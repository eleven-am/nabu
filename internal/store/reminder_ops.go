package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/notify"
	"github.com/eleven-am/nabu/internal/notify/email"
	"github.com/eleven-am/nabu/internal/recurring"
)

// ReminderJobTimeout is the time one reminder job may run. A claim on a reminder that is older
// than this plus a minute is treated as abandoned and may be taken over.
const ReminderJobTimeout = 2 * time.Minute

// Constants of the reminders. chargeDigestWeekday and chargeDigestDays define the charge digest
// week: seven days starting on a Monday. reminderPageSize is the page size of reads;
// reminderConflicts bounds retries of a conflicting transaction; reminderSettleTimeout bounds the
// detached write that marks a claim delivered or releases it; reminderClaimLifetime is how long a
// claim stands before it counts as abandoned; reminderDedupePrefix starts the queue deduplication
// key; chargeSubjectJoin and reminderSubjectsJoin are the separators of the subject encodings;
// remindersReason is the footer line of every reminder mail.
const (
	chargeDigestWeekday   = time.Monday
	chargeDigestDays      = 7
	daysPerWeek           = 7
	reminderPageSize      = 500
	reminderConflicts     = 3
	reminderSettleTimeout = 10 * time.Second
	reminderClaimLifetime = ReminderJobTimeout + time.Minute
	reminderDedupePrefix  = "reminder:"
	chargeSubjectJoin     = "@"
	reminderSubjectsJoin  = "\n"
	remindersReason       = "You get this because nabu reminds you about recurring payments and bank connections."
)

// Errors of reminder processing: a payload with a kind that is not one of the three reminder
// kinds, a charge subject that cannot be parsed, and a mail that was sent but whose claim could
// not be marked delivered.
var (
	errUnknownReminderKind = errors.New("unknown reminder kind")
	errBadReminderSubject  = errors.New("reminder subject is malformed")
	errReminderNotMarked   = errors.New("reminder was sent but not marked delivered")
)

// chargeSubjectParts is the decoded form of one charge subject: the payee key and currency of an
// active recurring series and the date its next charge is due.
type chargeSubjectParts struct {
	payeeKey string
	currency string
	dueOn    golem.Date
}

// reminderCandidate is one reminder to send: the user, the kind, and the subjects it covers. The
// subjects identify what is reminded about, a bank session id for an ending consent, an alert id
// for a price increase, or an encoded charge for the charge digest.
type reminderCandidate struct {
	userID   golem.UUID
	kind     ReminderKind
	subjects []string
}

// subjectKey joins the subjects into the single string stored with the job payload and the
// reminder log.
func (c reminderCandidate) subjectKey() string {
	return strings.Join(c.subjects, reminderSubjectsJoin)
}

// dedupeKey is the queue deduplication key of the reminder: the user, the kind and a hash of its
// subjects, so the same reminder is queued once.
func (c reminderCandidate) dedupeKey() string {
	digest := sha256.Sum256([]byte(c.subjectKey()))
	return reminderDedupePrefix + c.userID.String() + ":" + string(c.kind) + ":" + hex.EncodeToString(digest[:])
}

// payload returns the job payload that carries the candidate to RunReminder.
func (c reminderCandidate) payload() ReminderPayload {
	return ReminderPayload{UserID: c.userID.String(), Kind: c.kind, SubjectKey: c.subjectKey()}
}

// digestCandidates turns subjects grouped by user into one candidate of kind per user, with the
// subjects sorted. It sorts the slices in place.
func digestCandidates(kind ReminderKind, subjectsByUser map[golem.UUID][]string) []reminderCandidate {
	candidates := make([]reminderCandidate, 0, len(subjectsByUser))
	for userID, subjects := range subjectsByUser {
		slices.Sort(subjects)
		candidates = append(candidates, reminderCandidate{userID: userID, kind: kind, subjects: subjects})
	}
	return candidates
}

