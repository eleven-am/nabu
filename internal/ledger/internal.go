package ledger

import (
	"slices"
	"strings"
	"unicode"
)

// Strength is how strongly a record's wording suggests a move between own accounts.
type Strength uint8

const (
	// NoEvidence means nothing suggests an own-account move.
	NoEvidence Strength = iota
	// Weak means the evidence is suggestive but needs a mirrored record to count.
	Weak
	// Strong means the evidence is convincing on its own.
	Strong
	// Exact means the record names the other own account or the bank states the move outright.
	Exact
)

type internalEvidence struct {
	strength          Strength
	otherAccount      string
	needsUniqueMirror bool
}

func (book *book) looksInternal(record Record, meaning LineMeaning, method Method, payeeKey string) internalEvidence {
	if book.forbidsMove(record.ID) {
		return internalEvidence{}
	}
	if other := book.namedOwnAccount(record); other != "" {
		return internalEvidence{strength: Exact, otherAccount: other}
	}
	if meaning.InBankMove == Exact {
		return internalEvidence{strength: Exact}
	}
	ownAccountRule := book.ownAccountRule(payeeKey)
	if correction, found := book.correction(record.ID, CorrectMove); found {
		return internalEvidence{strength: Strong, otherAccount: otherThan(record.AccountID, correction.AccountID, ownAccountRule.AccountID)}
	}
	if ownAccountRule.OwnAccount {
		return internalEvidence{strength: Strong, otherAccount: otherThan(record.AccountID, ownAccountRule.AccountID)}
	}
	if meaning.InBankMove == Strong {
		return internalEvidence{strength: Strong}
	}
	if book.namesHolder(record) {
		return book.holderEvidence(record, method)
	}
	if book.namesAnotherBank(record) {
		return internalEvidence{strength: Weak}
	}
	return internalEvidence{}
}

func (book *book) ownAccountRule(payeeKey string) PayeeRule {
	if rule := book.payeeRules[payeeKey]; rule.OwnAccount && payeeKey != "" {
		return rule
	}
	return PayeeRule{}
}

func otherThan(own string, named ...string) string {
	for _, account := range named {
		if account != "" && account != own {
			return account
		}
	}
	return ""
}

func (book *book) namedOwnAccount(record Record) string {
	own := book.accounts[record.AccountID]
	namesItself := record.paysItself()
	for _, identifier := range record.counterpartyAccounts() {
		if identifier == "" {
			continue
		}
		if identifies(own, identifier) {
			namesItself = true
			continue
		}
		for _, account := range book.accountsInOrder {
			if identifies(account, identifier) {
				return account.ID
			}
		}
	}
	if namesItself {
		return own.ID
	}
	return ""
}

func (book *book) returnsToItself(i int) bool {
	return book.facts[i].evidence.otherAccount == book.records[i].AccountID
}

func (book *book) isHolder(name PersonName) bool {
	return slices.ContainsFunc(book.holderNames, name.Equal)
}

func (book *book) namesHolder(record Record) bool {
	return book.isHolder(PersonNameOf(cleanPayeeName(record)))
}

func (book *book) holderEvidence(record Record, method Method) internalEvidence {
	if book.isHolder(PersonNameOf(record.counterpartyName())) && method != DirectDebitMethod && method != CardMethod && book.namesUnconnectedAccount(record) {
		return internalEvidence{strength: Strong}
	}
	return internalEvidence{strength: Weak, needsUniqueMirror: true}
}

func (book *book) namesUnconnectedAccount(record Record) bool {
	return slices.ContainsFunc(record.counterpartyAccounts(), func(identifier string) bool {
		return namesAnAccount(identifier) && !slices.ContainsFunc(book.accountsInOrder, func(account Account) bool { return identifies(account, identifier) })
	})
}

func identifies(account Account, identifier string) bool {
	return normalizedIBAN(account.IBAN) == identifier || strings.TrimSpace(account.OtherID) == identifier
}

func (book *book) namesAnotherBank(record Record) bool {
	payee := wordsOf(payeeText(record))
	ownBank := book.accounts[record.AccountID].Bank
	for _, account := range book.accountsInOrder {
		bank := wordsOf(account.Bank)
		if account.ID != record.AccountID && account.Bank != ownBank && len(bank) > 0 && containsEvery(payee, bank) {
			return true
		}
	}
	return false
}

func (book *book) namesThirdParty(i int) bool {
	name := wordsOf(book.records[i].counterpartyName())
	return len(name) > 0 && !book.isHolder(PersonNameOf(book.records[i].counterpartyName())) && !slices.ContainsFunc(book.accountsInOrder, func(account Account) bool {
		bank := wordsOf(account.Bank)
		return len(bank) > 0 && containsEvery(name, bank)
	})
}

func (book *book) evidenceAllowsMove(sides ...int) bool {
	strongest := NoEvidence
	for _, i := range sides {
		strongest = max(strongest, book.facts[i].evidence.strength)
	}
	if strongest != Weak {
		return strongest > Weak
	}
	return !slices.ContainsFunc(sides, func(i int) bool {
		return book.facts[i].evidence.strength == NoEvidence && book.namesThirdParty(i)
	})
}

func mirrors(a, b Record) bool {
	return a.AccountID != b.AccountID && opposite(a, b)
}

func (book *book) roundTrip(i, j int) bool {
	return book.records[i].AccountID == book.records[j].AccountID && opposite(book.records[i], book.records[j]) && (book.returnsToItself(i) || book.returnsToItself(j))
}

func opposite(a, b Record) bool {
	return a.Direction != b.Direction && sameMoney(a, b)
}

func sameMoney(a, b Record) bool {
	return a.Amount == b.Amount && strings.EqualFold(a.Currency, b.Currency)
}

func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func containsEvery(words, wanted []string) bool {
	for _, word := range wanted {
		if !slices.Contains(words, word) {
			return false
		}
	}
	return true
}
