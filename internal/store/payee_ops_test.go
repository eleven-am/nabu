package store_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/descriptorapi"
	"github.com/eleven-am/nabu/internal/logodev"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestDescriptorNameSurvivesARestartWithoutAnotherLookup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nabu.db")
	descriptor := newFakeDescriptor(t, map[string]descriptorapi.Merchant{
		"PROCESSOR *STATEMENT": {ID: "provider-merchant", Name: "Example Merchant", Website: "https://example.com"},
	})
	var owner storetest.TestUser
	t.Run("first process", func(t *testing.T) {
		f := newPayeeFixture(t, descriptor, storetest.WithDatabasePath(path))
		owner = f.addOwner(t)
		f.configureDescriptorKey(t)
		f.addNamedMerchants(t, owner, namedMerchant{key: "statement", name: "", description: "CARTE 01/12/26 PROCESSOR *STATEMENT"})
		f.identify(t, owner)
		if name := f.payeeNames(t, owner)["CARTE 01/12/26 PROCESSOR *STATEMENT"]; name != "Example Merchant" {
			t.Fatalf("payee name %q, want the DescriptorAPI merchant", name)
		}
	})
	lookups := descriptor.lookupCount()
	f := newPayeeFixture(t, descriptor, storetest.WithDatabasePath(path))
	f.identify(t, owner)
	if name := f.payeeNames(t, owner)["CARTE 01/12/26 PROCESSOR *STATEMENT"]; name != "Example Merchant" {
		t.Fatalf("payee name after restart %q, want the saved DescriptorAPI merchant", name)
	}
	if descriptor.lookupCount() != lookups {
		t.Fatalf("DescriptorAPI was asked again after a restart: %d lookups, want %d", descriptor.lookupCount(), lookups)
	}
}

func TestPeopleAreNeverSentToDescriptorAPIOrLogoSearch(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureKeys(t)
	f.fake.autoMatch = true
	f.addNamedMerchants(t, owner,
		namedMerchant{key: "clementmorel", name: "Clement Morel", description: "VIR SEPA CLEMENT MOREL | Loyer"},
		namedMerchant{key: "leomorel", name: "Leo Morel", description: "VIR SEPA LEO MOREL"},
		namedMerchant{key: "hugomorel", name: "HUGO MOREL", description: "Remboursement"},
	)
	f.identify(t, owner)
	if descriptor.lookupCount() != 0 {
		t.Errorf("people were sent to DescriptorAPI: %v", descriptor.lookedUp())
	}
	if searches := f.fake.searchedFor(); len(searches) != 0 {
		t.Errorf("people were searched on logo.dev: %v", searches)
	}
	names := f.payeeNames(t, owner)
	want := map[string]string{"VIR SEPA CLEMENT MOREL | Loyer": "Clement Morel", "VIR SEPA LEO MOREL": "Leo Morel", "Remboursement": "Hugo Morel"}
	for description, name := range want {
		if names[description] != name {
			t.Errorf("payee name of %q is %q, want the cleaned counterparty %q", description, names[description], name)
		}
	}
}

func TestRecurringSeriesNameComesFromThePayeeIdentity(t *testing.T) {
	descriptor := newFakeDescriptor(t, map[string]descriptorapi.Merchant{
		"PAYPAL *NETFLIXCOM": {ID: "provider-netflix", Name: "Netflix", Website: "https://netflix.com"},
	})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "netflixcom", description: "CARTE 01/12/26 PAYPAL *NETFLIXCOM"})
	seriesID := f.seriesWithMerchant(t, owner, "netflixcom")
	f.identify(t, owner)
	if names := loadSeriesNames(t, seriesID); names[seriesID] != "Netflix" {
		t.Fatalf("series name %q, want the DescriptorAPI name over the bank text", names[seriesID])
	}
}

