package ledger_test

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

const vaultBothSidesFrom = "2027-09-10"

type vaultLine struct {
	record ledger.Record
	pocket bool
}

func vaultSeries(t *testing.T) []vaultLine {
	t.Helper()
	file, err := os.Open("testdata/vault_series.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	var lines []vaultLine
	scanner := bufio.NewScanner(file)
	for n := 0; scanner.Scan(); n++ {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 || (fields[0] != "S" && fields[0] != "T") {
			continue
		}
		thousandths, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		account, text := revolutVault, ""
		if fields[0] == "S" {
			account, text = revolutEUR, strings.ReplaceAll(fields[4], "_", " ")
		}
		direction := debit
		if thousandths > 0 {
			direction = credit
		}
		record := line(t, fmt.Sprintf("%s-%03d", fields[0], n), account, direction, "0", fields[1], text)
		record.Amount = ledger.Amount(max(thousandths, -thousandths))
		lines = append(lines, vaultLine{record: record, pocket: fields[0] == "S" && strings.HasPrefix(text, "To EUR")})
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}

func TestRevolutVaultSeriesEveryPocketLineIsAMoveWithTheVault(t *testing.T) {
	lines := vaultSeries(t)
	var records []ledger.Record
	for _, vault := range lines {
		records = append(records, vault.record)
	}
	events := groupOwn(records)
	var oneSided, twoSided int
	for _, vault := range lines {
		if !vault.pocket || vault.record.Amount == 0 {
			continue
		}
		event := eventOf(t, events, vault.record.ID)
		involvesVault := event.CounterAccountID == revolutVault || event.AccountID == revolutVault
		if event.Kind != ledger.Move || !involvesVault || event.Doubt != ledger.NoDoubt {
			t.Errorf("%s %q on %s = %+v, want a move with the vault", vault.record.ID, vault.record.Remittance, vault.record.EffectiveDate.Format("2006-01-02"), event)
			continue
		}
		if len(event.RecordIDs) == 1 {
			oneSided++
		} else {
			twoSided++
		}
		if !vault.record.EffectiveDate.Before(day(vaultBothSidesFrom)) && len(event.RecordIDs) != 2 {
			t.Errorf("%s on %s = %+v, want both sides once the vault reports its lines", vault.record.ID, vault.record.EffectiveDate.Format("2006-01-02"), event)
		}
	}
	t.Logf("pocket lines on the main account: %d one-sided moves, %d two-sided moves", oneSided, twoSided)

	seventh := eventOf(t, events, recordOn(t, lines, "2027-09-07", "To EUR", credit))
	if seventh.Kind != ledger.Move || seventh.GroupedBy != ledger.ByOneSidedMove || seventh.CounterAccountID != revolutVault {
		t.Errorf("7 Sep +400 = %+v, want a one-sided move from the vault", seventh)
	}
}

func recordOn(t *testing.T, lines []vaultLine, date, text string, direction ledger.Direction) string {
	t.Helper()
	for _, vault := range lines {
		if vault.record.EffectiveDate.Equal(day(date)) && vault.record.Remittance == text && vault.record.Direction == direction {
			return vault.record.ID
		}
	}
	t.Fatalf("no %s line %q on %s", direction, text, date)
	return ""
}
