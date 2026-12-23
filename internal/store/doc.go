// Package store is nabu's persistence layer and its application operations. It
// defines every database model, the access rules for each model, and the
// operations the API runs on top of them, all on the golem ORM over SQLite.
//
// # Models
//
// The models_*.go files declare one struct per table, grouped by area: identity
// and credentials, OAuth, bank connections and accounts, the ledger of records,
// events and corrections, categories, payees, recurring series, sync runs,
// tabs, alerts, mail and logos. Each model says through golem tags and its
// GolemModel method which GraphQL operations and live subscriptions it exposes,
// and through its DefinePolicy method who may read and write its rows.
// DefineSchema in schema.go registers every model; a new model must be added
// there. The zz_golem_*.gen.go files and the golemgqlgen directory are
// generated from these declarations and are not edited by hand.
//
// # Operations
//
// The *_ops*.go files and the other non-model files hold the behaviour: sign-in
// and credentials, bank connection and sync, ledger ingestion and regrouping,
// categorisation, recurring detection, reminders and the queries behind the
// interface. graphql.go declares the argument and result types of the GraphQL
// operations and wires them to these functions.
//
// # Access model
//
// Code reaches the database in one of two ways.
//
// A Caller acts for one signed-in user. Every read and write it makes passes
// through the model policies. Rows owned by a user are matched by comparing
// the row's owner with the Actor; invites are matched on their creator; and
// installation-wide rows such as the banking credential and the mail, logo and
// descriptor settings are open only to an Actor whose Role is RoleAdmin. An
// Actor is built from a Principal by ResolveActor, which re-checks the
// presented credential against the database on every request: a Principal is a
// claim made by the transport, an Actor is verified. Operations that serve a
// user's request use a Caller.
//
// A System acts for the server itself and bypasses the model policies. It is
// used by background jobs, sign-in and other work that has no user yet, and by
// the parts of an operation that must touch rows the user may not. A System
// operation therefore does its own scoping by user ID. SystemEscape lets a
// Caller transaction reach a System where an operation needs it.
//
// Policies grant write access only through named operations, and only to a
// credential with a read-write scope, so a read-only API key or OAuth token
// can read but never change data.
//
// # Dependencies
//
// Install supplies the clock, time zone, secrets, token and invite-code
// generators, the bank, logo and descriptor clients, the job queues and the
// logger that operations need. Mail has no client of its own: it is sent from
// the settings in MailSettings by queued jobs. BindSystem supplies the System
// used by operations that reach beyond the caller. Both must be called before
// operations run, and each fails clearly when it has not been.
package store
