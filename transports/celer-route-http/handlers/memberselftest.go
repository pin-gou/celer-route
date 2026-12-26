package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/modelcatalog"
	"github.com/pin-gou/celer-route/framework/temptoken"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// memberSelfTestTTL is deliberately short: the token is intended to be minted
// and consumed immediately by the member portal's "Test key" sheet.
const memberSelfTestTTL = 60 * time.Second

// memberSelfTestTimeout bounds the fixed minimal inference probe.
const memberSelfTestTimeout = 30 * time.Second

// memberSelfTestModelMaxLen caps the model identifier accepted by the probe.
const memberSelfTestModelMaxLen = 255

// selfTestInferenceClient is the narrow slice of *bifrost.Bifrost needed for the
// fixed minimal chat request. Tests inject a fake implementation.
type selfTestInferenceClient interface {
	ChatCompletionRequest(ctx *schemas.BifrostContext, req *schemas.BifrostChatRequest) (*schemas.BifrostChatResponse, *schemas.BifrostError)
}

// MemberSelfTestHandler implements P3 / D7 key self-testing:
//
//	POST /api/member/virtual-keys/{vk_id}/self-test-token  (member session)
//	POST /api/member/self-test/{id}                        (member_self_test temp token)
//
// The issue endpoint validates ownership + active state and mints a short-lived
// member_self_test temp token bound to the VK ID. The execute endpoint is
// authenticated ONLY by the temp token (X-Bifrost-Temp-Token header), loads the
// VK value server-side in memory, and sends one fixed minimal chat request
// through the normal gateway/governance pipeline. It is single-use (token row
// deleted after the attempt) and returns only a safe result summary.
//
// No VK plaintext is ever persisted in temp_tokens, logs, audit, or
// notifications; audit events record identifiers/status only.
type MemberSelfTestHandler struct {
	store        configstore.ConfigStore
	tempTokens   *temptoken.Service
	client       selfTestInferenceClient
	modelCatalog *modelcatalog.ModelCatalog
}

func NewMemberSelfTestHandler(store configstore.ConfigStore, tempTokens *temptoken.Service, client selfTestInferenceClient, mc *modelcatalog.ModelCatalog) *MemberSelfTestHandler {
	return &MemberSelfTestHandler{
		store:        store,
		tempTokens:   tempTokens,
		client:       client,
		modelCatalog: mc,
	}
}

func (h *MemberSelfTestHandler) RegisterRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.POST("/api/member/virtual-keys/{vk_id}/self-test-token", lib.ChainMiddlewares(h.issueToken, memberMW...))
	r.POST("/api/member/self-test/{id}", lib.ChainMiddlewares(h.executeSelfTest, memberSelfTestTempTokenMiddleware(h.tempTokens)))
}

// memberSelfTestTempTokenMiddleware validates ONLY the member_self_test temp
// token on the fixed self-test route. It intentionally does not depend on the
// admin dashboard session middleware or the global MCP temp-token flag; scope
// validation still goes through temptoken.Service.Validate (route substitution
// binds the token to its resource_id) with an explicit scope + path-id check.
func memberSelfTestTempTokenMiddleware(svc *temptoken.Service) schemas.BifrostHTTPMiddleware {
	return func(next fasthttp.RequestHandler) fasthttp.RequestHandler {
		return func(ctx *fasthttp.RequestCtx) {
			if svc == nil {
				SendError(ctx, fasthttp.StatusServiceUnavailable, "Temp token service unavailable")
				return
			}
			token := strings.TrimSpace(string(ctx.Request.Header.Peek("X-Bifrost-Temp-Token")))
			if token == "" {
				SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
				return
			}
			validated, err := svc.Validate(ctx, token, string(ctx.Method()), string(ctx.Path()))
			if err != nil || validated == nil {
				SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
				return
			}
			if validated.Scope != temptoken.MemberSelfTestScopeName {
				SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
				return
			}
			pathID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("id")))
			if pathID == "" || pathID != validated.ResourceID {
				SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
				return
			}
			ctx.SetUserValue(schemas.BifrostContextKeyTempTokenScope, validated.Scope)
			ctx.SetUserValue(schemas.BifrostContextKeyTempTokenResourceID, validated.ResourceID)
			next(ctx)
		}
	}
}

