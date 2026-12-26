package handlers

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// MemberLogsHandler exposes the member self-service log metadata surface (P3 /
// D6) and the team-scoped owner/admin counterpart.
//
// Member session routes (memberMW):
//
//	GET /api/member/logs                — only rows whose user_id == session user
//	GET /api/member/logs/{log_id}       — same user_id scope applied in SQL
//	GET /api/member/teams/{team_id}/logs        — owner/admin, TeamIDs scope
//	GET /api/member/teams/{team_id}/logs/{log_id}
//
// Scope isolation is enforced in the SearchFilters passed to the log store — the
// handler never fetches an unscoped row and rejects it in memory. Rows are then
// projected through an explicit whitelist DTO: prompt/response payloads, provider
// key metadata, raw request/response bodies, tool/image/audio inputs, routing
// engine/plugin logs and metadata are never serialized. Error details are reduced
// to a status-code-derived category + generic message so upstream error bodies
// (which can echo prompts or credentials) never cross the wire.
//
// Query parameters are whitelisted: status (or error=true), model/model(s),
// provider/provider(s), request_id, virtual_key_id, start_time/end_time (and
// aliases start/end), limit/offset. Any other query parameter is ignored.
type MemberLogsHandler struct {
	store configstore.ConfigStore
	logs  memberLogsStore
}

// memberLogsStore is the narrow slice of logstore.LogStore this surface needs.
// The concrete logstore.LogStore satisfies it; tests can substitute a small fake.
type memberLogsStore interface {
	SearchLogs(ctx context.Context, filters logstore.SearchFilters, pagination logstore.PaginationOptions) (*logstore.SearchResult, error)
	GetStats(ctx context.Context, filters logstore.SearchFilters) (*logstore.SearchStats, error)
	GetHistogram(ctx context.Context, filters logstore.SearchFilters, bucketSizeSeconds int64) (*logstore.HistogramResult, error)
	GetTokenHistogram(ctx context.Context, filters logstore.SearchFilters, bucketSizeSeconds int64) (*logstore.TokenHistogramResult, error)
	GetCostHistogram(ctx context.Context, filters logstore.SearchFilters, bucketSizeSeconds int64) (*logstore.CostHistogramResult, error)
}

func NewMemberLogsHandler(store configstore.ConfigStore, logStore logstore.LogStore) *MemberLogsHandler {
	h := &MemberLogsHandler{store: store}
	if logStore != nil {
		h.logs = logStore
	}
	return h
}

func (h *MemberLogsHandler) RegisterRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/member/logs", lib.ChainMiddlewares(h.memberList, memberMW...))
	r.GET("/api/member/logs/{log_id}", lib.ChainMiddlewares(h.memberDetail, memberMW...))
	r.GET("/api/member/teams/{team_id}/logs", lib.ChainMiddlewares(h.teamList, memberMW...))
	r.GET("/api/member/teams/{team_id}/logs/{log_id}", lib.ChainMiddlewares(h.teamDetail, memberMW...))
}

// ---------------------------------------------------------------------------
// Safe projection DTO (explicit whitelist — never serialize logstore.Log)
// ---------------------------------------------------------------------------

type memberLogErrorView struct {
	StatusCode int    `json:"status_code"`
	Category   string `json:"category"`
	Message    string `json:"message"`
}

