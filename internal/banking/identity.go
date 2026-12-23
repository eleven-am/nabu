package banking

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

// IsUsableCurrency reports whether currency names a real currency: after trimming and
// upper-casing it is neither empty nor XXX, the code for "no currency".
func IsUsableCurrency(currency string) bool {
	c := normalizeCode(currency)
	return c != "" && c != "XXX"
}

// AccountIdentity holds what a bank reports about an account, from which a stable key is
// derived to recognise the same account across fetches. Any field may be empty.
type AccountIdentity struct {
	BankName    string
	BankCountry string
	IBAN        string
	Currency    string
	Name        string
	AccountType string
	OtherID     string
}

// AccountKeys returns one stable key per account, in the same order. An account with an
// IBAN is keyed by it, with its currency added only when the accounts in the batch
// sharing that IBAN have more than one distinct currency; otherwise it is keyed by a
// digest of its bank and other identifier, or of its bank, name and account type.
func AccountKeys(accounts []AccountIdentity) []string {
	currenciesPerIBAN := make(map[string]map[string]struct{}, len(accounts))
	for _, account := range accounts {
		if iban := normalizeCode(account.IBAN); iban != "" {
			if currenciesPerIBAN[iban] == nil {
				currenciesPerIBAN[iban] = make(map[string]struct{})
			}
			currenciesPerIBAN[iban][normalizeCode(account.Currency)] = struct{}{}
		}
	}
	keys := make([]string, len(accounts))
	for i, account := range accounts {
		keys[i] = account.key(len(currenciesPerIBAN[normalizeCode(account.IBAN)]) > 1)
	}
	return keys
}

// SupersededAccountKeys returns the keys an account may be stored under, current or
// earlier, so stored accounts can be matched and re-keyed. With an IBAN it returns the
// IBAN key and the IBAN-and-currency key; without one it returns the plain name-and-type
// key, preceded by the bank, name and type digest key when there is an other identifier.
func SupersededAccountKeys(account AccountIdentity) []string {
	if iban := normalizeCode(account.IBAN); iban != "" {
		return []string{"iban:" + iban, "iban:" + iban + ":" + normalizeCode(account.Currency)}
	}
	nameKey := "name:" + strings.TrimSpace(account.Name) + ":" + strings.TrimSpace(account.AccountType)
	if strings.TrimSpace(account.OtherID) == "" {
		return []string{nameKey}
	}
	return []string{account.namedKey(), nameKey}
}

// key returns the account's current key; ibanShared says the IBAN is used by accounts
// in several currencies, so the currency must be part of the key.
func (account AccountIdentity) key(ibanShared bool) string {
	if iban := normalizeCode(account.IBAN); iban != "" {
		if ibanShared {
			return "iban:" + iban + ":" + normalizeCode(account.Currency)
		}
		return "iban:" + iban
	}
	if otherID := strings.TrimSpace(account.OtherID); otherID != "" {
		return "other:" + account.bankDigest(otherID)
	}
	return account.namedKey()
}

// namedKey returns the key derived from the bank, account name and account type.
func (account AccountIdentity) namedKey() string {
	return "named:" + account.bankDigest(strings.TrimSpace(account.Name), strings.TrimSpace(account.AccountType))
}

const accountDigestBytes = 16

type normalizedBank struct {
	country string
	name    string
}

// bank returns the bank's country and name normalised for comparison.
func (account AccountIdentity) bank() normalizedBank {
	return normalizedBank{country: normalizeCode(account.BankCountry), name: strings.ToLower(strings.Join(strings.Fields(account.BankName), " "))}
}

// bankDigest returns a hex digest of the normalised bank together with parts, used to key
// accounts that have no IBAN.
func (account AccountIdentity) bankDigest(parts ...string) string {
	bank := account.bank()
	fields := append([]string{bank.country, bank.name}, parts...)
	sum := sha256.Sum256([]byte(strings.Join(fields, fingerprintFieldSeparator)))
	return hex.EncodeToString(sum[:accountDigestBytes])
}

// MayBeRelinkedAs reports whether a stored account may be the same account as the one a
// bank now reports (linking): both are at the same bank, the stored other identifier
// is empty or equal, and the currencies match unless one of them is unusable.
func (account AccountIdentity) MayBeRelinkedAs(linking AccountIdentity) bool {
	return account.bank() == linking.bank() && account.otherIDAllows(linking) && account.currencyAllows(linking)
}

// otherIDAllows reports whether the stored account's other identifier is empty or
// equals linking's.
func (account AccountIdentity) otherIDAllows(linking AccountIdentity) bool {
	otherID := strings.TrimSpace(account.OtherID)
	return otherID == "" || otherID == strings.TrimSpace(linking.OtherID)
}

// currencyAllows reports whether the currencies match, treating an unusable currency on
// either side as compatible.
func (account AccountIdentity) currencyAllows(linking AccountIdentity) bool {
	if !IsUsableCurrency(account.Currency) || !IsUsableCurrency(linking.Currency) {
		return true
	}
	return normalizeCode(account.Currency) == normalizeCode(linking.Currency)
}

// normalizeCode trims a code and upper-cases it so codes compare equal regardless of
// formatting.
func normalizeCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

// IdentifiedRecord is a mapped record together with the key that recognises it across
// fetches (IdentityKey) and a content fingerprint.
type IdentifiedRecord struct {
	IdentityKey string
	Fingerprint string
	MappedRecord
}

