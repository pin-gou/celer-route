package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/pin-gou/celer-route/framework/sidekiq"
)

const (
	// InvitationExpiryJobKind is the sidekiq kind for the invitation expiry
	// reminder tick.
	InvitationExpiryJobKind = "invitation_expiry_reminder"
	// InvitationExpiryPartitionKey serializes reminder ticks across nodes.
	InvitationExpiryPartitionKey = "invitation_expiry_reminder"
	// InvitationExpiryWindow is how far ahead the job scans expires_at. A
	// 48h window with a 24h ticker leaves room for daily drift while the
	// dedupe below still guarantees each invitation is reminded at most once.
	InvitationExpiryWindow = 48 * time.Hour
	// InvitationExpiryJobInterval is the server ticker cadence (code constant,
	// no config field or env var); the first tick fires after one interval.
	InvitationExpiryJobInterval = 24 * time.Hour
	// InvitationExpiryNotificationKind is the in-app notification kind written
	// for each deduped (kind, user_id, target_id=invitation id) reminder.
	InvitationExpiryNotificationKind = "invitation.expiring"
	// InvitationExpiryLink is the fixed safe in-app link. No token, query or
	// session parameter is ever embedded.
	InvitationExpiryLink             = "/member/invitations"
	defaultInvitationExpiryBatchSize = 200
)

// InvitationExpiryStore is the narrow configstore subset the reminder job
// needs. Keeping it narrow makes fakes trivial in tests.
type InvitationExpiryStore interface {
	ListExpiringTeamInvitations(ctx context.Context, now, cutoff time.Time, afterID string, limit int) ([]tables.TableInvitation, error)
	GetUserByEmail(ctx context.Context, email string) (*tables.TableUser, error)
	CreateNotification(ctx context.Context, notification *tables.TableNotification) error
	NotificationTargetExists(ctx context.Context, kind, audience, userID, targetID string) (bool, error)
	ListExternalNotificationDeliveriesByEventIDs(ctx context.Context, eventIDs []string) (map[string][]tables.TableExternalNotificationDelivery, error)
}

// InvitationReminderMailer is the narrow transactional email seam. The
// production implementation is *extnotify.Service; nil or disabled SMTP
// returns disabled before any delivery row/network operation is attempted.
type InvitationReminderMailer interface {
	TransactionalStatus() extnotify.TransactionalStatus
	EnqueueInvitationEmail(ctx context.Context, eventType, invitationID string) extnotify.TransactionalDeliveryStatus
}

// InvitationExpiryJob scans usable pending team invitations whose expires_at
// is within the next InvitationExpiryWindow and:
//   - writes one deduped in-app notification ("invitation.expiring") to the
//     matching active user, if the invitee email already belongs to one;
//   - queues one deduped transactional email ("invitation.reminder") to the
//     invitation email when SMTP transactional email is enabled and configured.
//
// Password-reset invitations and terminal/expired invitations are never
// selected. Scanning is keyset-paginated by id with a bounded batch size.
type InvitationExpiryJob struct {
	store     InvitationExpiryStore
	mailer    InvitationReminderMailer
	logger    schemas.Logger
	now       func() time.Time
	batchSize int
}

func NewInvitationExpiryJob(store InvitationExpiryStore, mailer InvitationReminderMailer, logger schemas.Logger) *InvitationExpiryJob {
	return &InvitationExpiryJob{
		store:     store,
		mailer:    mailer,
		logger:    logger,
		now:       func() time.Time { return time.Now().UTC() },
		batchSize: defaultInvitationExpiryBatchSize,
	}
}

func (j *InvitationExpiryJob) Kind() string { return InvitationExpiryJobKind }

func (j *InvitationExpiryJob) warn(format string, args ...any) {
	if j != nil && j.logger != nil {
		j.logger.Warn(format, args...)
	}
}

func invitationReminderRole(role string) string {
	switch strings.TrimSpace(role) {
	case tables.TeamMemberRoleOwner, tables.TeamMemberRoleAdmin, tables.TeamMemberRoleMember:
		return strings.TrimSpace(role)
	default:
		return tables.TeamMemberRoleMember
	}
}

