package store

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/brand/horizon"
	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/notify/email"
	"github.com/eleven-am/nabu/internal/recurring"
)

const (
	recentPaymentCount = 3
)

// cycleWording is how a billing cycle is worded in an email and how many cycles make a year.
type cycleWording struct {
	phrase        string
	cyclesPerYear int64
}

// cycleWordings holds the wording of the monthly, quarterly and yearly cycles.
var cycleWordings = map[recurring.Frequency]cycleWording{
	recurring.Monthly:   {phrase: "a month", cyclesPerYear: 12},
	recurring.Quarterly: {phrase: "a quarter", cyclesPerYear: 4},
	recurring.Yearly:    {phrase: "a year", cyclesPerYear: 1},
}

// priceIncreaseReminders returns one reminder candidate per user who has price-increase alerts that
// are not dismissed and were created within the price alert window, and who has not turned price
// emails off. The subjects of a candidate are the IDs of those alerts. It only reads.
func priceIncreaseReminders(ctx context.Context, system System[Principal], now time.Time) ([]reminderCandidate, error) {
	optedOut, err := usersWithoutPriceAlertEmails(ctx, system)
	if err != nil {
		return nil, err
	}
	rows, err := readAllPages(
		reminderPageSize,
		func(after []golem.ReadOption[Alert]) ([]golem.Row[Alert], error) {
			return system.Alerts.FindMany(ctx, append([]golem.ReadOption[Alert]{
				Alerts.Where(Alerts.Kind.Eq(AlertPriceIncrease).And(Alerts.DismissedAt.IsNull()).And(Alerts.CreatedAt.GTE(now.Add(-priceAlertWindow)))),
				Alerts.OrderBy(Alerts.ID.Asc()),
				Alerts.Take(reminderPageSize),
				Alerts.Select(Alerts.ID, Alerts.UserID),
			}, after...)...)
		},
		func(row golem.Row[Alert]) (golem.UUID, error) {
			id, ok := golem.Value(row, Alerts.ID).Get()
			if !ok {
				return golem.UUID{}, errIncompleteRow
			}
			return id, nil
		},
		Alerts.ByID.Value,
	)
	if err != nil {
		return nil, err
	}
	alertsByUser := make(map[golem.UUID][]string)
	for _, row := range rows {
		id, idOK := golem.Value(row, Alerts.ID).Get()
		userID, userOK := golem.Value(row, Alerts.UserID).Get()
		if !idOK || !userOK {
			return nil, errIncompleteRow
		}
		if _, declined := optedOut[userID]; !declined {
			alertsByUser[userID] = append(alertsByUser[userID], id.String())
		}
	}
	return digestCandidates(ReminderPriceIncrease, alertsByUser), nil
}

// usersWithoutPriceAlertEmails returns the users who turned price emails off.
func usersWithoutPriceAlertEmails(ctx context.Context, system System[Principal]) (map[golem.UUID]struct{}, error) {
	rows, err := system.NotificationPreferences.FindMany(ctx,
		NotificationPreferences.Where(NotificationPreferences.PriceAlertEmails.Eq(false)),
		NotificationPreferences.Select(NotificationPreferences.UserID))
	if err != nil {
		return nil, err
	}
	declined := make(map[golem.UUID]struct{}, len(rows))
	for _, row := range rows {
		userID, ok := golem.Value(row, NotificationPreferences.UserID).Get()
		if !ok {
			return nil, errIncompleteRow
		}
		declined[userID] = struct{}{}
	}
	return declined, nil
}

// priceIncrease is a price change of a recurring series, as shown in the email: the series, its payee,
// currency and frequency, the next expected charge, the old and new amounts and the date of the
// change.
type priceIncrease struct {
	seriesID  golem.UUID
	payeeKey  string
	currency  string
	frequency recurring.Frequency
	nextDue   golem.Date
	from      string
	to        string
	changedOn golem.Date
}

// composePriceIncreaseReminder builds the price-change email for a candidate. It returns false and no
// content when none of the candidate's alerts is still open, so nothing is sent. A subject that is not
// an ID is a terminal error. One increase gets a detailed email with the cost of the change and the
// last payments; several get a summary of each and the total.
func composePriceIncreaseReminder(ctx context.Context, system System[Principal], deps Dependencies, candidate reminderCandidate) (email.Content, bool, error) {
	increases, err := openPriceIncreases(ctx, system, candidate)
	if err != nil || len(increases) == 0 {
		return email.Content{}, false, err
	}
	seriesIDs := make([]golem.UUID, len(increases))
	for i, increase := range increases {
		seriesIDs[i] = increase.seriesID
	}
	names, err := LoadRecurringSeriesNames(ctx, seriesIDs, RecurringSeriesFieldArgs{})
	if err != nil {
		return email.Content{}, false, err
	}
	marks, err := payeeMarks(ctx, system, seriesIDs)
	if err != nil {
		return email.Content{}, false, err
	}
	content := email.Content{
		Date:     deps.ApplicationNow(),
		Variant:  horizon.Rising,
		Eyebrow:  "Price change",
		Action:   publicLink(deps, "Open Recurring", config.RecurringPath),
		Reason:   "You get this because price emails are on.",
		Settings: publicLink(deps, "Turn them off", config.SettingsPath),
	}
	for _, increase := range increases {
		if mark := marks[increase.seriesID]; mark.image != nil {
			content.Images = append(content.Images, *mark.image)
		}
	}
	if len(increases) == 1 {
		err = describeSingleIncrease(ctx, system, candidate.userID, &content, increases[0], names[increases[0].seriesID], marks[increases[0].seriesID].mark)
	} else {
		err = describeIncreases(&content, increases, names, marks)
	}
	if err != nil {
		return email.Content{}, false, err
	}
	return content, true, nil
}

