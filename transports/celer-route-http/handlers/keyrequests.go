package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
	"gorm.io/gorm"
)

// KeyRequestHandler exposes member-side "submit request" + admin-side
// "approve / reject" endpoints. Approval is NOT side-effect free: for a
// join_team request, approving it creates an active team_members row when the
// user has no existing membership, or restores a removed row back to active
// member in place (see approve), so the applicant gains team access
// immediately — the request row is not just a status flip. VK creation is
// still left to the existing /api/governance/virtual-keys POST handler so
// admin remains the sole owner of VK lifecycle — see
// temp/team/01-identity/flows.md flow 1.5 + flow 2.

// errJoinTeamInvited marks a join_team approval blocked because the user has
// a pending invitation row: activating an invited membership through approval
// would bypass the accept-invitation flow, and marking the request approved
// while leaving the row invited is a silent no-op. The handler maps it to 409.
var errJoinTeamInvited = errors.New("user has a pending invitation to this team; accept the invitation instead")
type KeyRequestHandler struct {
	store configstore.ConfigStore
	// governanceManager is optional. When present, an approved extend_quota
	// grant is reloaded into the in-memory governance store so enforcement
	// starts immediately instead of waiting for the next boot/config reload.
	governanceManager GovernanceManager
}

// NewKeyRequestHandler builds the handler. store must be non-nil. The optional
// governance manager is the same one GovernanceHandler uses; tests and
// non-governance builds may omit it.
func NewKeyRequestHandler(store configstore.ConfigStore, managers ...GovernanceManager) *KeyRequestHandler {
	h := &KeyRequestHandler{store: store}
	for _, manager := range managers {
		if manager != nil {
			h.governanceManager = manager
			break
		}
	}
	return h
}

// RegisterRoutes wires three endpoint families:
//   - /api/member/key-requests (member session) — submit + list "mine" + cancel
//   - /api/governance/key-requests (admin session) — list all + decide
func (h *KeyRequestHandler) RegisterRoutes(r *router.Router, adminMW []schemas.BifrostHTTPMiddleware, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.POST("/api/member/key-requests", lib.ChainMiddlewares(h.submit, memberMW...))
	r.GET("/api/member/key-requests", lib.ChainMiddlewares(h.listMine, memberMW...))
	r.POST("/api/member/key-requests/{req_id}/cancel", lib.ChainMiddlewares(h.cancel, memberMW...))
	r.GET("/api/governance/key-requests", lib.ChainMiddlewares(h.listAll, adminMW...))
	r.POST("/api/governance/key-requests/{req_id}/approve", lib.ChainMiddlewares(h.approve, adminMW...))
	r.POST("/api/governance/key-requests/{req_id}/reject", lib.ChainMiddlewares(h.reject, adminMW...))
}

