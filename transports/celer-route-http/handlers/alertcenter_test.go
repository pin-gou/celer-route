package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

func TestAdminAlertRuleSeverityAndEventAckSilence(t *testing.T) {
	store := newAlertingHandlerTestStore(t)
	h := NewAlertingHandler(store, nil, nil)
	ctx := context.Background()

	// Invalid severity is rejected with a clear 400.
	bad := newWebhookRequestCtx(`{"name":"bad","scope_type":"global","metric":"budget_usage_percent","severity":"urgent","threshold":80,"comparison":"gte","cooldown_minutes":60,"status":"enabled"}`, nil)
	h.createAlertRule(bad)
	assert.Equal(t, fasthttp.StatusBadRequest, bad.Response.StatusCode(), "body: %s", bad.Response.Body())

	// Create with critical severity and verify it round-trips.
	createCtx := newWebhookRequestCtx(`{"name":"crit","scope_type":"team","scope_id":"team-a","metric":"rate_limit_rate","severity":"CRITICAL","threshold":10,"comparison":"gte","cooldown_minutes":60,"status":"enabled"}`, nil)
	h.createAlertRule(createCtx)
	require.Equal(t, fasthttp.StatusOK, createCtx.Response.StatusCode(), "body: %s", createCtx.Response.Body())
	rulePayload := decodeJSONResponse(t, createCtx)
	ruleID, _ := rulePayload["id"].(string)
	require.NotEmpty(t, ruleID)
	assert.Equal(t, tables.AlertSeverityCritical, rulePayload["severity"])

	// Update without severity preserves the existing critical severity.
	updateCtx := newWebhookRequestCtx(`{"name":"crit2","scope_type":"team","scope_id":"team-a","metric":"latency_p95_ms","threshold":1500,"comparison":"gte","cooldown_minutes":60,"status":"enabled"}`, map[string]string{"id": ruleID})
	h.updateAlertRule(updateCtx)
	require.Equal(t, fasthttp.StatusOK, updateCtx.Response.StatusCode(), "body: %s", updateCtx.Response.Body())
	updatedRule := decodeJSONResponse(t, updateCtx)
	assert.Equal(t, tables.AlertSeverityCritical, updatedRule["severity"], "omitted severity on update must not downgrade")

	// List rules filter by severity.
	listRulesCtx := newAlertingRequestCtx(fasthttp.MethodGet, "/api/alert-rules?severity=critical", "", nil)
	h.listAlertRules(listRulesCtx)
	require.Equal(t, fasthttp.StatusOK, listRulesCtx.Response.StatusCode(), "body: %s", listRulesCtx.Response.Body())
	assert.Equal(t, float64(1), decodeJSONResponse(t, listRulesCtx)["total"])
	listRulesBad := newAlertingRequestCtx(fasthttp.MethodGet, "/api/alert-rules?severity=bogus", "", nil)
	h.listAlertRules(listRulesBad)
	assert.Equal(t, fasthttp.StatusBadRequest, listRulesBad.Response.StatusCode())

	// Seed two events for different severities.
	now := time.Now().UTC()
	evCrit := &tables.TableAlertEvent{
		ID: "ev-crit", RuleID: ruleID, ScopeType: tables.AlertScopeTeam, ScopeID: "team-a",
		Event: string(tables.WebhookEventAlertRateLimitRate), Severity: tables.AlertSeverityCritical,
		MetricValue: 25, Threshold: 10, Message: "429 spike", DeliveryStatus: tables.AlertEventDeliveryStatusDelivered, TriggeredAt: now,
	}
	evInfo := &tables.TableAlertEvent{
		ID: "ev-info", RuleID: ruleID, ScopeType: tables.AlertScopeTeam, ScopeID: "team-b",
		Event: string(tables.WebhookEventAlertLatencyP95), Severity: tables.AlertSeverityInfo,
		MetricValue: 100, Threshold: 1500, Message: "ok", DeliveryStatus: tables.AlertEventDeliveryStatusSkipped, TriggeredAt: now.Add(-time.Minute),
	}
	require.NoError(t, store.CreateAlertEvent(ctx, evCrit))
	require.NoError(t, store.CreateAlertEvent(ctx, evInfo))

	// Event list filters severity/acknowledged.
	listCrit := newAlertingRequestCtx(fasthttp.MethodGet, "/api/alert-events?severity=critical", "", nil)
	h.listAlertEvents(listCrit)
	require.Equal(t, fasthttp.StatusOK, listCrit.Response.StatusCode(), "body: %s", listCrit.Response.Body())
	assert.Equal(t, float64(1), decodeJSONResponse(t, listCrit)["total"])
	listUnacked := newAlertingRequestCtx(fasthttp.MethodGet, "/api/alert-events?acknowledged=false", "", nil)
	h.listAlertEvents(listUnacked)
	assert.Equal(t, float64(2), decodeJSONResponse(t, listUnacked)["total"])
	listBadAck := newAlertingRequestCtx(fasthttp.MethodGet, "/api/alert-events?acknowledged=maybe", "", nil)
	h.listAlertEvents(listBadAck)
	assert.Equal(t, fasthttp.StatusBadRequest, listBadAck.Response.StatusCode())

	// Admin ack is idempotent and records actor type admin.
	ackCtx := newAlertingRequestCtx(fasthttp.MethodPost, "/api/alert-events/ev-crit/ack", "", map[string]string{"id": "ev-crit"})
	h.ackAlertEvent(ackCtx)
	require.Equal(t, fasthttp.StatusOK, ackCtx.Response.StatusCode(), "body: %s", ackCtx.Response.Body())
	acked := decodeJSONResponse(t, ackCtx)
	assert.Equal(t, tables.AlertSeverityCritical, acked["severity"])
	assert.Equal(t, tables.AlertAckActorAdmin, acked["acknowledged_by_type"])
	assert.Equal(t, "admin", acked["acknowledged_by_user_id"])
	firstAckAt, _ := acked["acknowledged_at"].(string)
	require.NotEmpty(t, firstAckAt)
	ackAgain := newAlertingRequestCtx(fasthttp.MethodPost, "/api/alert-events/ev-crit/ack", "", map[string]string{"id": "ev-crit"})
	h.ackAlertEvent(ackAgain)
	require.Equal(t, fasthttp.StatusOK, ackAgain.Response.StatusCode())
	assert.Equal(t, firstAckAt, decodeJSONResponse(t, ackAgain)["acknowledged_at"], "second ack must not overwrite first ack timestamp")

	// Silence validation: max 7d, past deadline, multiple params, bad JSON.
	for _, body := range []string{
		`{"duration_seconds":604801}`,
		`{"duration":"8d"}`,
		`{"until":"2000-01-01T00:00:00Z"}`,
		`{"duration_seconds":60,"until":"2099-01-01T00:00:00Z"}`,
		`{}`,
		`{"duration_seconds":0}`,
		`not-json`,
	} {
		badCtx := newAlertingRequestCtx(fasthttp.MethodPost, "/api/alert-events/ev-crit/silence", body, map[string]string{"id": "ev-crit"})
		h.silenceAlertEvent(badCtx)
		assert.Equal(t, fasthttp.StatusBadRequest, badCtx.Response.StatusCode(), "body %s -> %s", body, badCtx.Response.Body())
	}

	silenceCtx := newAlertingRequestCtx(fasthttp.MethodPost, "/api/alert-events/ev-crit/silence", `{"duration_seconds":3600}`, map[string]string{"id": "ev-crit"})
	h.silenceAlertEvent(silenceCtx)
	require.Equal(t, fasthttp.StatusOK, silenceCtx.Response.StatusCode(), "body: %s", silenceCtx.Response.Body())
	silenced := decodeJSONResponse(t, silenceCtx)
	silencedUntil, _ := silenced["silenced_until"].(string)
	require.NotEmpty(t, silencedUntil)
	parsed, err := time.Parse(time.RFC3339, silencedUntil)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().UTC().Add(time.Hour), parsed, 2*time.Minute)

	// Acknowledged filter now finds the acked event.
	listAcked := newAlertingRequestCtx(fasthttp.MethodGet, "/api/alert-events?acknowledged=true", "", nil)
	h.listAlertEvents(listAcked)
	assert.Equal(t, float64(1), decodeJSONResponse(t, listAcked)["total"])

	// Audit rows were persisted for ack and silence (no sensitive values).
	audits, total, err := store.ListAuditLogs(ctx, configstore.AuditLogQueryParams{Action: "alert_event.ack"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, audits, 1)
	assert.Equal(t, "alert_event", audits[0].TargetType)
	audits, total, err = store.ListAuditLogs(ctx, configstore.AuditLogQueryParams{Action: "alert_event.silence"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, audits, 1)
}

func TestTeamAlertCenterAuthorizationScopeAndOperations(t *testing.T) {
	store, h := seedTeamWorkspaceFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()

	mkRule := func(name, teamID, severity string) *tables.TableAlertRule {
		r := &tables.TableAlertRule{
			Name: name, ScopeType: tables.AlertScopeTeam, ScopeID: teamID,
			Metric: tables.AlertMetricBudgetUsagePercent, Severity: severity,
			Threshold: 80, Comparison: tables.AlertComparisonGTE, CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		}
		require.NoError(t, store.CreateAlertRule(ctx, r))
		return r
	}
	ruleA := mkRule("Team A budget", "team-a", tables.AlertSeverityCritical)
	ruleB := mkRule("Team B budget", "team-b", tables.AlertSeverityInfo)

	mkEvent := func(id, ruleID, scopeType, scopeID, severity string) {
		require.NoError(t, store.CreateAlertEvent(ctx, &tables.TableAlertEvent{
			ID: id, RuleID: ruleID, ScopeType: scopeType, ScopeID: scopeID,
			Event: string(tables.WebhookEventAlertBudgetThreshold), Severity: severity,
			MetricValue: 90, Threshold: 80, Message: "budget 90%",
			DeliveryStatus: tables.AlertEventDeliveryStatusDelivered, TriggeredAt: now,
		}))
	}
	mkEvent("ev-a-crit", ruleA.ID, tables.AlertScopeTeam, "team-a", tables.AlertSeverityCritical)
	mkEvent("ev-a-info", ruleA.ID, tables.AlertScopeTeam, "team-a", tables.AlertSeverityInfo)
	mkEvent("ev-b", ruleB.ID, tables.AlertScopeTeam, "team-b", tables.AlertSeverityCritical)
	// A team-scoped VK alert is NOT a team-scope event and must not leak into
	// the team alert center.
	mkEvent("ev-vk", ruleA.ID, tables.AlertScopeVirtualKey, "vk-team-a", tables.AlertSeverityCritical)

	// List authorization matrix.
	for _, tc := range []struct {
		name       string
		userID     string
		teamID     string
		uri        string
		wantStatus int
	}{
		{"owner list", "u-owner", "team-a", "/api/member/teams/team-a/alert-events", fasthttp.StatusOK},
		{"admin list", "u-admin", "team-a", "/api/member/teams/team-a/alert-events", fasthttp.StatusOK},
		{"member forbidden", "u-member", "team-a", "/api/member/teams/team-a/alert-events", fasthttp.StatusForbidden},
		{"non-member 404", "u-new", "team-a", "/api/member/teams/team-a/alert-events", fasthttp.StatusNotFound},
		{"cross-team 404", "u-other", "team-a", "/api/member/teams/team-a/alert-events", fasthttp.StatusNotFound},
		{"unknown team 404", "u-owner", "team-missing", "/api/member/teams/team-missing/alert-events", fasthttp.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := teamWorkspaceCtx(tc.userID, tc.teamID, fasthttp.MethodGet, tc.uri, "")
			h.listTeamAlertEvents(c)
			if c.Response.StatusCode() != tc.wantStatus {
				t.Fatalf("want %d got %d body=%s", tc.wantStatus, c.Response.StatusCode(), c.Response.Body())
			}
		})
	}

	// Team-scoped list excludes other-team + VK events.
	listCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/alert-events", "")
	h.listTeamAlertEvents(listCtx)
	require.Equal(t, fasthttp.StatusOK, listCtx.Response.StatusCode(), "body: %s", listCtx.Response.Body())
	payload := decodeJSONResponse(t, listCtx)
	assert.Equal(t, float64(2), payload["total"])
	events := payload["events"].([]any)
	for _, raw := range events {
		ev := raw.(map[string]any)
		assert.Equal(t, "team", ev["scope_type"])
		assert.Equal(t, "team-a", ev["scope_id"])
		assert.NotContains(t, ev, "channels", "team projection omits admin webhook metadata")
	}

	// Severity/acknowledged filters apply on team list.
	sevCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/alert-events?severity=critical", "")
	h.listTeamAlertEvents(sevCtx)
	assert.Equal(t, float64(1), decodeJSONResponse(t, sevCtx)["total"])
	ackCtxList := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/alert-events?acknowledged=true", "")
	h.listTeamAlertEvents(ackCtxList)
	assert.Equal(t, float64(0), decodeJSONResponse(t, ackCtxList)["total"])

	// Detail scope isolation: cross-team 404, own team 200.
	crossDetail := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/alert-events/ev-b", "")
	crossDetail.SetUserValue("id", "ev-b")
	h.getTeamAlertEvent(crossDetail)
	assert.Equal(t, fasthttp.StatusNotFound, crossDetail.Response.StatusCode())
	vkDetail := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/alert-events/ev-vk", "")
	vkDetail.SetUserValue("id", "ev-vk")
	h.getTeamAlertEvent(vkDetail)
	assert.Equal(t, fasthttp.StatusNotFound, vkDetail.Response.StatusCode())
	ownDetail := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/alert-events/ev-a-crit", "")
	ownDetail.SetUserValue("id", "ev-a-crit")
	h.getTeamAlertEvent(ownDetail)
	require.Equal(t, fasthttp.StatusOK, ownDetail.Response.StatusCode(), "body: %s", ownDetail.Response.Body())
	assert.Equal(t, "critical", decodeJSONResponse(t, ownDetail)["severity"])

	// Ack permissions + scope isolation.
	memberAck := teamWorkspaceCtx("u-member", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/alert-events/ev-a-crit/ack", "")
	memberAck.SetUserValue("id", "ev-a-crit")
	h.ackTeamAlertEvent(memberAck)
	assert.Equal(t, fasthttp.StatusForbidden, memberAck.Response.StatusCode())

	crossAck := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/alert-events/ev-b/ack", "")
	crossAck.SetUserValue("id", "ev-b")
	h.ackTeamAlertEvent(crossAck)
	assert.Equal(t, fasthttp.StatusNotFound, crossAck.Response.StatusCode())
	if ev, _ := store.GetAlertEventByID(ctx, "ev-b"); ev != nil {
		assert.Nil(t, ev.AcknowledgedAt, "cross-team ack must not mutate data")
	}

	ownerAck := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/alert-events/ev-a-crit/ack", "")
	ownerAck.SetUserValue("id", "ev-a-crit")
	h.ackTeamAlertEvent(ownerAck)
	require.Equal(t, fasthttp.StatusOK, ownerAck.Response.StatusCode(), "body: %s", ownerAck.Response.Body())
	acked := decodeJSONResponse(t, ownerAck)
	assert.Equal(t, "member", acked["acknowledged_by_type"])
	assert.Equal(t, "u-owner", acked["acknowledged_by_user_id"])

	// Silence permissions, max duration validation and cross-team isolation.
	memberSilence := teamWorkspaceCtx("u-member", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/alert-events/ev-a-crit/silence", `{"duration_seconds":60}`)
	memberSilence.SetUserValue("id", "ev-a-crit")
	h.silenceTeamAlertEvent(memberSilence)
	assert.Equal(t, fasthttp.StatusForbidden, memberSilence.Response.StatusCode())

	for _, body := range []string{`{"duration_seconds":604801}`, `{"duration":"30d"}`, `{"until":"2000-01-01T00:00:00Z"}`, `{}`} {
		badSilence := teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/alert-events/ev-a-info/silence", body)
		badSilence.SetUserValue("id", "ev-a-info")
		h.silenceTeamAlertEvent(badSilence)
		assert.Equal(t, fasthttp.StatusBadRequest, badSilence.Response.StatusCode(), "body %s -> %s", body, badSilence.Response.Body())
	}

	crossSilence := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/alert-events/ev-b/silence", `{"duration_seconds":60}`)
	crossSilence.SetUserValue("id", "ev-b")
	h.silenceTeamAlertEvent(crossSilence)
	assert.Equal(t, fasthttp.StatusNotFound, crossSilence.Response.StatusCode())

	adminSilence := teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/alert-events/ev-a-info/silence", `{"duration":"1h"}`)
	adminSilence.SetUserValue("id", "ev-a-info")
	h.silenceTeamAlertEvent(adminSilence)
	require.Equal(t, fasthttp.StatusOK, adminSilence.Response.StatusCode(), "body: %s", adminSilence.Response.Body())
	silenced := decodeJSONResponse(t, adminSilence)
	require.NotEmpty(t, silenced["silenced_until"])

	// Audit persisted with team scope for ack/silence.
	audits, total, err := store.ListAuditLogs(ctx, configstore.AuditLogQueryParams{TeamID: "team-a", Action: "alert_event.ack"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, audits, 1)
	assert.Equal(t, "alert_event", audits[0].TargetType)
	audits, total, err = store.ListAuditLogs(ctx, configstore.AuditLogQueryParams{TeamID: "team-a", Action: "alert_event.silence"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, audits, 1)

	// Team rules: read-only scoped list, no channels metadata; member 403/cross 404.
	rulesCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/alert-rules", "")
	h.listTeamAlertRules(rulesCtx)
	require.Equal(t, fasthttp.StatusOK, rulesCtx.Response.StatusCode(), "body: %s", rulesCtx.Response.Body())
	rulesPayload := decodeJSONResponse(t, rulesCtx)
	assert.Equal(t, float64(1), rulesPayload["total"])
	rulesList := rulesPayload["rules"].([]any)
	require.Len(t, rulesList, 1)
	ruleView := rulesList[0].(map[string]any)
	assert.Equal(t, ruleA.ID, ruleView["id"])
	assert.Equal(t, "critical", ruleView["severity"])
	assert.NotContains(t, ruleView, "channels")

	memberRules := teamWorkspaceCtx("u-member", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/alert-rules", "")
	h.listTeamAlertRules(memberRules)
	assert.Equal(t, fasthttp.StatusForbidden, memberRules.Response.StatusCode())
	otherRules := teamWorkspaceCtx("u-other", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/alert-rules", "")
	h.listTeamAlertRules(otherRules)
	assert.Equal(t, fasthttp.StatusNotFound, otherRules.Response.StatusCode())
}
