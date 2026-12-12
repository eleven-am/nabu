package enablebanking

import (
	"context"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eleven-am/nabu/internal/netaddr"
)

const (
	psuIPAddressHeader       = "Psu-Ip-Address"
	maxPSUHeaderValueBytes   = 512
	psuRequirementsRetryWait = 5 * time.Minute
	redactedPSUValue         = "[redacted]"
)

var psuHeaderOfRequestHeader = map[string]string{
	"User-Agent":      "Psu-User-Agent",
	"Referer":         "Psu-Referer",
	"Accept":          "Psu-Accept",
	"Accept-Charset":  "Psu-Accept-Charset",
	"Accept-Encoding": "Psu-Accept-Encoding",
	"Accept-Language": "Psu-Accept-Language",
}

type PSUHeaders map[string]string

func CapturePSUHeaders(clientAddress netip.Addr, request http.Header) PSUHeaders {
	captured := PSUHeaders{}
	if !netaddr.IsPublic(clientAddress) {
		return captured
	}
	captured[psuIPAddressHeader] = clientAddress.String()
	for requestHeader, psuHeader := range psuHeaderOfRequestHeader {
		value := psuValueOf(requestHeader, request.Get(requestHeader))
		if value != "" && len(value) <= maxPSUHeaderValueBytes {
			captured[psuHeader] = value
		}
	}
	return captured
}

func PSUAddressOf(clientAddress, networkPublicAddress netip.Addr) netip.Addr {
	if !clientAddress.IsValid() || netaddr.IsPublic(clientAddress) || !networkPublicAddress.IsValid() {
		return clientAddress
	}
	return networkPublicAddress
}

func psuValueOf(requestHeader, value string) string {
	if requestHeader == "Referer" {
		return originOf(value)
	}
	return value
}

func originOf(referer string) string {
	parsed, err := url.Parse(referer)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}

func (h PSUHeaders) Captured() bool {
	return len(h) > 0
}

func (h PSUHeaders) Covers(required []string) bool {
	if !h.Captured() {
		return false
	}
	for _, name := range required {
		if _, held := h[http.CanonicalHeaderKey(name)]; !held {
			return false
		}
	}
	return true
}

func (h PSUHeaders) Redact(text string) string {
	values := slices.Collect(maps.Values(h))
	slices.SortFunc(values, func(a, b string) int { return len(b) - len(a) })
	for _, value := range values {
		if value != "" {
			text = strings.ReplaceAll(text, value, redactedPSUValue)
		}
	}
	return text
}

func (c *Client) WithPSUHeaders(headers PSUHeaders) *Client {
	present := *c
	present.psuHeaders = headers
	return &present
}

type PSURequirements struct {
	freshFor time.Duration
	mu       sync.Mutex
	banks    map[ASPSP]learnedPSURequirement
	failures map[string]psuRequirementsFailure
}

type learnedPSURequirement struct {
	headers    []string
	listed     bool
	freshUntil time.Time
}

type psuRequirementsFailure struct {
	err      error
	failedAt time.Time
}

func NewPSURequirements(freshFor time.Duration) *PSURequirements {
	return &PSURequirements{freshFor: freshFor, banks: map[ASPSP]learnedPSURequirement{}, failures: map[string]psuRequirementsFailure{}}
}

func (r *PSURequirements) Of(ctx context.Context, catalogue *Client, bank ASPSP, now time.Time) ([]string, bool, error) {
	if learned, fresh := r.fresh(bank, now); fresh {
		return learned.headers, learned.listed, nil
	}
	if failure, recent := r.recentFailure(bank.Country, now); recent {
		return r.lastKnown(bank, failure.err)
	}
	entries, err := catalogue.ListASPSPs(ctx, bank.Country)
	if err != nil {
		if ctx.Err() == nil {
			r.rememberFailure(bank.Country, err, now)
		}
		return r.lastKnown(bank, err)
	}
	r.learn(bank, entries, now)
	learned, _ := r.fresh(bank, now)
	return learned.headers, learned.listed, nil
}

func (r *PSURequirements) fresh(bank ASPSP, now time.Time) (learnedPSURequirement, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	learned, known := r.banks[bank]
	if !known || !now.Before(learned.freshUntil) {
		return learnedPSURequirement{}, false
	}
	learned.headers = slices.Clone(learned.headers)
	return learned, true
}

func (r *PSURequirements) lastKnown(bank ASPSP, failure error) ([]string, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	learned, known := r.banks[bank]
	if !known {
		return nil, false, failure
	}
	return slices.Clone(learned.headers), learned.listed, nil
}

func (r *PSURequirements) recentFailure(country string, now time.Time) (psuRequirementsFailure, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	failure, failed := r.failures[country]
	return failure, failed && now.Sub(failure.failedAt) < psuRequirementsRetryWait
}

func (r *PSURequirements) rememberFailure(country string, err error, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failures[country] = psuRequirementsFailure{err: err, failedAt: now}
}

func (r *PSURequirements) learn(asked ASPSP, entries []ASPSPEntry, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.failures, asked.Country)
	r.banks[asked] = learnedPSURequirement{freshUntil: now.Add(psuRequirementsRetryWait)}
	for _, entry := range entries {
		bank := ASPSP{Name: entry.Name, Country: entry.Country}
		r.banks[bank] = learnedPSURequirement{headers: slices.Clone(entry.RequiredPSUHeaders), listed: true, freshUntil: now.Add(r.freshFor)}
	}
}