// EnqueueDueReminders is called by the system on a schedule. It does nothing when no mail settings
// are configured. Otherwise it collects the reminders that are due: ending bank consents
// (endingConsentReminders), the weekly charge digest (upcomingChargeReminders) and price increases
// (priceIncreaseReminders). For each one belonging to a user with an email address it queues a
// reminder job (enqueueReminder). A failure in one collection or one user does not stop the
// others; all failures are returned joined.
func EnqueueDueReminders(ctx context.Context, system System[Principal], deps Dependencies) error {
	configured, err := system.MailSettingses.Count(ctx)
	if err != nil || configured == 0 {
		return err
	}
	recipients, err := usersWithEmail(ctx, system)
	if err != nil {
		return err
	}
	now := deps.Now()
	consents, consentErr := endingConsentReminders(ctx, system, deps.Policy.ConsentWarnWindow, now)
	charges, chargeErr := upcomingChargeReminders(ctx, system, deps)
	prices, priceErr := priceIncreaseReminders(ctx, system, now)
	failures := []error{consentErr, chargeErr, priceErr}
	for _, candidate := range slices.Concat(consents, charges, prices) {
		if _, deliverable := recipients[candidate.userID]; !deliverable {
			continue
		}
		if err := enqueueReminder(ctx, system, deps, candidate); err != nil {
			failures = append(failures, fmt.Errorf("schedule %s reminder for user %s: %w", candidate.kind, candidate.userID, err))
		}
	}
	return errors.Join(failures...)
}

// usersWithEmail returns the ids of all users who have an email address, read page by page.
func usersWithEmail(ctx context.Context, system System[Principal]) (map[golem.UUID]struct{}, error) {
	rows, err := readAllPages(
		reminderPageSize,
		func(after []golem.ReadOption[User]) ([]golem.Row[User], error) {
			return system.Users.FindMany(ctx, append([]golem.ReadOption[User]{
				Users.Where(Users.Email.IsNotNull()),
				Users.OrderBy(Users.ID.Asc()),
				Users.Take(reminderPageSize),
				Users.Select(Users.ID),
			}, after...)...)
		},
		func(row golem.Row[User]) (golem.UUID, error) {
			id, ok := golem.Value(row, Users.ID).Get()
			if !ok {
				return golem.UUID{}, errIncompleteRow
			}
			return id, nil
		},
		Users.ByID.Value,
	)
	if err != nil {
		return nil, err
	}
	recipients := make(map[golem.UUID]struct{}, len(rows))
	for _, row := range rows {
		id, _ := golem.Value(row, Users.ID).Get()
		recipients[id] = struct{}{}
	}
	return recipients, nil
}

// endingConsentReminders returns one candidate per bank connection that is the current one of its
// bank and is expiring within warnWindow of now, addressed to the connection's user and with the
// connection id as its subject. It reads all bank sessions page by page.
func endingConsentReminders(ctx context.Context, system System[Principal], warnWindow time.Duration, now time.Time) ([]reminderCandidate, error) {
	rows, err := readAllPages(
		reminderPageSize,
		func(after []golem.ReadOption[BankSession]) ([]golem.Row[BankSession], error) {
			return system.BankSessions.FindMany(ctx, append([]golem.ReadOption[BankSession]{
				BankSessions.Where(golem.All[BankSession]()),
				BankSessions.OrderBy(BankSessions.ID.Asc()),
				BankSessions.Take(reminderPageSize),
				BankSessions.Select(bankConnectionColumns()...),
			}, after...)...)
		},
		func(row golem.Row[BankSession]) (golem.UUID, error) {
			id, ok := golem.Value(row, BankSessions.ID).Get()
			if !ok {
				return golem.UUID{}, errIncompleteRow
			}
			return id, nil
		},
		BankSessions.ByID.Value,
	)
	if err != nil {
		return nil, err
	}
	connections, err := bankConnectionsOf(rows)
	if err != nil {
		return nil, err
	}
	currents := currentOfEachBank(connections, now)
	candidates := make([]reminderCandidate, 0, len(connections))
	for _, connection := range connections {
		if !currents.isCurrent(connection.id) || connection.stateAt(now, warnWindow) != ConnectionExpiring {
			continue
		}
		candidates = append(candidates, reminderCandidate{userID: connection.userID, kind: ReminderConsentEnding, subjects: []string{connection.id.String()}})
	}
	return candidates, nil
}

