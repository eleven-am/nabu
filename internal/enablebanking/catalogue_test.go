package enablebanking_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
)

var catalogueNow = time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

func TestBankCatalogueAsksForACountryOnceWhileItIsFresh(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"})
	catalogue := enablebanking.NewBankCatalogue(24 * time.Hour)

	first, err := catalogue.ASPSPs(context.Background(), client, "FR", catalogueNow)
	require.NoError(t, err)
	fake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"}, enablebanking.ASPSPEntry{Name: "Shine", Country: "FR"})
	second, err := catalogue.ASPSPs(context.Background(), client, "FR", catalogueNow.Add(23*time.Hour))
	require.NoError(t, err)

	assert.Equal(t, first, second)
	assert.Equal(t, 1, fake.Calls(ebfake.ListASPSPs), "a second search of the same country makes no second upstream call")
}

func TestBankCatalogueAsksAgainOnceACountryExpires(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"})
	catalogue := enablebanking.NewBankCatalogue(24 * time.Hour)
	_, err := catalogue.ASPSPs(context.Background(), client, "FR", catalogueNow)
	require.NoError(t, err)
	fake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"}, enablebanking.ASPSPEntry{Name: "Shine", Country: "FR"})

	listed, err := catalogue.ASPSPs(context.Background(), client, "FR", catalogueNow.Add(24*time.Hour))

	require.NoError(t, err)
	assert.Len(t, listed, 2)
	assert.Equal(t, 2, fake.Calls(ebfake.ListASPSPs))
}

func TestBankCatalogueKeepsEachCountryApart(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"})
	fake.SetASPSPs("DE", enablebanking.ASPSPEntry{Name: "N26", Country: "DE"})
	catalogue := enablebanking.NewBankCatalogue(24 * time.Hour)

	french, err := catalogue.ASPSPs(context.Background(), client, "FR", catalogueNow)
	require.NoError(t, err)
	german, err := catalogue.ASPSPs(context.Background(), client, "DE", catalogueNow)
	require.NoError(t, err)

	assert.Equal(t, "Qonto", french[0].Name)
	assert.Equal(t, "N26", german[0].Name)
	assert.Equal(t, 2, fake.Calls(ebfake.ListASPSPs))
}

func TestBankCatalogueRemembersNoFailure(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.Fail("/aspsps", ebfake.Fault{Status: http.StatusServiceUnavailable})
	catalogue := enablebanking.NewBankCatalogue(24 * time.Hour)

	_, err := catalogue.ASPSPs(context.Background(), client, "FR", catalogueNow)
	require.Error(t, err)
	fake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"})
	fake.ClearFault("/aspsps")

	listed, err := catalogue.ASPSPs(context.Background(), client, "FR", catalogueNow)

	require.NoError(t, err)
	assert.Len(t, listed, 1)
}

func TestBankCatalogueServesNewCredentialsTheirOwnList(t *testing.T) {
	sandbox, sandboxFake := newFakeClient(t)
	sandboxFake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Mock ASPSP", Country: "FR"})
	key := generateKey(t)
	productionFake := ebfake.New(t, "production-app", &key.PublicKey)
	productionFake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Qonto", Country: "FR"})
	production, err := enablebanking.NewClient(productionFake.Config(), "production-app", key)
	require.NoError(t, err)
	catalogue := enablebanking.NewBankCatalogue(24 * time.Hour)

	_, err = catalogue.ASPSPs(context.Background(), sandbox, "FR", catalogueNow)
	require.NoError(t, err)
	listed, err := catalogue.ASPSPs(context.Background(), production, "FR", catalogueNow.Add(time.Minute))

	require.NoError(t, err)
	assert.Equal(t, "Qonto", listed[0].Name)
	assert.Equal(t, 1, productionFake.Calls(ebfake.ListASPSPs))
}
