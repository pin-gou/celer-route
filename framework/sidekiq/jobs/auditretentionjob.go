package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/sidekiq"
)

const (
	// AuditRetentionJobKind is the sidekiq kind for the opt-in retention
	// cleanup job (audit_logs and optionally notifications).
	AuditRetentionJobKind = "audit_retention_cleanup"
	// AuditRetentionJobInterval is the server ticker cadence (code constant).
	// The first tick fires after the interval; there is no startup cleanup.
	AuditRetentionJobInterval = 24 * time.Hour
	// defaultAuditRetentionBatchSize bounds each delete transaction.
	defaultAuditRetentionBatchSize = 500
)

// AuditRetentionStore is the narrow configstore subset the cleanup job needs.
// Keeping it narrow makes fakes trivial in tests.
type AuditRetentionStore interface {
	DeleteAuditLogsBefore(ctx context.Context, before time.Time, limit int) (int64, error)
	DeleteNotificationsBeforeBatch(ctx context.Context, before time.Time, limit int) (int64, error)
}

// AuditRetentionJob deletes audit_logs (and optionally notifications) older
// than the configured retention window in bounded batches. It is registered
// only when at least one retention_days > 0; absent that it never runs and has
// zero side effects. Cleanup intentionally never writes an audit row (which
// would feed itself).
type AuditRetentionJob struct {
	store                     AuditRetentionStore
	logger                    schemas.Logger
	now                       func() time.Time
	auditRetentionDays        int
	notificationRetentionDays int
	batchSize                 int
}

// NewAuditRetentionJob constructs the cleanup job. Non-positive retention days
// disable that source (0 = keep everything, the default).
func NewAuditRetentionJob(store AuditRetentionStore, logger schemas.Logger, auditRetentionDays, notificationRetentionDays int) *AuditRetentionJob {
	return &AuditRetentionJob{
		store:                     store,
		logger:                    logger,
		now:                       func() time.Time { return time.Now().UTC() },
		auditRetentionDays:        auditRetentionDays,
		notificationRetentionDays: notificationRetentionDays,
		batchSize:                 defaultAuditRetentionBatchSize,
	}
}

func (j *AuditRetentionJob) Kind() string { return AuditRetentionJobKind }

// Enabled reports whether any retention window is configured (>0).
func (j *AuditRetentionJob) Enabled() bool {
	return j != nil && (j.auditRetentionDays > 0 || j.notificationRetentionDays > 0)
}

func (j *AuditRetentionJob) warn(format string, args ...any) {
	if j != nil && j.logger != nil {
		j.logger.Warn(format, args...)
	}
}

func (j *AuditRetentionJob) info(format string, args ...any) {
	if j != nil && j.logger != nil {
		j.logger.Info(format, args...)
	}
}

func retentionCutoff(now time.Time, days int) time.Time {
	return now.UTC().Add(-time.Duration(days) * 24 * time.Hour)
}

