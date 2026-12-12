package enablebanking_test

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
)

func browserRequest() http.Header {
	header := http.Header{}
	header.Set("User-Agent", "Mozilla/5.0 Test")
	header.Set("Accept", "application/json")
	header.Set("Accept-Encoding", "gzip, br")
	header.Set("Accept-Language", "fr-FR,fr;q=0.9")
	header.Set("Referer", "https://nabu.test:8443/accounts/acc-1?tab=lines#recent")
	header.Set("Cookie", "session=secret")
	return header
}

func TestCapturePSUHeadersTakesOnlyTheHeadersEnableBankingDefines(t *testing.T) {
	captured := enablebanking.CapturePSUHeaders(netip.MustParseAddr("1.1.1.1"), browserRequest())

	assert.Equal(t, enablebanking.PSUHeaders{
		"Psu-Ip-Address":      "1.1.1.1",
		"Psu-User-Agent":      "Mozilla/5.0 Test",
		"Psu-Accept":          "application/json",
		"Psu-Accept-Encoding": "gzip, br",
		"Psu-Accept-Language": "fr-FR,fr;q=0.9",
		"Psu-Referer":         "https://nabu.test:8443",
	}, captured)
}

func TestCapturePSUHeadersSendsNoRefererWithoutAnOrigin(t *testing.T) {
	header := browserRequest()
	header.Set("Referer", "/accounts/acc-1")

	captured := enablebanking.CapturePSUHeaders(netip.MustParseAddr("1.1.1.1"), header)

	assert.NotContains(t, captured, "Psu-Referer")
}

func TestCapturePSUHeadersCapturesNothingFromAnAddressThatIsNotPublic(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "10.0.0.2", "172.16.4.1", "192.168.1.4", "169.254.1.1", "::1", "fe80::1", "fd00::1",
		"100.64.0.1", "100.127.255.254", "0.1.2.3", "192.0.0.9", "198.18.0.1", "240.0.0.1",
		"fc00::1", "fec0::1", "64:ff9b:1::a00:1", "::ffff:10.0.0.2", "::ffff:100.64.0.1",
		"64:ff9b::a00:1", "2002:a00:1::1", "192.0.2.1", "198.51.100.1", "203.0.113.7", "2001:db8::1", "2001:1::1", "5f00::1"} {
		captured := enablebanking.CapturePSUHeaders(netip.MustParseAddr(address), browserRequest())

		assert.Empty(t, captured, "a request from %s is no evidence the user is present", address)
	}
	assert.Empty(t, enablebanking.CapturePSUHeaders(netip.Addr{}, browserRequest()), "an unknown address is no evidence the user is present")
}

func TestCapturePSUHeadersDropsAnOversizedValueRatherThanCuttingIt(t *testing.T) {
	header := browserRequest()
	header.Set("User-Agent", strings.Repeat("x", 513))

	captured := enablebanking.CapturePSUHeaders(netip.MustParseAddr("1.1.1.1"), header)

	assert.NotContains(t, captured, "Psu-User-Agent")
	assert.Equal(t, "1.1.1.1", captured["Psu-Ip-Address"])
}

func TestPSUHeadersRedactEveryCapturedValue(t *testing.T) {
	headers := enablebanking.PSUHeaders{"Psu-Ip-Address": "1.1.1.1", "Psu-User-Agent": "Mozilla/5.0 Test"}

	redacted := headers.Redact(`{"error":"ACCESS_DENIED","detail":"1.1.1.1 sent Mozilla/5.0 Test twice: 1.1.1.1"}`)

	assert.NotContains(t, redacted, "1.1.1.1")
	assert.NotContains(t, redacted, "Mozilla/5.0 Test")
	assert.Contains(t, redacted, "ACCESS_DENIED")
}

func TestPSUHeadersCoverABankOnlyWhenEveryRequiredHeaderIsHeld(t *testing.T) {
	captured := enablebanking.CapturePSUHeaders(netip.MustParseAddr("1.1.1.1"), browserRequest())

	assert.True(t, captured.Covers([]string{"Psu-Ip-Address", "Psu-Accept-language"}))
	assert.False(t, captured.Covers([]string{"Psu-Ip-Address", "Psu-Geo-Location"}), "a bank needing a header nabu lacks must get none")
	assert.False(t, enablebanking.PSUHeaders{}.Covers(nil), "no captured header is never a present user")
	assert.False(t, enablebanking.PSUHeaders{}.Captured())
}

func TestAClientWithPSUHeadersSendsThemAndTheOriginalSendsNone(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetBalances("acc1")
	headers := enablebanking.PSUHeaders{"Psu-Ip-Address": "1.1.1.1", "Psu-User-Agent": "Mozilla/5.0 Test"}

	_, err := client.WithPSUHeaders(headers).GetBalances(context.Background(), "acc1")
	require.NoError(t, err)
	_, err = client.GetBalances(context.Background(), "acc1")
	require.NoError(t, err)

	requests := fake.Requests(ebfake.GetBalances)
	require.Len(t, requests, 2)
	assert.Equal(t, "1.1.1.1", requests[0].Header.Get("Psu-Ip-Address"))
	assert.Equal(t, "Mozilla/5.0 Test", requests[0].Header.Get("Psu-User-Agent"))
	assert.Empty(t, requests[1].Header.Get("Psu-Ip-Address"))
	assert.Empty(t, requests[1].Header.Get("Psu-User-Agent"))
}

