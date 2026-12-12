package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type Tab struct {
	_ struct{} `golem:"model;id=nabu.Tab;table=tabs"`
	_ struct{} `golem:"index=idx_tabs_user_created(user_id,created_at)"`

	ID        golem.UUID         `db:"id" golem:"id=nabu.Tab.ID;pk;default=uuid"`
	UserID    golem.UUID         `db:"user_id" golem:"internal;immutable"`
	Name      string             `db:"name" golem:"type=varchar(80)"`
	Note      golem.Null[string] `db:"note" golem:"type=varchar(280)"`
	CreatedAt time.Time          `db:"created_at" golem:"default=now;readonly"`
	UpdatedAt time.Time          `db:"updated_at" golem:"updated;readonly"`
	Members   []TabMember        `db:"-" golem:"internal;relation=has_many;fields=id;references=tab_id"`
}

func (Tab) GolemModel() golem.ModelSpec[Tab] {
	return golem.DefineModel(
		golem.Subscriptions[Tab](
			golem.DeleteSnapshot(Tabs.UserID, Tabs.Name, Tabs.Note),
		),
		golem.GraphQL[Tab](golem.GraphQLOperations()),
	)
}

func (Tab) DefinePolicy(rules *golem.Rules[Tab], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := Tabs.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, CreateTab).CanCreate(own)
		golem.Within(rules, UpdateTab).CanUpdate(own)
		golem.Within(rules, DeleteTab).CanDelete(own)
	}
}

type TabMember struct {
	_ struct{} `golem:"model;id=nabu.TabMember;table=tab_members"`
	_ struct{} `golem:"unique=uq_tab_members_tab_record(tab_id,record_id)"`
	_ struct{} `golem:"index=idx_tab_members_user_record(user_id,record_id)"`

	ID        golem.UUID `db:"id" golem:"id=nabu.TabMember.ID;pk;default=uuid"`
	UserID    golem.UUID `db:"user_id" golem:"internal;immutable"`
	TabID     golem.UUID `db:"tab_id" golem:"immutable"`
	RecordID  golem.UUID `db:"record_id" golem:"immutable"`
	CreatedAt time.Time  `db:"created_at" golem:"default=now;readonly"`
	Tab       *Tab       `db:"-" golem:"internal;relation=belongs_to;fields=tab_id;references=id"`
	Record    *Record    `db:"-" golem:"internal;relation=belongs_to;fields=record_id;references=id"`
}

func (TabMember) GolemModel() golem.ModelSpec[TabMember] {
	return golem.DefineModel(
		golem.Subscriptions[TabMember](
			golem.DeleteSnapshot(TabMembers.UserID, TabMembers.TabID, TabMembers.RecordID),
		),
		golem.RelationOptions(TabMembers.Tab).OnDelete(golem.Cascade),
		golem.RelationOptions(TabMembers.Record).OnDelete(golem.Cascade),
		golem.GraphQL[TabMember](golem.GraphQLOperations()),
	)
}

func (TabMember) DefinePolicy(rules *golem.Rules[TabMember], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := TabMembers.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, AddToTab).CanCreate(own)
		golem.Within(rules, RemoveFromTab).CanDelete(own)
	}
}