// Handle satisfies sidekiq.HandlerFunc. It drains both sources in bounded
// batches until no rows older than the cutoff remain (or the batch returns
// fewer than requested). Logs only aggregate counts — never audit contents.
func (j *AuditRetentionJob) Handle(ctx context.Context, _ tables.TableSidekiqJob, progress sidekiq.ProgressFunc) (string, error) {
	if j == nil || j.store == nil {
		return "", errors.New("audit retention job: store is nil")
	}
	if !j.Enabled() {
		meta, _ := json.Marshal(map[string]any{"skipped": true, "reason": "retention disabled"})
		return string(meta), nil
	}
	now := j.now().UTC()
	batchSize := j.batchSize
	if batchSize <= 0 {
		batchSize = defaultAuditRetentionBatchSize
	}

	var deletedAudit, deletedNotifications int64
	var auditBatches, notificationBatches int
	var auditErr, notificationErr error

	if j.auditRetentionDays > 0 {
		cutoff := retentionCutoff(now, j.auditRetentionDays)
		deletedAudit, auditBatches, auditErr = drainRetention(
			ctx, cutoff, batchSize,
			j.store.DeleteAuditLogsBefore,
			func(meta map[string]any) {
				if progress != nil {
					meta["audit_deleted"] = deletedAudit
					meta["notifications_deleted"] = deletedNotifications
					snapshot, _ := json.Marshal(meta)
					_ = progress(string(snapshot))
				}
			},
		)
		if auditErr != nil {
			j.warn("audit retention job: failed deleting audit_logs before %s: %v", cutoff.Format(time.RFC3339), auditErr)
		}
	}

	if j.notificationRetentionDays > 0 {
		cutoff := retentionCutoff(now, j.notificationRetentionDays)
		deletedNotifications, notificationBatches, notificationErr = drainRetention(
			ctx, cutoff, batchSize,
			j.store.DeleteNotificationsBeforeBatch,
			func(meta map[string]any) {
				if progress != nil {
					meta["audit_deleted"] = deletedAudit
					meta["notifications_deleted"] = deletedNotifications
					snapshot, _ := json.Marshal(meta)
					_ = progress(string(snapshot))
				}
			},
		)
		if notificationErr != nil {
			j.warn("audit retention job: failed deleting notifications before %s: %v", cutoff.Format(time.RFC3339), notificationErr)
		}
	}

	metadata := map[string]any{
		"audit_retention_days":        j.auditRetentionDays,
		"notification_retention_days": j.notificationRetentionDays,
		"audit_deleted":               deletedAudit,
		"notifications_deleted":       deletedNotifications,
		"audit_batches":               auditBatches,
		"notification_batches":        notificationBatches,
		"completed":                   auditErr == nil && notificationErr == nil,
	}
	if j.auditRetentionDays > 0 {
		metadata["audit_cutoff"] = retentionCutoff(now, j.auditRetentionDays).Format(time.RFC3339)
	}
	if j.notificationRetentionDays > 0 {
		metadata["notification_cutoff"] = retentionCutoff(now, j.notificationRetentionDays).Format(time.RFC3339)
	}
	encoded, _ := json.Marshal(metadata)

	j.info("audit retention cleanup: deleted %d audit log(s) in %d batch(es), %d notification(s) in %d batch(es)",
		deletedAudit, auditBatches, deletedNotifications, notificationBatches)

	if auditErr != nil || notificationErr != nil {
		return string(encoded), errors.Join(auditErr, notificationErr)
	}
	return string(encoded), nil
}

// drainRetention repeatedly calls del in bounded batches until a batch returns
// fewer rows than batchSize (drained) or zero rows. Errors abort that source so
// the caller can report partial completion.
func drainRetention(
	ctx context.Context,
	cutoff time.Time,
	batchSize int,
	del func(ctx context.Context, before time.Time, limit int) (int64, error),
	onBatch func(meta map[string]any),
) (int64, int, error) {
	var total int64
	batches := 0
	for {
		if err := ctx.Err(); err != nil {
			return total, batches, err
		}
		n, err := del(ctx, cutoff, batchSize)
		if err != nil {
			return total, batches, err
		}
		if n <= 0 {
			break
		}
		total += n
		batches++
		if onBatch != nil {
			onBatch(map[string]any{"batches": batches})
		}
		if n < int64(batchSize) {
			break
		}
	}
	return total, batches, nil
}

// EnqueueAuditRetentionCleanupNow schedules one cleanup tick on the next
// available sidekiq slot and returns the durable job id.
func EnqueueAuditRetentionCleanupNow(r *sidekiq.Runner, job *AuditRetentionJob) (string, error) {
	if r == nil {
		return "", errors.New("sidekiq runner is required")
	}
	if job == nil {
		return "", errors.New("audit retention job is required")
	}
	if !job.Enabled() {
		return "", fmt.Errorf("audit retention job is disabled (retention_days=0)")
	}
	id := "audit-retention-" + uuid.NewString()
	r.Register(job.Kind(), job.Handle)
	if err := r.Enqueue(context.Background(), id, job.Kind(), "{}", ""); err != nil {
		return "", err
	}
	return id, nil
}
