package ledger

import (
	"regexp"
	"strings"
	"time"
)

// Method is how a record was paid.
type Method string

const (
	// UnknownMethod means the bank gave no usable indication.
	UnknownMethod Method = ""
	// TransferMethod is a bank transfer.
	TransferMethod Method = "transfer"
	// DirectDebitMethod is a direct debit.
	DirectDebitMethod Method = "directDebit"
	// CardMethod is a card payment.
	CardMethod Method = "card"
)

// LineMeaning is what a bank's code and wording say about a record, such as its method, whether it is a fee, a loan payment or a cash withdrawal, and the date printed in the wording.
type LineMeaning struct {
	Method        Method
	InBankMove    Strength
	TopUp         bool
	Currency      string
	Pocket        string
	ExchangeTo    string
	Notice        bool
	Reversal      bool
	DebitReturned bool
	Fee           bool
	Loan          bool
	Cash          bool
	PrintedDate   time.Time
}

const (
	anyBank        = ""
	revolutBank    = "revolut"
	boursoramaBank = "bourso"
)

type codeRow struct {
	bank            string
	code            string
	meaning         LineMeaning
	genericTransfer bool
}

var codeRows = []codeRow{
	{anyBank, "ICDT", LineMeaning{Method: TransferMethod}, true},
	{anyBank, "RCDT", LineMeaning{Method: TransferMethod}, true},
	{anyBank, "IRCT", LineMeaning{Method: TransferMethod}, true},
	{anyBank, "RRCT", LineMeaning{Method: TransferMethod}, true},
	{anyBank, "IDDT", LineMeaning{Method: DirectDebitMethod}, false},
	{anyBank, "RDDT", LineMeaning{Method: DirectDebitMethod}, false},
	{anyBank, "CCRD", LineMeaning{Method: CardMethod}, false},
	{anyBank, "MCRD", LineMeaning{Method: CardMethod}, false},
	{anyBank, "DCRD", LineMeaning{Method: CardMethod}, false},
	{revolutBank, "TRANSFER", LineMeaning{Method: TransferMethod}, true},
	{revolutBank, "CARD_PAYMENT", LineMeaning{Method: CardMethod}, false},
	{revolutBank, "TOPUP", LineMeaning{Method: TransferMethod}, true},
	{revolutBank, "LOAN_PAYMENT", LineMeaning{Loan: true}, false},
}

type wordingRow struct {
	bank            string
	refinesTransfer bool
	pattern         *regexp.Regexp
	read            func(fields []string, meaning *LineMeaning)
}

var (
	methodWords   = regexp.MustCompile(`(?i)^(CARTE (\d{2}/\d{2}/\d{2})|TDF EMIS VIA CB (\d{2}/\d{2}/\d{2})|PRLV SEPA|VIR SEPA|VIR INST)(\s+|$)`)
	noticeWording = regexp.MustCompile(`(?i)^Transfert de fond en cours$`)
	mandateField  = regexp.MustCompile(`(?i)\b(?:MDT|RUM)\b\s*[/:]?\s*([A-Z0-9][A-Z0-9+?:().,'-]{0,34})`)
	exchangeLine  = regexp.MustCompile(`(?i)(\d{1,3}(?:[ .\x{a0}]\d{3})*,\d{1,3}|\d+)\s*([A-Z]{3})\s*/\s*1\s*(?:euro|eur)\b`)
	digitGroups   = strings.NewReplacer(" ", "", ".", "", "\u00a0", "")
)

var wordingRows = []wordingRow{
	{revolutBank, true, regexp.MustCompile(`^To ([A-Z]{3})(?:\s+(.+))?$`), func(fields []string, meaning *LineMeaning) {
		meaning.InBankMove, meaning.Currency, meaning.Pocket = Strong, fields[1], strings.TrimSpace(fields[2])
	}},
	{revolutBank, true, regexp.MustCompile(`^(?:Apple Pay |Google Pay )?Top-Up by \*\d{4}`), func(_ []string, meaning *LineMeaning) {
		meaning.InBankMove, meaning.TopUp = Strong, true
	}},
	{revolutBank, true, regexp.MustCompile(`^Exchanged to ([A-Z]{3})(?:\s+.+)?$`), func(fields []string, meaning *LineMeaning) {
		meaning.InBankMove, meaning.ExchangeTo = Strong, fields[1]
	}},
	{boursoramaBank, false, noticeWording, func(_ []string, meaning *LineMeaning) { meaning.Notice = true }},
	{anyBank, false, regexp.MustCompile(`(?i)^\W*(frais|cotis|commission|interets debiteurs|cion vir)`), func(_ []string, meaning *LineMeaning) { meaning.Fee = true }},
	{anyBank, false, regexp.MustCompile(`(?i)\b(rejet|retour|annulation|reversal|returned)`), func(_ []string, meaning *LineMeaning) { meaning.Reversal = !meaning.Fee }},
	{anyBank, false, regexp.MustCompile(`(?i)\b(rejet de prelevement|retour prelevement|prelevement rejete|returned direct debit)\b`), func(_ []string, meaning *LineMeaning) { meaning.DebitReturned = true }},
	{anyBank, false, regexp.MustCompile(`(?i)\b(repayment|echeance pret|remboursement pret|pret immobilier|mortgage|loan instalment)\b`), func(_ []string, meaning *LineMeaning) { meaning.Loan = true }},
	{anyBank, false, regexp.MustCompile(`(?i)\b(retrait|withdrawal)\b`), func(_ []string, meaning *LineMeaning) { meaning.Cash = true }},
}

