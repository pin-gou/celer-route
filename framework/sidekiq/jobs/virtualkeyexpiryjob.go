package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/sidekiq"
)

const (
	// VirtualKeyExpiryJobKind is the sidekiq kind for the daily virtual-key
	// expiry reminder.
	VirtualKeyExpiryJobKind = "virtual_key_expiry_reminder"
	// VirtualKeyExpiryWindow is how far ahead the job scans expires_at.
	VirtualKeyExpiryWindow = 7 * 24 * time.Hour
	// VirtualKeyExpiryJobInterval is the server ticker cadence (code constant,
	// no config field or env var).
	VirtualKeyExpiryJobInterval = 24 * time.Hour
	// VirtualKeyExpiryNotificationKind is the notification kind written for
	// each deduped (kind, user_id, target_id) reminder.
	VirtualKeyExpiryNotificationKind = "virtual_key.expiring"
	defaultVirtualKeyExpiryBatchSize = 200
)

// VirtualKeyExpiryStore is the narrow configstore subset the reminder job
// needs. Keeping it narrow makes fakes trivial in tests.
type VirtualKeyExpiryStore interface {
	ListExpiringVirtualKeys(ctx context.Context, cutoff time.Time, afterID string, limit int) ([]tables.TableVirtualKey, error)
	ListTeamMembers(ctx context.Context, teamID string) ([]tables.TableTeamMember, error)
	CreateNotification(ctx context.Context, notification *tables.TableNotification) error
	NotificationTargetExists(ctx context.Context, kind, audience, userID, targetID string) (bool, error)
}

// VirtualKeyExpiryJob scans active virtual keys whose expires_at is within the
// next 7 days or already in the past, and writes an in-app notification to the
// owning member (user-owned VK) or the team's active owner/admin (team-owned
// VK). Reminders are deduped per (kind, user_id, target_id) so repeated ticks
// never spam the same recipient about the same key.
//
// Scanning is keyset-paginated (id > afterID) with a bounded batch size so a
// large VK table cannot fan out into one unbounded query.
type VirtualKeyExpiryJob struct {
	store     VirtualKeyExpiryStore
	logger    schemas.Logger
	now       func() time.Time
	batchSize int
}

func NewVirtualKeyExpiryJob(store VirtualKeyExpiryStore, logger schemas.Logger) *VirtualKeyExpiryJob {
	return &VirtualKeyExpiryJob{
		store:     store,
		logger:    logger,
		now:       func() time.Time { return time.Now().UTC() },
		batchSize: defaultVirtualKeyExpiryBatchSize,
	}
}

func (j *VirtualKeyExpiryJob) Kind() string { return VirtualKeyExpiryJobKind }

func (j *VirtualKeyExpiryJob) warn(format string, args ...any) {
	if j != nil && j.logger != nil {
		j.logger.Warn(format, args...)
	}
}

type expiryRecipient struct {
	userID string
	teamID string
	link   string
}

func effectiveVKTeamID(vk *tables.TableVirtualKey) string {
	if vk == nil {
		return ""
	}
	if vk.TeamID != nil && strings.TrimSpace(*vk.TeamID) != "" {
		return strings.TrimSpace(*vk.TeamID)
	}
	if vk.ScopeTeamID != nil && strings.TrimSpace(*vk.ScopeTeamID) != "" {
		return strings.TrimSpace(*vk.ScopeTeamID)
	}
	return ""
}

func (j *VirtualKeyExpiryJob) recipientsFor(ctx context.Context, vk *tables.TableVirtualKey) ([]expiryRecipient, error) {
	teamID := effectiveVKTeamID(vk)
	if vk.UserID != nil && strings.TrimSpace(*vk.UserID) != "" {
		return []expiryRecipient{{
			userID: strings.TrimSpace(*vk.UserID),
			teamID: teamID,
			link:   "/member/keys",
		}}, nil
	}
	if teamID == "" {
		// Customer-owned or legacy untyped VK: no member/team recipient.
		return nil, nil
	}
	members, err := j.store.ListTeamMembers(ctx, teamID)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	ids := make([]string, 0)
	for i := range members {
		m := members[i]
		if m.Status != tables.TeamMemberStatusActive {
			continue
		}
		if m.RoleInTeam != tables.TeamMemberRoleOwner && m.RoleInTeam != tables.TeamMemberRoleAdmin {
			continue
		}
		uid := strings.TrimSpace(m.UserID)
		if uid == "" {
			continue
		}
		if _, ok := seen[uid]; ok {
			continue
		}
		seen[uid] = struct{}{}
		ids = append(ids, uid)
	}
	sort.Strings(ids)
	link := "/member/teams/" + url.PathEscape(teamID)
	out := make([]expiryRecipient, 0, len(ids))
	for _, uid := range ids {
		out = append(out, expiryRecipient{userID: uid, teamID: teamID, link: link})
	}
	return out, nil
}