// upcomingChargeReminders collects the weekly charge digests that are still to be sent, one
// candidate per user.
//
// The digest week is the seven days beginning on the Monday on or before today in the
// application's zone. A digest belongs to the week its charges fall due in: it lists the active
// recurring series whose next expected charge is due today or later and still inside that week,
// never one that falls due the following week even when it is within seven days. A user who
// already has a delivered digest for the current week (usersDigestedForWeek) is skipped for the
// rest of the week. Because the check runs repeatedly, a user whose digest was not sent
// earlier, because nothing was due yet, the send failed or the claim was abandoned, is caught up
// later in the same week with the charges still ahead.
//
// It fails with errIncompleteRow when a column is missing, or with the store or date error.
func upcomingChargeReminders(ctx context.Context, system System[Principal], deps Dependencies) ([]reminderCandidate, error) {
	today, err := deps.ApplicationToday()
	if err != nil {
		return nil, err
	}
	weekStart := chargeDigestWeekStart(today, deps.Zone)
	weekStartDay, err := golem.DateFromTime(weekStart)
	if err != nil {
		return nil, err
	}
	digested, err := usersDigestedForWeek(ctx, system, weekStart, weekStartDay)
	if err != nil {
		return nil, err
	}
	rows, err := readAllPages(
		reminderPageSize,
		func(after []golem.ReadOption[RecurringSeries]) ([]golem.Row[RecurringSeries], error) {
			return system.RecurringSerieses.FindMany(ctx, append([]golem.ReadOption[RecurringSeries]{
				RecurringSerieses.Where(RecurringSerieses.Status.Eq(RecurringActive)),
				RecurringSerieses.OrderBy(RecurringSerieses.ID.Asc()),
				RecurringSerieses.Take(reminderPageSize),
				RecurringSerieses.Select(RecurringSerieses.ID, RecurringSerieses.UserID, RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.LastSeen, RecurringSerieses.Frequency),
			}, after...)...)
		},
		func(row golem.Row[RecurringSeries]) (golem.UUID, error) {
			id, ok := golem.Value(row, RecurringSerieses.ID).Get()
			if !ok {
				return golem.UUID{}, errIncompleteRow
			}
			return id, nil
		},
		RecurringSerieses.ByID.Value,
	)
	if err != nil {
		return nil, err
	}
	dueByUser := make(map[golem.UUID][]string)
	for _, row := range rows {
		userID, userOK := golem.Value(row, RecurringSerieses.UserID).Get()
		payee, payeeOK := golem.Value(row, RecurringSerieses.PayeeKey).Get()
		currency, currencyOK := golem.Value(row, RecurringSerieses.Currency).Get()
		if !userOK || !payeeOK || !currencyOK {
			return nil, errIncompleteRow
		}
		due, err := nextExpectedOf(row)
		if err != nil {
			return nil, err
		}
		if _, alreadyDigested := digested[userID]; alreadyDigested {
			continue
		}
		if recurring.DueWithin(due, today, chargeDigestDays) && dueInDigestWeek(due, weekStartDay) {
			dueByUser[userID] = append(dueByUser[userID], chargeSubject(chargeSubjectParts{payeeKey: payee, currency: currency, dueOn: due}))
		}
	}
	return digestCandidates(ReminderChargeUpcoming, dueByUser), nil
}

// chargeDigestWeekStart returns midnight, in zone, of the Monday that starts the week containing
// today.
func chargeDigestWeekStart(today golem.Date, zone *time.Location) time.Time {
	daysSinceWeekStart := (int(dayStart(today).Weekday()) - int(chargeDigestWeekday) + daysPerWeek) % daysPerWeek
	return time.Date(today.Year(), today.Month(), today.Day()-daysSinceWeekStart, 0, 0, 0, 0, zone)
}

// usersDigestedForWeek returns the users who already received the charge digest
// for the week beginning weekStartDay. A delivered digest belongs to the week
// its charges fall due in, so a previous week's digest that is delivered or
// retried after the week boundary does not count. claimedSince only bounds the
// log read; the week is decided by the digest's own subjects.
func usersDigestedForWeek(ctx context.Context, system System[Principal], claimedSince time.Time, weekStartDay golem.Date) (map[golem.UUID]struct{}, error) {
	rows, err := readAllPages(
		reminderPageSize,
		func(after []golem.ReadOption[ReminderLog]) ([]golem.Row[ReminderLog], error) {
			return system.ReminderLogs.FindMany(ctx, append([]golem.ReadOption[ReminderLog]{
				ReminderLogs.Where(ReminderLogs.Kind.Eq(ReminderChargeUpcoming).And(ReminderLogs.DeliveredAt.IsNotNull()).And(ReminderLogs.ClaimedAt.GTE(claimedSince))),
				ReminderLogs.OrderBy(ReminderLogs.ID.Asc()),
				ReminderLogs.Take(reminderPageSize),
				ReminderLogs.Select(ReminderLogs.ID, ReminderLogs.UserID, ReminderLogs.SubjectKey),
			}, after...)...)
		},
		func(row golem.Row[ReminderLog]) (golem.UUID, error) {
			id, ok := golem.Value(row, ReminderLogs.ID).Get()
			if !ok {
				return golem.UUID{}, errIncompleteRow
			}
			return id, nil
		},
		ReminderLogs.ByID.Value,
	)
	if err != nil {
		return nil, err
	}
	digested := make(map[golem.UUID]struct{}, len(rows))
	for _, row := range rows {
		userID, userOK := golem.Value(row, ReminderLogs.UserID).Get()
		subjectKey, subjectOK := golem.Value(row, ReminderLogs.SubjectKey).Get()
		if !userOK || !subjectOK {
			return nil, errIncompleteRow
		}
		inWeek, err := digestFallsInWeek(subjectKey, weekStartDay)
		if err != nil {
			return nil, err
		}
		if inWeek {
			digested[userID] = struct{}{}
		}
	}
	return digested, nil
}

