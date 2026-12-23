package ledger

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

const (
	minRepeatedEndingLetters = 4
	minProcessorCodeLength   = 5
	cardTailDigits           = 4
)

var (
	cardNumberSuffix     = regexp.MustCompile(`(?i)\s*\bCB\*(\d+)\s*$`)
	dateToken            = regexp.MustCompile(`^\d{1,2}/\d{1,2}(/\d{2}|/\d{4})?$|^\d{1,2}/\d{4}$`)
	remittanceFieldWords = []string{"ref", "réf", "reference", "référence", "ech", "mdt", "mandat", "emetteur", "émetteur"}
	companyForms         = []string{"sas", "sasu", "sarl", "eurl", "sa", "sci", "snc", "scp", "selarl", "ltd", "limited", "gmbh", "ag", "bv", "nv", "inc", "llc", "plc", "corp", "sl", "srl", "oy", "ab", "pbc", "et cie"}
)

// PayeeRules indexes payee rules by payee key.
type PayeeRules map[string]PayeeRule

// PayeeRulesOf indexes rules by their payee key.
func PayeeRulesOf(rules []PayeeRule) PayeeRules {
	byKey := make(PayeeRules, len(rules))
	for _, rule := range rules {
		byKey[rule.PayeeKey] = rule
	}
	return byKey
}

// Resolve follows same-as rules from key to the key every alias stands for. A cycle ends the walk and returns the key reached.
func (rules PayeeRules) Resolve(key string) string {
	for range len(rules) {
		rule, found := rules[key]
		if !found || rule.SameAs == "" || rule.SameAs == key {
			return key
		}
		key = rule.SameAs
	}
	return key
}

// MergedPayeeValue returns own when it is set, otherwise the one value all non-zero members agree on, otherwise the zero value.
func MergedPayeeValue[T comparable](own T, members []T) T {
	var none T
	if own != none {
		return own
	}
	agreed := none
	for _, member := range members {
		if member == none {
			continue
		}
		if agreed != none && member != agreed {
			return none
		}
		agreed = member
	}
	return agreed
}

// PayeeKeyOf returns the normalised key of the record's payee, with processor prefixes, references and company forms removed.
func PayeeKeyOf(record Record) string {
	return NameKey(cleanPayeeName(record))
}

// NamesCompany reports whether the record's payee text contains a company form such as SAS or Ltd.
func NamesCompany(record Record) bool {
	return slices.ContainsFunc(strings.Fields(payeeText(record)), func(word string) bool {
		return slices.Contains(companyForms, NameKey(word))
	})
}

// PayeeLine classifies what a record's line says about its payee.
type PayeeLine struct {
	NamesMerchant bool
	Describable   bool
	BankService   bool
}

// PayeeLineOf classifies a record. merchantCode is the merchant category code when the bank supplies one, otherwise empty.
func PayeeLineOf(account Account, record Record, merchantCode string) PayeeLine {
	meaning := Meaning(account.Bank, record.BankCode, record.Remittance)
	method := paymentMethod(account, record, meaning)
	bankService := meaning.Fee || meaning.Loan || meaning.Cash
	return PayeeLine{
		NamesMerchant: !bankService && namesMerchant(record, method, merchantCode),
		Describable:   (method == CardMethod || method == DirectDebitMethod) && DescriptorText(record) != "",
		BankService:   bankService,
	}
}

func namesMerchant(record Record, method Method, merchantCode string) bool {
	switch method {
	case CardMethod, DirectDebitMethod:
		return true
	case TransferMethod:
		return merchantCode != "" || NamesCompany(record)
	}
	return merchantCode != "" || NamesCompany(record) || strings.Contains(DescriptorText(record), "*")
}

// PayeeNameOf returns the payee's cleaned name in display case.
func PayeeNameOf(record Record) string {
	words := strings.Fields(cleanPayeeName(record))
	for index, word := range words {
		words[index] = displayWord(word)
	}
	return strings.Join(words, " ")
}

func displayWord(word string) string {
	if word != strings.ToUpper(word) && word != strings.ToLower(word) {
		return word
	}
	title := cases.Title(language.Und)
	parts := strings.Split(strings.ToLower(word), "-")
	for index, part := range parts {
		parts[index] = titleDottedPart(part, title)
	}
	return strings.Join(parts, "-")
}

func titleDottedPart(part string, title cases.Caser) string {
	segments := strings.Split(part, ".")
	for index, segment := range segments {
		if index == 0 || utf8.RuneCountInString(segments[index-1]) == 1 {
			segments[index] = title.String(segment)
		}
	}
	return strings.Join(segments, ".")
}

func cleanPayeeName(record Record) string {
	words := strings.Fields(payeeText(record))
	words = afterProcessorStar(words)
	words = withoutReferences(words)
	words = withoutCompanyForms(words)
	words = withoutRepeatedEnding(words)
	return strings.Join(words, " ")
}

func payeeText(record Record) string {
	name := record.counterpartyName()
	if description := descriptionName(record.Remittance); name == "" || (mentionsPaymentProcessor(name) && isProcessorDescriptor(description)) {
		name = description
	}
	name = cardNumberSuffix.ReplaceAllString(name, "")
	if NameKey(name) == "" {
		return ""
	}
	return name
}