// revokeMemberSelfTestTokens deletes any member_self_test temp tokens bound to
// the given VK IDs. Called when a VK is rotated/disabled, a member leaves a
// team, or a team manager removes a member (both of which deactivate VKs).
func revokeMemberSelfTestTokens(ctx context.Context, svc *temptoken.Service, vkIDs []string) {
	if svc == nil || len(vkIDs) == 0 {
		return
	}
	for _, vkID := range vkIDs {
		vkID = strings.TrimSpace(vkID)
		if vkID == "" {
			continue
		}
		if _, err := svc.DeleteByResourceID(ctx, temptoken.MemberSelfTestScopeName, vkID); err != nil {
			if logger != nil {
				logger.Warn("member_self_test: failed to revoke tokens for virtual key %s: %v", vkID, err)
			}
		}
	}
}

func (h *MemberSelfTestHandler) issueToken(ctx *fasthttp.RequestCtx) {
	userID, ok := memberSessionUserID(ctx)
	if !ok {
		return
	}
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	if h.tempTokens == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Temp token service unavailable")
		return
	}
	vkID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("vk_id")))
	if vkID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "vk_id is required")
		return
	}
	vk, err := h.store.GetVirtualKey(ctx, vkID)
	if err != nil && !errors.Is(err, configstore.ErrNotFound) {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load virtual key")
		return
	}
	if errors.Is(err, configstore.ErrNotFound) {
		vk = nil
	}
	if vk == nil || vk.UserID == nil || *vk.UserID != userID {
		// Missing and foreign keys both collapse to 404 (no ownership oracle).
		SendError(ctx, fasthttp.StatusNotFound, "Virtual key not found")
		return
	}
	if !vk.IsActiveValue() || vk.IsExpiredAt(time.Now().UTC()) {
		SendError(ctx, fasthttp.StatusConflict, "virtual key is inactive or expired; create a new key instead")
		return
	}
	if strings.TrimSpace(vk.Value.GetValue()) == "" {
		SendError(ctx, fasthttp.StatusConflict, "virtual key has no usable value")
		return
	}

	// Revoke any older token bound to this VK before minting a fresh one so the
	// single-use lifecycle is deterministic even if a token was abandoned.
	if _, derr := h.tempTokens.DeleteByResourceID(ctx, temptoken.MemberSelfTestScopeName, vk.ID); derr != nil && logger != nil {
		logger.Warn("member_self_test: failed to clear prior tokens for %s: %v", vk.ID, derr)
	}
	token, err := h.tempTokens.Mint(ctx, temptoken.MemberSelfTestScopeName, vk.ID, memberSelfTestTTL)
	if err != nil {
		logAudit("member_self_test.issue", auditActorMember, userID, auditOutcomeFail,
			"vk_id", vk.ID, "reason", "mint_failed")
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to issue self-test token")
		return
	}
	expiresAt := time.Now().UTC().Add(memberSelfTestTTL).Format(time.RFC3339)
	logAudit("member_self_test.issue", auditActorMember, userID, auditOutcomeOK,
		"vk_id", vk.ID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    userID,
		Action:     "virtual_key.self_test_token_issue",
		TargetType: "virtual_key",
		TargetID:   vk.ID,
		TeamID:     memberVKAuditTeamID(vk),
		Summary:    fmt.Sprintf("issued 60s self-test token for member virtual key %s", vk.Name),
		After:      map[string]any{"vk_id": vk.ID, "is_active": vk.IsActiveValue()},
	})
	SendJSON(ctx, map[string]any{
		"token":          token,
		"expires_at":     expiresAt,
		"ttl_seconds":    int(memberSelfTestTTL / time.Second),
		"scope":          temptoken.MemberSelfTestScopeName,
		"virtual_key_id": vk.ID,
		"header":         "X-Bifrost-Temp-Token",
		"endpoint":       "/api/member/self-test/" + vk.ID,
	})
}

