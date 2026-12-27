package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

type auditRecordingLogger struct {
	mu     sync.Mutex
	infos  []string
	warns  []string
	errors []string
}

func (l *auditRecordingLogger) Debug(string, ...any) {}
func (l *auditRecordingLogger) Info(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.infos = append(l.infos, fmt.Sprintf(format, args...))
}
func (l *auditRecordingLogger) Warn(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.warns = append(l.warns, fmt.Sprintf(format, args...))
}
func (l *auditRecordingLogger) Error(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.errors = append(l.errors, fmt.Sprintf(format, args...))
}
func (l *auditRecordingLogger) Fatal(string, ...any)                   {}
func (l *auditRecordingLogger) SetLevel(schemas.LogLevel)              {}
func (l *auditRecordingLogger) SetOutputType(schemas.LoggerOutputType) {}
func (l *auditRecordingLogger) LogHTTPRequest(schemas.LogLevel, string) schemas.LogEventBuilder {
	return schemas.NoopLogEvent
}

func (l *auditRecordingLogger) infoLines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.infos))
	copy(out, l.infos)
	return out
}

func TestFormatAuditEventIncludesActorTargetOutcomeAndUTCTime(t *testing.T) {
	line := formatAuditEvent("provider_key.rotate", auditActorAdmin, "admin", auditOutcomeOK,
		"provider", "openai", "key_id", "key-1")

	for _, want := range []string{
		"event=provider_key.rotate",
		"actor_type=admin",
		`actor_id="admin"`,
		"outcome=success",
		"provider=\"openai\"",
		"key_id=\"key-1\"",
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("audit line missing %q: %s", want, line)
		}
	}
	atIdx := strings.Index(line, " at=")
	if atIdx < 0 {
		t.Fatalf("audit line missing UTC timestamp: %s", line)
	}
	ts := strings.Fields(line[atIdx+4:])[0]
	if _, err := time.Parse(time.RFC3339, ts); err != nil {
		t.Fatalf("timestamp %q is not RFC3339 UTC: %v", ts, err)
	}
	if !strings.HasSuffix(ts, "Z") {
		t.Fatalf("timestamp %q must be UTC (Z suffix)", ts)
	}
	if strings.Count(line, "\n") != 0 {
		t.Fatalf("audit line must be single-line: %q", line)
	}
}

func TestFormatAuditEventQuotesValuesAndNormalizesEmptyActor(t *testing.T) {
	line := formatAuditEvent("invitation.revoke", auditActorAdmin, "",
		auditOutcomeOK, "name", "evil\nx=y", "team_id", "t1")
	if !strings.Contains(line, `actor_id="unknown"`) {
		t.Fatalf("empty actor must be normalized to unknown: %s", line)
	}
	if strings.Count(line, "\n") != 0 {
		t.Fatalf("value newline must not break the audit line: %q", line)
	}
	if !strings.Contains(line, `name="evil\nx=y"`) {
		t.Fatalf("field value must be quoted/escaped: %s", line)
	}
}

func TestLogAuditNilLoggerDoesNotPanic(t *testing.T) {
	prev := logger
	SetLogger(nil)
	t.Cleanup(func() { SetLogger(prev) })
	logAudit("test.event", auditActorAdmin, "admin", auditOutcomeOK, "vk_id", "vk-1")
}

type adminFakeMemberStore struct {
	*fakeMemberConfigStore
}

func (s *adminFakeMemberStore) GetAuthConfig(context.Context) (*configstore.AuthConfig, error) {
	return &configstore.AuthConfig{
		AdminUserName: schemas.NewSecretVar("admin"),
		IsEnabled:     true,
	}, nil
}

