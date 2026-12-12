package ledger_test

import (
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/ledger"
)

const (
	revolut    = "Revolut"
	boursorama = "Boursorama Banque"
	amex       = "American Express"
)

func TestBankCodesNameTheMethodForAnyBank(t *testing.T) {
	cases := []struct {
		code ledger.BankCode
		want ledger.Method
	}{
		{ledger.BankCode{Code: "ICDT"}, ledger.TransferMethod},
		{ledger.BankCode{Code: "RCDT"}, ledger.TransferMethod},
		{ledger.BankCode{Code: "PMNT", SubCode: "IRCT"}, ledger.TransferMethod},
		{ledger.BankCode{Code: "RRCT"}, ledger.TransferMethod},
		{ledger.BankCode{Code: "IDDT"}, ledger.DirectDebitMethod},
		{ledger.BankCode{Code: "rddt"}, ledger.DirectDebitMethod},
		{ledger.BankCode{Code: "CCRD"}, ledger.CardMethod},
		{ledger.BankCode{Code: "MCRD"}, ledger.CardMethod},
		{ledger.BankCode{SubCode: "DCRD"}, ledger.CardMethod},
	}
	for _, bank := range []string{revolut, boursorama, amex} {
		for _, tc := range cases {
			if got := ledger.Meaning(bank, tc.code, "").Method; got != tc.want {
				t.Errorf("%s %+v: method %q, want %q", bank, tc.code, got, tc.want)
			}
		}
	}
}

func TestRevolutCodes(t *testing.T) {
	transfer := ledger.Meaning(revolut, ledger.BankCode{Code: "TRANSFER"}, "To Marin D")
	if transfer.Method != ledger.TransferMethod || transfer.InBankMove != ledger.NoEvidence {
		t.Errorf("TRANSFER = %+v, want a transfer that is not an in-bank move", transfer)
	}
	card := ledger.Meaning(revolut, ledger.BankCode{Code: "CARD_PAYMENT"}, "Corner Cafe")
	if card.Method != ledger.CardMethod {
		t.Errorf("CARD_PAYMENT = %+v, want a card payment", card)
	}
	topUp := ledger.Meaning(revolut, ledger.BankCode{Code: "TOPUP"}, "OBAX3MWYTKUFD9B28 | OBA topup from LEO M")
	if topUp.Method != ledger.TransferMethod || topUp.InBankMove != ledger.NoEvidence {
		t.Errorf("TOPUP = %+v, want a generic incoming transfer", topUp)
	}
	applePay := ledger.Meaning(revolut, ledger.BankCode{Code: "TOPUP"}, "Apple Pay Top-Up by *7342")
	if applePay.InBankMove != ledger.Strong || !applePay.TopUp {
		t.Errorf("TOPUP worded Top-Up by = %+v, want an in-bank top-up", applePay)
	}
	loan := ledger.Meaning(revolut, ledger.BankCode{Code: "LOAN_PAYMENT"}, "partial repayment")
	if !loan.Loan || loan.InBankMove != ledger.NoEvidence {
		t.Errorf("LOAN_PAYMENT = %+v, want a loan payment", loan)
	}
	elsewhere := ledger.Meaning(boursorama, ledger.BankCode{Code: "TOPUP"}, "")
	if elsewhere.TopUp || elsewhere.InBankMove != ledger.NoEvidence {
		t.Errorf("TOPUP at Boursorama = %+v, want the Revolut code unknown there", elsewhere)
	}
}

