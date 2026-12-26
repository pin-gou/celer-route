package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/pin-gou/celer-route/framework/sidekiq"
)

// ExternalNotificationDeliveryJobKind is the sidekiq kind that drains due
// external notification deliveries.
const ExternalNotificationDeliveryJobKind = extnotify.DeliveryJobKind

// ExternalNotificationDeliveryInterval is the periodic drain cadence (code
// constant; only ticked when at least one external channel is enabled). It
// picks up scheduled retries and any queued rows whose immediate drain trigger
// was lost.
const ExternalNotificationDeliveryInterval = 30 * time.Second

// ExternalNotificationDeliveryJob drains queued SMTP/Slack delivery rows with
// bounded attempts/backoff. It is idempotent per due row under the sidekiq
// partition key, so a crash mid-drain can re-run safely.
type ExternalNotificationDeliveryJob struct {
	service *extnotify.Service
	logger  schemas.Logger
}

func NewExternalNotificationDeliveryJob(service *extnotify.Service, logger schemas.Logger) *ExternalNotificationDeliveryJob {
	return &ExternalNotificationDeliveryJob{service: service, logger: logger}
}

func (j *ExternalNotificationDeliveryJob) Kind() string {
	return ExternalNotificationDeliveryJobKind
}

func (j *ExternalNotificationDeliveryJob) Handle(ctx context.Context, _ tables.TableSidekiqJob, _ sidekiq.ProgressFunc) (string, error) {
	if j == nil || j.service == nil {
		return "", fmt.Errorf("external notification delivery job: service is nil")
	}
	summary, err := j.service.ProcessDue(ctx, 100)
	if err != nil {
		return "", fmt.Errorf("external notification delivery job: %w", err)
	}
	metadata, _ := json.Marshal(summary)
	return string(metadata), nil
}

// EnqueueExternalNotificationDeliveryNow schedules one drain pass. The
// partitioning key serializes drain jobs across nodes.
func EnqueueExternalNotificationDeliveryNow(ctx context.Context, runner *sidekiq.Runner) (string, error) {
	if runner == nil {
		return "", fmt.Errorf("sidekiq runner is not configured")
	}
	id := uuid.NewString()
	if err := runner.EnqueuePartitioned(ctx, id, ExternalNotificationDeliveryJobKind, extnotify.DeliveryPartitionKey, "{}", ""); err != nil {
		return "", err
	}
	return id, nil
}
