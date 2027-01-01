package server

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/eleven-am/golem/go/queue"
	golemruntime "github.com/eleven-am/golem/go/runtime"

	"github.com/eleven-am/nabu/internal/notify"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	syncJobType                    = "sync.user"
	bankSyncJobType                = "sync.bank"
	syncJobAttempts                = 4
	syncJobTimeout                 = 10 * time.Minute
	syncBackoffBase                = time.Minute
	syncBackoffCap                 = 15 * time.Minute
	reminderJobType                = "reminder.send"
	inviteEmailJobType             = "invite.email"
	payeeIdentifyJobType           = "payee.identify"
	mailJobAttempts                = 6
	mailJobTimeout                 = 2 * time.Minute
	mailBackoffBase                = time.Minute
	mailBackoffCap                 = time.Hour
	payeeIdentifyJobAttempts       = 4
	payeeIdentifyJobTimeout        = 10 * time.Minute
	payeeIdentifyBackoffBase       = time.Minute
	payeeIdentifyBackoffCap        = 30 * time.Minute
	regroupJobType                 = "ledger.regroup"
	regroupJobAttempts             = 4
	regroupJobTimeout              = 10 * time.Minute
	regroupBackoffBase             = time.Minute
	regroupBackoffCap              = 15 * time.Minute
	notifyJobType                  = "notify.pushover"
	notifyJobAttempts              = 6
	notifyJobTimeout               = 30 * time.Second
	notifyBackoffBase              = 30 * time.Second
	notifyBackoffCap               = time.Hour
	queueConcurrency               = 2
	queueShutdownGrace             = 8 * time.Second
	notifyDeadLetterMessage        = "notification dead-lettered"
	reminderDeadLetterMessage      = "reminder email dead-lettered"
	inviteEmailDeadLetterMessage   = "invite email dead-lettered"
	payeeIdentifyDeadLetterMessage = "payee identification dead-lettered"
	regroupDeadLetterMessage       = "ledger regroup dead-lettered"
	notifyDeliveredWithWarning     = "notification delivered but the response close failed"
)

type jobTypes struct {
	registry      *queue.Registry
	sync          queue.Type[store.SyncPayload]
	bankSync      queue.Type[store.SyncPayload]
	notify        queue.Type[store.NotifyPayload]
	reminder      queue.Type[store.ReminderPayload]
	inviteEmail   queue.Type[store.InviteEmailPayload]
	payeeIdentify queue.Type[store.PayeeIdentifyPayload]
	regroup       queue.Type[store.RegroupPayload]
	mcpBank       queue.Type[store.MCPBankPayload]
}

func (p *process) registerJobs(pushover *notify.Pushover) (jobTypes, error) {
	jobs := jobTypes{registry: queue.NewRegistry()}
	if err := p.registerSyncJobs(&jobs); err != nil {
		return jobTypes{}, err
	}
	if err := p.registerBackgroundJobs(&jobs); err != nil {
		return jobTypes{}, err
	}
	if pushover == nil {
		return jobs, nil
	}
	notify, err := queue.Register(jobs.registry, notifyDefinition(pushover, p.log))
	jobs.notify = notify
	return jobs, err
}

func (p *process) registerSyncJobs(jobs *jobTypes) error {
	var err error
	if jobs.sync, err = queue.Register(jobs.registry, p.syncDefinition(syncJobType)); err != nil {
		return err
	}
	jobs.bankSync, err = queue.Register(jobs.registry, p.syncDefinition(bankSyncJobType))
	return err
}