func TestDescriptorLookupSendsOneDescriptorPerBusinessWithItsAccountCountry(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{key: "statement", description: "CARTE 01/12/26 PROCESSOR *STATEMENT"},
		namedMerchant{key: "statement", description: "CARTE 01/12/26 PROCESSOR *STATEMENT"},
		namedMerchant{key: "localservice", description: "CARTE 14/03/26 LOCAL SERVICE CB*1234 | Réf : 9864217"},
		namedMerchant{key: "janeexample", name: "Jane Example", description: "VIR SEPA JANE EXAMPLE | Private reference"},
	)
	f.identify(t, owner)
	lookups := descriptor.lookedUp()
	if len(lookups) != 2 || lookups[0] != (descriptorapi.Lookup{Descriptor: "LOCAL SERVICE", Country: "FR"}) || lookups[1] != (descriptorapi.Lookup{Descriptor: "PROCESSOR *STATEMENT", Country: "FR"}) {
		t.Fatalf("lookups = %+v, want one per business payee with its account's country", lookups)
	}
}

func TestRejectedDescriptorResultsAreRetriedAfterNinetyDaysAndAcceptedOnesNever(t *testing.T) {
	descriptor := newFakeDescriptor(t, map[string]descriptorapi.Merchant{
		"PROCESSOR *STATEMENT": {ID: "provider-merchant", Name: "Example Merchant"},
	})
	descriptor.answer("PROCESSOR *GUESSED", descriptorapi.Result{Merchant: &descriptorapi.Merchant{Name: "Somebody Else"}, Kind: "purchase", Confidence: .85})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{key: "statement", description: "CARTE 01/12/26 PROCESSOR *STATEMENT"},
		namedMerchant{key: "guessed", description: "CARTE 01/12/26 PROCESSOR *GUESSED"},
	)
	start := f.env.Clock.Now()
	f.identify(t, owner)

	accepted, _ := f.identityOf(t, owner, "statement")
	if accepted.name != "Example Merchant" || accepted.nameSource != store.PayeeNamedByDescriptor || !accepted.descriptorCheckedAt.Valid {
		t.Fatalf("accepted identity = %+v", accepted)
	}
	rejected, _ := f.identityOf(t, owner, "guessed")
	if rejected.name != "Guessed" || rejected.nameSource != store.PayeeNamedByBank || !rejected.descriptorCheckedAt.Value.Equal(start) {
		t.Fatalf("rejected identity = %+v, want the bank name checked at %s", rejected, start)
	}

	f.env.Clock.Advance(90*24*time.Hour - time.Second)
	f.identify(t, owner)
	if descriptor.lookupCount() != 2 {
		t.Fatalf("%d lookups before ninety days passed, want 2", descriptor.lookupCount())
	}
	f.env.Clock.Advance(time.Second)
	f.identify(t, owner)
	if lookups := descriptor.lookedUp(); len(lookups) != 3 || lookups[2].Descriptor != "PROCESSOR *GUESSED" {
		t.Fatalf("lookups after ninety days = %+v, want only the rejected payee again", lookups)
	}
}

func TestExhaustedDescriptorQuotaMarksNothingAndTheNextRunProceeds(t *testing.T) {
	for _, tc := range []struct {
		name      string
		remaining int
		status    int
	}{
		{"usage reports no remaining lookups", 0, 0},
		{"the batch is refused for payment", 500, http.StatusPaymentRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			descriptor := newFakeDescriptor(t, map[string]descriptorapi.Merchant{
				"PROCESSOR *STATEMENT": {ID: "provider-merchant", Name: "Example Merchant"},
			})
			f := newPayeeFixture(t, descriptor)
			owner := f.addOwner(t)
			f.configureDescriptorKey(t)
			f.addNamedMerchants(t, owner, namedMerchant{key: "statement", description: "CARTE 01/12/26 PROCESSOR *STATEMENT"})
			descriptor.setQuota(tc.remaining, tc.status)

			f.identify(t, owner)
			if identity, _ := f.identityOf(t, owner, "statement"); identity.descriptorCheckedAt.Valid || identity.nameSource != store.PayeeNamedByBank {
				t.Fatalf("identity after an exhausted quota = %+v, want it unchecked", identity)
			}
			if pending := f.pendingIdentifications(t); pending != 0 {
				t.Fatalf("%d identifications re-enqueued while the quota is exhausted, want none", pending)
			}

			descriptor.setQuota(500, 0)
			f.identify(t, owner)
			if identity, _ := f.identityOf(t, owner, "statement"); identity.name != "Example Merchant" {
				t.Fatalf("identity after the quota returned = %+v, want the DescriptorAPI name", identity)
			}
		})
	}
}