// digestFallsInWeek reports whether the charge digest identified by subjectKey
// lists charges due in the chargeDigestDays beginning weekStartDay. It fails
// with errBadReminderSubject when a subject cannot be parsed.
func digestFallsInWeek(subjectKey string, weekStartDay golem.Date) (bool, error) {
	for _, subject := range strings.Split(subjectKey, reminderSubjectsJoin) {
		parts, err := parseChargeSubject(subject)
		if err != nil {
			return false, err
		}
		if dueInDigestWeek(parts.dueOn, weekStartDay) {
			return true, nil
		}
	}
	return false, nil
}

// dueInDigestWeek reports whether a charge due on due belongs to the digest
// week beginning weekStartDay.
func dueInDigestWeek(due, weekStartDay golem.Date) bool {
	return recurring.DueWithin(due, weekStartDay, chargeDigestDays)
}

// dayStart returns midnight UTC of the date, for date arithmetic.
func dayStart(date golem.Date) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
}

// chargeSubject encodes a charge as one subject string, payee key, currency and due date joined by
// chargeSubjectJoin. parseChargeSubject is its inverse.
func chargeSubject(parts chargeSubjectParts) string {
	return strings.Join([]string{parts.payeeKey, parts.currency, parts.dueOn.String()}, chargeSubjectJoin)
}

// parseChargeSubject decodes a subject made by chargeSubject. The payee key may itself contain the
// separator, so only the last two fields are the currency and the date. It fails with
// errBadReminderSubject when there are too few fields or the date does not parse.
func parseChargeSubject(subject string) (chargeSubjectParts, error) {
	fields := strings.Split(subject, chargeSubjectJoin)
	if len(fields) < 3 {
		return chargeSubjectParts{}, errBadReminderSubject
	}
	dueIndex := len(fields) - 1
	date, err := golem.ParseDate(fields[dueIndex])
	if err != nil {
		return chargeSubjectParts{}, fmt.Errorf("%w: %w", errBadReminderSubject, err)
	}
	return chargeSubjectParts{
		payeeKey: strings.Join(fields[:dueIndex-1], chargeSubjectJoin),
		currency: fields[dueIndex-1],
		dueOn:    date,
	}, nil
}

// reminderLogsOf selects the reminder log rows of the candidate's user and kind for the given
// subjects.
func reminderLogsOf(candidate reminderCandidate, subjects ...string) golem.Predicate[ReminderLog] {
	return ReminderLogs.UserID.Eq(candidate.userID).
		And(ReminderLogs.Kind.Eq(candidate.kind)).
		And(ReminderLogs.SubjectKey.Compare(golem.DefaultComparison()).In(subjects...))
}

// abandonedClaim selects log rows that were claimed but never delivered and whose claim is older
// than reminderClaimLifetime at now, so another run may take them over.
func abandonedClaim(now time.Time) golem.Predicate[ReminderLog] {
	return ReminderLogs.DeliveredAt.IsNull().And(ReminderLogs.ClaimedAt.LTE(now.Add(-reminderClaimLifetime)))
}

// pendingSubjects returns the candidate's subjects that still need sending: those with no log row,
// or only an abandoned claim. A subject that is delivered, or claimed by a run that is still
// within its lifetime, is left out.
func pendingSubjects(ctx context.Context, logs reminderLogReader, candidate reminderCandidate, now time.Time) ([]string, error) {
	rows, err := logs.FindMany(ctx,
		ReminderLogs.Where(reminderLogsOf(candidate, candidate.subjects...).And(abandonedClaim(now).Not())),
		ReminderLogs.Select(ReminderLogs.SubjectKey),
	)
	if err != nil {
		return nil, err
	}
	handled := make(map[string]bool, len(rows))
	for _, row := range rows {
		subject, ok := golem.Value(row, ReminderLogs.SubjectKey).Get()
		if !ok {
			return nil, errIncompleteRow
		}
		handled[subject] = true
	}
	var pending []string
	for _, subject := range candidate.subjects {
		if !handled[subject] {
			pending = append(pending, subject)
		}
	}
	return pending, nil
}

