package server

import (
	"context"
	"log/slog"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	maintenanceInterval = time.Minute
	payeeScanEvery      = time.Hour
)

type maintenanceTask struct {
	name string
	run  func(context.Context) error
}

func (p *process) maintenanceTasks() []maintenanceTask {
	system := p.app.System()
	return []maintenanceTask{
		{"purge expired bank connections", func(ctx context.Context) error {
			return store.PurgeExpiredConnections(ctx, system, p.deps)
		}},
		{"transition session expiry", func(ctx context.Context) error {
			return store.TransitionSessionExpiry(ctx, system, p.deps)
		}},
		{"enqueue due syncs", func(ctx context.Context) error {
			return store.EnqueueDueSyncs(ctx, system, p.deps)
		}},
		{"purge stale oauth clients", func(ctx context.Context) error {
			return store.PurgeStaleOAuthClients(ctx, system, p.deps)
		}},
		{"purge expired oauth records", func(ctx context.Context) error {
			return store.PurgeExpiredOAuthRecords(ctx, system, p.deps)
		}},
		{"purge expired MCP records", func(ctx context.Context) error {
			return store.PurgeExpiredMCPRecords(ctx, system, p.deps)
		}},
		{"purge old sync runs", oncePerApplicationDay(p.deps, func(ctx context.Context) error {
			return store.PurgeOldSyncRuns(ctx, system, p.deps)
		})},
		{"enqueue due reminders", oncePerApplicationDay(p.deps, func(ctx context.Context) error {
			return store.EnqueueDueReminders(ctx, system, p.deps)
		})},
		{"enqueue payee identification", every(p.deps.Now, payeeScanEvery, func(ctx context.Context) error {
			return store.EnqueuePayeeIdentificationForEveryUser(ctx, system, p.deps)
		})},
	}
}

func every(now func() time.Time, interval time.Duration, run func(context.Context) error) func(context.Context) error {
	var lastSuccess time.Time
	return func(ctx context.Context) error {
		if !lastSuccess.IsZero() && now().Sub(lastSuccess) < interval {
			return nil
		}
		if err := run(ctx); err != nil {
			return err
		}
		lastSuccess = now()
		return nil
	}
}

func oncePerApplicationDay(deps store.Dependencies, run func(context.Context) error) func(context.Context) error {
	var lastSuccess golem.Date
	succeeded := false
	return func(ctx context.Context) error {
		today, err := deps.ApplicationToday()
		if err != nil {
			return err
		}
		if succeeded && lastSuccess == today {
			return nil
		}
		if err := run(ctx); err != nil {
			return err
		}
		lastSuccess, succeeded = today, true
		return nil
	}
}

func (p *process) runScheduler(ctx context.Context) error {
	tasks := p.maintenanceTasks()
	ticker := time.NewTicker(maintenanceInterval)
	defer ticker.Stop()
	runTasks(ctx, p.log, tasks)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			runTasks(ctx, p.log, tasks)
		}
	}
}

func runTasks(ctx context.Context, log *slog.Logger, tasks []maintenanceTask) {
	for _, task := range tasks {
		if err := task.run(ctx); err != nil && ctx.Err() == nil {
			log.ErrorContext(ctx, "maintenance task failed", "task", task.name, "error", err)
		}
	}
}