func buildInvitationExpiryNotification(inv *tables.TableInvitation, userID string, now time.Time) *tables.TableNotification {
	role := invitationReminderRole(inv.RoleInTeam)
	title := "Team invitation expiring soon"
	body := fmt.Sprintf("Your team invitation (role: %s) expires at %s. Open your invitations to accept or decline.", role, inv.ExpiresAt.UTC().Format(time.RFC3339))
	uid := userID
	link := InvitationExpiryLink
	target := inv.ID
	row := &tables.TableNotification{
		ID:        uuid.NewString(),
		Audience:  tables.NotificationAudienceUser,
		UserID:    &uid,
		Kind:      InvitationExpiryNotificationKind,
		Title:     title,
		Body:      body,
		Link:      &link,
		TargetID:  &target,
		CreatedAt: now,
	}
	if teamID := strings.TrimSpace(inv.TeamID); teamID != "" {
		row.TeamID = &teamID
	}
	return row
}

func (j *InvitationExpiryJob) mailerTransactionalEnabled() bool {
	if j == nil || j.mailer == nil {
		return false
	}
	return j.mailer.TransactionalStatus().Status == "enabled"
}

func hasReminderDelivery(rows []tables.TableExternalNotificationDelivery) bool {
	for i := range rows {
		if strings.TrimSpace(rows[i].EventType) == extnotify.EventInvitationReminder {
			return true
		}
	}
	return false
}