func TestRejectedDescriptorKeyFailsTerminallyWithoutStoppingLogoSearch(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureKeys(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.addMerchants(t, owner, "netflix")
	descriptor.setQuota(500, http.StatusForbidden)

	err := f.runLookup(owner)
	if err == nil || queue.Classify(err).Resolution != queue.ResolutionFailed {
		t.Fatalf("error = %v, want a terminal failure for the rejected key", err)
	}
	if identity, _ := f.identityOf(t, owner, "netflix"); identity.domain != "netflix.com" || identity.descriptorCheckedAt.Valid {
		t.Fatalf("identity = %+v, want the logo found and the description unchecked", identity)
	}
}

func TestWebsiteOverrideWinsOverDescriptorAndSearchDomainsAndSurvivesReidentification(t *testing.T) {
	descriptor := newFakeDescriptor(t, map[string]descriptorapi.Merchant{
		"PROCESSOR *STATEMENT": {ID: "provider-merchant", Name: "Example Merchant", Website: "https://example.com"},
	})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureKeys(t)
	f.fake.autoMatch = true
	f.addNamedMerchants(t, owner,
		namedMerchant{key: "statement", description: "CARTE 01/12/26 PROCESSOR *STATEMENT"},
		namedMerchant{key: "netflix", name: "Netflix"},
	)
	if err := f.setWebsite(t, owner, "statement", golem.InputValueOf("mine.example")); err != nil {
		t.Fatalf("set website: %v", err)
	}
	if err := f.setWebsite(t, owner, "netflix", golem.InputValueOf("other.example")); err != nil {
		t.Fatalf("set website: %v", err)
	}
	f.identify(t, owner)
	f.env.Clock.Advance(100 * 24 * time.Hour)
	f.identify(t, owner)

	statement, _ := f.identityOf(t, owner, "statement")
	if statement.name != "Example Merchant" || statement.domain != "mine.example" || statement.domainSource != store.PayeeDomainUser {
		t.Fatalf("statement identity = %+v, want the DescriptorAPI name with the user's website", statement)
	}
	netflix, _ := f.identityOf(t, owner, "netflix")
	if netflix.domain != "other.example" || netflix.domainSource != store.PayeeDomainUser {
		t.Fatalf("netflix identity = %+v, want the user's website", netflix)
	}
	if searches := f.fake.searchedFor(); len(searches) != 0 {
		t.Fatalf("searched for %v despite the user's websites", searches)
	}
}

func TestDescriptorNameIsNeverReplacedByLaterBankText(t *testing.T) {
	descriptor := newFakeDescriptor(t, map[string]descriptorapi.Merchant{
		"PROCESSOR *STATEMENT": {ID: "provider-merchant", Name: "Example Merchant"},
	})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "statement", description: "CARTE 01/12/26 PROCESSOR *STATEMENT"}, namedMerchant{key: "cornershop", name: "Corner-Shop"})
	f.identify(t, owner)
	if identity, _ := f.identityOf(t, owner, "cornershop"); identity.name != "Corner-Shop" || identity.nameSource != store.PayeeNamedByBank {
		t.Fatalf("bank identity = %+v", identity)
	}

	f.configureDescriptorKey(t)
	f.identify(t, owner)
	f.addNamedMerchants(t, owner, namedMerchant{key: "statement", description: "CARTE 01/12/26 PROCESSOR *STATEMENT", bookedOn: "2026-12-02"}, namedMerchant{key: "cornershop", name: "Corner Shop", bookedOn: "2026-12-02"})
	f.identify(t, owner)

	if identity, _ := f.identityOf(t, owner, "statement"); identity.name != "Example Merchant" {
		t.Fatalf("descriptor identity after new bank text = %+v, want the DescriptorAPI name kept", identity)
	}
	if identity, _ := f.identityOf(t, owner, "cornershop"); identity.name != "Corner Shop" {
		t.Fatalf("bank identity after new bank text = %+v, want the newer bank name", identity)
	}
}

