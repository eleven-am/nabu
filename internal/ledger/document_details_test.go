package ledger_test

import (
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func TestCardNumberTailReadsTheLastFourDigitsOfTheCardSuffix(t *testing.T) {
	cases := []struct {
		record ledger.Record
		want   string
	}{
		{ledger.Record{Remittance: "CARTE 29/11/26 STARBUCKS CB*4821"}, "4821"},
		{ledger.Record{Remittance: "CARTE 29/11/26 SHOP CB*12344821\nsecond line"}, "4821"},
		{ledger.Record{Direction: ledger.Debit, CreditorName: "STARBUCKS CB*4821"}, "4821"},
		{ledger.Record{Remittance: "PRLV SEPA EDF"}, ""},
		{ledger.Record{Remittance: "CB*4821 STARBUCKS"}, ""},
	}
	for _, tc := range cases {
		if got := ledger.CardNumberTail(tc.record); got != tc.want {
			t.Errorf("card tail of %+v = %q, want %q", tc.record, got, tc.want)
		}
	}
}

func TestMandateOfReadsTheMandateFieldOfADirectDebit(t *testing.T) {
	cases := []struct {
		remittance string
		want       string
	}{
		{"PRLV SEPA FREE MOBILE ECH/031226 ID EMETTEUR/FR12ZZZ123456 MDT/FMM1234567 REF/0099887766", "FMM1234567"},
		{"PRLV SEPA EDF clients particuliers\nDUPONT MARIE\nNumero de client : 123456789\n0000000A0AAAAAAA\nRUM MM0000000000000001", "MM0000000000000001"},
		{"PRLV SEPA BOUYGUES TELECOM\n0900000000\nFR00000000000000\nRUM BTAA0A0AAAA00", "BTAA0A0AAAA00"},
		{"PRLV SEPA FREE MOBILE\n0000000A0AAAAAAA\nRUM FM-00000000-1", "FM-00000000-1"},
		{"PRLV SEPA PayPal Europe S.a.r.l. et Cie | 1000000000001/PAYPAL | 1000000000001 | RUM 5AAA0000AA00Y", "5AAA0000AA00Y"},
		{"PRLV SEPA RUM BAR\nRUM MM0000000000000001", "MM0000000000000001"},
		{"PRLV SEPA EDF clients particuliers\nDUPONT MARIE\nNumero de client : 123456789", ""},
	}
	for _, tc := range cases {
		if got := ledger.MandateOf(tc.remittance); got != tc.want {
			t.Errorf("mandate of %q = %q, want %q", tc.remittance, got, tc.want)
		}
	}
}

func TestCounterpartyIBANIsTheOtherPartysAccountOnlyWhenItIsAnIBAN(t *testing.T) {
	cases := []struct {
		record ledger.Record
		want   string
	}{
		{ledger.Record{Direction: ledger.Debit, CreditorIBAN: "fr76 9876 5000 0200 0000 0000 002", DebtorIBAN: "FR7612345000010000000000001"}, "FR7698765000020000000000002"},
		{ledger.Record{Direction: ledger.Credit, DebtorIBAN: "FR7612345000010000000000001"}, "FR7612345000010000000000001"},
		{ledger.Record{Direction: ledger.Debit, CreditorAccountOther: "12345678"}, ""},
	}
	for _, tc := range cases {
		if got := tc.record.CounterpartyIBAN(); got != tc.want {
			t.Errorf("counterparty IBAN of %+v = %q, want %q", tc.record, got, tc.want)
		}
	}
}

func TestCardProductOfDropsTheCardWordAndTheHoldersName(t *testing.T) {
	cases := map[string]string{
		"Carte Visa Ultim - MME DUPONT MARIE": "Visa Ultim",
		"CARTE VISA PREMIER - MME JANE DOE":   "VISA PREMIER",
		"Card Mastercard Gold - Mr. A Smith":  "Mastercard Gold",
		"American Express":                    "American Express",
		"Visa - Gold":                         "Visa - Gold",
		"Carte":                               "",
	}
	for name, want := range cases {
		if got := ledger.CardProductOf(name); got != want {
			t.Errorf("card product of %q = %q, want %q", name, got, want)
		}
	}
}

func TestForeignAmountOfReadsTheBanksExchangeLine(t *testing.T) {
	cases := []struct {
		remittance string
		want       ledger.ForeignAmount
		found      bool
	}{
		{"CARTE 01/12/26 TFL CONTACTLESS CHARGE\n8,90 GBP / 1 euro = 0,833333333", ledger.ForeignAmount{Amount: 8900, Currency: "GBP"}, true},
		{"CARTE 01/12/26 TFL CONTACTLESS C CB*4821\n8,90 GBP / 1 euro = 0,833333333", ledger.ForeignAmount{Amount: 8900, Currency: "GBP"}, true},
		{"CARTE 02/12/26 TFL TRAVEL CHARGE\n10,50 GBP / 1 euro = 0,832012678", ledger.ForeignAmount{Amount: 10500, Currency: "GBP"}, true},
		{"CARTE 30/11/26 TFL CONTACTLESS CHARGE\n3,10 GBP / 1 euro = 0,833333333", ledger.ForeignAmount{Amount: 3100, Currency: "GBP"}, true},
		{"CARTE 01/12/26 VMS St James Park CB*4821\n49,40 GBP / 1 euro = 0,833896016", ledger.ForeignAmount{Amount: 49400, Currency: "GBP"}, true},
		{"CARTE 01/12/26 VMS St James Park CB*4821 | 49,40 GBP / 1 euro = 0,833896016", ledger.ForeignAmount{Amount: 49400, Currency: "GBP"}, true},
		{"CARTE 01/12/26 HOTEL CB*4821\n1 234,56 USD / 1 euro = 1,0567", ledger.ForeignAmount{Amount: 1234560, Currency: "USD"}, true},
		{"CARTE 01/12/26 TFL CONTACTLESS CHARGE", ledger.ForeignAmount{}, false},
	}
	for _, tc := range cases {
		got, found := ledger.ForeignAmountOf(tc.remittance)
		if found != tc.found || got != tc.want {
			t.Errorf("foreign amount of %q = %+v (found %v), want %+v (found %v)", tc.remittance, got, found, tc.want, tc.found)
		}
	}
}