// Meaning reads what a record's bank code and the first line of its remittance text say. A recognised code gives that code's method, refined by the wording for transfers. An unrecognised code gives the method named by the wording, such as direct debit for PRLV, and any pattern the wording matches. The printed date is read in every case. Wording that matches nothing leaves the other fields at their zero values.
func Meaning(bank string, code BankCode, text string) LineMeaning {
	line := firstLine(text)
	row, coded := codeRowOf(bank, code)
	meaning := row.meaning
	meaning.PrintedDate = printedDate(line)
	switch {
	case !coded:
		meaning.Method = wordingMethod(line)
		readWording(bank, line, &meaning, false)
	case row.genericTransfer:
		readWording(bank, line, &meaning, true)
	}
	return meaning
}

// MandateOf returns the direct-debit mandate reference in remittance, or empty when there is none.
func MandateOf(remittance string) string {
	for _, fields := range mandateField.FindAllStringSubmatch(remittance, -1) {
		if strings.ContainsAny(fields[1], "0123456789") {
			return fields[1]
		}
	}
	return ""
}

// ForeignAmount is an amount in a foreign currency.
type ForeignAmount struct {
	Amount   Amount
	Currency string
}

// ForeignAmountOf reads the foreign amount a bank prints in remittance, and reports false when there is none.
func ForeignAmountOf(remittance string) (ForeignAmount, bool) {
	fields := exchangeLine.FindStringSubmatch(remittance)
	if fields == nil {
		return ForeignAmount{}, false
	}
	amount, err := ParseAmount(strings.Replace(digitGroups.Replace(fields[1]), ",", ".", 1))
	if err != nil {
		return ForeignAmount{}, false
	}
	return ForeignAmount{Amount: amount, Currency: strings.ToUpper(fields[2])}, true
}

func codeRowOf(bank string, code BankCode) (codeRow, bool) {
	for _, value := range []string{code.Code, code.SubCode} {
		value = strings.ToUpper(strings.TrimSpace(value))
		for _, row := range codeRows {
			if row.code == value && bankIs(bank, row.bank) {
				return row, true
			}
		}
	}
	return codeRow{}, false
}

func readWording(bank, line string, meaning *LineMeaning, transferRefinementsOnly bool) {
	for _, row := range wordingRows {
		if !bankIs(bank, row.bank) || (transferRefinementsOnly && !row.refinesTransfer) {
			continue
		}
		if fields := row.pattern.FindStringSubmatch(line); fields != nil {
			row.read(fields, meaning)
		}
	}
}

func wordingMethod(line string) Method {
	method := UnknownMethod
	for {
		fields := methodWords.FindStringSubmatch(line)
		if fields == nil {
			return method
		}
		switch prefix := strings.ToUpper(fields[1]); {
		case strings.HasPrefix(prefix, "PRLV"):
			method = DirectDebitMethod
		case strings.HasPrefix(prefix, "VIR"), strings.HasPrefix(prefix, "TDF"):
			method = TransferMethod
		default:
			method = CardMethod
		}
		line = line[len(fields[0]):]
	}
}

func printedDate(line string) time.Time {
	fields := methodWords.FindStringSubmatch(line)
	if fields == nil {
		return time.Time{}
	}
	for _, printed := range fields[2:4] {
		if date, err := time.Parse("02/01/06", printed); err == nil {
			return date
		}
	}
	return time.Time{}
}

func withoutMethodWords(line string) string {
	for {
		prefix := methodWords.FindString(line)
		if prefix == "" {
			return strings.TrimSpace(line)
		}
		line = line[len(prefix):]
	}
}

func bankIs(bank, rowBank string) bool {
	return strings.Contains(strings.ToLower(bank), rowBank)
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	line, _, _ = strings.Cut(line, "|")
	line, _, _ = strings.Cut(line, `\`)
	return strings.TrimSpace(line)
}
