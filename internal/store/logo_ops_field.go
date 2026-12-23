package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

// LoadRecurringSeriesLogos is the batch loader for a recurring series' merchant logo: for
// each series ID it returns a reference to the logo image of the series' payee, or nil when
// the payee has no website or no image was found. Every requested ID has an entry. It reads
// as the System and returns ErrSystemNotBound when none is bound. The args are unused.
func LoadRecurringSeriesLogos(ctx context.Context, seriesIDs []golem.UUID, _ LogoFieldArgs) (map[golem.UUID]*MerchantLogoRef, error) {
	refs := noLogoRefs(seriesIDs)
	if len(seriesIDs) == 0 {
		return refs, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	merchants, err := seriesMerchants(ctx, system, seriesIDs)
	if err != nil {
		return nil, err
	}
	owners := make(map[golem.UUID]payeeOwner, len(merchants))
	for id, merchant := range merchants {
		owners[id] = merchant.owner()
	}
	return refs, addPayeeLogoRefs(ctx, system, refs, owners)
}

func noLogoRefs(ids []golem.UUID) map[golem.UUID]*MerchantLogoRef {
	refs := make(map[golem.UUID]*MerchantLogoRef, len(ids))
	for _, id := range ids {
		refs[id] = nil
	}
	return refs
}

func addPayeeLogoRefs(ctx context.Context, system System[Principal], refs map[golem.UUID]*MerchantLogoRef, owners map[golem.UUID]payeeOwner) error {
	looks, err := payeeLooksOf(ctx, system, owners)
	if err != nil {
		return err
	}
	for id := range owners {
		refs[id] = looks[id].logo
	}
	return nil
}

func logoRefFor(domain string, found map[string]bool) *MerchantLogoRef {
	if !found[domain] {
		return nil
	}
	return &MerchantLogoRef{URL: LogoPath(domain), Website: domain}
}

func foundLogoDomains(ctx context.Context, system System[Principal], domains []string) (map[string]bool, error) {
	if len(domains) == 0 {
		return nil, nil
	}
	rows, err := system.LogoImages.FindMany(ctx,
		LogoImages.Where(LogoImages.Domain.Compare(golem.DefaultComparison()).In(domains...).And(LogoImages.Status.Eq(LogoFound))),
		LogoImages.Select(LogoImages.Domain),
	)
	if err != nil {
		return nil, err
	}
	found := make(map[string]bool, len(rows))
	for _, row := range rows {
		domain, ok := golem.Value(row, LogoImages.Domain).Get()
		if !ok {
			return nil, errIncompleteRow
		}
		found[domain] = true
	}
	return found, nil
}

// LoadEventLogos is the batch loader for an event's merchant logo: for each event ID it
// returns a reference to the logo image of the event's payee, or nil when there is none.
// Every requested ID has an entry. It reads as the System and returns ErrSystemNotBound
// when none is bound. The args are unused.
func LoadEventLogos(ctx context.Context, eventIDs []golem.UUID, _ LogoFieldArgs) (map[golem.UUID]*MerchantLogoRef, error) {
	refs := noLogoRefs(eventIDs)
	if len(eventIDs) == 0 {
		return refs, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	faces, err := eventFacesByID(ctx, system, eventIDs)
	if err != nil {
		return nil, err
	}
	return refs, addPayeeLogoRefs(ctx, system, refs, eventOwners(faces))
}

func eventLogoImages(ctx context.Context, eventIDs []golem.UUID) (map[golem.UUID]LogoContent, error) {
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	faces, err := eventFacesByID(ctx, system, eventIDs)
	if err != nil {
		return nil, err
	}
	return ownerLogoImages(ctx, system, eventOwners(faces))
}
