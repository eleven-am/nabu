package store

import (
	"context"
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"
)

const (
	cardAccountType    = "CARD"
	savingsAccountType = "SVGS"
	unknownBankName    = "Bank"
	ibanTailLength     = 4
)

type AccountName struct {
	DisplayName string
	Bank        string
	IBANTail    string
}

type namedAccount struct {
	id          golem.UUID
	ownerID     golem.UUID
	sessionID   golem.UUID
	iban        string
	currency    string
	accountType string
}

func namedAccountColumns() []golem.Selection[Account] {
	return []golem.Selection[Account]{Accounts.ID, Accounts.UserID, Accounts.BankSessionID, Accounts.IBAN, Accounts.Currency, Accounts.AccountType}
}

func namedAccountOf(row golem.Row[Account]) (namedAccount, error) {
	id, idOK := golem.Value(row, Accounts.ID).Get()
	ownerID, ownerOK := golem.Value(row, Accounts.UserID).Get()
	sessionID, sessionOK := golem.Value(row, Accounts.BankSessionID).Get()
	iban, ibanOK := golem.Value(row, Accounts.IBAN).Get()
	currency, currencyOK := golem.Value(row, Accounts.Currency).Get()
	accountType, typeOK := golem.Value(row, Accounts.AccountType).Get()
	if !idOK || !ownerOK || !sessionOK || !ibanOK || !currencyOK || !typeOK {
		return namedAccount{}, errIncompleteRow
	}
	return namedAccount{id: id, ownerID: ownerID, sessionID: sessionID, iban: iban, currency: strings.ToUpper(strings.TrimSpace(currency)), accountType: accountType}, nil
}

func bankNameOf(aspspName string) string {
	if name := strings.TrimSpace(aspspName); name != "" {
		return name
	}
	return unknownBankName
}

func ibanTailOf(iban string) string {
	if iban == "" {
		return ""
	}
	return "•• " + iban[max(0, len(iban)-ibanTailLength):]
}

func accountNamesOf(accounts []namedAccount, bankOfSession map[golem.UUID]string) map[golem.UUID]AccountName {
	currenciesOfBank := map[string][]string{}
	for _, account := range accounts {
		bank := bankOfSession[account.sessionID]
		if account.accountType != savingsAccountType && account.currency != "" && !slices.Contains(currenciesOfBank[bank], account.currency) {
			currenciesOfBank[bank] = append(currenciesOfBank[bank], account.currency)
		}
	}
	names := make(map[golem.UUID]AccountName, len(accounts))
	holders := map[string]int{}
	for _, account := range accounts {
		bank := bankOfSession[account.sessionID]
		name := baseAccountName(account, bank, len(currenciesOfBank[bank]) > 1)
		names[account.id] = AccountName{DisplayName: name, Bank: bank, IBANTail: ibanTailOf(account.iban)}
		holders[name]++
	}
	for id, name := range names {
		if holders[name.DisplayName] > 1 && name.IBANTail != "" {
			name.DisplayName += " " + name.IBANTail
			names[id] = name
		}
	}
	return names
}

func baseAccountName(account namedAccount, bank string, bankHoldsSeveralCurrencies bool) string {
	switch {
	case account.accountType == cardAccountType:
		return bank + " card"
	case account.accountType == savingsAccountType:
		return strings.Join(slices.DeleteFunc([]string{bank, account.currency, "savings"}, func(part string) bool { return part == "" }), " ")
	case bankHoldsSeveralCurrencies && account.currency != "":
		return bank + " " + account.currency
	default:
		return bank
	}
}

func accountNamesOfOwners(ctx context.Context, accounts accountReader, sessions bankSessionReader, owners []golem.UUID) (map[golem.UUID]AccountName, error) {
	if len(owners) == 0 {
		return map[golem.UUID]AccountName{}, nil
	}
	return accountNamesWhere(ctx, accounts, sessions, Accounts.UserID.In(owners...), BankSessions.UserID.In(owners...))
}

func accountNamesWhere(ctx context.Context, accounts accountReader, sessions bankSessionReader, accountsOf golem.Predicate[Account], sessionsOf golem.Predicate[BankSession]) (map[golem.UUID]AccountName, error) {
	sessionRows, err := sessions.FindMany(ctx, BankSessions.Where(sessionsOf), BankSessions.Select(BankSessions.ID, BankSessions.AspspName))
	if err != nil {
		return nil, err
	}
	bankOfSession := make(map[golem.UUID]string, len(sessionRows))
	for _, row := range sessionRows {
		id, idOK := golem.Value(row, BankSessions.ID).Get()
		name, nameOK := golem.Value(row, BankSessions.AspspName).Get()
		if !idOK || !nameOK {
			return nil, errIncompleteRow
		}
		bankOfSession[id] = bankNameOf(name)
	}
	accountRows, err := accounts.FindMany(ctx, Accounts.Where(accountsOf), Accounts.OrderBy(Accounts.ID.Asc()), Accounts.Select(namedAccountColumns()...))
	if err != nil {
		return nil, err
	}
	byOwner := map[golem.UUID][]namedAccount{}
	for _, row := range accountRows {
		account, err := namedAccountOf(row)
		if err != nil {
			return nil, err
		}
		byOwner[account.ownerID] = append(byOwner[account.ownerID], account)
	}
	names := make(map[golem.UUID]AccountName, len(accountRows))
	for _, owned := range byOwner {
		for id, name := range accountNamesOf(owned, bankOfSession) {
			names[id] = name
		}
	}
	return names, nil
}

func AccountNames(ctx context.Context, caller *Caller[Principal]) (map[golem.UUID]AccountName, error) {
	return accountNamesWhere(ctx, caller.Accounts, caller.BankSessions, golem.All[Account](), golem.All[BankSession]())
}

func loadAccountNames(ctx context.Context, accountIDs []golem.UUID) (map[golem.UUID]AccountName, error) {
	if len(accountIDs) == 0 {
		return map[golem.UUID]AccountName{}, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	asked, err := system.Accounts.FindMany(ctx, Accounts.Where(Accounts.ID.In(accountIDs...)), Accounts.Select(Accounts.UserID))
	if err != nil {
		return nil, err
	}
	owners := make([]golem.UUID, 0, len(asked))
	for _, row := range asked {
		owner, ok := golem.Value(row, Accounts.UserID).Get()
		if !ok {
			return nil, errIncompleteRow
		}
		if !slices.Contains(owners, owner) {
			owners = append(owners, owner)
		}
	}
	return accountNamesOfOwners(ctx, system.Accounts, system.BankSessions, owners)
}

func loadAccountNameField(ctx context.Context, accountIDs []golem.UUID, field func(AccountName) string) (map[golem.UUID]string, error) {
	names, err := loadAccountNames(ctx, accountIDs)
	if err != nil {
		return nil, err
	}
	values := make(map[golem.UUID]string, len(accountIDs))
	for _, id := range accountIDs {
		values[id] = field(names[id])
	}
	return values, nil
}

func LoadAccountDisplayNames(ctx context.Context, accountIDs []golem.UUID, _ AccountFieldArgs) (map[golem.UUID]string, error) {
	return loadAccountNameField(ctx, accountIDs, func(name AccountName) string { return name.DisplayName })
}

func LoadAccountIBANTails(ctx context.Context, accountIDs []golem.UUID, _ AccountFieldArgs) (map[golem.UUID]string, error) {
	return loadAccountNameField(ctx, accountIDs, func(name AccountName) string { return name.IBANTail })
}