// openPriceIncreases reads the candidate's alerts that still belong to the user and are not dismissed,
// with the series each refers to and its next expected charge, sorted by series ID. A subject that is
// not an ID is a terminal error.
func openPriceIncreases(ctx context.Context, system System[Principal], candidate reminderCandidate) ([]priceIncrease, error) {
	alertIDs := make([]golem.UUID, 0, len(candidate.subjects))
	for _, subject := range candidate.subjects {
		id, err := golem.ParseUUID(subject)
		if err != nil {
			return nil, queue.Terminal(fmt.Errorf("%w: %w", errBadReminderSubject, err))
		}
		alertIDs = append(alertIDs, id)
	}
	alerts, err := system.Alerts.FindMany(ctx,
		Alerts.Where(Alerts.ID.In(alertIDs...).And(Alerts.UserID.Eq(candidate.userID)).And(Alerts.DismissedAt.IsNull())),
		Alerts.Select(Alerts.SeriesID, Alerts.FromAmount, Alerts.ToAmount, Alerts.ChangedOn),
	)
	if err != nil {
		return nil, err
	}
	increases := make([]priceIncrease, 0, len(alerts))
	for _, alert := range alerts {
		seriesID, seriesOK := golem.Value(alert, Alerts.SeriesID).Get()
		from, fromOK := golem.Value(alert, Alerts.FromAmount).Get()
		to, toOK := golem.Value(alert, Alerts.ToAmount).Get()
		changedOn, changedOK := golem.Value(alert, Alerts.ChangedOn).Get()
		if !seriesOK || !fromOK || !toOK || !changedOK {
			return nil, errIncompleteRow
		}
		series, err := system.RecurringSerieses.FindUnique(ctx, RecurringSerieses.ByID.Value(seriesID),
			RecurringSerieses.Select(RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Frequency, RecurringSerieses.LastSeen))
		if err != nil {
			return nil, err
		}
		payeeKey, payeeOK := golem.Value(series, RecurringSerieses.PayeeKey).Get()
		currency, currencyOK := golem.Value(series, RecurringSerieses.Currency).Get()
		frequency, frequencyOK := golem.Value(series, RecurringSerieses.Frequency).Get()
		if !payeeOK || !currencyOK || !frequencyOK {
			return nil, errIncompleteRow
		}
		nextDue, err := nextExpectedOf(series)
		if err != nil {
			return nil, err
		}
		increases = append(increases, priceIncrease{
			seriesID: seriesID, payeeKey: payeeKey, currency: currency, frequency: recurring.Frequency(frequency),
			nextDue: nextDue, from: from.String(), to: to.String(), changedOn: changedOn,
		})
	}
	sort.Slice(increases, func(i, j int) bool { return increases[i].seriesID.String() < increases[j].seriesID.String() })
	return increases, nil
}

// describeSingleIncrease fills the email for one increase: the headline, the new price as the hero, a
// sentence with the old price, the date of the change and the extra cost per cycle and per year, the
// last three payments and the next charge.
func describeSingleIncrease(ctx context.Context, system System[Principal], userID golem.UUID, content *email.Content, increase priceIncrease, name string, mark email.Mark) error {
	hero, err := email.MoneyAmount(increase.to, increase.currency, "")
	if err != nil {
		return err
	}
	before, err := email.MoneyAmount(increase.from, increase.currency, "")
	if err != nil {
		return err
	}
	cycle, year, err := extraCost(increase)
	if err != nil {
		return err
	}
	wording := cycleWordings[increase.frequency]
	content.Headline = name + " costs more now."
	content.Hero = &hero
	content.Sentence = []email.Span{
		{Text: fmt.Sprintf("%s, up from %s since %s. That’s ", wording.phrase, before, dayStart(increase.changedOn).Format(mailDayLayout))},
		{Text: fmt.Sprintf("%s more %s", cycle, wording.phrase), Accent: true},
		{Text: fmt.Sprintf(", %s over a year.", year)},
	}
	content.RowsTitle = "Last three payments"
	rows, err := recentPaymentRows(ctx, system, userID, increase, name, mark)
	if err != nil {
		return err
	}
	content.Rows = rows
	content.Aside = "Next charge " + dayStart(increase.nextDue).Format(mailDayLayout)
	return nil
}