// selfTestResult is the only wire shape returned by the execute endpoint. It
// deliberately carries no upstream response body, no request/response payload,
// no provider key metadata and never the VK value.
type selfTestResult struct {
	OK         bool                `json:"ok"`
	Status     string              `json:"status"`
	StatusCode int                 `json:"status_code"`
	Model      string              `json:"model"`
	Provider   string              `json:"provider,omitempty"`
	LatencyMS  int64               `json:"latency_ms"`
	RequestID  string              `json:"request_id,omitempty"`
	Error      *memberLogErrorView `json:"error,omitempty"`
}

func (h *MemberSelfTestHandler) executeSelfTest(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	if h.client == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Inference client unavailable")
		return
	}
	vkID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("id")))
	resourceID, _ := ctx.UserValue(schemas.BifrostContextKeyTempTokenResourceID).(string)
	if vkID == "" || resourceID == "" || vkID != resourceID {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	// Single-use: once a valid temp token reaches the handler it is consumed
	// immediately, including malformed requests and inactive-VK rejections.
	h.consumeToken(ctx, vkID)
	vk, err := h.store.GetVirtualKey(ctx, vkID)
	if err != nil && !errors.Is(err, configstore.ErrNotFound) {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load virtual key")
		return
	}
	if errors.Is(err, configstore.ErrNotFound) {
		vk = nil
	}
	if vk == nil || !vk.IsActiveValue() || vk.IsExpiredAt(time.Now().UTC()) {
		// Inactive/expired/missing VK all fold to 404.
		logAudit("member_self_test.use", auditActorMember, "unknown", auditOutcomeFail,
			"vk_id", vkID, "reason", "inactive_or_not_found")
		persistAuditEvent(ctx, h.store, auditEvent{
			ActorType:  auditActorMember,
			ActorID:    memberVKOwnerOrEmpty(vk),
			Action:     "virtual_key.self_test_fail",
			TargetType: "virtual_key",
			TargetID:   vkID,
			TeamID:     memberVKAuditTeamID(vk),
			Summary:    "self-test rejected: virtual key inactive or missing",
			After:      map[string]any{"vk_id": vkID, "reason": "inactive_or_not_found"},
		})
		SendError(ctx, fasthttp.StatusNotFound, "Virtual key not found")
		return
	}
	if strings.TrimSpace(vk.Value.GetValue()) == "" {
		SendError(ctx, fasthttp.StatusConflict, "virtual key has no usable value")
		return
	}
	ownerID := memberVKOwnerOrEmpty(vk)

	body := ctx.PostBody()
	payload := struct {
		Model string `json:"model"`
	}{}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil && !errors.Is(err, io.EOF) {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	modelInput := strings.TrimSpace(payload.Model)
	if modelInput == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "model is required")
		return
	}
	if len(modelInput) > memberSelfTestModelMaxLen {
		SendError(ctx, fasthttp.StatusBadRequest, "model is too long")
		return
	}
	provider, modelName := schemas.ParseModelString(modelInput, "")
	if provider == "" && h.modelCatalog != nil && modelName != "" {
		providers := h.modelCatalog.GetProvidersForModel(modelName)
		if len(providers) == 1 {
			provider = providers[0]
		}
	}
	if provider == "" || modelName == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "model must be formatted as provider/model")
		return
	}

	requestID := auditRequestID(ctx)
	bctx, cancel := schemas.NewBifrostContextWithTimeout(context.Background(), memberSelfTestTimeout)
	defer cancel()
	bctx.SetValue(schemas.BifrostContextKeyRequestID, requestID)
	bctx.SetValue(schemas.BifrostContextKeyVirtualKey, vk.Value.GetValue())
	// Never persist the fixed self-test prompt / any provider response content.
	bctx.SetValue(schemas.BifrostContextKeyDisableContentLogging, true)

	maxTokens := 8
	temperature := 0.0
	probeReq := &schemas.BifrostChatRequest{
		Provider: provider,
		Model:    modelName,
		Input: []schemas.ChatMessage{{
			Role:    schemas.ChatMessageRoleUser,
			Content: &schemas.ChatMessageContent{ContentStr: schemas.Ptr("ping")},
		}},
		Params: &schemas.ChatParameters{
			MaxCompletionTokens: &maxTokens,
			Temperature:         &temperature,
		},
	}

	start := time.Now()
	resp, bifrostErr := h.client.ChatCompletionRequest(bctx, probeReq)
	latencyMS := time.Since(start).Milliseconds()

	result := selfTestResult{
		Model:     modelInput,
		Provider:  string(provider),
		LatencyMS: latencyMS,
		RequestID: requestID,
	}
	if bifrostErr != nil {
		statusCode := fasthttp.StatusInternalServerError
		if bifrostErr.StatusCode != nil && *bifrostErr.StatusCode > 0 {
			statusCode = *bifrostErr.StatusCode
		}
		category, message := memberErrorCategory(statusCode)
		result.OK = false
		result.Status = "error"
		result.StatusCode = statusCode
		result.Error = &memberLogErrorView{StatusCode: statusCode, Category: category, Message: message}
		logAudit("member_self_test.use", auditActorMember, ownerID, auditOutcomeFail,
			"vk_id", vk.ID, "provider", string(provider), "model", modelName, "status_code", fmt.Sprintf("%d", statusCode), "reason", category)
		persistAuditEvent(ctx, h.store, auditEvent{
			ActorType:  auditActorMember,
			ActorID:    ownerID,
			Action:     "virtual_key.self_test_fail",
			TargetType: "virtual_key",
			TargetID:   vk.ID,
			TeamID:     memberVKAuditTeamID(vk),
			Summary:    fmt.Sprintf("self-test failed for %s/%s (%s)", provider, modelName, category),
			After: map[string]any{
				"vk_id":       vk.ID,
				"provider":    string(provider),
				"model":       modelName,
				"status_code": statusCode,
				"reason":      category,
			},
		})
		SendJSON(ctx, result)
		return
	}

	// Success: prefer the provider/model actually used from response metadata.
	actualProvider := string(provider)
	actualModel := modelInput
	if resp != nil {
		if resp.ExtraFields.Provider != "" {
			actualProvider = string(resp.ExtraFields.Provider)
		} else if resp.ExtraFields.RoutingInfo.Provider != "" {
			actualProvider = string(resp.ExtraFields.RoutingInfo.Provider)
		}
		if resp.Model != "" {
			actualModel = resp.Model
		}
	}
	result.OK = true
	result.Status = "success"
	result.StatusCode = fasthttp.StatusOK
	result.Provider = actualProvider
	result.Model = actualModel
	logAudit("member_self_test.use", auditActorMember, ownerID, auditOutcomeOK,
		"vk_id", vk.ID, "provider", actualProvider, "model", actualModel)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    ownerID,
		Action:     "virtual_key.self_test",
		TargetType: "virtual_key",
		TargetID:   vk.ID,
		TeamID:     memberVKAuditTeamID(vk),
		Summary:    fmt.Sprintf("self-test succeeded for %s/%s", actualProvider, actualModel),
		After: map[string]any{
			"vk_id":       vk.ID,
			"provider":    actualProvider,
			"model":       actualModel,
			"status_code": fasthttp.StatusOK,
		},
	})
	SendJSON(ctx, result)
}

func (h *MemberSelfTestHandler) consumeToken(ctx *fasthttp.RequestCtx, vkID string) {
	if h.tempTokens == nil {
		return
	}
	if _, err := h.tempTokens.DeleteByResourceID(ctx, temptoken.MemberSelfTestScopeName, vkID); err != nil && logger != nil {
		logger.Warn("member_self_test: failed to consume token for %s: %v", vkID, err)
	}
}

func memberVKOwnerOrEmpty(vk *tables.TableVirtualKey) string {
	if vk == nil || vk.UserID == nil {
		return ""
	}
	return strings.TrimSpace(*vk.UserID)
}