func buildExpiryNotification(vk *tables.TableVirtualKey, recipient expiryRecipient, now time.Time) *tables.TableNotification {
	kind := VirtualKeyExpiryNotificationKind
	title := "Virtual key expiring soon"
	body := "A virtual key will expire soon. Rotate or create a replacement key before it stops working."
	if vk.ExpiresAt != nil {
		if !vk.ExpiresAt.After(now) {
			title = "Virtual key expired"
			body = "A virtual key has expired. Create a replacement key if you still need access."
		}
		body = fmt.Sprintf("%s Expires at %s.", body, vk.ExpiresAt.UTC().Format(time.RFC3339))
	}
	uid := recipient.userID
	link := recipient.link
	target := vk.ID
	row := &tables.TableNotification{
		ID:        uuid.NewString(),
		Audience:  tables.NotificationAudienceUser,
		UserID:    &uid,
		Kind:      kind,
		Title:     title,
		Body:      body,
		Link:      &link,
		TargetID:  &target,
		CreatedAt: now,
	}
	if recipient.teamID != "" {
		tid := recipient.teamID
		row.TeamID = &tid
	}
	return row
}

// Handle satisfies sidekiq.HandlerFunc. It scans expiring/expired active VKs
// in bounded batches and writes deduped notifications. Row-level failures are
// logged and counted rather than failing the whole tick.
func (j *VirtualKeyExpiryJob) Handle(ctx context.Context, _ tables.TableSidekiqJob, progress sidekiq.ProgressFunc) (string, error) {
	if j == nil || j.store == nil {
		return "", errors.New("virtual key expiry job: store is nil")
	}
	now := j.now().UTC()
	cutoff := now.Add(VirtualKeyExpiryWindow)
	batchSize := j.batchSize
	if batchSize <= 0 {
		batchSize = defaultVirtualKeyExpiryBatchSize
	}

	afterID := ""
	scanned := 0
	notified := 0
	deduped := 0
	failed := 0
	batchCount := 0

	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		keys, err := j.store.ListExpiringVirtualKeys(ctx, cutoff, afterID, batchSize)
		if err != nil {
			return "", fmt.Errorf("virtual key expiry job: list expiring keys after %q: %w", afterID, err)
		}
		if len(keys) == 0 {
			break
		}
		batchCount++
		prevAfter := afterID
		for i := range keys {
			vk := &keys[i]
			if strings.TrimSpace(vk.ID) == "" {
				continue
			}
			afterID = vk.ID
			scanned++
			recipients, rerr := j.recipientsFor(ctx, vk)
			if rerr != nil {
				failed++
				j.warn("virtual key expiry job: resolve recipients for %s failed: %v", vk.ID, rerr)
				continue
			}
			for _, r := range recipients {
				if strings.TrimSpace(r.userID) == "" {
					continue
				}
				exists, derr := j.store.NotificationTargetExists(ctx, VirtualKeyExpiryNotificationKind, tables.NotificationAudienceUser, r.userID, vk.ID)
				if derr != nil {
					failed++
					j.warn("virtual key expiry job: dedupe check for key %s user %s failed: %v", vk.ID, r.userID, derr)
					continue
				}
				if exists {
					deduped++
					continue
				}
				row := buildExpiryNotification(vk, r, now)
				if err := j.store.CreateNotification(ctx, row); err != nil {
					failed++
					j.warn("virtual key expiry job: create notification for key %s user %s failed: %v", vk.ID, r.userID, err)
					continue
				}
				notified++
			}
		}
		if progress != nil {
			snapshot, _ := json.Marshal(map[string]any{
				"cursor":   afterID,
				"scanned":  scanned,
				"notified": notified,
			})
			if err := progress(string(snapshot)); err != nil {
				// Ownership loss / cancellation surfaces here; let the runner
				// handle the final state.
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
			}
		}
		if afterID == prevAfter {
			break
		}
		if len(keys) < batchSize {
			break
		}
	}

	metadata, _ := json.Marshal(map[string]any{
		"scanned":   scanned,
		"notified":  notified,
		"deduped":   deduped,
		"failed":    failed,
		"batches":   batchCount,
		"cutoff":    cutoff.Format(time.RFC3339),
		"completed": true,
	})
	return string(metadata), nil
}

// EnqueueVirtualKeyExpiryNow schedules one expiry-reminder tick on the next
// available sidekiq slot and returns the durable job id. Mirrors
// EnqueueBudgetSnapshotNow / EnqueueAlertMetricNow.
func EnqueueVirtualKeyExpiryNow(r *sidekiq.Runner, job *VirtualKeyExpiryJob) (string, error) {
	if r == nil {
		return "", errors.New("sidekiq runner is required")
	}
	if job == nil {
		return "", errors.New("virtual key expiry job is required")
	}
	id := "virtual_key_expiry-" + uuid.NewString()
	r.Register(job.Kind(), job.Handle)
	if err := r.Enqueue(context.Background(), id, job.Kind(), "{}", ""); err != nil {
		return "", err
	}
	return id, nil
}