func TestResetPasswordTokenAuditLogsActorAndNeverLogsToken(t *testing.T) {
	rec := &auditRecordingLogger{}
	prev := logger
	SetLogger(rec)
	t.Cleanup(func() { SetLogger(prev) })

	base := newFakeMemberConfigStore()
	user := seedActiveMember(t, base, "user-1", "alice@example.com", "OldPass123")
	base.memberships = []tables.TableTeamMember{{
		ID:         "m-1",
		TeamID:     "team-1",
		UserID:     user.ID,
		RoleInTeam: tables.TeamMemberRoleMember,
		Status:     tables.TeamMemberStatusActive,
	}}
	store := &adminFakeMemberStore{fakeMemberConfigStore: base}
	h := NewUserManagementHandler(store)

	ctx := &fasthttp.RequestCtx{}
	ctx.SetUserValue(schemas.IsLocalAdminContextKey, true)
	ctx.SetUserValue("user_id", "user-1")
	h.resetPasswordToken(ctx)
	require.Equal(t, fasthttp.StatusCreated, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))

	var resp struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &resp))
	require.NotEmpty(t, resp.Token)

	lines := rec.infoLines()
	joined := strings.Join(lines, "\n")
	for _, want := range []string{
		"event=user.reset_password_token",
		"actor_type=admin",
		`actor_id="admin"`,
		"outcome=success",
		`user_id="user-1"`,
		`purpose="password_reset"`,
		"invitation_id=",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("reset-token audit log missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, resp.Token) {
		t.Fatalf("reset-token audit log must never contain the invitation token:\n%s", joined)
	}
}

func TestMemberVirtualKeyAuditLogsMemberActorAndNeverSecret(t *testing.T) {
	rec := &auditRecordingLogger{}
	prev := logger
	SetLogger(rec)
	t.Cleanup(func() { SetLogger(prev) })

	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKUser(t, store, "user-2", "user2@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedOwnedMemberVK(t, store, "vk-1", "user-1", true)

	h := NewMemberVirtualKeyHandler(store, nil)
	ctx := callMemberVKAction(h, h.rotateVirtualKey, "user-1", "vk-1")
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))
	stored, err := store.GetVirtualKey(context.Background(), "vk-1")
	require.NoError(t, err)
	newSecret := stored.Value.GetValue()

	foreign := callMemberVKAction(h, h.rotateVirtualKey, "user-2", "vk-1")
	assert.Equal(t, fasthttp.StatusNotFound, foreign.Response.StatusCode())

	disable := callMemberVKAction(h, h.disableVirtualKey, "user-1", "vk-1")
	require.Equal(t, fasthttp.StatusOK, disable.Response.StatusCode(), "body: %s", string(disable.Response.Body()))

	// Seed a fresh active key so disable logs a success transition, not
	// just the already-disabled idempotent branch.
	seedOwnedMemberVK(t, store, "vk-2", "user-1", true)
	disable2 := callMemberVKAction(h, h.disableVirtualKey, "user-1", "vk-2")
	require.Equal(t, fasthttp.StatusOK, disable2.Response.StatusCode())

	lines := rec.infoLines()
	var sawRotateOK, sawRotateFail, sawDisableOK bool
	for _, line := range lines {
		if strings.Contains(line, newSecret) || strings.Contains(line, "sk-bf-old-") {
			t.Fatalf("audit log leaked a virtual key secret: %s", line)
		}
		if strings.Contains(line, "event=member_vk.rotate") && strings.Contains(line, "actor_type=member") &&
			strings.Contains(line, `actor_id="user-1"`) && strings.Contains(line, "outcome=success") &&
			strings.Contains(line, `vk_id="vk-1"`) {
			sawRotateOK = true
		}
		if strings.Contains(line, "event=member_vk.rotate") && strings.Contains(line, "actor_type=member") &&
			strings.Contains(line, `actor_id="user-2"`) && strings.Contains(line, "outcome=failure") &&
			strings.Contains(line, `vk_id="vk-1"`) {
			sawRotateFail = true
		}
		if strings.Contains(line, "event=member_vk.disable") && strings.Contains(line, "actor_type=member") &&
			strings.Contains(line, `actor_id="user-1"`) && strings.Contains(line, "outcome=success") &&
			strings.Contains(line, `vk_id="vk-2"`) {
			sawDisableOK = true
		}
	}
	if !sawRotateOK || !sawRotateFail || !sawDisableOK {
		t.Fatalf("missing expected audit lines (rotateOK=%v rotateFail=%v disableOK=%v): %v",
			sawRotateOK, sawRotateFail, sawDisableOK, lines)
	}
}