// submit handles POST /api/member/key-requests. kind comes from the
// three values in tables.KeyRequestKind*; requested_models + budget_limit
// are optional and only validated against the relevant kind.
//
// Authorization (Phase C-2 / C2-fix): the caller may only target a team
// they have a legitimate relationship with. Without this rule any
// authenticated member could file a join_team request against an
// arbitrary team_id and, on admin approval, leverage the auto-create
// membership side-effect in approve() to acquire team access they were
// never invited to. The rule is intentionally asymmetric:
//
//   - join_team: caller must NOT be an active member. The legitimate
//     path into a team is the invitation flow; the self-service
//     request exists only to surface "I want in" to admin.
//   - extend_quota / add_vk: caller MUST already be an active member.
//     A non-member has nothing to extend and nothing to add a VK to.
//
// Returns 409 for the join_team-already-member case (the user's status
// conflicts with what they asked for) and 403 for the missing-membership
// case (the caller is forbidden from requesting against this team).
func (h *KeyRequestHandler) submit(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	payload := struct {
		Kind            string   `json:"kind"`
		Purpose         string   `json:"purpose"`
		TeamID          string   `json:"team_id"`
		RequestedModels []string `json:"requested_models,omitempty"`
		BudgetLimit     *float64 `json:"budget_limit,omitempty"`
		ResetDuration   string   `json:"reset_duration,omitempty"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	purpose := strings.TrimSpace(payload.Purpose)
	if payload.Kind == "" || purpose == "" || payload.TeamID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "kind, purpose, and team_id are required")
		return
	}
	switch payload.Kind {
	case tables.KeyRequestKindJoinTeam, tables.KeyRequestKindExtendQuota, tables.KeyRequestKindAddVK:
	default:
		SendError(ctx, fasthttp.StatusBadRequest, "kind must be join_team, extend_quota, or add_vk")
		return
	}
	// reset_duration is optional and additive. When provided it must parse to a
	// positive duration using the same grammar as budget reset windows; an empty
	// or whitespace-only value is treated as "not provided" (stored as NULL).
	resetDuration := strings.TrimSpace(payload.ResetDuration)
	if resetDuration != "" {
		if d, err := tables.ParseDuration(resetDuration); err != nil || d <= 0 {
			SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("invalid reset_duration (must be a positive duration): %s", resetDuration))
			return
		}
	}

	// Authorization gate: confirm the caller's membership state matches
	// the kind's expectation. We deliberately check via
	// GetTeamMembership (single-row lookup keyed by the unique index)
	// rather than GetUserTeamMemberships so an unrelated team membership
	// cannot accidentally satisfy this check. The store returns
	// (nil, nil) when no row exists, so a missing membership is a clean
	// "no access" rather than an error path.
	membership, err := h.store.GetTeamMembership(ctx, payload.TeamID, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to look up team membership: %v", err))
		return
	}
	switch payload.Kind {
	case tables.KeyRequestKindJoinTeam:
		// Already an active member (including pending/invited) cannot
		// legitimately file a fresh join request. The legitimate path
		// for "I want in" without an invite is the request itself; the
		// path from invite to active membership is accept-invitation.
		if membership != nil && membership.Status != tables.TeamMemberStatusRemoved {
			SendError(ctx, fasthttp.StatusConflict, fmt.Sprintf("already a member of this team (status=%s); accept your invitation or contact admin instead of filing a duplicate request", membership.Status))
			return
		}
	case tables.KeyRequestKindExtendQuota, tables.KeyRequestKindAddVK:
		// Quota extensions and new VKs only make sense inside a team
		// the caller already belongs to. A non-member has no team-
		// scoped budget or VK to extend.
		if membership == nil || membership.Status != tables.TeamMemberStatusActive {
			SendError(ctx, fasthttp.StatusForbidden, "must be an active member of this team to file this request")
			return
		}
	}

	now := time.Now().UTC()
	req := &tables.TableKeyRequest{
		ID:        uuid.New().String(),
		UserID:    userID,
		TeamID:    payload.TeamID,
		Kind:      payload.Kind,
		Purpose:   purpose,
		Status:    tables.KeyRequestStatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if len(payload.RequestedModels) > 0 {
		// Stash as JSON so the admin UI can re-render the requested model
		// list without us having to add a join table.
		raw, _ := json.Marshal(payload.RequestedModels)
		s := string(raw)
		req.RequestedModels = &s
	}
	if payload.BudgetLimit != nil {
		req.BudgetLimit = payload.BudgetLimit
	}
	if resetDuration != "" {
		req.ResetDuration = &resetDuration
	}
	if err := h.store.CreateKeyRequest(ctx, req); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to create key request: %v", err))
		return
	}
	SendJSONWithStatus(ctx, map[string]any{
		"key_request": h.viewForRequest(ctx, req),
		"message":     "Key request submitted",
	}, fasthttp.StatusCreated)
}

// parseKeyRequestKindFilter reads the optional `kind` query param. An empty
// value means "any kind"; an unknown value is rejected (ok=false) so the
// caller returns 400 instead of silently ignoring the filter.
func parseKeyRequestKindFilter(ctx *fasthttp.RequestCtx) (string, bool) {
	kind := string(ctx.QueryArgs().Peek("kind"))
	if kind == "" {
		return "", true
	}
	switch kind {
	case tables.KeyRequestKindJoinTeam, tables.KeyRequestKindExtendQuota, tables.KeyRequestKindAddVK:
		return kind, true
	default:
		return "", false
	}
}

// listMine handles GET /api/member/key-requests. Scoped to the current
// member so the UI can render "my requests" without an admin filter.
func (h *KeyRequestHandler) listMine(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	status := string(ctx.QueryArgs().Peek("status"))
	kind, ok := parseKeyRequestKindFilter(ctx)
	if !ok {
		SendError(ctx, fasthttp.StatusBadRequest, "kind must be join_team, extend_quota, or add_vk")
		return
	}
	limit := intFromQuery(ctx, "limit", 50)
	offset := intFromQuery(ctx, "offset", 0)
	if limit > 200 {
		limit = 200
	}
	if limit < 1 {
		limit = 50
	}
	rows, total, err := h.store.ListKeyRequests(ctx, status, kind, userID, "", limit, offset)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list key requests: %v", err))
		return
	}
	teamNames := h.resolveTeamNames(ctx, rows)
	vkNames := h.resolveVirtualKeyNames(ctx, rows)
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, keyRequestView(&rows[i], teamNames[rows[i].TeamID], virtualKeyNameOf(&rows[i], vkNames)))
	}
	SendJSON(ctx, map[string]any{
		"key_requests": out,
		"total":        total,
		"limit":        limit,
		"offset":       offset,
	})
}

// listAll handles GET /api/governance/key-requests. Admin can filter by
// status / kind / user / team independently; missing filters default to
// "any". The kind filter is applied in the store query so total and
// pagination stay accurate across pages.
func (h *KeyRequestHandler) listAll(ctx *fasthttp.RequestCtx) {
	status := string(ctx.QueryArgs().Peek("status"))
	kind, ok := parseKeyRequestKindFilter(ctx)
	if !ok {
		SendError(ctx, fasthttp.StatusBadRequest, "kind must be join_team, extend_quota, or add_vk")
		return
	}
	userID := string(ctx.QueryArgs().Peek("user_id"))
	teamID := string(ctx.QueryArgs().Peek("team_id"))
	limit := intFromQuery(ctx, "limit", 50)
	offset := intFromQuery(ctx, "offset", 0)
	if limit > 500 {
		limit = 500
	}
	if limit < 1 {
		limit = 50
	}
	rows, total, err := h.store.ListKeyRequests(ctx, status, kind, userID, teamID, limit, offset)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list key requests: %v", err))
		return
	}
	teamNames := h.resolveTeamNames(ctx, rows)
	vkNames := h.resolveVirtualKeyNames(ctx, rows)
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, keyRequestView(&rows[i], teamNames[rows[i].TeamID], virtualKeyNameOf(&rows[i], vkNames)))
	}
	SendJSON(ctx, map[string]any{
		"key_requests": out,
		"total":        total,
		"limit":        limit,
		"offset":       offset,
	})
}

// approve handles POST /api/governance/key-requests/:req_id/approve.
// Side effects by kind:
//   - join_team: create the team_members row (status=active) when absent, or
//     restore a removed row back to active/member (refreshing joined_at); an
//     invited row is a 409 rather than a silent status-only approval. The
//     membership change and key_request update share one transaction.
//   - extend_quota: when the body carries a complete grant
//     (budget_limit + reset_duration), create/update the member's
//     user-scoped wildcard model config so the approval actually takes
//     effect. Without those fields the request is only marked approved.
//   - add_vk: admin still has to press the "create VK" button separately;
//     we only stamp approved_by + decision_note and the downstream call
//     back-fills virtual_key_id via the backfillVK helper below.
//
// Optional body:
//
//	{
//	  "virtual_key_id": "optional",
//	  "decision_note": "optional",
//	  "budget_limit": 10.0,      // extend_quota only; requires reset_duration
//	  "reset_duration": "1M"     // extend_quota only; requires budget_limit
//	}
//
// virtual_key_id is only relevant for extend_quota / add_vk.
func (h *KeyRequestHandler) approve(ctx *fasthttp.RequestCtx) {
	reqID := ctx.UserValue("req_id").(string)
	if reqID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "request id is required")
		return
	}
	payload := struct {
		VirtualKeyID  string   `json:"virtual_key_id,omitempty"`
		DecisionNote  string   `json:"decision_note,omitempty"`
		BudgetLimit   *float64 `json:"budget_limit,omitempty"`
		ResetDuration string   `json:"reset_duration,omitempty"`
	}{}
	if len(ctx.PostBody()) > 0 {
		if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
			return
		}
	}
	// A grant is two halves of one statement: a limit with no window (or vice
	// versa) is ambiguous, so reject rather than silently ignoring half of it.
	hasLimit := payload.BudgetLimit != nil
	resetDuration := strings.TrimSpace(payload.ResetDuration)
	hasDuration := resetDuration != ""
	if hasLimit != hasDuration {
		SendError(ctx, fasthttp.StatusBadRequest, "budget_limit and reset_duration must be provided together")
		return
	}

	req, err := h.store.GetKeyRequestByID(ctx, reqID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load key request: %v", err))
		return
	}
	if req == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Key request not found")
		return
	}
	if req.IsTerminal() {
		SendError(ctx, fasthttp.StatusConflict, "Key request already decided")
		return
	}
	if hasLimit && req.Kind != tables.KeyRequestKindExtendQuota {
		SendError(ctx, fasthttp.StatusBadRequest, "budget_limit and reset_duration are only supported for extend_quota requests")
		return
	}

	// Validate the grant before touching any state. The owner check keeps a
	// dangling scope_id from being created: user-scoped model configs carry no
	// FK on scope_id, so an orphan would be invisible to the governance store.
	applyQuota := hasLimit && req.Kind == tables.KeyRequestKindExtendQuota
	if applyQuota {
		user, err := h.store.GetUserByID(ctx, req.UserID)
		if err != nil {
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load user: %v", err))
			return
		}
		if user == nil {
			SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("User '%s' not found", req.UserID))
			return
		}
		grant := newBudgetFromRequest(CreateBudgetRequest{MaxLimit: *payload.BudgetLimit, ResetDuration: resetDuration}, false)
		if err := validateBudget(&grant); err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid quota grant: %v", err))
			return
		}
	}

	approver := h.adminUserIDFromContext(ctx)
	now := time.Now().UTC()
	req.MarkApproved(approver, payload.DecisionNote, now)
	if payload.VirtualKeyID != "" {
		req.VirtualKeyID = &payload.VirtualKeyID
	}

	// join_team side effect: resolve/create/restore the membership row and
	// mark the request approved in ONE transaction, so an error can never
	// leave "approved but membership unchanged" (or the reverse). VK creation
	// and re-enabling old team-scoped keys remain separate admin actions — a
	// removed member rejoining gets a fresh active membership but their old
	// deactivated VKs stay off until an admin (or the member) creates/enables
	// one.
	if req.Kind == tables.KeyRequestKindJoinTeam {
		err := h.store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
			existing, err := h.store.GetTeamMembership(ctx, req.TeamID, req.UserID)
			if err != nil {
				return err
			}
			switch {
			case existing == nil:
				member := &tables.TableTeamMember{
					ID:         uuid.New().String(),
					TeamID:     req.TeamID,
					UserID:     req.UserID,
					RoleInTeam: tables.TeamMemberRoleMember,
					Status:     tables.TeamMemberStatusActive,
					JoinedAt:   now,
					CreatedAt:  now,
					UpdatedAt:  now,
				}
				if err := h.store.CreateTeamMember(ctx, member, tx); err != nil {
					return err
				}
			case existing.Status == tables.TeamMemberStatusInvited:
				return errJoinTeamInvited
			case existing.Status == tables.TeamMemberStatusRemoved:
				if err := h.store.RestoreTeamMemberForJoin(ctx, req.TeamID, req.UserID, now, tx); err != nil {
					return err
				}
			case existing.Status == tables.TeamMemberStatusActive:
				// Already active: approval is idempotent with respect to the
				// membership row. Do not create a duplicate or rewrite role.
			default:
				return fmt.Errorf("unsupported team membership status %q", existing.Status)
			}
			return h.store.UpdateKeyRequest(ctx, req, tx)
		})
		if err != nil {
			switch {
			case errors.Is(err, errJoinTeamInvited):
				SendError(ctx, fasthttp.StatusConflict, err.Error())
			case errors.Is(err, configstore.ErrNotFound):
				SendError(ctx, fasthttp.StatusConflict, "Team membership changed while approving; retry")
			default:
				SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to approve join_team request: %v", err))
			}
			return
		}
		SendJSON(ctx, map[string]any{
			"key_request":          h.viewForRequest(ctx, req),
			"message":              "Key request approved",
			"member_quota_applied": false,
		})
		return
	}

	if applyQuota {
		mcID, err := h.applyMemberQuota(ctx, req.UserID, *payload.BudgetLimit, resetDuration)
		if err != nil {
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to apply member quota: %v", err))
			return
		}
		// Load the grant into the store that enforces spend. Non-fatal: the row
		// is committed, and a failed reload is corrected by the next config load.
		if h.governanceManager != nil {
			if _, err := h.governanceManager.ReloadModelConfig(ctx, mcID); err != nil {
				logger.Error("failed to reload member quota model config %s in memory: %v", mcID, err)
			}
		}
	}

	if err := h.store.UpdateKeyRequest(ctx, req); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update key request: %v", err))
		return
	}
	SendJSON(ctx, map[string]any{
		"key_request":          h.viewForRequest(ctx, req),
		"message":              "Key request approved",
		"member_quota_applied": applyQuota,
	})
}

// applyMemberQuota creates or updates the wildcard user-scoped model config
// that expresses a member's LLM-inference quota (scope=user, scope_id=<user>,
// model_name="*", provider=nil). A grant is a single budget — one limit for one
// reset window — so an existing config's extra budgets are removed and the
// remaining one is updated in place. Usage is runtime-owned and carried forward
// by UpdateBudget, so approving a top-up never resets what the member already
// spent.
func (h *KeyRequestHandler) applyMemberQuota(ctx context.Context, userID string, limit float64, resetDuration string) (string, error) {
	scopeID := userID
	mc, err := h.store.GetModelConfig(ctx, tables.ModelConfigScopeUser, &scopeID, tables.ModelConfigAllModels, nil)
	if err != nil && !errors.Is(err, configstore.ErrNotFound) {
		return "", err
	}
	// mcID is what the caller reloads into the in-memory store.
	mcID := ""
	if mc != nil {
		mcID = mc.ID
	}
	now := time.Now().UTC()
	err = h.store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
		if mc == nil {
			mc = &tables.TableModelConfig{
				ID:        uuid.NewString(),
				ModelName: tables.ModelConfigAllModels,
				Scope:     tables.ModelConfigScopeUser,
				ScopeID:   &scopeID,
				CreatedAt: now,
				UpdatedAt: now,
			}
			mcID = mc.ID
			if err := h.store.CreateModelConfig(ctx, mc, tx); err != nil {
				return err
			}
			budget := newBudgetFromRequest(CreateBudgetRequest{MaxLimit: limit, ResetDuration: resetDuration}, mc.CalendarAligned)
			budget.ModelConfigID = &mc.ID
			return h.store.CreateBudget(ctx, &budget, tx)
		}

		var keep *tables.TableBudget
		for i := range mc.Budgets {
			if keep == nil {
				b := mc.Budgets[i]
				keep = &b
				continue
			}
			if err := h.store.DeleteBudget(ctx, mc.Budgets[i].ID, tx); err != nil {
				return err
			}
		}
		if keep == nil {
			budget := newBudgetFromRequest(CreateBudgetRequest{MaxLimit: limit, ResetDuration: resetDuration}, mc.CalendarAligned)
			budget.ModelConfigID = &mc.ID
			return h.store.CreateBudget(ctx, &budget, tx)
		}
		keep.MaxLimit = limit
		keep.ResetDuration = resetDuration
		// The grant is not quarterly unless the admin said so; leaving a stale
		// reset_config behind would make the API reject the next write.
		keep.ResetConfig = nil
		keep.ModelConfigID = &mc.ID
		// Deliberately no UpdateModelConfig here: Save would re-upsert every
		// association still on mc.Budgets, resurrecting the rows deleted above.
		return h.store.UpdateBudget(ctx, keep, tx)
	})
	return mcID, err
}

// reject handles POST /api/governance/key-requests/:req_id/reject. We
// require a non-empty reason so the audit log carries the rationale; the
// applicant will see this reason on the member portal.
func (h *KeyRequestHandler) reject(ctx *fasthttp.RequestCtx) {
	reqID := ctx.UserValue("req_id").(string)
	if reqID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "request id is required")
		return
	}
	payload := struct {
		DecisionNote string `json:"decision_note"`
	}{}
	if len(ctx.PostBody()) > 0 {
		if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
			return
		}
	}
	reason := strings.TrimSpace(payload.DecisionNote)
	if reason == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "decision_note is required for rejection")
		return
	}
	req, err := h.store.GetKeyRequestByID(ctx, reqID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load key request: %v", err))
		return
	}
	if req == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Key request not found")
		return
	}
	if req.IsTerminal() {
		SendError(ctx, fasthttp.StatusConflict, "Key request already decided")
		return
	}
	approver := h.adminUserIDFromContext(ctx)
	now := time.Now().UTC()
	req.MarkRejected(approver, reason, now)
	if err := h.store.UpdateKeyRequest(ctx, req); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update key request: %v", err))
		return
	}
	SendJSON(ctx, map[string]any{
		"key_request": h.viewForRequest(ctx, req),
		"message":     "Key request rejected",
	})
}

// cancel handles POST /api/member/key-requests/:req_id/cancel. The caller may
// only retract their own still-pending request. A missing request and someone
// else's request both collapse to 404 so the endpoint cannot be used to probe
// request ids; any non-pending state (including already cancelled) is a 409.
func (h *KeyRequestHandler) cancel(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	reqID, _ := ctx.UserValue("req_id").(string)
	if reqID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "request id is required")
		return
	}
	req, err := h.store.GetKeyRequestByID(ctx, reqID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load key request: %v", err))
		return
	}
	if req == nil || req.UserID != userID {
		SendError(ctx, fasthttp.StatusNotFound, "Key request not found")
		return
	}
	if req.Status != tables.KeyRequestStatusPending {
		SendError(ctx, fasthttp.StatusConflict, fmt.Sprintf("only pending key requests can be cancelled (status=%s)", req.Status))
		return
	}
	req.MarkCancelled(time.Now().UTC())
	if err := h.store.UpdateKeyRequest(ctx, req); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update key request: %v", err))
		return
	}
	SendJSON(ctx, map[string]any{
		"key_request": h.viewForRequest(ctx, req),
		"message":     "Key request cancelled",
	})
}

// resolveTeamName resolves one team's display name for key-request views.
// Lookup failures degrade to an empty name rather than failing the request.
func (h *KeyRequestHandler) resolveTeamName(ctx context.Context, teamID string) string {
	if teamID == "" {
		return ""
	}
	team, err := h.store.GetTeam(ctx, teamID)
	if err != nil || team == nil {
		return ""
	}
	return team.Name
}

// resolveTeamNames resolves each distinct team id referenced by reqs once.
func (h *KeyRequestHandler) resolveTeamNames(ctx context.Context, reqs []tables.TableKeyRequest) map[string]string {
	names := make(map[string]string, len(reqs))
	for i := range reqs {
		id := reqs[i].TeamID
		if id == "" {
			continue
		}
		if _, ok := names[id]; ok {
			continue
		}
		names[id] = h.resolveTeamName(ctx, id)
	}
	return names
}

// viewForRequest builds the key-request view for a single request, resolving
// the team name and the linked virtual key's display name. Lookup failures
// degrade to empty strings rather than failing the response.
func (h *KeyRequestHandler) viewForRequest(ctx context.Context, req *tables.TableKeyRequest) map[string]any {
	if req == nil {
		return nil
	}
	vkName := ""
	if req.VirtualKeyID != nil && *req.VirtualKeyID != "" {
		vkName = h.resolveVirtualKeyName(ctx, *req.VirtualKeyID)
	}
	return keyRequestView(req, h.resolveTeamName(ctx, req.TeamID), vkName)
}

// resolveVirtualKeyName resolves one virtual key's display name for a
// key-request view. Only the name is returned — never the secret value or
// provider key metadata. Lookup failures degrade to an empty string.
func (h *KeyRequestHandler) resolveVirtualKeyName(ctx context.Context, id string) string {
	if id == "" {
		return ""
	}
	vk, err := h.store.GetVirtualKey(ctx, id)
	if err != nil || vk == nil {
		return ""
	}
	return vk.Name
}

// resolveVirtualKeyNames resolves each distinct virtual_key_id referenced by
// reqs once, mirroring resolveTeamNames.
func (h *KeyRequestHandler) resolveVirtualKeyNames(ctx context.Context, reqs []tables.TableKeyRequest) map[string]string {
	names := make(map[string]string)
	for i := range reqs {
		id := reqs[i].VirtualKeyID
		if id == nil || *id == "" {
			continue
		}
		if _, ok := names[*id]; ok {
			continue
		}
		names[*id] = h.resolveVirtualKeyName(ctx, *id)
	}
	return names
}

func virtualKeyNameOf(r *tables.TableKeyRequest, names map[string]string) string {
	if r == nil || r.VirtualKeyID == nil {
		return ""
	}
	return names[*r.VirtualKeyID]
}

// keyRequestView is the JSON shape for both the admin and member views.
// We expose requested_models as a decoded slice (the raw column is JSON) and
// include team_name / virtual_key_name so list UIs can render the team and
// linked key without a second lookup.
func keyRequestView(r *tables.TableKeyRequest, teamName, virtualKeyName string) map[string]any {
	if r == nil {
		return nil
	}
	var models []string
	if r.RequestedModels != nil && *r.RequestedModels != "" {
		_ = json.Unmarshal([]byte(*r.RequestedModels), &models)
	}
	return map[string]any{
		"id":                  r.ID,
		"user_id":             r.UserID,
		"team_id":             r.TeamID,
		"team_name":           teamName,
		"kind":                r.Kind,
		"purpose":             r.Purpose,
		"requested_models":    models,
		"budget_limit":        r.BudgetLimit,
		"reset_duration":      r.ResetDuration,
		"status":              r.Status,
		"approved_by_user_id": r.ApprovedByUserID,
		"decision_note":       r.DecisionNote,
		"virtual_key_id":      r.VirtualKeyID,
		"virtual_key_name":    virtualKeyName,
		"created_at":          r.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":          r.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

// adminUserIDFromContext returns the canonical admin identifier for the
// current request. Same semantics as invitations.go: read the
// IsLocalAdminContextKey flag, then resolve AuthConfig.AdminUserName
// from the config store. Empty string on missing flag or missing
// config so callers can persist "no actor recorded".
func (h *KeyRequestHandler) adminUserIDFromContext(ctx *fasthttp.RequestCtx) string {
	v, ok := ctx.UserValue(schemas.IsLocalAdminContextKey).(bool)
	if !ok || !v {
		return ""
	}
	cfg, err := h.store.GetAuthConfig(ctx)
	if err != nil || cfg == nil || cfg.AdminUserName == nil {
		return ""
	}
	return cfg.AdminUserName.GetValue()
}