type memberLogView struct {
	ID                  string              `json:"id"`
	RequestID           string              `json:"request_id"`
	Timestamp           string              `json:"timestamp"`
	CreatedAt           string              `json:"created_at"`
	Model               string              `json:"model"`
	Provider            string              `json:"provider"`
	ProviderDisplayName string              `json:"provider_display_name,omitempty"`
	Alias               *string             `json:"alias,omitempty"`
	Object              string              `json:"object,omitempty"`
	Status              string              `json:"status"`
	StopReason          *string             `json:"stop_reason,omitempty"`
	LatencyMS           *float64            `json:"latency_ms,omitempty"`
	PromptTokens        int                 `json:"prompt_tokens"`
	CompletionTokens    int                 `json:"completion_tokens"`
	TotalTokens         int                 `json:"total_tokens"`
	Cost                *float64            `json:"cost,omitempty"`
	CostCurrency        string              `json:"cost_currency"`
	CostBasis           string              `json:"cost_basis"`
	CostAccuracy        string              `json:"cost_accuracy,omitempty"`
	Stream              bool                `json:"stream"`
	VirtualKeyID        *string             `json:"virtual_key_id,omitempty"`
	VirtualKeyName      *string             `json:"virtual_key_name,omitempty"`
	TeamID              *string             `json:"team_id,omitempty"`
	TeamName            *string             `json:"team_name,omitempty"`
	UserID              *string             `json:"user_id,omitempty"`
	UserDisplayName     string              `json:"user_display_name,omitempty"`
	ContentHidden       bool                `json:"content_hidden"`
	PayloadStripped     bool                `json:"payload_stripped"`
	Error               *memberLogErrorView `json:"error,omitempty"`
}

type memberLogProjectionOpts struct {
	userDisplayNames map[string]string
}

// memberErrorCategory maps an HTTP-ish status code to a fixed safe category and
// generic message. Raw upstream error bodies are deliberately never returned:
// they can contain prompts, provider URLs or credential fragments.
func memberErrorCategory(statusCode int) (category, message string) {
	switch {
	case statusCode == 400:
		return "request_error", "Invalid request"
	case statusCode == 401:
		return "invalid_key", "Invalid or inactive virtual key"
	case statusCode == 402:
		return "budget_exceeded", "Budget or quota exceeded"
	case statusCode == 403:
		return "policy_blocked", "Model or provider blocked by policy, or key disabled"
	case statusCode == 404:
		return "not_found", "Model or endpoint not found"
	case statusCode == 408:
		return "timeout", "Request timed out"
	case statusCode == 409:
		return "conflict", "Request conflict"
	case statusCode == 413:
		return "too_large", "Request payload too large"
	case statusCode == 422:
		return "invalid_request", "Request validation failed"
	case statusCode == 429:
		return "rate_limited", "Rate limit exceeded"
	case statusCode >= 500 && statusCode <= 599:
		return "upstream_error", "Upstream provider error"
	case statusCode >= 400 && statusCode <= 499:
		return "client_error", "Request rejected"
	default:
		return "request_failed", "Request failed"
	}
}

func projectMemberLogError(log *logstore.Log) *memberLogErrorView {
	if log == nil {
		return nil
	}
	if log.Status != "error" && log.ErrorDetailsParsed == nil {
		return nil
	}
	statusCode := 0
	if log.ErrorDetailsParsed != nil && log.ErrorDetailsParsed.StatusCode != nil {
		statusCode = *log.ErrorDetailsParsed.StatusCode
	}
	if statusCode <= 0 {
		statusCode = fasthttp.StatusInternalServerError
	}
	category, message := memberErrorCategory(statusCode)
	return &memberLogErrorView{StatusCode: statusCode, Category: category, Message: message}
}

func projectMemberLog(log *logstore.Log, opts memberLogProjectionOpts) *memberLogView {
	if log == nil {
		return nil
	}
	view := &memberLogView{
		ID:                  log.ID,
		RequestID:           log.ID,
		Timestamp:           log.Timestamp.UTC().Format(time.RFC3339),
		CreatedAt:           log.CreatedAt.UTC().Format(time.RFC3339),
		Model:               log.Model,
		Provider:            log.Provider,
		ProviderDisplayName: providerDisplayName(log.Provider),
		Alias:               log.Alias,
		Object:              log.Object,
		Status:              log.Status,
		StopReason:          log.StopReason,
		LatencyMS:           log.Latency,
		PromptTokens:        log.PromptTokens,
		CompletionTokens:    log.CompletionTokens,
		TotalTokens:         log.TotalTokens,
		Cost:                log.Cost,
		CostCurrency:        "USD",
		CostBasis:           "actual",
		CostAccuracy:        log.CostAccuracy,
		Stream:              log.Stream,
		VirtualKeyID:        log.VirtualKeyID,
		VirtualKeyName:      log.VirtualKeyName,
		TeamID:              log.TeamID,
		TeamName:            log.TeamName,
		UserID:              log.UserID,
		ContentHidden:       log.ContentHidden,
		PayloadStripped:     log.PayloadStripped,
		Error:               projectMemberLogError(log),
	}
	if log.UserID != nil && opts.userDisplayNames != nil {
		view.UserDisplayName = opts.userDisplayNames[*log.UserID]
	}
	return view
}