func TestMethodPrefixesAndThePrintedCardDate(t *testing.T) {
	cases := []struct {
		text    string
		method  ledger.Method
		printed time.Time
	}{
		{"CARTE 01/08/26 VOLTA LYON 47 CB*9012", ledger.CardMethod, day("2026-08-01")},
		{"TDF EMIS VIA CB 27/11/26 Revolut**8053*", ledger.TransferMethod, day("2026-11-27")},
		{"PRLV SEPA MAIF 79038 NIORT CEDEX", ledger.DirectDebitMethod, time.Time{}},
		{"VIR SEPA MARCHAND ELOISE", ledger.TransferMethod, time.Time{}},
		{"VIR INST LEO MOREL", ledger.TransferMethod, time.Time{}},
		{"KLM LONDON", ledger.UnknownMethod, time.Time{}},
	}
	for _, tc := range cases {
		got := ledger.Meaning(boursorama, ledger.BankCode{}, tc.text)
		if got.Method != tc.method || !got.PrintedDate.Equal(tc.printed) {
			t.Errorf("%q = method %q printed %v, want %q %v", tc.text, got.Method, got.PrintedDate, tc.method, tc.printed)
		}
	}
}

func TestRevolutInBankMoveWording(t *testing.T) {
	cases := []struct {
		text     string
		topUp    bool
		currency string
		pocket   string
		exchange string
	}{
		{"To EUR Holiday Fund", false, "EUR", "Holiday Fund", ""},
		{"To EUR", false, "EUR", "", ""},
		{" To EUR | ref", false, "EUR", "", ""},
		{"Apple Pay Top-Up by *7342", true, "", "", ""},
		{"Top-Up by *1234", true, "", "", ""},
		{"Exchanged to USD", false, "", "", "USD"},
	}
	for _, tc := range cases {
		got := ledger.Meaning(revolut, ledger.BankCode{}, tc.text)
		if got.InBankMove != ledger.Strong || got.TopUp != tc.topUp || got.Currency != tc.currency || got.Pocket != tc.pocket || got.ExchangeTo != tc.exchange {
			t.Errorf("%q = %+v, want a strong in-bank move (top-up %t, %s %q, exchange %q)", tc.text, got, tc.topUp, tc.currency, tc.pocket, tc.exchange)
		}
	}
	for _, text := range []string{"To DUPONT MARGAUX", "To eur", "Money exchanged to EUR at the airport", "Anthropic* Claude Sub"} {
		if got := ledger.Meaning(revolut, ledger.BankCode{}, text); got.InBankMove != ledger.NoEvidence {
			t.Errorf("%q = %+v, want no in-bank move", text, got)
		}
	}
	if got := ledger.Meaning(boursorama, ledger.BankCode{}, "To EUR"); got.InBankMove != ledger.NoEvidence {
		t.Errorf("Revolut wording at Boursorama = %+v, want nothing", got)
	}
}

func TestBoursoramaInProgressNotice(t *testing.T) {
	if got := ledger.Meaning(boursorama, ledger.BankCode{}, "Transfert de fond en cours"); !got.Notice {
		t.Errorf("in-progress notice = %+v, want it recognised", got)
	}
	if got := ledger.Meaning(revolut, ledger.BankCode{}, "Transfert de fond en cours"); got.Notice {
		t.Errorf("notice wording at Revolut = %+v, want nothing", got)
	}
}

func TestReversalFeeLoanAndCashWording(t *testing.T) {
	type flags struct{ reversal, fee, loan, cash bool }
	cases := map[string]flags{
		"REJET DE PRELEVEMENT":                   {reversal: true},
		"Retour virement":                        {reversal: true},
		"ANNULATION CARTE":                       {reversal: true},
		"Payment reversal":                       {reversal: true},
		"Returned payment":                       {reversal: true},
		"FRAIS DE REJET DE PRELEVEMENT":          {fee: true},
		"*COTIS ASS.COMPTE 01/2026":              {fee: true},
		"COMMISSION INTERVENTION":                {fee: true},
		"INTERETS DEBITEURS":                     {fee: true},
		"CION VIR SEPA":                          {fee: true},
		"repayment":                              {loan: true},
		"partial repayment":                      {loan: true},
		"To overdue credit repayment":            {loan: true},
		"ECHEANCE PRET 0123":                     {loan: true},
		"REMBOURSEMENT PRET":                     {loan: true},
		"PRET IMMOBILIER":                        {loan: true},
		"Monthly mortgage":                       {loan: true},
		"loan instalment":                        {loan: true},
		"RETRAIT DAB 01/12/26":                   {cash: true},
		"Cash withdrawal":                        {cash: true},
		"Spotify":                                {},
		"CARTE 01/12/26 RETRAITE COMPLEMENTAIRE": {},
	}
	for text, want := range cases {
		got := ledger.Meaning(boursorama, ledger.BankCode{}, text)
		if (flags{got.Reversal, got.Fee, got.Loan, got.Cash}) != want {
			t.Errorf("%q = %+v, want %+v", text, got, want)
		}
	}
}

