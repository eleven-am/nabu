package store

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

const payeePageSize = 500

// businessPayee is a payee that is a business: its key, the bank's name for it, the statement text
// sent to the descriptor provider, whether that text can be looked up, the account its latest payment
// was on and, once loaded, its stored identity.
type businessPayee struct {
	key         string
	bankName    string
	descriptor  string
	describable bool
	accountID   golem.UUID
	identity    payeeIdentity
}

// businessPayees is a list of business payees.
type businessPayees []businessPayee

// payeeIdentity is what is stored about a payee: its display name and who chose it, its website and
// who set it, and the descriptor provider's answer with the times it and the logo search were last
// tried.
type payeeIdentity struct {
	name                           string
	nameSource                     PayeeNameSource
	domain                         string
	domainSource                   PayeeDomainSource
	descriptorCheckedAt            golem.Null[time.Time]
	searchCheckedAt                golem.Null[time.Time]
	descriptorName                 golem.Null[string]
	descriptorWebsite              golem.Null[string]
	descriptorNormalized           golem.Null[string]
	descriptorKind                 golem.Null[string]
	descriptorConfidence           golem.Null[int32]
	descriptorVerified             golem.Null[bool]
	descriptorProcessor            golem.Null[string]
	descriptorCategory             golem.Null[string]
	descriptorSubcategory          golem.Null[string]
	descriptorMerchantCategoryCode golem.Null[string]
}

// payeeIdentityReader is the read access to payee identities, satisfied by a transaction or a table.
type payeeIdentityReader interface {
	FindMany(ctx context.Context, options ...golem.ReadOption[PayeeIdentity]) ([]golem.Row[PayeeIdentity], error)
}

// recordBankPayees brings the user's stored payee identities in line with the bank's names. In one
// transaction retried on payee conflicts, it settles the name of the payee behind each payee key's
// latest face (settleBankName) and, for the keys that only ever appear as a bank service, forgets what
// providers claimed about them (forgetProviderClaims). It returns the payees whose latest face names a
// merchant, sorted by key, and whether any identity changed.
func recordBankPayees(ctx context.Context, system System[Principal], userID golem.UUID) (businessPayees, bool, error) {
	faces, err := payeeFacesOf(ctx, system, userID)
	if err != nil {
		return nil, false, err
	}
	latest := faces.latest()
	identities, err := payeeIdentitiesOf(ctx, system.PayeeIdentities, userID, nil)
	if err != nil {
		return nil, false, err
	}
	var changed bool
	err = system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		changed = false
		for key, face := range latest {
			renamed, err := settleBankName(ctx, tx, userID, key, face, identities)
			if err != nil {
				return err
			}
			changed = changed || renamed
		}
		for key, service := range faces.bankServicesByOwnKey() {
			forgotten, err := forgetProviderClaims(ctx, tx, userID, key, service.bankName(), identities[key])
			if err != nil {
				return err
			}
			changed = changed || forgotten
		}
		return nil
	}, golem.RetryConflicts(payeeConflictRetries))
	if err != nil {
		return nil, false, err
	}
	return businessesAmong(latest), changed, nil
}

// forgetProviderClaims undoes what the providers decided for a payee that is really a bank service. A
// name chosen by the descriptor provider reverts to the bank's name, and a website found by search or
// by the descriptor is cleared. It returns whether either happened.
func forgetProviderClaims(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, key, bankName string, identity payeeIdentity) (bool, error) {
	named := identity.nameSource == PayeeNamedByDescriptor
	guessed := identity.domainSource == PayeeDomainSearch || identity.domainSource == PayeeDomainDescriptor
	if named {
		if err := revertToBankName(ctx, tx, userID, key, bankName); err != nil {
			return false, err
		}
	}
	if guessed {
		if _, err := forgetWebsites(ctx, tx, ownPayee(userID, key), PayeeDomainSearch, PayeeDomainDescriptor); err != nil {
			return false, err
		}
	}
	return named || guessed, nil
}

// settleBankName makes the stored identity of the payee key agree with the bank's name. An identity
// named by the descriptor provider is kept while the stored claim still holds for the bank's name and
// descriptor and otherwise reverts to the bank's name. An identity with the same name needs nothing;
// any other identity gets the bank's name, and a missing one is created. It returns whether anything
// changed.
func settleBankName(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, key string, face payeeFace, identities map[string]payeeIdentity) (bool, error) {
	name := face.bankName()
	identity, known := identities[key]
	switch {
	case known && identity.nameSource == PayeeNamedByDescriptor:
		if identity.storedClaim().holds(name, face.lookupDescriptor()) {
			return false, nil
		}
		return true, revertToBankName(ctx, tx, userID, key, name)
	case known && identity.name == name:
		return false, nil
	}
	return true, saveBankName(ctx, tx, userID, key, name)
}

// payeeFace is an event face with how its payee is classified: whether it names a merchant or is a
// bank service.
type payeeFace struct {
	eventFace
	line ledger.PayeeLine
}

// payeeFaces is a list of payee faces.
type payeeFaces []payeeFace