// ---------------------------------------------------------------------------
// Query parsing
// ---------------------------------------------------------------------------

func parseMemberLogTime(ctx *fasthttp.RequestCtx, primary, alias string) (*time.Time, error) {
	raw := strings.TrimSpace(string(ctx.QueryArgs().Peek(primary)))
	if raw == "" && alias != "" {
		raw = strings.TrimSpace(string(ctx.QueryArgs().Peek(alias)))
	}
	if raw == "" {
		return nil, nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			utc := parsed.UTC()
			return &utc, nil
		}
	}
	return nil, fmt.Errorf("%s must be an RFC3339 timestamp or YYYY-MM-DD", primary)
}

// parseMemberLogFilters parses only the D6-whitelisted query parameters. Any
// other parameter (content_search, metadata_*, user_ids, team_ids, ...) is
// ignored; identity/scope fields are always overwritten by the caller.
func parseMemberLogFilters(ctx *fasthttp.RequestCtx) (*logstore.SearchFilters, *logstore.PaginationOptions, error) {
	filters := &logstore.SearchFilters{}
	pagination := &logstore.PaginationOptions{SortBy: "timestamp", Order: "desc"}

	if raw := strings.TrimSpace(string(ctx.QueryArgs().Peek("status"))); raw != "" {
		statuses := parseCommaSeparated(raw)
		for _, status := range statuses {
			switch status {
			case "success", "error", "processing", "cancelled":
			default:
				return nil, nil, fmt.Errorf("invalid status %q", status)
			}
		}
		filters.Status = statuses
	} else if rawErr := strings.TrimSpace(string(ctx.QueryArgs().Peek("error"))); rawErr != "" {
		if isTrue, err := strconv.ParseBool(rawErr); err == nil && isTrue {
			filters.Status = []string{"error"}
		}
	}
	if providers := firstNonEmptyQuery(ctx, "provider", "providers"); providers != "" {
		filters.Providers = parseCommaSeparated(providers)
	}
	if models := firstNonEmptyQuery(ctx, "model", "models"); models != "" {
		filters.Models = parseCommaSeparated(models)
	}
	if requestID := strings.TrimSpace(string(ctx.QueryArgs().Peek("request_id"))); requestID != "" {
		filters.LogIDs = []string{requestID}
	}
	if vkID := firstNonEmptyQuery(ctx, "virtual_key_id", "virtual_key_ids"); vkID != "" {
		filters.VirtualKeyIDs = parseCommaSeparated(vkID)
	}
	start, err := parseMemberLogTime(ctx, "start_time", "start")
	if err != nil {
		return nil, nil, err
	}
	end, err := parseMemberLogTime(ctx, "end_time", "end")
	if err != nil {
		return nil, nil, err
	}
	if start != nil && end != nil && end.Before(*start) {
		return nil, nil, fmt.Errorf("end_time must not be before start_time")
	}
	filters.StartTime = start
	filters.EndTime = end

	limit := intFromQuery(ctx, "limit", 50)
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := intFromQuery(ctx, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	pagination.Limit = limit
	pagination.Offset = offset
	filters.MemberProjection = true
	return filters, pagination, nil
}

func firstNonEmptyQuery(ctx *fasthttp.RequestCtx, keys ...string) string {
	for _, key := range keys {
		if raw := strings.TrimSpace(string(ctx.QueryArgs().Peek(key))); raw != "" {
			return raw
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

func memberSessionUserID(ctx *fasthttp.RequestCtx) (string, bool) {
	userID, _ := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return "", false
	}
	return userID, true
}

func memberLogIDFromCtx(ctx *fasthttp.RequestCtx) string {
	raw := valueFromUserValue(ctx.UserValue("log_id"))
	if unescaped, err := urlPathUnescape(raw); err == nil {
		raw = unescaped
	}
	return strings.TrimSpace(raw)
}

func urlPathUnescape(raw string) (string, error) {
	// Kept local so the handler stays self-contained; fasthttp router already
	// decodes path values in most cases, this is defense in depth for IDs with
	// percent escapes.
	return fasthttpDecodePathSegment(raw)
}

func fasthttpDecodePathSegment(raw string) (string, error) {
	if raw == "" || !strings.Contains(raw, "%") {
		return raw, nil
	}
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] == '%' && i+2 < len(raw) {
			hi, ok1 := hexVal(raw[i+1])
			lo, ok2 := hexVal(raw[i+2])
			if ok1 && ok2 {
				b.WriteByte(hi<<4 | lo)
				i += 2
				continue
			}
		}
		b.WriteByte(raw[i])
	}
	return b.String(), nil
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

func (h *MemberLogsHandler) requireLogStore(ctx *fasthttp.RequestCtx) bool {
	if h.logs == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "log store unavailable")
		return false
	}
	return true
}