// extraCost returns the extra cost of an increase per cycle and per year, computed exactly. It fails
// when an amount is not a decimal.
func extraCost(increase priceIncrease) (cycle, year email.Amount, err error) {
	from, fromOK := new(big.Rat).SetString(increase.from)
	to, toOK := new(big.Rat).SetString(increase.to)
	if !fromOK || !toOK {
		return email.Amount{}, email.Amount{}, fmt.Errorf("price increase amounts %q and %q are not decimals", increase.from, increase.to)
	}
	perCycle := new(big.Rat).Sub(to, from)
	perYear := new(big.Rat).Mul(perCycle, new(big.Rat).SetInt64(cycleWordings[increase.frequency].cyclesPerYear))
	return email.MoneyAmountOf(perCycle, increase.currency, ""), email.MoneyAmountOf(perYear, increase.currency, ""), nil
}

// recentPaymentRows returns the series' last three booked payments, newest first, as rows. Payments
// from the date of the change are noted as at the new price, and earlier ones are shown quietly.
func recentPaymentRows(ctx context.Context, system System[Principal], userID golem.UUID, increase priceIncrease, name string, mark email.Mark) ([]email.Row, error) {
	members, err := seriesPayments(ctx, system.Events, system.RecurringSerieses, paymentsOfSeries{
		userID: userID, seriesID: increase.seriesID, payeeKey: increase.payeeKey, currency: increase.currency,
	})
	if err != nil {
		return nil, err
	}
	payments := chargesOfPurchases(members)
	sort.SliceStable(payments, func(i, j int) bool { return payments[i].BookedOn.String() > payments[j].BookedOn.String() })
	if len(payments) > recentPaymentCount {
		payments = payments[:recentPaymentCount]
	}
	rows := make([]email.Row, len(payments))
	for i, payment := range payments {
		amount, err := email.MoneyAmount(payment.Amount.String(), increase.currency, debitSign)
		if err != nil {
			return nil, err
		}
		note := dayStart(payment.BookedOn).Format(mailDayLayout)
		if payment.BookedOn.String() >= increase.changedOn.String() {
			note += " · new price"
		}
		rows[i] = email.Row{Mark: mark, Name: name, Note: note, Amount: &amount, Quiet: payment.BookedOn.String() < increase.changedOn.String()}
	}
	return rows, nil
}

// describeIncreases fills the email for several increases: a headline with the count, a row for each
// series, sorted by name, and the total extra cost.
func describeIncreases(content *email.Content, increases []priceIncrease, names map[golem.UUID]string, marks map[golem.UUID]payeeMark) error {
	content.Headline = fmt.Sprintf("%d bills cost more now.", len(increases))
	content.RowsTitle = "What changed"
	for _, increase := range increases {
		before, err := email.MoneyAmount(increase.from, increase.currency, "")
		if err != nil {
			return err
		}
		amount, err := email.MoneyAmount(increase.to, increase.currency, "")
		if err != nil {
			return err
		}
		note := fmt.Sprintf("%s → since %s", before, dayStart(increase.changedOn).Format(mailDayLayout))
		content.Rows = append(content.Rows, email.Row{Mark: marks[increase.seriesID].mark, Name: names[increase.seriesID], Note: note, Amount: &amount})
	}
	sort.SliceStable(content.Rows, func(i, j int) bool { return content.Rows[i].Name < content.Rows[j].Name })
	content.Sentence = togetherSentence(increases)
	return nil
}

const monthsPerYear = 12

// togetherSentence returns the sentence with the extra cost of all the increases per month and per
// year. It returns nothing when the increases are in more than one currency or an amount is not a
// decimal.
func togetherSentence(increases []priceIncrease) []email.Span {
	yearly := new(big.Rat)
	for _, increase := range increases {
		from, fromOK := new(big.Rat).SetString(increase.from)
		to, toOK := new(big.Rat).SetString(increase.to)
		if !fromOK || !toOK || increase.currency != increases[0].currency {
			return nil
		}
		perYear := new(big.Rat).Sub(to, from)
		yearly.Add(yearly, perYear.Mul(perYear, new(big.Rat).SetInt64(cycleWordings[increase.frequency].cyclesPerYear)))
	}
	monthly := new(big.Rat).Quo(yearly, new(big.Rat).SetInt64(monthsPerYear))
	perMonth := email.MoneyAmountOf(monthly, increases[0].currency, "")
	perYear := email.MoneyAmountOf(yearly, increases[0].currency, "")
	return []email.Span{{Text: "Together that’s "}, {Text: perMonth.String() + " more a month", Accent: true}, {Text: ", " + perYear.String() + " over a year."}}
}
