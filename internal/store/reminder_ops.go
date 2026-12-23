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

const ReminderJobTimeout = 2 * time.Minute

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

var (
	errUnknownReminderKind = errors.New("unknown reminder kind")
	errBadReminderSubject  = errors.New("reminder subject is malformed")
	errReminderNotMarked   = errors.New("reminder was sent but not marked delivered")
)

type chargeSubjectParts struct {
	payeeKey string
	currency string
	dueOn    golem.Date
}

type reminderCandidate struct {
	userID   golem.UUID
	kind     ReminderKind
	subjects []string
}

func (c reminderCandidate) subjectKey() string {
	return strings.Join(c.subjects, reminderSubjectsJoin)
}

func (c reminderCandidate) dedupeKey() string {
	digest := sha256.Sum256([]byte(c.subjectKey()))
	return reminderDedupePrefix + c.userID.String() + ":" + string(c.kind) + ":" + hex.EncodeToString(digest[:])
}

func (c reminderCandidate) payload() ReminderPayload {
	return ReminderPayload{UserID: c.userID.String(), Kind: c.kind, SubjectKey: c.subjectKey()}
}

func digestCandidates(kind ReminderKind, subjectsByUser map[golem.UUID][]string) []reminderCandidate {
	candidates := make([]reminderCandidate, 0, len(subjectsByUser))
	for userID, subjects := range subjectsByUser {
		slices.Sort(subjects)
		candidates = append(candidates, reminderCandidate{userID: userID, kind: kind, subjects: subjects})
	}
	return candidates
}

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

func dayStart(date golem.Date) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
}

func chargeSubject(parts chargeSubjectParts) string {
	return strings.Join([]string{parts.payeeKey, parts.currency, parts.dueOn.String()}, chargeSubjectJoin)
}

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

func reminderLogsOf(candidate reminderCandidate, subjects ...string) golem.Predicate[ReminderLog] {
	return ReminderLogs.UserID.Eq(candidate.userID).
		And(ReminderLogs.Kind.Eq(candidate.kind)).
		And(ReminderLogs.SubjectKey.Compare(golem.DefaultComparison()).In(subjects...))
}

func abandonedClaim(now time.Time) golem.Predicate[ReminderLog] {
	return ReminderLogs.DeliveredAt.IsNull().And(ReminderLogs.ClaimedAt.LTE(now.Add(-reminderClaimLifetime)))
}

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

type reminderLogReader interface {
	FindMany(ctx context.Context, options ...golem.ReadOption[ReminderLog]) ([]golem.Row[ReminderLog], error)
}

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

func terminalWhen(err, permanent error) error {
	if errors.Is(err, permanent) {
		return queue.Terminal(err)
	}
	return err
}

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

type dueCharge struct {
	seriesID    golem.UUID
	amount      string
	approximate bool
	currency    string
	dueOn       golem.Date
}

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

type reminderRows struct {
	rows   []email.Row
	images []notify.InlineImage
}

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

type reminderClaim struct {
	reminder  reminderCandidate
	claimedAt time.Time
	rows      []golem.UUID
}

func (c reminderClaim) ownUnsettledRows() golem.Predicate[ReminderLog] {
	return ReminderLogs.ID.In(c.rows...).
		And(ReminderLogs.DeliveredAt.IsNull()).
		And(ReminderLogs.ClaimedAt.Eq(c.claimedAt))
}

func claimInstant(now time.Time) time.Time {
	return now.UTC().Truncate(time.Microsecond)
}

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

func retakeClaim(ctx context.Context, tx *SystemTx[Principal], abandoned golem.Row[ReminderLog], claimedAt time.Time) (golem.UUID, error) {
	id, err := claimRowID(abandoned)
	if err != nil {
		return golem.UUID{}, err
	}
	_, err = tx.ReminderLogs.UpdateMany(ctx, ReminderLogs.ID.Eq(id), ReminderLogs.UpdateMany(ReminderLogs.ClaimedAt.Set(claimedAt)))
	return id, err
}

func claimRowID(row golem.Row[ReminderLog]) (golem.UUID, error) {
	id, ok := golem.Value(row, ReminderLogs.ID).Get()
	if !ok {
		return golem.UUID{}, errIncompleteRow
	}
	return id, nil
}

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

func releaseReminder(ctx context.Context, system System[Principal], claim reminderClaim) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), reminderSettleTimeout)
	defer cancel()
	_, err := system.ReminderLogs.DeleteMany(ctx, claim.ownUnsettledRows())
	return err
}
