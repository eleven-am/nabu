package enablebanking

import (
	"context"
	"slices"
	"sync"
	"time"
)

type BankCatalogue struct {
	freshFor time.Duration
	mu       sync.Mutex
	listings map[catalogueKey]countryListing
}

type catalogueKey struct {
	baseURL string
	appID   string
	country string
}

type countryListing struct {
	entries    []ASPSPEntry
	freshUntil time.Time
}

func NewBankCatalogue(freshFor time.Duration) *BankCatalogue {
	return &BankCatalogue{freshFor: freshFor, listings: map[catalogueKey]countryListing{}}
}

func (c *BankCatalogue) ASPSPs(ctx context.Context, client *Client, country string, now time.Time) ([]ASPSPEntry, error) {
	key := catalogueKey{baseURL: client.baseURL, appID: client.signer.appID, country: country}
	if entries, fresh := c.fresh(key, now); fresh {
		return entries, nil
	}
	entries, err := client.ListASPSPs(ctx, country)
	if err != nil {
		return nil, err
	}
	c.remember(key, entries, now)
	return slices.Clone(entries), nil
}

func (c *BankCatalogue) fresh(key catalogueKey, now time.Time) ([]ASPSPEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	listing, known := c.listings[key]
	if !known || !now.Before(listing.freshUntil) {
		return nil, false
	}
	return slices.Clone(listing.entries), true
}

func (c *BankCatalogue) remember(key catalogueKey, entries []ASPSPEntry, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.listings[key] = countryListing{entries: slices.Clone(entries), freshUntil: now.Add(c.freshFor)}
}