// reminderLogReader is the read access to the reminder log shared by the system and a transaction.
type reminderLogReader interface {
	FindMany(ctx context.Context, options ...golem.ReadOption[ReminderLog]) ([]golem.Row[ReminderLog], error)
}

// enqueueReminder queues the reminder job for the candidate in one retried transaction, covering
// only the subjects that are still pending. Nothing is queued when every subject is handled. The
// job is deduplicated by the pending subjects.
func enqueueReminder(ctx context.Context, system System[Principal], deps Dependencies, candidate reminderCandidate) error {
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		pending, err := pendingSubjects(ctx, tx.ReminderLogs, candidate, claimInstant(deps.Now()))
		if err != nil || len(pending) == 0 {
			return err
		}
		candidate.subjects = pending
		job, err := deps.ReminderJob.New(candidate.payload(), queue.Dedupe(candidate.dedupeKey()))
		if err != nil {
			return err
		}
		_, err = tx.Enqueue(ctx, job)
		return err
	}, golem.RetryConflicts(reminderConflicts))
}

// RunReminder is the queue handler of a reminder job, called by the system. It sends one reminder
// mail and records that it did.
//
// It decodes the payload (a bad user id or unknown kind is terminal), finds the user's email
// address (a user without one is terminal with errMailNoRecipient), and claims the subjects that
// are still pending by writing a reminder log row for each (claimReminder). With nothing pending
// it returns nil. It then composes and sends the mail (sendReminder). When the mail was delivered
// it marks the claimed rows delivered. When it was not, because the reminder was no longer due or
// sending failed, it releases the claim by deleting its rows, and returns the send error, nil for
// a reminder that was no longer due.
//
// A mail that was sent but could not be marked delivered fails terminally with
// errReminderNotMarked, so it is not sent twice.
func RunReminder(ctx context.Context, system System[Principal], deps Dependencies, job queue.Job[ReminderPayload]) error {
	candidate, err := reminderOfPayload(job.Payload)
	if err != nil {
		return queue.Terminal(err)
	}
	recipient, err := emailOf(ctx, system.Users, candidate.userID)
	if err != nil {
		return terminalWhen(err, errMailNoRecipient)
	}
	claim, err := claimReminder(ctx, system, candidate, deps.Now())
	if err != nil || len(claim.reminder.subjects) == 0 {
		return err
	}
	delivered, err := sendReminder(ctx, system, deps, claim.reminder, recipient)
	if delivered {
		return markReminderDelivered(ctx, system, claim, deps.Now())
	}
	if releaseErr := releaseReminder(ctx, system, claim); releaseErr != nil {
		return errors.Join(err, releaseErr)
	}
	return err
}

// sendReminder composes the mail for the candidate and delivers it to recipient. It returns true
// only when the mail was delivered. It returns false with a nil error when the reminder is no
// longer due, and false with the compose or delivery error otherwise.
func sendReminder(ctx context.Context, system System[Principal], deps Dependencies, candidate reminderCandidate, recipient string) (bool, error) {
	content, due, err := composeReminder(ctx, system, deps, candidate)
	if err != nil || !due {
		return false, err
	}
	message, err := content.Compose(recipient)
	if err != nil {
		return false, err
	}
	if err := deliverMail(ctx, system.MailSettingses, deps, message); err != nil {
		return false, err
	}
	return true, nil
}

// terminalWhen makes err terminal for the queue when it is the permanent error, and leaves it
// retryable otherwise.
func terminalWhen(err, permanent error) error {
	if errors.Is(err, permanent) {
		return queue.Terminal(err)
	}
	return err
}

// reminderOfPayload decodes a job payload to a candidate. It fails when the user id does not
// parse, or with errUnknownReminderKind for a kind other than consent ending, charge upcoming or
// price increase.
func reminderOfPayload(payload ReminderPayload) (reminderCandidate, error) {
	userID, err := golem.ParseUUID(payload.UserID)
	if err != nil {
		return reminderCandidate{}, fmt.Errorf("reminder payload user: %w", err)
	}
	switch payload.Kind {
	case ReminderConsentEnding, ReminderChargeUpcoming, ReminderPriceIncrease:
		return reminderCandidate{userID: userID, kind: payload.Kind, subjects: strings.Split(payload.SubjectKey, reminderSubjectsJoin)}, nil
	default:
		return reminderCandidate{}, fmt.Errorf("%w: %q", errUnknownReminderKind, string(payload.Kind))
	}
}