// IdentifiedFetch is the outcome of identifying one fetch: the records with duplicates
// removed, and how many duplicate versions were dropped.
type IdentifiedFetch struct {
	Records    []IdentifiedRecord
	Duplicates int32
}

const fingerprintFieldSeparator = "\x1f"

// IdentifyRecords gives every record an identity key and removes duplicates, keeping the
// order of first appearance. A record the bank identifies (entry reference, else
// transaction ID) is keyed by that; when the same ID appears again only the preferred
// version is kept and Duplicates counts the dropped ones. A record with no bank ID is
// keyed by its fingerprint plus a number that orders identical records by their raw
// payload, so genuinely repeated transactions stay distinct.
func IdentifyRecords(records []MappedRecord) IdentifiedFetch {
	var fetch IdentifiedFetch
	positionByBankID := make(map[string]int, len(records))
	sameFingerprint := make(map[string][]int)
	for _, record := range records {
		identified := IdentifiedRecord{IdentityKey: bankIDKeyOf(record), Fingerprint: fingerprintOf(record), MappedRecord: record}
		if identified.IdentityKey == "" {
			sameFingerprint[identified.Fingerprint] = append(sameFingerprint[identified.Fingerprint], len(fetch.Records))
			fetch.Records = append(fetch.Records, identified)
			continue
		}
		position, seen := positionByBankID[identified.IdentityKey]
		if !seen {
			positionByBankID[identified.IdentityKey] = len(fetch.Records)
			fetch.Records = append(fetch.Records, identified)
			continue
		}
		fetch.Duplicates++
		if preferredVersion(identified.MappedRecord, fetch.Records[position].MappedRecord) {
			fetch.Records[position] = identified
		}
	}
	for fingerprint, positions := range sameFingerprint {
		numberSameFingerprintLines(fetch.Records, fingerprint, positions)
	}
	return fetch
}

// bankIDKeyOf returns the key built from the bank's own identifier, or empty when the
// record has none.
func bankIDKeyOf(record MappedRecord) string {
	switch {
	case record.EntryReference != "":
		return "ref:" + record.EntryReference
	case record.TransactionID != "":
		return "txn:" + record.TransactionID
	}
	return ""
}

var statusPreference = map[RecordStatus]int{RecordBooked: 0, RecordCancelled: 1, RecordPending: 2}

// preferredVersion reports whether candidate should replace kept as the version of one
// transaction: booked beats cancelled beats pending, and ties go to the larger raw
// payload.
func preferredVersion(candidate, kept MappedRecord) bool {
	if statusPreference[candidate.Status] != statusPreference[kept.Status] {
		return statusPreference[candidate.Status] < statusPreference[kept.Status]
	}
	return candidate.Raw > kept.Raw
}

// numberSameFingerprintLines assigns fingerprint-based keys to the records at positions,
// which share a fingerprint, numbering them from 1 in order of their raw payload.
func numberSameFingerprintLines(records []IdentifiedRecord, fingerprint string, positions []int) {
	byRaw := slices.Clone(positions)
	slices.SortStableFunc(byRaw, func(a, b int) int { return strings.Compare(records[a].Raw, records[b].Raw) })
	for counter, position := range byRaw {
		records[position].IdentityKey = FingerprintKeyPrefix(fingerprint) + strconv.Itoa(counter+1)
	}
}

// FingerprintKeyPrefix returns the prefix shared by the identity keys of all records with
// the given fingerprint.
func FingerprintKeyPrefix(fingerprint string) string {
	return "fp:" + fingerprint + ":"
}

// FingerprintOfKey splits a fingerprint-based identity key into its fingerprint and number.
// The boolean is false when the key is not of that form.
func FingerprintOfKey(identityKey string) (string, int, bool) {
	numbered, isFingerprint := strings.CutPrefix(identityKey, "fp:")
	fingerprint, counter, numberedWell := strings.Cut(numbered, ":")
	number, err := strconv.Atoi(counter)
	return fingerprint, number, isFingerprint && numberedWell && err == nil
}

// fingerprintOf returns a digest of the record's dates, amount, direction, parties and
// references, identifying a transaction the bank gave no ID to.
func fingerprintOf(record MappedRecord) string {
	fields := []string{
		optionalDateText(record.BookingDate),
		optionalDateText(record.ValueDate),
		optionalDateText(record.TransactionDate),
		record.Amount.String(),
		record.Currency,
		string(record.Direction),
		record.CreditorName,
		record.DebtorName,
		record.CreditorIBAN,
		record.DebtorIBAN,
		record.ReferenceNumber,
		record.RemittanceInformation,
	}
	sum := sha256.Sum256([]byte(strings.Join(fields, fingerprintFieldSeparator)))
	return hex.EncodeToString(sum[:16])
}

// optionalDateText returns the date as text, or empty when it is absent.
func optionalDateText(date golem.Null[golem.Date]) string {
	if !date.Valid {
		return ""
	}
	return date.Value.String()
}

// AccountIdentityOf builds the identity of a bank account from the bank it belongs to and
// the account as the bank described it.
func AccountIdentityOf(bankName, bankCountry string, account enablebanking.AccountResponse) AccountIdentity {
	return AccountIdentity{
		BankName:    bankName,
		BankCountry: bankCountry,
		IBAN:        account.AccountID.IBAN,
		Currency:    account.Currency,
		Name:        account.Name,
		AccountType: account.CashAccountType,
		OtherID:     otherAccountOf(&account.AccountID, nil),
	}
}