func (p *process) registerBackgroundJobs(jobs *jobTypes) error {
	var err error
	if jobs.reminder, err = queue.Register(jobs.registry, p.reminderDefinition()); err != nil {
		return err
	}
	if jobs.inviteEmail, err = queue.Register(jobs.registry, p.inviteEmailDefinition()); err != nil {
		return err
	}
	if jobs.payeeIdentify, err = queue.Register(jobs.registry, p.payeeIdentifyDefinition()); err != nil {
		return err
	}
	if jobs.regroup, err = queue.Register(jobs.registry, p.regroupDefinition()); err != nil {
		return err
	}
	jobs.mcpBank, err = queue.Register(jobs.registry, queue.Definition[store.MCPBankPayload]{
		Type: "bank.mcp_authorize", MaxAttempts: 1, Timeout: mailJobTimeout,
		ExclusiveBy: func(payload store.MCPBankPayload) string { return payload.UserID },
		Handle: func(ctx context.Context, job queue.Job[store.MCPBankPayload]) error {
			return store.RunMCPBankStart(ctx, p.app.System(), p.deps, job.Payload, p.startMCPBankConnection)
		},
	})
	return err
}

func (p *process) startMCPBankConnection(ctx context.Context, principal store.Principal, args store.StartBankConnectionArgs) (store.BankAuthorization, error) {
	caller, err := p.app.ForPrincipal(ctx, principal)
	if err != nil {
		return store.BankAuthorization{}, err
	}
	return store.Mutate(ctx, caller, store.StartBankConnection, args)
}

func (p *process) syncDefinition(jobType string) queue.Definition[store.SyncPayload] {
	return store.SyncDefinition(jobType, store.SyncRetry{
		Attempts: syncJobAttempts,
		Timeout:  syncJobTimeout,
		Backoff:  queue.Backoff{Base: syncBackoffBase, Cap: syncBackoffCap},
	}, p.runSync)
}

func (p *process) reminderDefinition() queue.Definition[store.ReminderPayload] {
	return queue.Definition[store.ReminderPayload]{
		Type:        reminderJobType,
		MaxAttempts: mailJobAttempts,
		Timeout:     store.ReminderJobTimeout,
		Backoff:     queue.Backoff{Base: mailBackoffBase, Cap: mailBackoffCap},
		Handle:      p.runReminder,
	}
}

func (p *process) inviteEmailDefinition() queue.Definition[store.InviteEmailPayload] {
	return queue.Definition[store.InviteEmailPayload]{
		Type:        inviteEmailJobType,
		MaxAttempts: mailJobAttempts,
		Timeout:     mailJobTimeout,
		Backoff:     queue.Backoff{Base: mailBackoffBase, Cap: mailBackoffCap},
		Handle:      p.runInviteEmail,
	}
}

func (p *process) payeeIdentifyDefinition() queue.Definition[store.PayeeIdentifyPayload] {
	return queue.Definition[store.PayeeIdentifyPayload]{
		Type:        payeeIdentifyJobType,
		MaxAttempts: payeeIdentifyJobAttempts,
		Timeout:     payeeIdentifyJobTimeout,
		Backoff:     queue.Backoff{Base: payeeIdentifyBackoffBase, Cap: payeeIdentifyBackoffCap},
		ExclusiveBy: func(payload store.PayeeIdentifyPayload) string { return payload.UserID },
		Handle:      p.runPayeeIdentify,
	}
}

func (p *process) regroupDefinition() queue.Definition[store.RegroupPayload] {
	return queue.Definition[store.RegroupPayload]{
		Type:        regroupJobType,
		MaxAttempts: regroupJobAttempts,
		Timeout:     regroupJobTimeout,
		Backoff:     queue.Backoff{Base: regroupBackoffBase, Cap: regroupBackoffCap},
		ExclusiveBy: func(payload store.RegroupPayload) string { return payload.UserID },
		Handle:      p.runRegroup,
	}
}

func notifyDefinition(pushover *notify.Pushover, log *slog.Logger) queue.Definition[store.NotifyPayload] {
	return queue.Definition[store.NotifyPayload]{
		Type:        notifyJobType,
		MaxAttempts: notifyJobAttempts,
		Timeout:     notifyJobTimeout,
		Backoff:     queue.Backoff{Base: notifyBackoffBase, Cap: notifyBackoffCap},
		Handle:      deliverNotice(pushover, log),
	}
}