func (h *MemberLogsHandler) searchScoped(ctx context.Context, filters *logstore.SearchFilters, pagination *logstore.PaginationOptions) (*logstore.SearchResult, error) {
	return h.logs.SearchLogs(ctx, *filters, *pagination)
}

// memberList handles GET /api/member/logs — rows owned by the session user only.
func (h *MemberLogsHandler) memberList(ctx *fasthttp.RequestCtx) {
	userID, ok := memberSessionUserID(ctx)
	if !ok {
		return
	}
	if !h.requireLogStore(ctx) {
		return
	}
	filters, pagination, err := parseMemberLogFilters(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}
	// Identity scope is always forced server-side; historical rows with NULL
	// user_id are excluded by the SQL `user_id IN (...)` predicate.
	filters.UserIDs = []string{userID}
	result, err := h.searchScoped(ctx, filters, pagination)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to search logs")
		return
	}
	views := make([]memberLogView, 0, len(result.Logs))
	for i := range result.Logs {
		views = append(views, *projectMemberLog(&result.Logs[i], memberLogProjectionOpts{}))
	}
	SendJSON(ctx, map[string]any{
		"logs":          views,
		"total":         result.Pagination.TotalCount,
		"limit":         pagination.Limit,
		"offset":        pagination.Offset,
		"cost_basis":    "actual",
		"cost_currency": "USD",
	})
}

// memberDetail handles GET /api/member/logs/{log_id}. The same user_id scope is
// part of the SQL query (LogIDs + UserIDs); missing/foreign rows both return 404.
func (h *MemberLogsHandler) memberDetail(ctx *fasthttp.RequestCtx) {
	userID, ok := memberSessionUserID(ctx)
	if !ok {
		return
	}
	if !h.requireLogStore(ctx) {
		return
	}
	logID := memberLogIDFromCtx(ctx)
	if logID == "" {
		SendError(ctx, fasthttp.StatusNotFound, "Log not found")
		return
	}
	filters := &logstore.SearchFilters{
		UserIDs:          []string{userID},
		LogIDs:           []string{logID},
		MemberProjection: true,
	}
	pagination := &logstore.PaginationOptions{Limit: 1, SortBy: "timestamp", Order: "desc"}
	result, err := h.searchScoped(ctx, filters, pagination)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load log")
		return
	}
	if result == nil || len(result.Logs) == 0 {
		SendError(ctx, fasthttp.StatusNotFound, "Log not found")
		return
	}
	SendJSON(ctx, map[string]any{
		"log":           projectMemberLog(&result.Logs[0], memberLogProjectionOpts{}),
		"cost_basis":    "actual",
		"cost_currency": "USD",
	})
}