func TestALineWithASpecificCodeNeverReachesTheWordingList(t *testing.T) {
	cases := []struct {
		code ledger.BankCode
		text string
	}{
		{ledger.BankCode{Code: "CARD_PAYMENT"}, "To EUR Holiday Fund"},
		{ledger.BankCode{Code: "CARD_PAYMENT"}, "Exchanged to USD"},
		{ledger.BankCode{Code: "CCRD"}, "REJET DE PRELEVEMENT"},
		{ledger.BankCode{Code: "IDDT"}, "FRAIS"},
		{ledger.BankCode{Code: "TOPUP"}, "partial repayment"},
	}
	for _, tc := range cases {
		got := ledger.Meaning(revolut, tc.code, tc.text)
		if got.InBankMove == ledger.Strong || got.ExchangeTo != "" || got.Reversal || got.Fee || got.Loan {
			t.Errorf("%+v %q = %+v, want the code alone", tc.code, tc.text, got)
		}
	}
}

func TestALineWithoutACodeReachesTheWordingList(t *testing.T) {
	got := ledger.Meaning(revolut, ledger.BankCode{}, "partial repayment")
	if !got.Loan {
		t.Errorf("uncoded loan wording = %+v, want Loans", got)
	}
}

func TestAGenericTransferCodeStillLetsTheWordingNameAnInBankMove(t *testing.T) {
	got := ledger.Meaning(revolut, ledger.BankCode{Code: "TRANSFER"}, "To EUR Holiday Fund")
	if got.Method != ledger.TransferMethod || got.InBankMove != ledger.Strong || got.Pocket != "Holiday Fund" {
		t.Errorf("TRANSFER with pocket wording = %+v, want a transfer that is a strong in-bank move", got)
	}
}

func day(text string) time.Time {
	date, err := time.Parse(time.DateOnly, text)
	if err != nil {
		panic(err)
	}
	return date
}

func TestAGenericTransferCodeIsRefinedOnlyToAnInBankMoveExchangeOrTopUp(t *testing.T) {
	for _, code := range []ledger.BankCode{{Code: "TRANSFER"}, {Code: "ICDT"}, {Code: "RCDT"}} {
		exchange := ledger.Meaning(revolut, code, "Exchanged to USD")
		if exchange.Method != ledger.TransferMethod || exchange.InBankMove != ledger.Strong || exchange.ExchangeTo != "USD" {
			t.Errorf("%+v exchange wording = %+v, want a transfer refined to an exchange", code, exchange)
		}
		topUp := ledger.Meaning(revolut, code, "Apple Pay Top-Up by *7342")
		if topUp.InBankMove != ledger.Strong || !topUp.TopUp {
			t.Errorf("%+v top-up wording = %+v, want a transfer refined to a top-up", code, topUp)
		}
		for _, text := range []string{"partial repayment", "FRAIS VIREMENT", "REJET VIREMENT", "RETRAIT"} {
			if got := ledger.Meaning(revolut, code, text); got.Loan || got.Fee || got.Reversal || got.Cash {
				t.Errorf("%+v %q = %+v, want the transfer code alone", code, text, got)
			}
		}
	}
}
