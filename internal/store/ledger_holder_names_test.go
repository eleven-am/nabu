package store_test

import (
	"reflect"
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
	"github.com/eleven-am/nabu/internal/store"
)

func namedAccount(bank, name string) ledger.Account {
	return ledger.Account{Bank: bank, Name: name}
}

func TestTheHolderNameIsTheNameAtTwoOrMoreBanks(t *testing.T) {
	cases := map[string]struct {
		accounts []ledger.Account
		want     []ledger.PersonName
	}{
		"revolut and boursorama with titles": {
			accounts: []ledger.Account{
				namedAccount("Revolut", "Leo Morel"),
				namedAccount("Revolut", "Leo Morel"),
				namedAccount("Boursorama Banque", "M MOREL LEO"),
				namedAccount("Boursorama Banque", "Carte Visa Ultim - MR LEO MOREL"),
			},
			want: []ledger.PersonName{{"leo", "morel"}},
		},
		"a single bank": {
			accounts: []ledger.Account{
				namedAccount("Boursorama Banque", "M MOREL LEO"),
				namedAccount("Boursorama Banque", "Carte Visa Ultim - MR LEO MOREL"),
			},
		},
		"product names": {
			accounts: []ledger.Account{
				namedAccount("Boursorama Banque", "Compte courant"),
				namedAccount("Boursorama Banque", "Compte courant"),
				namedAccount("Revolut", "Current account"),
			},
		},
		"product names at two banks": {
			accounts: []ledger.Account{
				namedAccount("Boursorama Banque", "Compte courant"),
				namedAccount("Revolut", "Compte courant"),
				namedAccount("Boursorama Banque", "LIVRET A"),
				namedAccount("Revolut", "Livret A"),
			},
		},
		"one-word names": {
			accounts: []ledger.Account{
				namedAccount("Revolut", "Morel"),
				namedAccount("Boursorama Banque", "MOREL"),
				namedAccount("American Express", "Visa"),
				namedAccount("Revolut", "Visa"),
			},
		},
		"only titles": {
			accounts: []ledger.Account{
				namedAccount("Revolut", "MR"),
				namedAccount("Boursorama Banque", "M."),
			},
		},
	}
	for name, tc := range cases {
		if got := store.HolderNamesOf(tc.accounts); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: holder names = %v, want %v", name, got, tc.want)
		}
	}
}
