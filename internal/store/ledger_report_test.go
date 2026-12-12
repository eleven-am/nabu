//go:build ledgerreport

package store_test

import (
	"cmp"
	"context"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const ledgerReportDatabase = "NABU_LEDGER_REPORT_DB"

type reportMonth struct {
	month    golem.Date
	currency string
}

type monthFigures struct {
	kinds         map[store.EventKind]int
	purchases     ledger.Amount
	refunds       ledger.Amount
	income        ledger.Amount
	transfers     ledger.Amount
	loans         ledger.Amount
	uncategorised int
}

type ledgerReport struct {
	months         map[reportMonth]*monthFigures
	doubts         map[store.EventDoubt]int
	purchases      int
	uncategorised  int
	droppedNotices []string
}

func TestLedgerReportOnACopyOfARealDatabase(t *testing.T) {
	source := os.Getenv(ledgerReportDatabase)
	if source == "" {
		t.Fatalf("%s must name a database migrated to the current 0001_init, for example a fresh re-import", ledgerReportDatabase)
	}
	path := filepath.Join(t.TempDir(), "nabu.db")
	copyDatabaseFiles(t, source, path)
	env := storetest.New(t, storetest.WithDatabasePath(path))
	ctx := context.Background()
	users, err := env.System.Users.FindMany(ctx, store.Users.Select(store.Users.ID, store.Users.Username))
	if err != nil {
		t.Fatalf("read users: %v", err)
	}
	for _, row := range users {
		user := storetest.TestUser{}
		user.ID, _ = golem.Value(row, store.Users.ID).Get()
		user.Username, _ = golem.Value(row, store.Users.Username).Get()
		regroup, err := store.RegroupLedger(ctx, env.System, user.ID)
		if err != nil {
			t.Fatalf("regroup %s: %v", user.Username, err)
		}
		t.Logf("user %s: regroup wrote %+v", user.Username, regroup)
		report := readLedgerReport(t, env, user)
		report.addDroppedNotices(t, env, user)
		report.log(t)
	}
}

func copyDatabaseFiles(t *testing.T, source, destination string) {
	t.Helper()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		in, err := os.Open(source + suffix)
		if suffix != "" && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("open %s: %v", source+suffix, err)
		}
		out, err := os.Create(destination + suffix)
		if err != nil {
			t.Fatalf("create %s: %v", destination+suffix, err)
		}
		if _, err := io.Copy(out, in); err != nil {
			t.Fatalf("copy %s: %v", source+suffix, err)
		}
		_ = in.Close()
		_ = out.Close()
	}
}

func builtinCategoryIDs(t *testing.T, env *storetest.Env, userID golem.UUID) map[string]golem.UUID {
	t.Helper()
	rows, err := env.System.Categories.FindMany(context.Background(),
		store.Categories.Where(golem.And(store.Categories.UserID.Eq(userID), store.Categories.BuiltinKey.IsNotNull())),
		store.Categories.Select(store.Categories.ID, store.Categories.BuiltinKey))
	if err != nil {
		t.Fatalf("read categories: %v", err)
	}
	ids := map[string]golem.UUID{}
	for _, row := range rows {
		key, _ := golem.Value(row, store.Categories.BuiltinKey).Get()
		ids[key], _ = golem.Value(row, store.Categories.ID).Get()
	}
	return ids
}

func reportEvents(t *testing.T, env *storetest.Env, where golem.Predicate[store.Event]) []golem.Row[store.Event] {
	t.Helper()
	rows, err := env.System.Events.FindMany(context.Background(), store.Events.Where(where),
		store.Events.Select(store.Events.Kind, store.Events.Month, store.Events.Currency, store.Events.Amount, store.Events.Doubt, store.Events.CategoryID))
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	return rows
}