// teamList handles GET /api/member/teams/{team_id}/logs. Access follows the D1
// team workspace gate: non-member / cross-team / unknown team -> 404, active
// ordinary member -> 403, active owner/admin -> allowed. Team scope uses the
// same SearchFilters.TeamIDs predicate as the admin team cost reports
// (logs.team_id = team, plus the multi-team team_ids array on Postgres).
func (h *MemberLogsHandler) teamList(ctx *fasthttp.RequestCtx) {
	access, ok := resolveTeamWorkspaceAccessFor(ctx, h.store)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	if !h.requireLogStore(ctx) {
		return
	}
	filters, pagination, err := parseMemberLogFilters(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}
	filters.TeamIDs = []string{access.teamID}
	result, err := h.searchScoped(ctx, filters, pagination)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to search logs")
		return
	}
	displayNames := h.resolveLogUserDisplayNames(ctx, result.Logs)
	views := make([]memberLogView, 0, len(result.Logs))
	for i := range result.Logs {
		views = append(views, *projectMemberLog(&result.Logs[i], memberLogProjectionOpts{userDisplayNames: displayNames}))
	}
	SendJSON(ctx, map[string]any{
		"logs":          views,
		"total":         result.Pagination.TotalCount,
		"limit":         pagination.Limit,
		"offset":        pagination.Offset,
		"team_id":       access.teamID,
		"cost_basis":    "actual",
		"cost_currency": "USD",
	})
}

// teamDetail handles GET /api/member/teams/{team_id}/logs/{log_id}.
func (h *MemberLogsHandler) teamDetail(ctx *fasthttp.RequestCtx) {
	access, ok := resolveTeamWorkspaceAccessFor(ctx, h.store)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	if !h.requireLogStore(ctx) {
		return
	}
	logID := memberLogIDFromCtx(ctx)
	if logID == "" {
		SendError(ctx, fasthttp.StatusNotFound, "Log not found")
		return
	}
	filters := &logstore.SearchFilters{
		TeamIDs:          []string{access.teamID},
		LogIDs:           []string{logID},
		MemberProjection: true,
	}
	pagination := &logstore.PaginationOptions{Limit: 1, SortBy: "timestamp", Order: "desc"}
	result, err := h.searchScoped(ctx, filters, pagination)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load log")
		return
	}
	if result == nil || len(result.Logs) == 0 {
		SendError(ctx, fasthttp.StatusNotFound, "Log not found")
		return
	}
	displayNames := h.resolveLogUserDisplayNames(ctx, result.Logs)
	SendJSON(ctx, map[string]any{
		"log":           projectMemberLog(&result.Logs[0], memberLogProjectionOpts{userDisplayNames: displayNames}),
		"team_id":       access.teamID,
		"cost_basis":    "actual",
		"cost_currency": "USD",
	})
}

func (h *MemberLogsHandler) resolveLogUserDisplayNames(ctx context.Context, logs []logstore.Log) map[string]string {
	names := make(map[string]string)
	if h.store == nil {
		return names
	}
	for i := range logs {
		uid := logs[i].UserID
		if uid == nil || *uid == "" {
			continue
		}
		if _, ok := names[*uid]; ok {
			continue
		}
		user, err := h.store.GetUserByID(ctx, *uid)
		if err != nil || user == nil {
			continue
		}
		if user.DisplayName != "" {
			names[*uid] = user.DisplayName
		} else {
			names[*uid] = user.Email
		}
	}
	return names
}

// ---------------------------------------------------------------------------
// Team health overview (additive field on GET /api/member/teams/{team_id}/overview)
// ---------------------------------------------------------------------------

