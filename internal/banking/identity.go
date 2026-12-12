package banking

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"

	"github.com/eleven-am/golem/go/golem"
)

func IsUsableCurrency(currency string) bool {
	c := normalizeCode(currency)
	return c != "" && c != "XXX"
}

type AccountIdentity struct {
	BankName    string
	BankCountry string
	IBAN        string
	Currency    string
	Name        string
	AccountType string
	OtherID     string
}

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

func (account AccountIdentity) namedKey() string {
	return "named:" + account.bankDigest(strings.TrimSpace(account.Name), strings.TrimSpace(account.AccountType))
}

const accountDigestBytes = 16

type normalizedBank struct {
	country string
	name    string
}

func (account AccountIdentity) bank() normalizedBank {
	return normalizedBank{country: normalizeCode(account.BankCountry), name: strings.ToLower(strings.Join(strings.Fields(account.BankName), " "))}
}

func (account AccountIdentity) bankDigest(parts ...string) string {
	bank := account.bank()
	fields := append([]string{bank.country, bank.name}, parts...)
	sum := sha256.Sum256([]byte(strings.Join(fields, fingerprintFieldSeparator)))
	return hex.EncodeToString(sum[:accountDigestBytes])
}

func (account AccountIdentity) MayBeRelinkedAs(linking AccountIdentity) bool {
	return account.bank() == linking.bank() && account.otherIDAllows(linking) && account.currencyAllows(linking)
}

func (account AccountIdentity) otherIDAllows(linking AccountIdentity) bool {
	otherID := strings.TrimSpace(account.OtherID)
	return otherID == "" || otherID == strings.TrimSpace(linking.OtherID)
}

func (account AccountIdentity) currencyAllows(linking AccountIdentity) bool {
	if !IsUsableCurrency(account.Currency) || !IsUsableCurrency(linking.Currency) {
		return true
	}
	return normalizeCode(account.Currency) == normalizeCode(linking.Currency)
}

func normalizeCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

type IdentifiedRecord struct {
	IdentityKey string
	Fingerprint string
	MappedRecord
}

type IdentifiedFetch struct {
	Records    []IdentifiedRecord
	Duplicates int32
}

const fingerprintFieldSeparator = "\x1f"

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

func preferredVersion(candidate, kept MappedRecord) bool {
	if statusPreference[candidate.Status] != statusPreference[kept.Status] {
		return statusPreference[candidate.Status] < statusPreference[kept.Status]
	}
	return candidate.Raw > kept.Raw
}

func numberSameFingerprintLines(records []IdentifiedRecord, fingerprint string, positions []int) {
	byRaw := slices.Clone(positions)
	slices.SortStableFunc(byRaw, func(a, b int) int { return strings.Compare(records[a].Raw, records[b].Raw) })
	for counter, position := range byRaw {
		records[position].IdentityKey = FingerprintKeyPrefix(fingerprint) + strconv.Itoa(counter+1)
	}
}

func FingerprintKeyPrefix(fingerprint string) string {
	return "fp:" + fingerprint + ":"
}

func FingerprintOfKey(identityKey string) (string, int, bool) {
	numbered, isFingerprint := strings.CutPrefix(identityKey, "fp:")
	fingerprint, counter, numberedWell := strings.Cut(numbered, ":")
	number, err := strconv.Atoi(counter)
	return fingerprint, number, isFingerprint && numberedWell && err == nil
}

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

func optionalDateText(date golem.Null[golem.Date]) string {
	if !date.Valid {
		return ""
	}
	return date.Value.String()
}