// composeReminder builds the mail of the candidate's kind. It returns the content and whether the
// reminder is still due; when it is not, nothing should be sent.
func composeReminder(ctx context.Context, system System[Principal], deps Dependencies, candidate reminderCandidate) (email.Content, bool, error) {
	switch candidate.kind {
	case ReminderConsentEnding:
		return composeConsentReminder(ctx, system, deps, candidate)
	case ReminderPriceIncrease:
		return composePriceIncreaseReminder(ctx, system, deps, candidate)
	default:
		return composeChargeReminder(ctx, system, deps, candidate)
	}
}

// composeConsentReminder builds the mail that tells a user to reconnect a bank. The subject is the
// bank session id; a malformed id is terminal. The reminder is not due when the session no longer
// exists for the user, is no longer active or has already expired.
func composeConsentReminder(ctx context.Context, system System[Principal], deps Dependencies, candidate reminderCandidate) (email.Content, bool, error) {
	sessionID, err := golem.ParseUUID(candidate.subjects[0])
	if err != nil {
		return email.Content{}, false, queue.Terminal(fmt.Errorf("%w: %w", errBadReminderSubject, err))
	}
	session, found, err := system.BankSessions.FindFirst(ctx,
		BankSessions.Where(BankSessions.ID.Eq(sessionID).And(BankSessions.UserID.Eq(candidate.userID))),
		BankSessions.Select(BankSessions.AspspName, BankSessions.Status, BankSessions.ValidUntil),
	)
	if err != nil || !found {
		return email.Content{}, false, err
	}
	status, _ := golem.Value(session, BankSessions.Status).Get()
	validUntil, _ := golem.Value(session, BankSessions.ValidUntil).Get()
	if status != SessionActive || !validUntil.After(deps.Now()) {
		return email.Content{}, false, nil
	}
	aspsp, _ := golem.Value(session, BankSessions.AspspName).Get()
	return email.Content{
		Date:     deps.ApplicationNow(),
		Eyebrow:  "Bank connection",
		Headline: aspsp + " needs you to reconnect soon.",
		Sentence: []email.Span{{Text: "Your bank’s permission for nabu ends on " + validUntil.In(deps.Zone).Format(mailDayLayout) + ". Reconnect before then and syncing carries on without a gap."}},
		Aside:    "Takes about a minute",
		Action:   publicLink(deps, "Open Banks", config.AccountsPath),
		Reason:   remindersReason,
	}, true, nil
}

// dueCharge is a recurring charge falling due: its series, amount, whether the amount is
// approximate because the price varies, currency and due date.
type dueCharge struct {
	seriesID    golem.UUID
	amount      string
	approximate bool
	currency    string
	dueOn       golem.Date
}

// composeChargeReminder builds the weekly charge digest mail. It decodes each subject (a malformed
// one is terminal) and looks up the series due on that date (dueChargesOf). It is not due when
// none of them is still due, for example because the series was cancelled or its next date moved.
// Otherwise it lists each charge with its payee, due day and amount; one charge names the payee in
// the headline, several show a count and, when they share a currency, a total.
func composeChargeReminder(ctx context.Context, system System[Principal], deps Dependencies, candidate reminderCandidate) (email.Content, bool, error) {
	var charges []dueCharge
	for _, subjectKey := range candidate.subjects {
		subject, err := parseChargeSubject(subjectKey)
		if err != nil {
			return email.Content{}, false, queue.Terminal(err)
		}
		due, err := dueChargesOf(ctx, system, candidate.userID, subject)
		if err != nil {
			return email.Content{}, false, err
		}
		charges = append(charges, due...)
	}
	if len(charges) == 0 {
		return email.Content{}, false, nil
	}
	today, err := deps.ApplicationToday()
	if err != nil {
		return email.Content{}, false, err
	}
	rows, err := chargeRows(ctx, system, charges, today)
	if err != nil {
		return email.Content{}, false, err
	}
	content := email.Content{
		Date:      deps.ApplicationNow(),
		Eyebrow:   "Coming up",
		Headline:  rows.rows[0].Name + " charges you this week.",
		RowsTitle: "This week",
		Rows:      rows.rows,
		Action:    publicLink(deps, "Open Recurring", config.RecurringPath),
		Reason:    remindersReason,
		Images:    rows.images,
	}
	if len(charges) > 1 {
		content.Headline = fmt.Sprintf("%d charges this week.", len(charges))
		content.Aside = totalDue(charges)
	}
	return content, true, nil
}