// payeeFacesOf reads the user's events that have a payee key, in pages, with their face records, and
// classifies each with the user's accounts.
func payeeFacesOf(ctx context.Context, system System[Principal], userID golem.UUID) (payeeFaces, error) {
	accounts, err := ledgerAccountsByID(ctx, system, userID)
	if err != nil {
		return nil, err
	}
	faces, err := readAllPages(
		payeePageSize,
		func(after []golem.ReadOption[Event]) ([]eventFace, error) {
			return eventFacesOf(ctx, system, append([]golem.ReadOption[Event]{
				Events.Where(golem.And(Events.UserID.Eq(userID), Events.PayeeKey.Ne(keylessPayee))), Events.OrderBy(Events.ID.Asc()), Events.Take(payeePageSize),
			}, after...)...)
		},
		func(face eventFace) (golem.UUID, error) {
			return face.eventID, nil
		},
		Events.ByID.Value,
	)
	if err != nil {
		return nil, err
	}
	classified := make(payeeFaces, len(faces))
	for i, face := range faces {
		classified[i] = payeeFace{eventFace: face, line: ledger.PayeeLineOf(accounts[face.accountID], face.record, face.merchantCode)}
	}
	return classified, nil
}

// latest returns, for each payee key, the face that best represents it: one that names a merchant over
// one that does not, then the later date, then the greater event ID.
func (faces payeeFaces) latest() map[string]payeeFace {
	latest := make(map[string]payeeFace)
	for _, face := range faces {
		if current, seen := latest[face.payeeKey]; !seen || face.represents(current) {
			latest[face.payeeKey] = face
		}
	}
	return latest
}

// bankServicesByOwnKey returns a bank-service face for each payee key taken from the record's own
// text, leaving out the keys that any face names as a merchant.
func (faces payeeFaces) bankServicesByOwnKey() map[string]payeeFace {
	merchant, services := make(map[string]bool), make(map[string]payeeFace)
	for _, face := range faces {
		own := ledger.PayeeKeyOf(face.record)
		if own == "" {
			continue
		}
		merchant[own] = merchant[own] || face.line.NamesMerchant
		if face.line.BankService {
			services[own] = face
		}
	}
	for key := range services {
		if merchant[key] {
			delete(services, key)
		}
	}
	return services
}

// ledgerAccountsByID reads the user's ledger accounts, in one transaction, indexed by ID. It fails
// when an account ID cannot be parsed.
func ledgerAccountsByID(ctx context.Context, system System[Principal], userID golem.UUID) (map[golem.UUID]ledger.Account, error) {
	var accounts []ledger.Account
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		var err error
		accounts, err = ledgerAccountsOf(ctx, tx.Accounts, tx.BankSessions, userID)
		return err
	})
	if err != nil {
		return nil, err
	}
	byID := make(map[golem.UUID]ledger.Account, len(accounts))
	for _, account := range accounts {
		id, err := golem.ParseUUID(account.ID)
		if err != nil {
			return nil, err
		}
		byID[id] = account
	}
	return byID, nil
}

// represents reports whether face should replace current as its payee's representative: a face that
// names a merchant wins over one that does not, then the later date, then the greater event ID.
func (face payeeFace) represents(current payeeFace) bool {
	if face.line.NamesMerchant != current.line.NamesMerchant {
		return face.line.NamesMerchant
	}
	if face.date != current.date {
		return face.date.String() > current.date.String()
	}
	return face.eventID.String() > current.eventID.String()
}

// businessesAmong returns the faces that name a merchant as business payees, sorted by key.
func businessesAmong(latest map[string]payeeFace) businessPayees {
	var businesses businessPayees
	for key, face := range latest {
		if face.line.NamesMerchant {
			businesses = append(businesses, businessPayee{key: key, bankName: face.bankName(), descriptor: face.lookupDescriptor(), describable: face.line.Describable, accountID: face.accountID})
		}
	}
	slices.SortFunc(businesses, func(a, b businessPayee) int { return cmp.Compare(a.key, b.key) })
	return businesses
}

// identified returns the payees that have a stored identity, with the identity attached, and drops the
// others.
func (payees businessPayees) identified(ctx context.Context, system System[Principal], userID golem.UUID) (businessPayees, error) {
	if len(payees) == 0 {
		return nil, nil
	}
	keys := make([]string, len(payees))
	for i, payee := range payees {
		keys[i] = payee.key
	}
	identities, err := payeeIdentitiesOf(ctx, system.PayeeIdentities, userID, keys)
	if err != nil {
		return nil, err
	}
	identified := make(businessPayees, 0, len(payees))
	for _, payee := range payees {
		if identity, known := identities[payee.key]; known {
			payee.identity = identity
			identified = append(identified, payee)
		}
	}
	return identified, nil
}