// CardNumberTail returns the last digits of the card number printed in the record, or empty when none is printed.
func CardNumberTail(record Record) string {
	for _, source := range []string{firstLine(record.Remittance), record.counterpartyName()} {
		if fields := cardNumberSuffix.FindStringSubmatch(source); fields != nil {
			return fields[1][max(0, len(fields[1])-cardTailDigits):]
		}
	}
	return ""
}

// DescriptorText returns the merchant descriptor the bank printed for the record, or empty when there is none.
func DescriptorText(record Record) string {
	for _, source := range []string{descriptionName(record.Remittance), record.counterpartyName()} {
		if descriptor := merchantDescriptor(source); NameKey(descriptor) != "" {
			return descriptor
		}
	}
	return ""
}

func merchantDescriptor(text string) string {
	words := strings.Fields(cardNumberSuffix.ReplaceAllString(text, ""))
	if len(words) > 0 && isWebAddress(words[0]) {
		return strings.Join(append(words[:1], untilRemittanceDetail(words[1:])...), " ")
	}
	return strings.Join(untilRemittanceDetail(words), " ")
}

func untilRemittanceDetail(words []string) []string {
	if end := slices.IndexFunc(words, startsRemittanceDetail); end != -1 {
		return words[:end]
	}
	return words
}

func isWebAddress(word string) bool {
	host, _, _ := strings.Cut(word, "/")
	name, domain, dotted := strings.Cut(host, ".")
	return dotted && strings.ContainsFunc(name, unicode.IsLetter) && strings.ContainsFunc(domain, unicode.IsLetter) && !isReference(word)
}

func startsRemittanceDetail(word string) bool {
	return isReference(word) || strings.ContainsAny(word, "/:") || slices.Contains(remittanceFieldWords, strings.ToLower(word))
}

func descriptionName(remittance string) string {
	line := firstLine(remittance)
	if noticeWording.MatchString(line) {
		return ""
	}
	return withoutMethodWords(line)
}

func afterProcessorStar(words []string) []string {
	text := strings.Join(words, " ")
	before, after, found := strings.Cut(text, "*")
	if !found {
		return words
	}
	processor := strings.Fields(before)
	payee := strings.Fields(strings.ReplaceAll(after, "*", " "))
	if len(processor) == 0 || namesSomething(payee) {
		return payee
	}
	return processor
}

func namesSomething(words []string) bool {
	return slices.ContainsFunc(words, func(word string) bool {
		return !isReference(word) && !isProcessorCode(word) && strings.ContainsFunc(word, unicode.IsLetter)
	})
}

func isProcessorCode(word string) bool {
	return strings.ContainsFunc(word, unicode.IsDigit) && utf8.RuneCountInString(word) >= minProcessorCodeLength
}

func withoutReferences(words []string) []string {
	return withoutWords(words, isReference)
}

func isReference(word string) bool {
	var letters, digits int
	for _, r := range word {
		switch {
		case unicode.IsLetter(r):
			letters++
		case unicode.IsDigit(r):
			digits++
		}
	}
	return digits >= 5 || (letters > 0 && digits >= 4) || dateToken.MatchString(word)
}

func withoutCompanyForms(words []string) []string {
	end := len(words)
	for length := companyFormEnding(words[:end]); length > 0; length = companyFormEnding(words[:end]) {
		end -= length
	}
	return words[:end]
}

func companyFormEnding(words []string) int {
	for length := 1; length < len(words); length++ {
		ending := words[len(words)-length:]
		if slices.ContainsFunc(companyForms, func(form string) bool { return writesCompanyForm(ending, strings.Fields(form)) }) {
			return length
		}
	}
	return 0
}

func writesCompanyForm(ending, form []string) bool {
	if NameKey(strings.Join(ending, "")) == NameKey(strings.Join(form, "")) {
		return true
	}
	last := len(form) - 1
	if last == 0 || len(ending) != len(form) {
		return false
	}
	cut := NameKey(ending[last])
	return cut != "" && NameKey(strings.Join(ending[:last], "")) == NameKey(strings.Join(form[:last], "")) && strings.HasPrefix(NameKey(form[last]), cut)
}

func withoutWords(words []string, drop func(string) bool) []string {
	kept := slices.DeleteFunc(slices.Clone(words), drop)
	if len(kept) == 0 && len(words) > 0 {
		return words[len(words)-1:]
	}
	return kept
}

func withoutRepeatedEnding(words []string) []string {
	for split := 1; split < len(words); split++ {
		leading, trailing := NameKey(strings.Join(words[:split], "")), NameKey(strings.Join(words[split:], ""))
		if len(trailing) >= minRepeatedEndingLetters && strings.HasPrefix(leading, trailing) {
			return words[:split]
		}
	}
	return words
}

// NameKey lower-cases name and keeps only its letters and digits, so equal names compare equal.
func NameKey(name string) string {
	var key strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			key.WriteRune(r)
		}
	}
	return key.String()
}