// Handle satisfies sidekiq.HandlerFunc. It scans expiring invitations in
// bounded batches and writes deduped in-app notifications / queues deduped
// reminder emails. Row-level failures are logged and counted rather than
// aborting the whole tick.
func (j *InvitationExpiryJob) Handle(ctx context.Context, _ tables.TableSidekiqJob, progress sidekiq.ProgressFunc) (string, error) {
	if j == nil || j.store == nil {
		return "", errors.New("invitation expiry job: store is nil")
	}
	now := j.now().UTC()
	cutoff := now.Add(InvitationExpiryWindow)
	batchSize := j.batchSize
	if batchSize <= 0 {
		batchSize = defaultInvitationExpiryBatchSize
	}
	mailEnabled := j.mailerTransactionalEnabled()

	afterID := ""
	scanned := 0
	notified := 0
	deduped := 0
	skipped := 0
	emailQueued := 0
	emailDeduped := 0
	emailSkipped := 0
	failed := 0
	batchCount := 0

	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		rows, err := j.store.ListExpiringTeamInvitations(ctx, now, cutoff, afterID, batchSize)
		if err != nil {
			return "", fmt.Errorf("invitation expiry job: list expiring invitations after %q: %w", afterID, err)
		}
		if len(rows) == 0 {
			break
		}
		batchCount++

		// When transactional email is enabled, resolve existing reminder
		// delivery rows for the whole batch in one read so repeated ticks (or
		// multi-node ticks) never queue a second reminder for the same
		// invitation. If the lookup fails, skip email for this batch rather
		// than risking duplicates; in-app notifications still proceed.
		var reminderRows map[string][]tables.TableExternalNotificationDelivery
		mailLookupOK := true
		if mailEnabled {
			ids := make([]string, 0, len(rows))
			for i := range rows {
				if id := strings.TrimSpace(rows[i].ID); id != "" {
					ids = append(ids, id)
				}
			}
			if len(ids) > 0 {
				reminderRows, err = j.store.ListExternalNotificationDeliveriesByEventIDs(ctx, ids)
				if err != nil {
					mailLookupOK = false
					failed++
					j.warn("invitation expiry job: delivery dedupe lookup failed: %v", err)
				}
			}
		}

		prevAfter := afterID
		for i := range rows {
			inv := &rows[i]
			if strings.TrimSpace(inv.ID) == "" {
				continue
			}
			afterID = inv.ID
			scanned++

			email := strings.ToLower(strings.TrimSpace(inv.Email))
			if email != "" {
				user, uerr := j.store.GetUserByEmail(ctx, email)
				if uerr != nil {
					failed++
					j.warn("invitation expiry job: resolve invitee for %s failed: %v", inv.ID, uerr)
				} else if user != nil && user.Status == tables.UserStatusActive && strings.TrimSpace(user.ID) != "" {
					exists, derr := j.store.NotificationTargetExists(ctx, InvitationExpiryNotificationKind, tables.NotificationAudienceUser, user.ID, inv.ID)
					if derr != nil {
						failed++
						j.warn("invitation expiry job: dedupe check for invitation %s user %s failed: %v", inv.ID, user.ID, derr)
					} else if exists {
						deduped++
					} else {
						row := buildInvitationExpiryNotification(inv, user.ID, now)
						if err := j.store.CreateNotification(ctx, row); err != nil {
							failed++
							j.warn("invitation expiry job: create notification for invitation %s user %s failed: %v", inv.ID, user.ID, err)
						} else {
							notified++
						}
					}
				} else {
					// New/unregistered/pending/disabled invites have no
					// in-app notification recipient; the email reminder (if
					// enabled) still targets the invitation email.
					skipped++
				}
			}

			if !mailEnabled {
				continue
			}
			if !mailLookupOK {
				emailSkipped++
				continue
			}
			if hasReminderDelivery(reminderRows[inv.ID]) {
				emailDeduped++
				continue
			}
			res := j.mailer.EnqueueInvitationEmail(ctx, extnotify.EventInvitationReminder, inv.ID)
			switch res.Status {
			case tables.ExternalNotificationStatusQueued:
				emailQueued++
			case "disabled", "not_configured":
				emailSkipped++
			default:
				failed++
				j.warn("invitation expiry job: queue reminder email for invitation %s ended as %s (%s)", inv.ID, res.Status, res.Reason)
			}
		}

		if progress != nil {
			snapshot, _ := json.Marshal(map[string]any{
				"cursor":       afterID,
				"scanned":      scanned,
				"notified":     notified,
				"email_queued": emailQueued,
			})
			if err := progress(string(snapshot)); err != nil {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
			}
		}
		if afterID == prevAfter {
			break
		}
		if len(rows) < batchSize {
			break
		}
	}

	metadata, _ := json.Marshal(map[string]any{
		"scanned":       scanned,
		"notified":      notified,
		"deduped":       deduped,
		"skipped":       skipped,
		"email_queued":  emailQueued,
		"email_deduped": emailDeduped,
		"email_skipped": emailSkipped,
		"failed":        failed,
		"batches":       batchCount,
		"window_hours":  int(InvitationExpiryWindow / time.Hour),
		"cutoff":        cutoff.Format(time.RFC3339),
		"mail_enabled":  mailEnabled,
		"completed":     true,
	})
	return string(metadata), nil
}

// InvitationExpiryJobID returns the deterministic daily sidekiq job id. Two
// nodes ticking on the same UTC day race to insert the same id; only one wins,
// giving cluster-wide dedupe on top of the sidekiq claim and partition key.
func InvitationExpiryJobID(now time.Time) string {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return "invitation-expiry-" + now.UTC().Format("2006-01-02")
}

// EnqueueInvitationExpiryNow registers and enqueues one reminder tick
// partitioned under InvitationExpiryPartitionKey so ticks run serially across
// the cluster.
func EnqueueInvitationExpiryNow(ctx context.Context, r *sidekiq.Runner, job *InvitationExpiryJob, now time.Time) (string, error) {
	if r == nil {
		return "", errors.New("sidekiq runner is required")
	}
	if job == nil {
		return "", errors.New("invitation expiry job is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	id := InvitationExpiryJobID(now)
	r.Register(job.Kind(), job.Handle)
	if err := r.EnqueuePartitioned(ctx, id, job.Kind(), InvitationExpiryPartitionKey, "{}", ""); err != nil {
		return id, err
	}
	return id, nil
}
