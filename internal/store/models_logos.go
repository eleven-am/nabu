package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type LogoStatus string

const (
	LogoFound LogoStatus = "found"
	LogoNone  LogoStatus = "none"
)

func (LogoStatus) GolemEnum() golem.EnumSpec[LogoStatus] {
	return golem.DefineEnum(
		golem.EnumValue(LogoFound, golem.GraphQLValue("found")),
		golem.EnumValue(LogoNone, golem.GraphQLValue("none")),
	)
}

type LogoImage struct {
	_ struct{} `golem:"model;id=nabu.LogoImage;table=logo_images"`

	Domain      string     `db:"domain" golem:"id=nabu.LogoImage.Domain;pk;type=varchar(255)"`
	Status      LogoStatus `db:"status"`
	Image       []byte     `db:"image"`
	ContentType string     `db:"content_type" golem:"type=varchar(100)"`
	ETag        string     `db:"etag" golem:"type=varchar(255)"`
	FetchedAt   time.Time  `db:"fetched_at"`
	RetryAfter  time.Time  `db:"retry_after"`
}

func (LogoImage) GolemModel() golem.ModelSpec[LogoImage] {
	return golem.DefineModel(
		golem.Subscriptions[LogoImage](
			golem.DeleteSnapshot(LogoImages.Status),
		),
		golem.GraphQL[LogoImage](golem.GraphQLOperations()),
	)
}

func (LogoImage) DefinePolicy(rules *golem.Rules[LogoImage], actor Actor) {
	if actor.Authenticated {
		rules.CanRead(golem.All[LogoImage]())
	}
}

type LogoSettings struct {
	_ struct{} `golem:"model;id=nabu.LogoSettings;table=logo_settings"`

	ID           int32     `db:"id" golem:"id=nabu.LogoSettings.ID;pk"`
	SealedAPIKey []byte    `db:"sealed_api_key" golem:"internal"`
	UpdatedAt    time.Time `db:"updated_at" golem:"updated;readonly"`
}

func (LogoSettings) GolemModel() golem.ModelSpec[LogoSettings] {
	return golem.DefineModel(
		golem.GraphQL[LogoSettings](golem.GraphQLOperations()),
	)
}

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
