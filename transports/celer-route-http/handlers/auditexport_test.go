package handlers

import (
	"context"
	"encoding/csv"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

func auditExportCtx(query string) *fasthttp.RequestCtx {
	var req fasthttp.Request
	req.Header.SetMethod(fasthttp.MethodGet)
	uri := "/api/audit-logs/export.csv"
	if query != "" {
		uri += "?" + query
	}
	req.SetRequestURI(uri)
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&req, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}, nil)
	return ctx
}

func parseAuditCSVBody(t *testing.T, ctx *fasthttp.RequestCtx) [][]string {
	t.Helper()
	r := csv.NewReader(strings.NewReader(string(ctx.Response.Body())))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	require.NoError(t, err, "body=%s", ctx.Response.Body())
	return records
}

func TestAuditExportCSVFiltersEscapesAndHidesSensitiveFields(t *testing.T) {
	store := newTestConfigStore(t)
	ctx := context.Background()

	// Persist through buildAuditLogRow with sensitive keys mixed in; only the
	// whitelisted fields may survive into the DB and CSV export.
	rowCtx := auditExportCtx("")
	row := buildAuditLogRow(rowCtx, store, auditEvent{
		ActorType:  tables.AuditActorTypeMember,
		ActorID:    "u-1",
		Action:     "invitation.create",
		TargetType: "invitation",
		TargetID:   "+inv-1",
		TeamID:     "team-a",
		Summary:    "=SUM(A1:A2)",
		Before: map[string]any{
			"role":       "member",
			"api_key":    "SENTINEL_API_KEY",
			"password":   "SENTINEL_PASSWORD",
			"token":      "SENTINEL_TOKEN",
			"value":      "SENTINEL_VALUE",
			"secret":     "SENTINEL_SECRET",
			"payload":    "SENTINEL_PAYLOAD",
			"actor_role": "platform-admin",
		},
		After: map[string]any{
			"role_in_team": "admin",
			"@cmd":         "ignored",
			"api_key":      "SENTINEL_AFTER_API_KEY",
		},
	})
	require.NoError(t, store.CreateAuditLog(ctx, row))

	other := buildAuditLogRow(rowCtx, store, auditEvent{
		ActorType:  tables.AuditActorTypeAdmin,
		ActorID:    "admin",
		Action:     "virtual_key.rotate",
		TargetType: "virtual_key",
		Summary:    "other action",
	})
	other.CreatedAt = row.CreatedAt.Add(time.Minute)
	require.NoError(t, store.CreateAuditLog(ctx, other))

	h := NewAuditLogsHandler(store)

	// Filtered export: only the surviving row, no sensitive sentinel anywhere.
	exCtx := auditExportCtx("action=invitation.create&team_id=team-a")
	h.exportCSV(exCtx)
	require.Equal(t, fasthttp.StatusOK, exCtx.Response.StatusCode(), "body=%s", exCtx.Response.Body())
	assert.Contains(t, string(exCtx.Response.Header.ContentType()), "text/csv")
	assert.Contains(t, string(exCtx.Response.Header.Peek("Content-Disposition")), "attachment")

	body := string(exCtx.Response.Body())
	for _, sentinel := range []string{"SENTINEL_API_KEY", "SENTINEL_PASSWORD", "SENTINEL_TOKEN", "SENTINEL_VALUE", "SENTINEL_SECRET", "SENTINEL_PAYLOAD", "SENTINEL_AFTER_API_KEY"} {
		assert.NotContains(t, body, sentinel, "export must never leak %s", sentinel)
	}
	assert.Contains(t, body, "invitation.create")
	assert.NotContains(t, body, "virtual_key.rotate", "action filter must apply")
	assert.Contains(t, body, "role_in_team")
	assert.Contains(t, body, "actor_role")

	records := parseAuditCSVBody(t, exCtx)
	require.GreaterOrEqual(t, len(records), 2)
	header := records[0]
	wantHeader := []string{
		"id", "created_at", "actor_type", "actor_id", "actor_email",
		"action", "target_type", "target_id", "team_id",
		"summary", "before_json", "after_json", "request_id", "ip",
	}
	assert.Equal(t, wantHeader, header)
	assert.Len(t, records, 2, "1 header + 1 filtered row")
	for i, cell := range records[1] {
		trimmed := strings.TrimLeft(cell, " \t\r\n")
		if trimmed == "" {
			continue
		}
		switch trimmed[0] {
		case '=', '+', '-', '@', '\t', '\r':
			t.Errorf("cell[%d]=%q was not formula-hardened", i, cell)
		}
	}
	// Specific known cells are prefixed with an apostrophe.
	targetIdx := 7
	summaryIdx := 9
	assert.Equal(t, "'+inv-1", records[1][targetIdx])
	assert.Equal(t, "'=SUM(A1:A2)", records[1][summaryIdx])
}

type auditExportCapStore struct {
	configstore.ConfigStore
	totalRows int64
	calls     []configstore.AuditLogQueryParams
}

func (s *auditExportCapStore) ListAuditLogs(_ context.Context, params configstore.AuditLogQueryParams) ([]tables.TableAuditLog, int64, error) {
	s.calls = append(s.calls, params)
	limit := params.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	start := params.Offset
	if int64(start) >= s.totalRows {
		return nil, s.totalRows, nil
	}
	end := start + limit
	if int64(end) > s.totalRows {
		end = int(s.totalRows)
	}
	rows := make([]tables.TableAuditLog, 0, end-start)
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := start; i < end; i++ {
		rows = append(rows, tables.TableAuditLog{
			ID:         fmt.Sprintf("row-%05d", i),
			ActorType:  tables.AuditActorTypeAdmin,
			ActorID:    "admin",
			Action:     "test.action",
			TargetType: "test",
			Summary:    "synthetic",
			CreatedAt:  base.Add(time.Duration(s.totalRows-int64(i)) * time.Second),
		})
	}
	return rows, s.totalRows, nil
}

func TestAuditExportCSVRespectsRowCapAndBatches(t *testing.T) {
	store := &auditExportCapStore{totalRows: maxAuditExportRows + 250}
	h := NewAuditLogsHandler(store)
	ctx := auditExportCtx("")
	h.exportCSV(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode())
	assert.Equal(t, "true", string(ctx.Response.Header.Peek("X-Audit-Export-Truncated")))

	records := parseAuditCSVBody(t, ctx)
	assert.Len(t, records, maxAuditExportRows+1, "header + capped rows")
	assert.Greater(t, len(store.calls), 1, "export must fetch in bounded pages")
	first := store.calls[0]
	assert.Equal(t, 0, first.Offset)
	assert.LessOrEqual(t, first.Limit, auditExportBatchSize)
	for _, call := range store.calls {
		assert.LessOrEqual(t, call.Limit, auditExportBatchSize)
	}
}

func TestAuditExportCSVRejectsBadTimeFilter(t *testing.T) {
	store := newTestConfigStore(t)
	h := NewAuditLogsHandler(store)
	ctx := auditExportCtx("start_time=not-a-time")
	h.exportCSV(ctx)
	assert.Equal(t, fasthttp.StatusBadRequest, ctx.Response.StatusCode())
}