func TestIdentificationReenqueuesItselfOnlyWhileWorkRemains(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.autoMatch = true
	keys := make([]string, 21)
	for i := range keys {
		keys[i] = fmt.Sprintf("shop%c%c", 'a'+i/26, 'a'+i%26)
	}
	f.addMerchants(t, f.alice, keys...)

	f.identify(t, f.alice)
	if searches, _ := f.fake.callCounts(); searches != 20 {
		t.Fatalf("first run searched %d payees, want a bounded 20", searches)
	}
	if pending := f.pendingIdentifications(t); pending != 1 {
		t.Fatalf("%d follow-up identifications queued, want 1", pending)
	}
	f.env.StartWorker(t)
	awaitLogoCondition(t, "the follow-up finishing every payee", func() bool {
		return f.imageCount(t) == int64(len(keys)) && f.pendingIdentifications(t) == 0
	})
	if searches, _ := f.fake.callCounts(); searches != len(keys) {
		t.Fatalf("searched %d times, want each payee once", searches)
	}
	f.identify(t, f.alice)
	if pending := f.pendingIdentifications(t); pending != 0 {
		t.Fatalf("%d identifications queued with no work left, want none", pending)
	}
}

func TestDescriptorSettingsAreForAdministratorsAndReportRemainingLookups(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	f := newPayeeFixture(t, descriptor)
	f.admin = f.env.AddUser(t, "root", store.RoleAdmin)
	member := f.env.Caller(t, f.addOwner(t), store.ScopeReadWrite)
	ctx := context.Background()
	adminRead := f.env.Caller(t, f.admin, store.ScopeRead)
	adminWrite := f.env.Caller(t, f.admin, store.ScopeReadWrite)
	view := func(caller *store.Caller[store.Principal]) (store.DescriptorSettingsView, error) {
		return store.Query(ctx, caller, store.ViewDescriptorSettings, store.DescriptorSettingsArgs{})
	}
	set := func(caller *store.Caller[store.Principal], key golem.InputValue[string]) (store.DescriptorSettingsView, error) {
		return store.Mutate(ctx, caller, store.UpdateDescriptorSettings, store.UpdateDescriptorSettingsArgs{APIKey: key})
	}

	if _, err := view(member); err == nil || logoRefusalOf(t, err).Code != golem.CodeForbidden {
		t.Errorf("member view error = %v, want forbidden", err)
	}
	if _, err := set(member, golem.InputValueOf(descriptorAPIKey)); err == nil || logoRefusalOf(t, err).Code != golem.CodeForbidden {
		t.Errorf("member update error = %v, want forbidden", err)
	}
	if current, err := view(adminRead); err != nil || current.Configured || current.RemainingLookups != nil {
		t.Fatalf("fresh settings = %+v, %v; want unconfigured", current, err)
	}
	for name, key := range map[string]golem.InputValue[string]{"blank": golem.InputValueOf(" "), "omitted": {}} {
		if _, err := set(adminWrite, key); err == nil || string(logoRefusalOf(t, err).Reason) != "INVALID_API_KEY" {
			t.Errorf("%s key: error = %v, want INVALID_API_KEY", name, err)
		}
	}

	descriptor.setQuota(321, 0)
	updated, err := set(adminWrite, golem.InputValueOf(" "+descriptorAPIKey+" "))
	if err != nil || !updated.Configured || updated.RemainingLookups == nil || *updated.RemainingLookups != 321 {
		t.Fatalf("set key = %+v, %v; want configured with 321 remaining lookups", updated, err)
	}
	stored, _, err := f.env.System.DescriptorSettingses.FindFirst(ctx, store.DescriptorSettingses.Select(store.DescriptorSettingses.SealedAPIKey))
	if err != nil {
		t.Fatalf("read stored key: %v", err)
	}
	if sealed, _ := golem.Value(stored, store.DescriptorSettingses.SealedAPIKey).Get(); len(sealed) == 0 || bytes.Contains(sealed, []byte(descriptorAPIKey)) {
		t.Fatalf("stored key is not sealed: %q", sealed)
	}

	if _, err := set(adminWrite, golem.InputValueOf("sk_wrong_key")); err != nil {
		t.Fatalf("replace key: %v", err)
	}
	if current, err := view(adminRead); err != nil || !current.Configured || current.RemainingLookups != nil {
		t.Fatalf("settings with a rejected key = %+v, %v; want configured with unavailable remaining lookups", current, err)
	}

	if removed, err := set(adminWrite, golem.NullInputValue[string]()); err != nil || removed.Configured {
		t.Fatalf("remove key = %+v, %v", removed, err)
	}
}