func (j jobTypes) queueConfig() *golemruntime.QueueConfig {
	return &golemruntime.QueueConfig{
		Registry: j.registry,
		Limits:   queue.Limits{Concurrency: queueConcurrency, ShutdownGrace: queueShutdownGrace},
	}
}

func (j jobTypes) failureCallbacks(log *slog.Logger, notificationsEnabled bool) []golemruntime.JobFailed[store.Principal, store.Actor] {
	callbacks := []golemruntime.JobFailed[store.Principal, store.Actor]{
		store.OnJobFailed(j.sync, store.MarkSyncFailed),
		store.OnJobFailed(j.bankSync, store.MarkSyncFailed),
		store.OnJobFailed(j.reminder, logDeadJob[store.ReminderPayload](log, reminderDeadLetterMessage)),
		store.OnJobFailed(j.inviteEmail, logDeadJob[store.InviteEmailPayload](log, inviteEmailDeadLetterMessage)),
		store.OnJobFailed(j.payeeIdentify, logDeadJob[store.PayeeIdentifyPayload](log, payeeIdentifyDeadLetterMessage)),
		store.OnJobFailed(j.regroup, logDeadJob[store.RegroupPayload](log, regroupDeadLetterMessage)),
	}
	if notificationsEnabled {
		callbacks = append(callbacks, store.OnJobFailed(j.notify, logDeadNotice(log)))
	}
	return callbacks
}

func (p *process) runSync(ctx context.Context, job queue.Job[store.SyncPayload]) error {
	return store.RunSync(ctx, p.app.System(), p.deps, job)
}

func (p *process) runReminder(ctx context.Context, job queue.Job[store.ReminderPayload]) error {
	return store.RunReminder(ctx, p.app.System(), p.deps, job)
}

func (p *process) runInviteEmail(ctx context.Context, job queue.Job[store.InviteEmailPayload]) error {
	return store.RunInviteEmail(ctx, p.app.System(), p.deps, job)
}

func (p *process) runPayeeIdentify(ctx context.Context, job queue.Job[store.PayeeIdentifyPayload]) error {
	return store.RunPayeeIdentification(ctx, p.app.System(), p.deps, job)
}

func (p *process) runRegroup(ctx context.Context, job queue.Job[store.RegroupPayload]) error {
	return store.RunRegroup(ctx, p.app.System(), job)
}

func deliverNotice(pushover *notify.Pushover, log *slog.Logger) func(context.Context, queue.Job[store.NotifyPayload]) error {
	return func(ctx context.Context, job queue.Job[store.NotifyPayload]) error {
		err := pushover.Send(ctx, job.Payload.Title, job.Payload.Message)
		var failure *notify.DeliveryError
		if errors.As(err, &failure) && failure.Delivered() {
			log.WarnContext(ctx, notifyDeliveredWithWarning, "job", job.ID, "error", err)
			return nil
		}
		return classifyDelivery(err)
	}
}

func classifyDelivery(err error) error {
	if err == nil {
		return nil
	}
	var failure *notify.DeliveryError
	if !errors.As(err, &failure) || failure.Permanent() {
		return queue.Terminal(err)
	}
	return err
}

func logDeadNotice(log *slog.Logger) func(context.Context, *store.SystemTx[store.Principal], queue.Failure[store.NotifyPayload]) error {
	return func(ctx context.Context, _ *store.SystemTx[store.Principal], failure queue.Failure[store.NotifyPayload]) error {
		log.ErrorContext(ctx, notifyDeadLetterMessage,
			"job", failure.ID,
			"code", failure.Code,
			"attempt", failure.Attempt,
			"title", failure.Payload.Title,
		)
		return nil
	}
}

func logDeadJob[T any](log *slog.Logger, message string) func(context.Context, *store.SystemTx[store.Principal], queue.Failure[T]) error {
	return func(ctx context.Context, _ *store.SystemTx[store.Principal], failure queue.Failure[T]) error {
		log.ErrorContext(ctx, message, "job", failure.ID, "code", failure.Code, "attempt", failure.Attempt)
		return nil
	}
}
