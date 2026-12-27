package handlers

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAuditActionCoverageChecklist guards the P1~P5a sensitive write paths:
// each required action string must still be present in a handler file that
// also calls persistAuditEvent. This is a lightweight code-level checklist on
// top of the behavioural audit tests; adding or renaming a sensitive action
// should update this table and docs/team/status.md's audit action list.
func TestAuditActionCoverageChecklist(t *testing.T) {
	type entry struct {
		file    string
		actions []string
	}
	checklist := []entry{
		{"adminusers.go", []string{"admin_user.create", "admin_user.update", "admin_user.reset_password", "admin_user.delete"}},
		{"session.go", []string{"admin_user.login", "admin_user.login_2fa_failed", "admin_user.password_changed", "admin_user.2fa_setup", "admin_user.2fa_enabled", "admin_user.2fa_disabled"}},
		{"sessions.go", []string{"session.revoke", "session.revoke_others"}},
		{"memberaccount.go", []string{"member.password_change", "member.logout_all"}},
		{"memberteams.go", []string{"team_member.leave"}},
		{"membervirtualkeys.go", []string{"member_vk.rotate", "member_vk.disable"}},
		{"memberselftest.go", []string{"virtual_key.self_test_token_issue", "virtual_key.self_test", "virtual_key.self_test_fail"}},
		{"invitations.go", []string{"invitation.create", "invitation.resend", "invitation.revoke", "invitation.accept", "invitation.decline", "team_member.role_change", "team_member.remove"}},
		{"invitationbatch.go", []string{"invitation.create", "invitation.batch_create"}},
		{"memberinvitations.go", []string{"invitation.accept", "invitation.decline"}},
		{"passwordresets.go", []string{"user.password_reset_accept", "user.password_reset_decline"}},
		{"keyrequests.go", []string{"key_request.approve", "key_request.reject"}},
		{"usermanagement.go", []string{"user.role_change", "user.status_change", "user.disable", "user.disable_vks", "user.reset_password_token", "user.delete"}},
		{"teamworkspace.go", []string{"team_member.role_change", "team_member.remove", "invitation.create", "invitation.resend", "invitation.revoke", "key_request.approve", "key_request.reject", "team_member_quota.upsert", "team_member_quota.delete"}},
		{"teammodelpolicies.go", []string{"team_model_policy.upsert", "team_model_policy.delete"}},
		{"teamalerts.go", []string{"alert_event.ack", "alert_event.silence"}},
		{"alerting.go", []string{"alert_rule.create", "alert_rule.update", "alert_rule.delete", "alert_rule.test", "alert_event.ack", "alert_event.silence"}},
		{"notificationchannels.go", []string{"notification_channel.test"}},
		{"provider_keys.go", []string{"provider_key.rotate"}},
		{"reports_standard_prices.go", []string{"standard_price.create", "standard_price.delete", "standard_price.sync", "team_pricing_profile.upsert", "team_pricing_profile.delete"}},
		{"reports_reconciliation.go", []string{"reconciliation.run", "reconciliation.apply"}},
		{"governance.go", []string{"team.create", "team.update", "team.delete", "virtual_key.create", "virtual_key.update", "virtual_key.rotate", "virtual_key.delete", "customer.create", "customer.update", "customer.delete", "model_config.create", "model_config.update", "model_config.delete"}},
	}
	for _, e := range checklist {
		raw, err := os.ReadFile(e.file)
		require.NoError(t, err, "read %s", e.file)
		src := string(raw)
		assert.Contains(t, src, "persistAuditEvent", "%s must persist audit events", e.file)
		for _, action := range e.actions {
			assert.Contains(t, src, `"`+action+`"`, "%s must emit audit action %q", e.file, action)
		}
	}
}

// TestAuditWhitelistExcludesSecretFields pins the audit diff whitelist against
// accidentally admitting credential/payload keys.
func TestAuditWhitelistExcludesSecretFields(t *testing.T) {
	forbidden := []string{
		"api_key", "apikey", "password", "current_password", "new_password", "password_hash", "token", "access_token", "refresh_token",
		"secret", "provider_key", "value", "virtual_key_value", "authorization", "cookie", "headers",
		"payload", "raw_request", "raw_response", "input_history", "output_message", "totp_secret",
		"backup_codes", "session_token", "link", "subject", "body", "recipient", "email_body",
		"email_subject", "base_url", "invitation_token",
	}
	for _, key := range forbidden {
		_, exists := auditAllowedFields[key]
		assert.Falsef(t, exists, "audit whitelist must not allow sensitive field %q", key)
	}
	// Known safe fields stay allowed.
	for _, key := range []string{"role", "role_in_team", "status", "reason", "purpose", "existing_account", "reconciliation_id", "ratio", "provider", "succeeded", "failed"} {
		_, exists := auditAllowedFields[key]
		assert.Truef(t, exists, "audit whitelist missing safe field %q", key)
	}
}

// TestStandardPriceCreateAuditCarriesOptionalReason verifies the additive
// request reason is recorded in the audit summary/after whitelist without a
// schema migration.
func TestStandardPriceCreateAuditCarriesOptionalReason(t *testing.T) {
	store := newStandardPriceTestStore(t)
	h := &StandardPriceHandler{store: store}
	payload := `{"provider":"openai","model":"gpt-4o","input_cost_per_million":1,"output_cost_per_million":2,"reason":"SENTINEL_REASON_Q4"}`
	ctx := newStandardPriceCtx("PUT", "/api/reports/standard-prices", payload)
	h.upsert(ctx)
	require.Equal(t, 200, ctx.Response.StatusCode(), string(ctx.Response.Body()))

	rows, total, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{Action: "standard_price.create"})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Summary, "reason")
	require.NotNil(t, rows[0].AfterJSON)
	assert.Contains(t, *rows[0].AfterJSON, "SENTINEL_REASON_Q4")
	assert.Contains(t, *rows[0].AfterJSON, `"reason"`)
	assert.False(t, strings.Contains(*rows[0].AfterJSON, "api_key"))
}