func TestPossiblyChargedDescriptorFailureIsNotPostedAgain(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "statement", description: "CARTE 01/12/26 PROCESSOR *STATEMENT"})
	descriptor.setQuota(500, http.StatusBadGateway)

	err := f.runLookup(owner)
	if err == nil || queue.Classify(err).Resolution != queue.ResolutionRetry {
		t.Fatalf("error = %v, want a retryable failure", err)
	}
	identity, _ := f.identityOf(t, owner, "statement")
	if !identity.descriptorCheckedAt.Valid || identity.nameSource != store.PayeeNamedByBank {
		t.Fatalf("identity after a possibly charged failure = %+v, want it checked like a no-match", identity)
	}

	descriptor.setQuota(500, 0)
	f.identify(t, owner)
	if descriptor.lookupCount() != 1 {
		t.Fatalf("DescriptorAPI received %d lookups, want the possibly charged one not posted again", descriptor.lookupCount())
	}
}

func TestRejectedDescriptorKeyDoesNotStopLogoSearchFromContinuing(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureKeys(t)
	f.fake.autoMatch = true
	keys := make([]string, 21)
	for i := range keys {
		keys[i] = fmt.Sprintf("shop%c%c", 'a'+i/26, 'a'+i%26)
	}
	f.addMerchants(t, owner, keys...)
	descriptor.setQuota(500, http.StatusForbidden)

	if err := f.runLookup(owner); err != nil {
		t.Fatalf("run with a rejected DescriptorAPI key and logo work left = %v, want the follow-up to carry on", err)
	}
	if searches, _ := f.fake.callCounts(); searches != 20 {
		t.Fatalf("searched %d payees, want a bounded 20", searches)
	}
	if pending := f.pendingIdentifications(t); pending != 1 {
		t.Fatalf("%d follow-ups queued, want 1 for the remaining logo work", pending)
	}
}

func TestRejectedLogoKeyDoesNotStopDescriptorFromContinuing(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureKeys(t)
	f.fake.setFaults(http.StatusUnauthorized, 0)
	keys := make([]string, 101)
	for i := range keys {
		keys[i] = fmt.Sprintf("shop%c%c", 'a'+i/26, 'a'+i%26)
	}
	f.addMerchants(t, owner, keys...)

	if err := f.runLookup(owner); err != nil {
		t.Fatalf("run with a rejected logo.dev key and DescriptorAPI work left = %v, want the follow-up to carry on", err)
	}
	if sizes := descriptor.batchSizes(); !slices.Equal(sizes, []int{20, 20, 20, 20, 20}) {
		t.Fatalf("DescriptorAPI requests carried %v payees, want five requests of 20", sizes)
	}
	if pending := f.pendingIdentifications(t); pending != 1 {
		t.Fatalf("%d follow-ups queued, want 1 for the remaining DescriptorAPI work", pending)
	}
}

func TestFailingLogoSearchLeavesTheRetryToTheQueueBackoffInsteadOfAFollowUp(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		resolution queue.Resolution
	}{
		{"unauthorized key", http.StatusUnauthorized, queue.ResolutionFailed},
		{"forbidden key", http.StatusForbidden, queue.ResolutionFailed},
		{"rate limited", http.StatusTooManyRequests, queue.ResolutionRetry},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLogoFixture(t)
			f.configureKey(t)
			f.fake.setFaults(tc.status, 0)
			keys := make([]string, 21)
			for i := range keys {
				keys[i] = fmt.Sprintf("shop%c%c", 'a'+i/26, 'a'+i%26)
			}
			f.addMerchants(t, f.alice, keys...)

			err := f.runLookup(f.alice)
			if err == nil || queue.Classify(err).Resolution != tc.resolution {
				t.Fatalf("error = %v, want resolution %v", err, tc.resolution)
			}
			if pending := f.pendingIdentifications(t); pending != 0 {
				t.Fatalf("%d immediate follow-ups queued after logo.dev failed, want none", pending)
			}
		})
	}
}