func TestPSURequirementsAreLearnedFromTheBankListAndRefreshedWhenStale(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Bank", Country: "FR", RequiredPSUHeaders: []string{"Psu-Ip-Address"}})
	requirements := enablebanking.NewPSURequirements(time.Hour)
	bank := enablebanking.ASPSP{Name: "Bank", Country: "FR"}
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

	headers, known, err := requirements.Of(context.Background(), client, bank, now)
	require.NoError(t, err)
	assert.True(t, known)
	assert.Equal(t, []string{"Psu-Ip-Address"}, headers)

	fake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Bank", Country: "FR", RequiredPSUHeaders: []string{"Psu-Ip-Address", "Psu-User-Agent"}})
	headers, _, err = requirements.Of(context.Background(), client, bank, now.Add(59*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, []string{"Psu-Ip-Address"}, headers, "a fresh answer is served from memory")
	assert.Equal(t, 1, fake.Calls(ebfake.ListASPSPs))

	headers, _, err = requirements.Of(context.Background(), client, bank, now.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, []string{"Psu-Ip-Address", "Psu-User-Agent"}, headers)
	assert.Equal(t, 2, fake.Calls(ebfake.ListASPSPs))
}

func TestPSURequirementsOfABankMissingFromTheListAreUnknown(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Other", Country: "FR"})

	requirements := enablebanking.NewPSURequirements(time.Hour)
	bank := enablebanking.ASPSP{Name: "Bank", Country: "FR"}
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

	_, known, err := requirements.Of(context.Background(), client, bank, now)
	require.NoError(t, err)
	assert.False(t, known)

	_, known, err = requirements.Of(context.Background(), client, bank, now.Add(4*time.Minute))
	require.NoError(t, err)
	assert.False(t, known)
	assert.Equal(t, 1, fake.Calls(ebfake.ListASPSPs), "a bank missing from the list is remembered as unlisted for a while")

	_, _, err = requirements.Of(context.Background(), client, bank, now.Add(6*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, 2, fake.Calls(ebfake.ListASPSPs), "the remembered absence expires")
}

func TestPSURequirementsServeTheLastKnownAnswerWhileTheBankListFailsAndRememberTheFailure(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Bank", Country: "FR", RequiredPSUHeaders: []string{"Psu-Ip-Address"}})
	requirements := enablebanking.NewPSURequirements(time.Hour)
	bank := enablebanking.ASPSP{Name: "Bank", Country: "FR"}
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	_, _, err := requirements.Of(context.Background(), client, bank, now)
	require.NoError(t, err)

	fake.Fail("/aspsps", ebfake.Fault{Status: http.StatusServiceUnavailable})
	headers, known, err := requirements.Of(context.Background(), client, bank, now.Add(2*time.Hour))
	require.NoError(t, err)
	assert.True(t, known)
	assert.Equal(t, []string{"Psu-Ip-Address"}, headers, "a failed refresh serves the last answer")

	fake.ClearFault("/aspsps")
	_, _, err = requirements.Of(context.Background(), client, bank, now.Add(2*time.Hour+4*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, 2, fake.Calls(ebfake.ListASPSPs), "a recent failure is remembered rather than retried at once")

	_, _, err = requirements.Of(context.Background(), client, bank, now.Add(2*time.Hour+6*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, 3, fake.Calls(ebfake.ListASPSPs), "a remembered failure expires")
}

func TestPSURequirementsOfANeverLearnedBankFailWhileTheBankListFails(t *testing.T) {
	client, fake := newFakeClient(t)
	fake.Fail("/aspsps", ebfake.Fault{Status: http.StatusServiceUnavailable})
	requirements := enablebanking.NewPSURequirements(time.Hour)
	bank := enablebanking.ASPSP{Name: "Bank", Country: "FR"}
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

	_, known, err := requirements.Of(context.Background(), client, bank, now)
	require.Error(t, err)
	assert.False(t, known)

	fake.ClearFault("/aspsps")
	_, known, err = requirements.Of(context.Background(), client, bank, now.Add(time.Minute))
	require.Error(t, err, "the remembered failure answers until it expires")
	assert.False(t, known)
	assert.Equal(t, 1, fake.Calls(ebfake.ListASPSPs))
}

func TestPSUAddressOfStandsTheNetworksPublicAddressInOnlyForAPrivateClient(t *testing.T) {
	network := netip.MustParseAddr("8.8.8.8")
	for _, c := range []struct {
		client, network, want netip.Addr
	}{
		{netip.MustParseAddr("192.168.1.20"), network, network},
		{netip.MustParseAddr("10.244.3.7"), network, network},
		{netip.MustParseAddr("1.1.1.1"), network, netip.MustParseAddr("1.1.1.1")},
		{netip.MustParseAddr("192.168.1.20"), netip.Addr{}, netip.MustParseAddr("192.168.1.20")},
		{netip.Addr{}, network, netip.Addr{}},
	} {
		assert.Equal(t, c.want, enablebanking.PSUAddressOf(c.client, c.network), "client %v with network %v", c.client, c.network)
	}
}