// totalDue returns the "Total" line summing the charges, marked approximate when any amount is, or
// an empty string when an amount cannot be read or the currencies differ.
func totalDue(charges []dueCharge) string {
	total := new(big.Rat)
	approximate := false
	for _, charge := range charges {
		amount, ok := new(big.Rat).SetString(charge.amount)
		if !ok || charge.currency != charges[0].currency {
			return ""
		}
		total.Add(total, amount)
		approximate = approximate || charge.approximate
	}
	sum := email.MoneyAmountOf(total, charges[0].currency, "")
	sum.Approximate = approximate
	return "Total " + sum.String()
}

// dueDayNote names the due day relative to today: Today, Tomorrow, or the weekday.
func dueDayNote(dueOn, today golem.Date) string {
	due := dayStart(dueOn)
	switch due.Sub(dayStart(today)) {
	case 0:
		return "Today"
	case 24 * time.Hour:
		return "Tomorrow"
	default:
		return due.Weekday().String()
	}
}

// dueChargesOf returns the user's active recurring series of the payee and currency in subject
// whose next expected charge falls on the subject's date.
func dueChargesOf(ctx context.Context, system System[Principal], userID golem.UUID, subject chargeSubjectParts) ([]dueCharge, error) {
	series, err := system.RecurringSerieses.FindMany(ctx,
		RecurringSerieses.Where(RecurringSerieses.UserID.Eq(userID).
			And(RecurringSerieses.PayeeKey.Eq(subject.payeeKey)).
			And(RecurringSerieses.Currency.Eq(subject.currency)).
			And(RecurringSerieses.Status.Eq(RecurringActive))),
		RecurringSerieses.Select(RecurringSerieses.ID, RecurringSerieses.Amount, RecurringSerieses.Pricing, RecurringSerieses.LastSeen, RecurringSerieses.Frequency),
	)
	if err != nil {
		return nil, err
	}
	var due []dueCharge
	for _, row := range series {
		currentDue, err := nextExpectedOf(row)
		if err != nil {
			return nil, err
		}
		id, hasID := golem.Value(row, RecurringSerieses.ID).Get()
		amount, hasAmount := golem.Value(row, RecurringSerieses.Amount).Get()
		pricing, hasPricing := golem.Value(row, RecurringSerieses.Pricing).Get()
		if !hasID || !hasAmount || !hasPricing {
			return nil, errIncompleteRow
		}
		if currentDue == subject.dueOn {
			due = append(due, dueCharge{seriesID: id, amount: amount.String(), approximate: pricing == RecurringVarying, currency: subject.currency, dueOn: currentDue})
		}
	}
	return due, nil
}

// reminderRows are the table rows of a charge digest mail and the inline images its payee marks
// need.
type reminderRows struct {
	rows   []email.Row
	images []notify.InlineImage
}

// chargeRows builds one mail row per charge with the series name, payee mark, due day note and
// debit amount, and collects the inline images of the marks.
func chargeRows(ctx context.Context, system System[Principal], charges []dueCharge, today golem.Date) (reminderRows, error) {
	seriesIDs := make([]golem.UUID, len(charges))
	for i, charge := range charges {
		seriesIDs[i] = charge.seriesID
	}
	names, err := LoadRecurringSeriesNames(ctx, seriesIDs, RecurringSeriesFieldArgs{})
	if err != nil {
		return reminderRows{}, err
	}
	marks, err := payeeMarks(ctx, system, seriesIDs)
	if err != nil {
		return reminderRows{}, err
	}
	var result reminderRows
	for _, charge := range charges {
		amount, err := email.MoneyAmount(charge.amount, charge.currency, debitSign)
		if err != nil {
			return reminderRows{}, err
		}
		amount.Approximate = charge.approximate
		mark := marks[charge.seriesID]
		result.rows = append(result.rows, email.Row{Mark: mark.mark, Name: names[charge.seriesID], Note: dueDayNote(charge.dueOn, today), Amount: &amount})
		if mark.image != nil {
			result.images = append(result.images, *mark.image)
		}
	}
	return result, nil
}

// reminderClaim is one run's hold on a reminder: the candidate narrowed to the subjects claimed,
// the claim time and the ids of the log rows written for it.
type reminderClaim struct {
	reminder  reminderCandidate
	claimedAt time.Time
	rows      []golem.UUID
}

// ownUnsettledRows selects the claim's log rows that are still undelivered and still carry this
// claim's time, so a row another run took over is never touched.
func (c reminderClaim) ownUnsettledRows() golem.Predicate[ReminderLog] {
	return ReminderLogs.ID.In(c.rows...).
		And(ReminderLogs.DeliveredAt.IsNull()).
		And(ReminderLogs.ClaimedAt.Eq(c.claimedAt))
}