const descriptorClientTimeout = 200 * time.Millisecond

func TestSlowDescriptorAnswerWithinTheClientTimeoutIsSaved(t *testing.T) {
	descriptor := newFakeDescriptor(t, map[string]descriptorapi.Merchant{
		"PROCESSOR *STATEMENT": {ID: "provider-merchant", Name: "Example Merchant"},
	})
	descriptor.config.Timeout = descriptorClientTimeout
	descriptor.answerSlowly(100 * time.Millisecond)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "statement", description: "CARTE 01/12/26 PROCESSOR *STATEMENT"})

	f.identify(t, owner)
	if name := f.payeeNames(t, owner)["CARTE 01/12/26 PROCESSOR *STATEMENT"]; name != "Example Merchant" {
		t.Fatalf("payee name %q after a slow answer, want the DescriptorAPI name", name)
	}
}

func TestDescriptorRequestThatTimesOutIsTreatedAsPossiblyCharged(t *testing.T) {
	descriptor := newFakeDescriptor(t, map[string]descriptorapi.Merchant{
		"PROCESSOR *STATEMENT": {ID: "provider-merchant", Name: "Example Merchant"},
	})
	descriptor.config.Timeout = 50 * time.Millisecond
	descriptor.answerSlowly(300 * time.Millisecond)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "statement", description: "CARTE 01/12/26 PROCESSOR *STATEMENT"})

	err := f.runLookup(owner)
	if err == nil || queue.Classify(err).Resolution != queue.ResolutionRetry {
		t.Fatalf("error = %v, want a retryable timeout", err)
	}
	if identity, _ := f.identityOf(t, owner, "statement"); !identity.descriptorCheckedAt.Valid || identity.nameSource != store.PayeeNamedByBank {
		t.Fatalf("identity after a timeout = %+v, want it checked like a no-match", identity)
	}
}

func TestEachDescriptorRequestIsSavedBeforeTheNextOne(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	keys := make([]string, 45)
	for i := range keys {
		keys[i] = fmt.Sprintf("shop%c%c", 'a'+i/26, 'a'+i%26)
		descriptor.answer(strings.ToUpper(keys[i]), verifiedResult(descriptorapi.Merchant{ID: "m-" + keys[i], Name: "Shop " + keys[i]}))
	}
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addMerchants(t, owner, keys...)
	descriptor.failBatchWith(2, http.StatusBadGateway)

	if err := f.runLookup(owner); err == nil {
		t.Fatal("the failed second request was not reported")
	}
	if sizes := descriptor.batchSizes(); !slices.Equal(sizes, []int{20, 20}) {
		t.Fatalf("requests carried %v payees, want 20 then the failing 20", sizes)
	}
	if identity, _ := f.identityOf(t, owner, keys[19]); identity.name != "Shop "+keys[19] || identity.nameSource != store.PayeeNamedByDescriptor {
		t.Fatalf("identity answered by the first request = %+v, want its name saved", identity)
	}
	if identity, _ := f.identityOf(t, owner, keys[20]); identity.nameSource != store.PayeeNamedByBank || !identity.descriptorCheckedAt.Valid {
		t.Fatalf("identity of the failed request = %+v, want it marked possibly charged", identity)
	}

	descriptor.failBatchWith(0, 0)
	f.identify(t, owner)
	if sizes := descriptor.batchSizes(); !slices.Equal(sizes, []int{20, 20, 5}) {
		t.Fatalf("requests carried %v payees, want only the 5 unasked payees next", sizes)
	}
}