// saveBankName creates the payee's identity named by the bank, without a website, or, when one exists,
// sets only its display name; its name source is left as it is.
func saveBankName(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, key, name string) error {
	_, err := tx.PayeeIdentities.Upsert(ctx, PayeeIdentities.UserID_PayeeKey.Value(userID, key),
		PayeeIdentities.Create(
			PayeeIdentities.UserID.Create(userID),
			PayeeIdentities.PayeeKey.Create(key),
			PayeeIdentities.DisplayName.Create(name),
			PayeeIdentities.NameSource.Create(PayeeNamedByBank),
			PayeeIdentities.Domain.Create(""),
		),
		PayeeIdentities.Update(PayeeIdentities.DisplayName.Set(name)),
	)
	return err
}

// payeeIdentitiesOf reads the user's payee identities, or only those of keys, indexed by payee key. It
// reads in pages and fails on a storage error or a missing column.
func payeeIdentitiesOf(ctx context.Context, reader payeeIdentityReader, userID golem.UUID, keys []string) (map[string]payeeIdentity, error) {
	predicate := PayeeIdentities.UserID.Eq(userID)
	if keys != nil {
		predicate = predicate.And(PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).In(keys...))
	}
	rows, err := readAllPages(
		payeePageSize,
		func(after []golem.ReadOption[PayeeIdentity]) ([]golem.Row[PayeeIdentity], error) {
			return reader.FindMany(ctx, append([]golem.ReadOption[PayeeIdentity]{
				PayeeIdentities.Where(predicate), PayeeIdentities.OrderBy(PayeeIdentities.ID.Asc()), PayeeIdentities.Take(payeePageSize),
				PayeeIdentities.Select(PayeeIdentities.ID, PayeeIdentities.PayeeKey, PayeeIdentities.DisplayName, PayeeIdentities.NameSource,
					PayeeIdentities.Domain, PayeeIdentities.DomainSource, PayeeIdentities.DescriptorCheckedAt, PayeeIdentities.SearchCheckedAt,
					PayeeIdentities.DescriptorName, PayeeIdentities.DescriptorWebsite, PayeeIdentities.DescriptorNormalized, PayeeIdentities.DescriptorKind,
					PayeeIdentities.DescriptorConfidence, PayeeIdentities.DescriptorVerified,
					PayeeIdentities.DescriptorProcessor, PayeeIdentities.DescriptorCategory, PayeeIdentities.DescriptorSubcategory, PayeeIdentities.DescriptorMerchantCategoryCode),
			}, after...)...)
		},
		func(row golem.Row[PayeeIdentity]) (golem.UUID, error) {
			id, _, _, err := payeeIdentityOf(row)
			if err != nil {
				return golem.UUID{}, err
			}
			return id, nil
		},
		PayeeIdentities.ByID.Value,
	)
	if err != nil {
		return nil, err
	}
	identities := make(map[string]payeeIdentity, len(rows))
	for _, row := range rows {
		_, key, identity, err := payeeIdentityOf(row)
		if err != nil {
			return nil, err
		}
		identities[key] = identity
	}
	return identities, nil
}

// payeeIdentityOf reads an identity row selected with the identity columns, returning its ID, payee
// key and identity. Any missing column is errIncompleteRow.
func payeeIdentityOf(row golem.Row[PayeeIdentity]) (golem.UUID, string, payeeIdentity, error) {
	fields := rowFields[PayeeIdentity]{row: row}
	id, key := required(&fields, PayeeIdentities.ID), required(&fields, PayeeIdentities.PayeeKey)
	identity := payeeIdentity{
		name:                           required(&fields, PayeeIdentities.DisplayName),
		nameSource:                     required(&fields, PayeeIdentities.NameSource),
		domain:                         required(&fields, PayeeIdentities.Domain),
		domainSource:                   required(&fields, PayeeIdentities.DomainSource),
		descriptorCheckedAt:            optional(&fields, PayeeIdentities.DescriptorCheckedAt),
		searchCheckedAt:                optional(&fields, PayeeIdentities.SearchCheckedAt),
		descriptorName:                 optional(&fields, PayeeIdentities.DescriptorName),
		descriptorWebsite:              optional(&fields, PayeeIdentities.DescriptorWebsite),
		descriptorNormalized:           optional(&fields, PayeeIdentities.DescriptorNormalized),
		descriptorKind:                 optional(&fields, PayeeIdentities.DescriptorKind),
		descriptorConfidence:           optional(&fields, PayeeIdentities.DescriptorConfidence),
		descriptorVerified:             optional(&fields, PayeeIdentities.DescriptorVerified),
		descriptorProcessor:            optional(&fields, PayeeIdentities.DescriptorProcessor),
		descriptorCategory:             optional(&fields, PayeeIdentities.DescriptorCategory),
		descriptorSubcategory:          optional(&fields, PayeeIdentities.DescriptorSubcategory),
		descriptorMerchantCategoryCode: optional(&fields, PayeeIdentities.DescriptorMerchantCategoryCode),
	}
	if fields.err != nil {
		return golem.UUID{}, "", payeeIdentity{}, errIncompleteRow
	}
	return id, key, identity, nil
}

// checkDue reports whether a check made at checkedAt is due again at now after delay. A check never
// made is always due.
func checkDue(checkedAt golem.Null[time.Time], now time.Time, delay time.Duration) bool {
	return !checkedAt.Valid || !checkedAt.Value.Add(delay).After(now)
}