func readLedgerReport(t *testing.T, env *storetest.Env, user storetest.TestUser) ledgerReport {
	t.Helper()
	report := ledgerReport{months: map[reportMonth]*monthFigures{}, doubts: map[store.EventDoubt]int{}}
	for _, row := range reportEvents(t, env, store.Events.UserID.Eq(user.ID)) {
		kind, _ := golem.Value(row, store.Events.Kind).Get()
		doubt, _ := golem.Value(row, store.Events.Doubt).Get()
		_, categorised := golem.Value(row, store.Events.CategoryID).Get()
		figures := report.monthOf(row)
		figures.kinds[kind]++
		report.doubts[doubt]++
		if kind == store.EventPurchase {
			report.purchases++
			if !categorised {
				report.uncategorised++
				figures.uncategorised++
			}
		}
	}
	builtins := builtinCategoryIDs(t, env, user.ID)
	for _, row := range reportEvents(t, env, golem.And(store.Events.UserID.Eq(user.ID), store.CountedEvents())) {
		kind, _ := golem.Value(row, store.Events.Kind).Get()
		category, categorised := golem.Value(row, store.Events.CategoryID).Get()
		decimal, _ := golem.Value(row, store.Events.Amount).Get()
		amount, err := ledger.ParseAmount(decimal.String())
		if err != nil {
			t.Fatalf("event amount %s: %v", decimal, err)
		}
		figures := report.monthOf(row)
		switch kind {
		case store.EventPurchase:
			figures.purchases += amount
			if categorised && category == builtins["transfers"] {
				figures.transfers += amount
			}
			if categorised && category == builtins["loans"] {
				figures.loans += amount
			}
		case store.EventRefund:
			figures.refunds += amount
		case store.EventIncome:
			figures.income += amount
		}
	}
	return report
}

func (report ledgerReport) monthOf(row golem.Row[store.Event]) *monthFigures {
	month, _ := golem.Value(row, store.Events.Month).Get()
	currency, _ := golem.Value(row, store.Events.Currency).Get()
	return report.month(reportMonth{month: month, currency: currency})
}

func (report ledgerReport) month(key reportMonth) *monthFigures {
	figures, found := report.months[key]
	if !found {
		figures = &monthFigures{kinds: map[store.EventKind]int{}}
		report.months[key] = figures
	}
	return figures
}

func (report *ledgerReport) addDroppedNotices(t *testing.T, env *storetest.Env, user storetest.TestUser) {
	t.Helper()
	rows, err := env.System.Records.FindMany(context.Background(),
		store.Records.Where(golem.And(store.Records.UserID.Eq(user.ID), store.Records.Status.Eq(store.RecordBooked),
			store.Records.GoneAt.IsNull(), store.Records.EventID.IsNull())),
		store.Records.Select(store.Records.EffectiveDate, store.Records.Amount, store.Records.Currency, store.Records.RemittanceInformation))
	if err != nil {
		t.Fatalf("read booked records without an event: %v", err)
	}
	for _, row := range rows {
		date, _ := golem.Value(row, store.Records.EffectiveDate).Get()
		amount, _ := golem.Value(row, store.Records.Amount).Get()
		currency, _ := golem.Value(row, store.Records.Currency).Get()
		text, _ := golem.Value(row, store.Records.RemittanceInformation).Get()
		report.droppedNotices = append(report.droppedNotices, date.String()+" "+amount.String()+" "+currency+" "+text)
	}
}

func share(part, whole int) float64 {
	if whole == 0 {
		return 0
	}
	return 100 * float64(part) / float64(whole)
}

func (report ledgerReport) log(t *testing.T) {
	t.Helper()
	t.Logf("doubts: %v", report.doubts)
	t.Logf("booked in-progress notices dropped from grouping: %d", len(report.droppedNotices))
	for _, notice := range report.droppedNotices {
		t.Logf("  dropped notice: %s", notice)
	}
	t.Logf("uncategorised: %d of %d purchase events (%.1f%%)", report.uncategorised, report.purchases, share(report.uncategorised, report.purchases))
	t.Logf("%-10s %-3s | %5s %5s %5s %5s | %12s %12s %12s | %12s | %5s", "month", "cur",
		"purch", "refnd", "incom", "move", "spending", "transfers", "loans", "income", "uncat")
	keys := slices.SortedFunc(maps.Keys(report.months), func(a, b reportMonth) int {
		return cmp.Or(cmp.Compare(a.month.String(), b.month.String()), cmp.Compare(a.currency, b.currency))
	})
	for _, key := range keys {
		figures := report.months[key]
		t.Logf("%-10s %-3s | %5d %5d %5d %5d | %12s %12s %12s | %12s | %5d", key.month, key.currency,
			figures.kinds[store.EventPurchase], figures.kinds[store.EventRefund], figures.kinds[store.EventIncome], figures.kinds[store.EventMove],
			money(figures.purchases-figures.refunds), money(figures.transfers), money(figures.loans),
			money(figures.income), figures.uncategorised)
	}
}

func money(amount ledger.Amount) string {
	decimal, err := golem.NewDecimal(int64(amount), 3)
	if err != nil {
		return "?"
	}
	return decimal.String()
}
