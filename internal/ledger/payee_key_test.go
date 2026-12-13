package ledger_test

import (
	"bufio"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func payment(name, remittance string) ledger.Record {
	return ledger.Record{Direction: ledger.Debit, CreditorName: name, Remittance: remittance}
}

func TestPayeeKeyOfTheNamedRealCases(t *testing.T) {
	cases := []struct {
		rule       string
		remittance string
		key        string
		name       string
	}{
		{"P2 reference after the star", "Remitly* R39308934516", "remitly", "Remitly"},
		{"P3 trailing reference", "SERVICE NAVIGO 2209524", "servicenavigo", "Service Navigo"},
		{"P2 name after the star", "3CPAYMENT*11311451 STAR LONDON", "starlondon", "Star London"},
		{"P1 and P5 repeated ending", "PRLV SEPA BOUYGUES TELECOM BOUYGUES TELE", "bouyguestelecom", "Bouygues Telecom"},
	}
	for _, tc := range cases {
		record := payment("", tc.remittance)
		if got := ledger.PayeeKeyOf(record); got != tc.key {
			t.Errorf("%s: PayeeKeyOf(%q) = %q, want %q", tc.rule, tc.remittance, got, tc.key)
		}
		if got := ledger.PayeeNameOf(record); got != tc.name {
			t.Errorf("%s: PayeeNameOf(%q) = %q, want %q", tc.rule, tc.remittance, got, tc.name)
		}
	}
}

func TestPayeeKeyOfKeepsShortNumbersAndTheLastWord(t *testing.T) {
	cases := map[string]string{
		"7 Eleven":      "7eleven",
		"Paris 15":      "paris15",
		"R39308934516":  "r39308934516",
		"ANTHROPIC PBC": "anthropic",
		"SAS":           "sas",
	}
	for name, want := range cases {
		if got := ledger.PayeeKeyOf(payment(name, "")); got != want {
			t.Errorf("PayeeKeyOf(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestPayeeKeyOfUsesTheCounterpartyNameForTheDirection(t *testing.T) {
	out := ledger.Record{Direction: ledger.Debit, CreditorName: "Marchand Eloise", DebtorName: "Leo Morel"}
	in := ledger.Record{Direction: ledger.Credit, CreditorName: "Leo Morel", DebtorName: "Hugo M"}
	if got := ledger.PayeeKeyOf(out); got != "marchandeloise" {
		t.Errorf("money out keyed %q, want the creditor", got)
	}
	if got := ledger.PayeeKeyOf(in); got != "hugom" {
		t.Errorf("money in keyed %q, want the debtor", got)
	}
}

func TestPayeeKeyOfFallsBackToTheFirstDescriptionLineWithoutMethodWords(t *testing.T) {
	cases := map[string]string{
		"CARTE 29/12/25 SERVICE NAVIGO 4042878":                  "servicenavigo",
		"PRLV SEPA MAIF 79038 NIORT CEDEX | ECHEANCE JANV":       "maifniortcedex",
		"VIR SEPA MARCHAND ELOISE\nLoyer":                        "marchandeloise",
		"VIR INST LEO MOREL":                                     "leomorel",
		"TDF EMIS VIA CB 27/11/26 Revolut**8053*":                "revolut",
		"CARTE 27/11/26 TDF EMIS VIA CB 27/11/26 Revolut**8053*": "revolut",
		"CARTE 27/09/26 PAUL 4 CB*9012":                          "paul4",
		"*COTIS ASS.COMPTE 01/2026 | COTISATION":                 "cotisasscompte",
		`ANTHROPIC IRELAND\+14152360599\ IE`:                     "anthropicireland",
	}
	for remittance, want := range cases {
		if got := ledger.PayeeKeyOf(payment("", remittance)); got != want {
			t.Errorf("PayeeKeyOf(%q) = %q, want %q", remittance, got, want)
		}
	}
}

func TestPayeeWithNothingUsableIsUnknown(t *testing.T) {
	for _, remittance := range []string{"", "CARTE 01/08/26", "Transfert de fond en cours", " | "} {
		if got := ledger.PayeeKeyOf(payment("", remittance)); got != "" {
			t.Errorf("PayeeKeyOf(%q) = %q, want unknown", remittance, got)
		}
	}
}

func TestResolveFollowsSameAsChainsToTheirEnd(t *testing.T) {
	rules := ledger.PayeeRulesOf([]ledger.PayeeRule{
		{PayeeKey: "anthropicireland", SameAs: "anthropic"},
		{PayeeKey: "claudeai", SameAs: "anthropicireland"},
		{PayeeKey: "starlondon", SameAs: "starlondon"},
	})
	cases := map[string]string{
		"anthropicireland": "anthropic",
		"claudeai":         "anthropic",
		"starlondon":       "starlondon",
		"remitly":          "remitly",
	}
	for key, want := range cases {
		if got := rules.Resolve(key); got != want {
			t.Errorf("Resolve(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestResolveEndsOnASameAsCycle(t *testing.T) {
	rules := ledger.PayeeRulesOf([]ledger.PayeeRule{{PayeeKey: "a", SameAs: "b"}, {PayeeKey: "b", SameAs: "a"}})

	if got := rules.Resolve("a"); got != "a" && got != "b" {
		t.Fatalf("Resolve(a) = %q, want a key of the cycle", got)
	}
}

func TestReferenceSampleCollapsesToFewerPayees(t *testing.T) {
	file, err := os.Open("testdata/ref_keys_sample.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	before, after := map[string]bool{}, map[string]bool{}
	afterByLine := map[string]string{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		oldKey, remittance, _ := strings.Cut(scanner.Text(), "|")
		key := ledger.PayeeKeyOf(payment("", remittance))
		before[oldKey], after[key] = true, true
		afterByLine[remittance] = key
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("distinct payee keys: %d before, %d after", len(before), len(after))
	if len(before) != 35 || len(after) != 26 {
		t.Errorf("distinct keys = %d before, %d after; want 35 and 26", len(before), len(after))
	}
	for remittance, want := range map[string]string{
		"CARTE 19/05/25 REMITLY* R40271835592":               "remitly",
		"CARTE 08/09/25 REMITLY* R51938274061":               "remitly",
		"*COTIS ASS.COMPTE 11/2025 | ASSURANCE COMPTE STAND": "cotisasscompte",
		"CARTE 30/07/25 VOLTA LYON 47 5396217":               "voltalyon47",
		"Spotify P4d71a9f02":                                 "spotify",
		"CARTE 02/09/25 LAPOSTE H471830":                     "laposte",
	} {
		if got, found := afterByLine[remittance]; !found || got != want {
			t.Errorf("%q keyed %q (found %t), want %q", remittance, got, found, want)
		}
	}
}

func TestNamesCompanyReadsACompanyFormWordInThePayeeName(t *testing.T) {
	cases := map[string]bool{"ANTHROPIC PBC": true, "SCI MARCHAND": true, "Ron Weasley": false, "Sarah Connor": false}
	for name, want := range cases {
		if got := ledger.NamesCompany(ledger.Record{Direction: ledger.Debit, CreditorName: name}); got != want {
			t.Errorf("%q: got %v, want %v", name, got, want)
		}
	}
}

func TestDescriptorTextReadsTheBankDescriptionBeforeTheCounterpartyName(t *testing.T) {
	cases := []struct {
		record ledger.Record
		want   string
	}{
		{payment("PayPal", "CARTE 29/12/25 PAYPAL *NETFLIX CB*1234"), "PAYPAL *NETFLIX"},
		{payment("shopaa", "CARTE 01/12/26 SHOPAA"), "SHOPAA"},
		{payment("EDF", "PRLV SEPA EDF clients particuliers | ECH/011226"), "EDF clients particuliers"},
		{payment("Netflix", ""), "Netflix"},
	}
	for _, tc := range cases {
		if got := ledger.DescriptorText(tc.record); got != tc.want {
			t.Errorf("DescriptorText(%q, %q) = %q, want %q", tc.record.CreditorName, tc.record.Remittance, got, tc.want)
		}
	}
}
func TestPayeeNameOfIsSafeToCallConcurrently(_ *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_ = ledger.PayeeNameOf(ledger.Record{CreditorName: "BOULANGERIE PAUL"})
			}
		}()
	}
	wg.Wait()
}

func TestPayeeLineOfClassifiesMerchantsDescriptorsAndBankServicesTogether(t *testing.T) {
	current := ledger.Account{Bank: boursorama, Type: ledger.CurrentAccount}
	amexCard := ledger.Account{Bank: amex, Type: ledger.CardAccount}
	cases := []struct {
		name         string
		account      ledger.Account
		record       ledger.Record
		merchantCode string
		want         ledger.PayeeLine
	}{
		{"fee wording behind a star", current, payment("", "*FRAIS BOURSO PROTECT MONO + OPT"), "", ledger.PayeeLine{BankService: true}},
		{"card account fee line", amexCard, payment("", "FRAIS RETARD DE PAIEMENT"), "", ledger.PayeeLine{Describable: true, BankService: true}},
		{"card account fee line with a merchant code", amexCard, payment("", "FRAIS RETARD DE PAIEMENT"), "6012", ledger.PayeeLine{Describable: true, BankService: true}},
		{"loan instalment by direct debit", current, payment("COFIDIS", "PRLV SEPA COFIDIS ECHEANCE PRET 0042"), "", ledger.PayeeLine{Describable: true, BankService: true}},
		{"cash withdrawal by card", current, payment("", "CARTE 03/12/26 RETRAIT DAB PARIS 11"), "", ledger.PayeeLine{Describable: true, BankService: true}},
		{"card purchase", current, payment("", "CARTE 01/12/26 AKWABBA CB*9012"), "", ledger.PayeeLine{NamesMerchant: true, Describable: true}},
		{"card account purchase", amexCard, payment("", "PAYPAL *UK VISA FEE 02072704927"), "", ledger.PayeeLine{NamesMerchant: true, Describable: true}},
		{"transfer to a person", current, payment("Jane Example", "VIR SEPA JANE EXAMPLE"), "", ledger.PayeeLine{}},
		{"transfer to a company", current, payment("ANTHROPIC PBC", "VIR SEPA ANTHROPIC PBC"), "", ledger.PayeeLine{NamesMerchant: true}},
	}
	for _, tc := range cases {
		if got := ledger.PayeeLineOf(tc.account, tc.record, tc.merchantCode); got != tc.want {
			t.Errorf("%s: PayeeLineOf(%q) = %+v, want %+v", tc.name, tc.record.Remittance, got, tc.want)
		}
	}
}

func TestPayeeNameOfKeepsTheCasingOfMixedCaseWords(t *testing.T) {
	cases := []struct{ sent, name string }{
		{"Apple iCloud", "Apple iCloud"},
		{"E.Leclerc", "E.Leclerc"},
		{"eBay", "eBay"},
		{"YouTube Premium", "YouTube Premium"},
		{"CARREFOUR MARKET", "Carrefour Market"},
		{"uber eats", "Uber Eats"},
		{"E.LECLERC", "E.Leclerc"},
		{"COCA-COLA", "Coca-Cola"},
		{"AMAZON.FR", "Amazon.fr"},
		{"WWW.SITE.COM", "Www.site.com"},
		{"e.leclerc drive", "E.Leclerc Drive"},
	}
	for _, tc := range cases {
		if got := ledger.PayeeNameOf(payment(tc.sent, "")); got != tc.name {
			t.Errorf("PayeeNameOf(%q) = %q, want %q", tc.sent, got, tc.name)
		}
	}
}