func TestEveryDescriptorAnswerIsStoredOnTheIdentity(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	descriptor.answer("PAYPAL *PMNTSBVEATS", descriptorapi.Result{Normalized: "PMNTSBVEATS", Processor: "PayPal", Kind: "purchase", Confidence: .85,
		Merchant: &descriptorapi.Merchant{Name: "Uber Eats", Website: "https://www.ubereats.com"}})
	descriptor.answer("PROCESSOR *NOBODY", descriptorapi.Result{Normalized: "NOBODY", Kind: "purchase", Confidence: 0})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{key: "pmntsbveats", description: "CARTE 01/12/26 PAYPAL *PMNTSBVEATS"},
		namedMerchant{key: "nobody", description: "CARTE 01/12/26 PROCESSOR *NOBODY"},
	)
	f.identify(t, owner)

	uber := f.descriptorAnswerOf(t, owner, "pmntsbveats")
	want := storedAnswer{
		name: golem.Null[string]{Value: "Uber Eats", Valid: true}, website: golem.Null[string]{Value: "https://www.ubereats.com", Valid: true},
		normalized: golem.Null[string]{Value: "PMNTSBVEATS", Valid: true}, kind: golem.Null[string]{Value: "purchase", Valid: true},
		confidence: golem.Null[int32]{Value: 8500, Valid: true}, verified: golem.Null[bool]{Value: false, Valid: true},
	}
	if uber != want {
		t.Fatalf("stored answer = %+v, want %+v", uber, want)
	}
	if identity, _ := f.identityOf(t, owner, "pmntsbveats"); identity.nameSource != store.PayeeNamedByBank || identity.domain != "" {
		t.Fatalf("identity = %+v, want the Uber Eats answer stored but rejected: nothing in the descriptor names Uber Eats", identity)
	}
	nobody := f.descriptorAnswerOf(t, owner, "nobody")
	if nobody.name.Valid || nobody.normalized.Value != "NOBODY" || nobody.kind.Value != "purchase" || !nobody.confidence.Valid || nobody.confidence.Value != 0 {
		t.Fatalf("stored answer without a merchant = %+v, want normalized, kind and confidence kept", nobody)
	}
}

func TestSavingAProviderKeyIdentifiesEveryUser(t *testing.T) {
	for _, tc := range []struct {
		name string
		save func(*store.Caller[store.Principal], golem.InputValue[string]) error
	}{
		{"DescriptorAPI key", func(caller *store.Caller[store.Principal], key golem.InputValue[string]) error {
			_, err := store.Mutate(context.Background(), caller, store.UpdateDescriptorSettings, store.UpdateDescriptorSettingsArgs{APIKey: key})
			return err
		}},
		{"logo.dev key", func(caller *store.Caller[store.Principal], key golem.InputValue[string]) error {
			_, err := store.Mutate(context.Background(), caller, store.UpdateLogoSettings, store.UpdateLogoSettingsArgs{APIKey: key})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLogoFixture(t)
			admin := f.env.Caller(t, f.admin, store.ScopeReadWrite)
			if err := tc.save(admin, golem.NullInputValue[string]()); err != nil {
				t.Fatalf("remove key: %v", err)
			}
			if pending := f.pendingIdentifications(t); pending != 0 {
				t.Fatalf("%d identifications queued after removing a key, want none", pending)
			}
			if err := tc.save(admin, golem.InputValueOf("sk_saved_key")); err != nil {
				t.Fatalf("save key: %v", err)
			}
			if pending := f.pendingIdentifications(t); pending != 2 {
				t.Fatalf("%d identifications queued after saving a key, want one per user", pending)
			}
		})
	}
}

func TestBankNamesAreRecordedUnderTheEventPayeeKey(t *testing.T) {
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "servicenavigo2209524", name: "SERVICE NAVIGO 2209524", description: "CARTE 01/12/26 SERVICE NAVIGO 2209524"})

	f.identify(t, owner)

	identity, found := f.identityOf(t, owner, "servicenavigo")
	if !found || identity.name != "Service Navigo" {
		t.Fatalf("identity under the event payee key = %+v (found %t), want the cleaned name Service Navigo", identity, found)
	}
	if _, old := f.identityOf(t, owner, "servicenavigo2209524"); old {
		t.Fatal("an identity was recorded under the old merchant key")
	}
}