// buildTeamLogHealth computes a bounded N-day health summary strictly scoped to
// the team via SearchFilters.TeamIDs. It reads only aggregates from the existing
// logstore histogram/stats paths — no new table, no hot-path work.
func buildTeamLogHealth(ctx context.Context, logs memberLogsStore, teamID string, days int, now time.Time) (map[string]any, error) {
	if logs == nil {
		return nil, errors.New("log store unavailable")
	}
	if days <= 0 {
		days = 7
	}
	now = now.UTC()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(days - 1))
	filters := logstore.SearchFilters{TeamIDs: []string{teamID}, StartTime: &start, EndTime: &now}

	stats, err := logs.GetStats(ctx, filters)
	if err != nil {
		return nil, err
	}
	if stats == nil {
		stats = &logstore.SearchStats{}
	}
	bucketSeconds := int64(24 * 3600)
	countHist, err := logs.GetHistogram(ctx, filters, bucketSeconds)
	if err != nil {
		return nil, err
	}
	tokenHist, err := logs.GetTokenHistogram(ctx, filters, bucketSeconds)
	if err != nil {
		return nil, err
	}
	costHist, err := logs.GetCostHistogram(ctx, filters, bucketSeconds)
	if err != nil {
		return nil, err
	}

	type dayBucket struct {
		Date         string  `json:"date"`
		RequestCount int64   `json:"request_count"`
		Success      int64   `json:"success"`
		Error        int64   `json:"error"`
		Cancelled    int64   `json:"cancelled"`
		PromptTokens int64   `json:"prompt_tokens"`
		TotalTokens  int64   `json:"total_tokens"`
		TotalCost    float64 `json:"total_cost"`
	}
	byDate := make(map[string]*dayBucket, days)
	order := make([]string, 0, days)
	for d := 0; d < days; d++ {
		key := start.AddDate(0, 0, d).Format("2006-01-02")
		byDate[key] = &dayBucket{Date: key}
		order = append(order, key)
	}
	bucketFor := func(ts time.Time) *dayBucket {
		key := ts.UTC().Format("2006-01-02")
		if b, ok := byDate[key]; ok {
			return b
		}
		// Clamp buckets outside the day grid (e.g. timezone-edge) to the nearest
		// bucket so totals are not silently dropped.
		b := &dayBucket{Date: key}
		byDate[key] = b
		order = append(order, key)
		return b
	}
	if countHist != nil {
		for _, b := range countHist.Buckets {
			db := bucketFor(b.Timestamp)
			db.RequestCount += b.Count
			db.Success += b.Success
			db.Error += b.Error
			db.Cancelled += b.Cancelled
		}
	}
	if tokenHist != nil {
		for _, b := range tokenHist.Buckets {
			db := bucketFor(b.Timestamp)
			db.PromptTokens += b.PromptTokens
			db.TotalTokens += b.TotalTokens
		}
	}
	if costHist != nil {
		for _, b := range costHist.Buckets {
			db := bucketFor(b.Timestamp)
			db.TotalCost += b.TotalCost
		}
	}
	daily := make([]dayBucket, 0, len(order))
	for _, key := range order {
		daily = append(daily, *byDate[key])
	}

	successRate := stats.SuccessRate
	errorRate := 0.0
	if successRate > 0 && successRate <= 100 {
		errorRate = 100 - successRate
	}
	return map[string]any{
		"available":          true,
		"window_days":        days,
		"window_start":       start.Format(time.RFC3339),
		"window_end":         now.Format(time.RFC3339),
		"total_requests":     stats.TotalRequests,
		"success_rate":       successRate,
		"error_rate":         errorRate,
		"average_latency_ms": stats.AverageLatency,
		"prompt_tokens":      stats.PromptTokens,
		"completion_tokens":  stats.CompletionTokens,
		"total_tokens":       stats.TotalTokens,
		"total_cost":         stats.TotalCost,
		"cost_basis":         "actual",
		"cost_currency":      "USD",
		"daily":              daily,
	}, nil
}
