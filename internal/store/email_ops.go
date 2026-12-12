package store

import (
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/notify"
	"github.com/eleven-am/nabu/internal/notify/email"
)

const (
	neutralMarkColor  = "#8a857c"
	logoContentIDBase = "logo-"
	debitSign         = "−"
	mailDayLayout     = "2 January"
)

var categoryHex = map[CategoryColor]string{
	ColorOlive: "#7a8b5c", ColorAmber: "#c0793f", ColorSlate: "#4f6d8a", ColorUmber: "#8c6a55", ColorPewter: "#6e7f86",
	ColorLavender: "#7a6c9c", ColorTerracotta: "#b4563d", ColorOchre: "#c49a3a", ColorEucalyptus: "#5e8f7e", ColorDusk: "#6b7a99",
	ColorLagoon: "#3f7f95", ColorMulberry: "#a35c7b", ColorMoss: "#8a8250", ColorStone: "#8f8a82", ColorSand: "#a0957a",
	ColorOxblood: "#9a4e4e", ColorInk: "#5c5a72", ColorForest: "#4e7a56", ColorAsh: "#b9b3a8", ColorCobalt: "#3e5c9a", ColorRose: "#c9707f",
}

func (color CategoryColor) Hex() (string, bool) {
	hex, known := categoryHex[color]
	return hex, known
}

var inlineLogoTypes = []string{"image/png", "image/jpeg", "image/gif"}

func publicLink(deps Dependencies, label, path string) *email.Link {
	url, known := deps.Endpoints.PublicLink(path)
	if !known {
		return nil
	}
	return &email.Link{Label: label, URL: url}
}

type payeeMark struct {
	mark  email.Mark
	image *notify.InlineImage
}

func payeeMarks(ctx context.Context, system System[Principal], seriesIDs []golem.UUID) (map[golem.UUID]payeeMark, error) {
	marks := make(map[golem.UUID]payeeMark, len(seriesIDs))
	if len(seriesIDs) == 0 {
		return marks, nil
	}
	categories, err := LoadRecurringSeriesCategories(ctx, seriesIDs, RecurringSeriesFieldArgs{})
	if err != nil {
		return nil, err
	}
	logos, err := payeeLogoImages(ctx, system, seriesIDs)
	if err != nil {
		return nil, err
	}
	for _, seriesID := range seriesIDs {
		if logo, found := logos[seriesID]; found {
			contentID := logoContentIDBase + seriesID.String()
			marks[seriesID] = payeeMark{mark: email.Mark{ImageID: contentID}, image: &notify.InlineImage{ContentID: contentID, MIMEType: logo.ContentType, Data: logo.Bytes}}
			continue
		}
		color := neutralMarkColor
		if category := categories[seriesID]; category != nil {
			if hex, known := category.Color.Hex(); known {
				color = hex
			}
		}
		marks[seriesID] = payeeMark{mark: email.Mark{Color: color}}
	}
	return marks, nil
}

func payeeLogoImages(ctx context.Context, system System[Principal], seriesIDs []golem.UUID) (map[golem.UUID]LogoContent, error) {
	merchants, err := seriesMerchants(ctx, system, seriesIDs)
	if err != nil {
		return nil, err
	}
	owners := make(map[golem.UUID]payeeOwner, len(merchants))
	for seriesID, merchant := range merchants {
		owners[seriesID] = merchant.owner()
	}
	return ownerLogoImages(ctx, system, owners)
}

func ownerLogoImages[K comparable](ctx context.Context, system System[Principal], owners map[K]payeeOwner) (map[K]LogoContent, error) {
	profiles, err := ownerProfiles(ctx, system, owners)
	if err != nil {
		return nil, err
	}
	images, err := foundLogoContents(ctx, system, profileDomains(profiles))
	if err != nil {
		return nil, err
	}
	logos := make(map[K]LogoContent, len(owners))
	for id, owner := range owners {
		if logo, found := images[profiles[owner].domain]; found {
			logos[id] = logo
		}
	}
	return logos, nil
}

func foundLogoContents(ctx context.Context, system System[Principal], domains []string) (map[string]LogoContent, error) {
	if len(domains) == 0 {
		return nil, nil
	}
	rows, err := system.LogoImages.FindMany(ctx,
		LogoImages.Where(LogoImages.Domain.Compare(golem.DefaultComparison()).In(domains...).And(LogoImages.Status.Eq(LogoFound))),
		LogoImages.Select(LogoImages.Domain, LogoImages.Image, LogoImages.ContentType),
	)
	if err != nil {
		return nil, err
	}
	contents := make(map[string]LogoContent, len(rows))
	for _, row := range rows {
		domain, hasDomain := golem.Value(row, LogoImages.Domain).Get()
		image, hasImage := golem.Value(row, LogoImages.Image).Get()
		contentType, hasType := golem.Value(row, LogoImages.ContentType).Get()
		if !hasDomain || !hasImage || !hasType {
			return nil, errIncompleteRow
		}
		if slices.Contains(inlineLogoTypes, contentType) {
			contents[domain] = LogoContent{Bytes: image, ContentType: contentType}
		}
	}
	return contents, nil
}
