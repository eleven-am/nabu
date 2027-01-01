package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// Tab is a named collection of a user's records, such as a trip or a shared expense, used to look at related payments together. A record may belong to several tabs. Tabs carry no money of their own; their figures are computed from the member records.
type Tab struct {
	_ struct{} `golem:"model;id=nabu.Tab;table=tabs"`
	_ struct{} `golem:"index=idx_tabs_user_created(user_id,created_at)"`

	// ID identifies this tab.
	ID golem.UUID `db:"id" golem:"id=nabu.Tab.ID;pk;default=uuid"`
	// UserID is the user who owns the tab.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// Name is the tab's title, at most 80 characters.
	Name string `db:"name" golem:"type=varchar(80)"`
	// Note is an optional description, at most 280 characters; null when none.
	Note golem.Null[string] `db:"note" golem:"type=varchar(280)"`
	// CreatedAt is when the tab was created; tabs are listed newest first.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
	// UpdatedAt is when this tab was last updated.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
	// Members are the record entries of the tab.
	Members []TabMember `db:"-" golem:"internal;relation=has_many;fields=id;references=tab_id"`
}

// GolemModel declares live subscriptions, including the fields kept on delete, and no GraphQL operations: tabs are served by dedicated queries.
func (Tab) GolemModel() golem.ModelSpec[Tab] {
	return golem.DefineModel(
		golem.Subscriptions[Tab](
			golem.DeleteSnapshot(Tabs.UserID, Tabs.Name, Tabs.Note),
		),
		golem.GraphQL[Tab](golem.GraphQLOperations()),
	)
}

// DefinePolicy lets an authenticated user read their own tabs. A read-write credential may create, update and delete them through CreateTab, UpdateTab and DeleteTab.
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

// TabMember puts one record into one tab. Each record appears at most once in a tab. It is removed with its tab or its record.
type TabMember struct {
	_ struct{} `golem:"model;id=nabu.TabMember;table=tab_members"`
	_ struct{} `golem:"unique=uq_tab_members_tab_record(tab_id,record_id)"`
	_ struct{} `golem:"index=idx_tab_members_user_record(user_id,record_id)"`

	// ID identifies this tab membership.
	ID golem.UUID `db:"id" golem:"id=nabu.TabMember.ID;pk;default=uuid"`
	// UserID is the user who owns both the tab and the record.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// TabID is the tab the record belongs to.
	TabID golem.UUID `db:"tab_id" golem:"immutable"`
	// RecordID is the record in the tab.
	RecordID golem.UUID `db:"record_id" golem:"immutable"`
	// CreatedAt is when this tab membership was created.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
	// Tab is the tab the membership belongs to. Deleting the tab deletes its memberships.
	Tab *Tab `db:"-" golem:"internal;relation=belongs_to;fields=tab_id;references=id"`
	// Record is the record in the tab. Deleting the record deletes its memberships.
	Record *Record `db:"-" golem:"internal;relation=belongs_to;fields=record_id;references=id"`
}

// GolemModel declares live subscriptions, including the fields kept on delete, the cascading relations to tab and record, and no GraphQL operations.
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

// DefinePolicy lets an authenticated user read their own memberships. A read-write credential may create them through AddToTab and delete them through RemoveFromTab.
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