// claimInstant is the time as stored on a claim: UTC at microsecond precision, so it compares
// equal after a round trip through the store.
func claimInstant(now time.Time) time.Time {
	return now.UTC().Truncate(time.Microsecond)
}

// claimReminder writes a log row for each subject that is still pending, in one retried
// transaction, so that other runs see them as handled. An abandoned row is taken over by giving it
// the new claim time. It returns the claim; the claimed reminder has no subjects when everything
// was already handled.
func claimReminder(ctx context.Context, system System[Principal], candidate reminderCandidate, now time.Time) (reminderClaim, error) {
	claimedAt := claimInstant(now)
	var claim reminderClaim
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		claim = reminderClaim{reminder: candidate, claimedAt: claimedAt}
		pending, err := pendingSubjects(ctx, tx.ReminderLogs, candidate, claimedAt)
		if err != nil {
			return err
		}
		claim.reminder.subjects = pending
		for _, subject := range pending {
			row, err := claimSubject(ctx, tx, candidate, subject, claimedAt)
			if err != nil {
				return err
			}
			claim.rows = append(claim.rows, row)
		}
		return nil
	}, golem.RetryConflicts(reminderConflicts))
	return claim, err
}

// claimSubject claims one subject: it takes over an abandoned log row when there is one and
// otherwise creates a new one, and returns the row id.
func claimSubject(ctx context.Context, tx *SystemTx[Principal], candidate reminderCandidate, subject string, claimedAt time.Time) (golem.UUID, error) {
	abandoned, found, err := tx.ReminderLogs.FindFirst(ctx,
		ReminderLogs.Where(reminderLogsOf(candidate, subject).And(abandonedClaim(claimedAt))),
		ReminderLogs.Select(ReminderLogs.ID),
	)
	if err != nil {
		return golem.UUID{}, err
	}
	if found {
		return retakeClaim(ctx, tx, abandoned, claimedAt)
	}
	created, err := tx.ReminderLogs.Create(ctx, ReminderLogs.Create(
		ReminderLogs.UserID.Create(candidate.userID),
		ReminderLogs.Kind.Create(candidate.kind),
		ReminderLogs.SubjectKey.Create(subject),
		ReminderLogs.ClaimedAt.Create(claimedAt),
	), ReminderLogs.Select(ReminderLogs.ID))
	if err != nil {
		return golem.UUID{}, err
	}
	return claimRowID(created)
}

// retakeClaim gives an abandoned log row the new claim time and returns its id.
func retakeClaim(ctx context.Context, tx *SystemTx[Principal], abandoned golem.Row[ReminderLog], claimedAt time.Time) (golem.UUID, error) {
	id, err := claimRowID(abandoned)
	if err != nil {
		return golem.UUID{}, err
	}
	_, err = tx.ReminderLogs.UpdateMany(ctx, ReminderLogs.ID.Eq(id), ReminderLogs.UpdateMany(ReminderLogs.ClaimedAt.Set(claimedAt)))
	return id, err
}

// claimRowID reads the id of a log row; it fails with errIncompleteRow when it is missing.
func claimRowID(row golem.Row[ReminderLog]) (golem.UUID, error) {
	id, ok := golem.Value(row, ReminderLogs.ID).Get()
	if !ok {
		return golem.UUID{}, errIncompleteRow
	}
	return id, nil
}

// markReminderDelivered records the claim's rows as delivered at now. It uses a context detached
// from the job's cancellation, limited by reminderSettleTimeout, because the mail has been sent
// already. It fails terminally with errReminderNotMarked when the update fails or does not update
// every claimed row.
func markReminderDelivered(ctx context.Context, system System[Principal], claim reminderClaim, now time.Time) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), reminderSettleTimeout)
	defer cancel()
	marked, err := system.ReminderLogs.UpdateMany(ctx,
		claim.ownUnsettledRows(),
		ReminderLogs.UpdateMany(ReminderLogs.DeliveredAt.Set(claimInstant(now))),
	)
	if err != nil {
		return queue.Terminal(fmt.Errorf("%w: %w", errReminderNotMarked, err))
	}
	if int(marked) != len(claim.rows) {
		return queue.Terminal(fmt.Errorf("%w: %d of %d claims were still this run's", errReminderNotMarked, marked, len(claim.rows)))
	}
	return nil
}

// releaseReminder deletes the claim's own undelivered rows so the reminder can be tried again. It
// uses a detached context limited by reminderSettleTimeout.
func releaseReminder(ctx context.Context, system System[Principal], claim reminderClaim) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), reminderSettleTimeout)
	defer cancel()
	_, err := system.ReminderLogs.DeleteMany(ctx, claim.ownUnsettledRows())
	return err
}
