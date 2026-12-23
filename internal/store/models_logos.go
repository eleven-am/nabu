package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// LogoStatus says whether a logo was found for a domain.
type LogoStatus string

const (
	// LogoFound means Image holds a logo for the domain.
	LogoFound LogoStatus = "found"
	// LogoNone means there is no logo, or the lookup is still being retried; Image is empty.
	LogoNone LogoStatus = "none"
)

// GolemEnum declares the GraphQL values of LogoStatus.
func (LogoStatus) GolemEnum() golem.EnumSpec[LogoStatus] {
	return golem.DefineEnum(
		golem.EnumValue(LogoFound, golem.GraphQLValue("found")),
		golem.EnumValue(LogoNone, golem.GraphQLValue("none")),
	)
}

// LogoImage is the cached logo of a website domain, fetched from the logo service and shared by every user. Payee logos are served from this cache; a domain with no logo is cached too, so it is not asked for again until RetryAfter.
type LogoImage struct {
	_ struct{} `golem:"model;id=nabu.LogoImage;table=logo_images"`

	// Domain is the website domain the logo belongs to; it is the primary key.
	Domain string `db:"domain" golem:"id=nabu.LogoImage.Domain;pk;type=varchar(255)"`
	// Status is whether a logo was found.
	Status LogoStatus `db:"status"`
	// Image is the logo's bytes; empty when Status is LogoNone.
	Image []byte `db:"image"`
	// ContentType is the media type of Image; empty when there is no image.
	ContentType string `db:"content_type" golem:"type=varchar(100)"`
	// ETag is the logo service's validator, sent on the next fetch so an unchanged logo is not downloaded again.
	ETag string `db:"etag" golem:"type=varchar(255)"`
	// FetchedAt is when the logo service was last asked.
	FetchedAt time.Time `db:"fetched_at"`
	// RetryAfter is the earliest time the logo service may be asked again for this domain.
	RetryAfter time.Time `db:"retry_after"`
}

// GolemModel declares live subscriptions, including the status kept on delete, and no GraphQL operations.
func (LogoImage) GolemModel() golem.ModelSpec[LogoImage] {
	return golem.DefineModel(
		golem.Subscriptions[LogoImage](
			golem.DeleteSnapshot(LogoImages.Status),
		),
		golem.GraphQL[LogoImage](golem.GraphQLOperations()),
	)
}

// DefinePolicy lets any authenticated user read cached logos. Logos are written only by the logo fetch operations.
func (LogoImage) DefinePolicy(rules *golem.Rules[LogoImage], actor Actor) {
	if actor.Authenticated {
		rules.CanRead(golem.All[LogoImage]())
	}
}

// LogoSettings is the installation's configuration for the logo service. It is a single row with ID 1, edited by an admin.
type LogoSettings struct {
	_ struct{} `golem:"model;id=nabu.LogoSettings;table=logo_settings"`

	// ID is always 1: the table holds one row.
	ID int32 `db:"id" golem:"id=nabu.LogoSettings.ID;pk"`
	// SealedAPIKey is the logo service's API key, encrypted with the server's secret key. It is never readable through the API.
	SealedAPIKey []byte `db:"sealed_api_key" golem:"internal"`
	// UpdatedAt is when the key was last changed.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
}

// GolemModel exposes no GraphQL operations for LogoSettings.
func (LogoSettings) GolemModel() golem.ModelSpec[LogoSettings] {
	return golem.DefineModel(
		golem.GraphQL[LogoSettings](golem.GraphQLOperations()),
	)
}

// DefinePolicy lets admins read the row. A read-write admin credential may create or change it through UpdateLogoSettings.
func (LogoSettings) DefinePolicy(rules *golem.Rules[LogoSettings], actor Actor) {
	if !actor.Authenticated || actor.Role != RoleAdmin {
		return
	}
	rules.CanRead(golem.All[LogoSettings]())
	if writable(actor) {
		golem.Within(rules, UpdateLogoSettings).CanCreate(golem.All[LogoSettings]())
		golem.Within(rules, UpdateLogoSettings).CanUpdate(golem.All[LogoSettings]())
	}
}
