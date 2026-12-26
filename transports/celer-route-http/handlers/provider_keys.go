package handlers

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	bifrost "github.com/pin-gou/celer-route/core"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
	"gorm.io/gorm"
)

// ListProviderKeysResponse represents the response for listing keys for a provider.
type ListProviderKeysResponse struct {
	Keys  []schemas.Key `json:"keys"`
	Total int           `json:"total"`
}

// BatchUpdateProviderKeysRequest is the body of POST /api/providers/{provider}/keys/batch.
type BatchUpdateProviderKeysRequest struct {
	KeyIDs  []string `json:"key_ids"`
	Enabled bool     `json:"enabled"`
}

// BatchUpdateProviderKeysResponse is the success body of the batch keys endpoint.
type BatchUpdateProviderKeysResponse struct {
	Updated int      `json:"updated"`
	KeyIDs  []string `json:"key_ids"`
}

// BatchUpdateProviderKeysErrorResponse is the 4xx body of the batch keys endpoint.
type BatchUpdateProviderKeysErrorResponse struct {
	Error         string   `json:"error"`
	Message       string   `json:"message"`
	MissingKeyIDs []string `json:"missing_key_ids"`
}

// batchUpdateRequestMaxKeyIDs caps the batch keys payload size so a single
// request can never mount an unbounded UPDATE.
const batchUpdateRequestMaxKeyIDs = 500

// batchUpdateProviderKeys handles POST /api/providers/{provider}/keys/batch.
// It toggles the enabled flag of many keys atomically: every key_id in the
// payload must belong to the provider, otherwise the request fails with 400
// and (when a DB store is present) the transaction is rolled back so no key is
// partially updated.
func (h *ProviderHandler) batchUpdateProviderKeys(ctx *fasthttp.RequestCtx) {
	provider, err := getProviderFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid provider: %v", err))
		return
	}

	var payload BatchUpdateProviderKeysRequest
	if err := sonic.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	if len(payload.KeyIDs) == 0 {
		SendError(ctx, fasthttp.StatusBadRequest, "key_ids must not be empty")
		return
	}
	if len(payload.KeyIDs) > batchUpdateRequestMaxKeyIDs {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("key_ids exceeds the maximum of %d keys", batchUpdateRequestMaxKeyIDs))
		return
	}

	providerConfig, err := h.inMemoryStore.GetProviderConfigRaw(provider)
	if err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, "Provider not found")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider config: %v", err))
		return
	}

	if providerConfig.CustomProviderConfig != nil && providerConfig.CustomProviderConfig.IsKeyLess {
		SendError(ctx, fasthttp.StatusBadRequest, "Cannot update keys on a keyless provider")
		return
	}

	// Validate every requested key_id belongs to the provider; collect the missing ones.
	validIDs := make(map[string]bool, len(providerConfig.Keys))
	for _, key := range providerConfig.Keys {
		validIDs[key.ID] = true
	}
	var missingKeyIDs []string
	seen := make(map[string]bool, len(payload.KeyIDs))
	for _, keyID := range payload.KeyIDs {
		if seen[keyID] {
			continue
		}
		seen[keyID] = true
		if !validIDs[keyID] {
			missingKeyIDs = append(missingKeyIDs, keyID)
		}
	}
	if len(missingKeyIDs) > 0 {
		SendJSONWithStatus(ctx, BatchUpdateProviderKeysErrorResponse{
			Error:         "batch_update_failed",
			Message:       fmt.Sprintf("key_ids [%s] not found for provider %s", strings.Join(missingKeyIDs, ", "), provider),
			MissingKeyIDs: missingKeyIDs,
		}, fasthttp.StatusBadRequest)
		return
	}

	// Build the per-key updates (preserve every other field).
	enabled := payload.Enabled
	type keyUpdate struct {
		keyID string
		key   schemas.Key
	}
	updates := make([]keyUpdate, 0, len(payload.KeyIDs))
	seen = make(map[string]bool, len(payload.KeyIDs))
	for _, keyID := range payload.KeyIDs {
		if seen[keyID] {
			continue
		}
		seen[keyID] = true
		idx := slices.IndexFunc(providerConfig.Keys, func(k schemas.Key) bool { return k.ID == keyID })
		if idx < 0 {
			continue // validated above; defensive
		}
		updatedKey := providerConfig.Keys[idx]
		updatedKey.Enabled = &enabled
		updates = append(updates, keyUpdate{keyID: keyID, key: updatedKey})
	}

	// Persist atomically when a DB store is present: all updates run inside one
	// transaction, so any failure rolls back every key.
	if h.dbStore != nil {
		if err := h.dbStore.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
			for _, update := range updates {
				if err := h.dbStore.UpdateProviderKey(ctx, provider, update.keyID, update.key, tx); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			logger.Error("Batch update failed for provider %s (%d keys): %v", provider, len(updates), err)
			SendError(ctx, fasthttp.StatusInternalServerError, "Failed to batch update keys")
			return
		}
	}

	// Mirror the change into the in-memory store.
	h.inMemoryStore.Mu.Lock()
	inMemoryConfig, ok := h.inMemoryStore.Providers[provider]
	if ok {
		copiedKeys := make([]schemas.Key, len(inMemoryConfig.Keys))
		copy(copiedKeys, inMemoryConfig.Keys)
		for i := range copiedKeys {
			if seen[copiedKeys[i].ID] {
				copiedKeys[i].Enabled = &enabled
			}
		}
		inMemoryConfig.Keys = copiedKeys
		h.inMemoryStore.Providers[provider] = inMemoryConfig
	}
	h.inMemoryStore.Mu.Unlock()

	// Reload the runtime provider so the new enabled flags take effect in
	// request routing (no-op when no client is configured).
	if clientErr := h.inMemoryStore.ReloadProviderInClient(provider); clientErr != nil {
		logger.Warn("Failed to reload provider %s after batch key update: %v", provider, clientErr)
	}

	logger.Info("Batch updated %d keys for provider %s (enabled=%v)", len(updates), provider, enabled)
	keyIDs := make([]string, 0, len(updates))
	for _, update := range updates {
		keyIDs = append(keyIDs, update.keyID)
	}
	SendJSON(ctx, BatchUpdateProviderKeysResponse{Updated: len(keyIDs), KeyIDs: keyIDs})
}

func (h *ProviderHandler) listProviderKeys(ctx *fasthttp.RequestCtx) {
	provider, err := getProviderFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid provider: %v", err))
		return
	}

	keys, err := h.inMemoryStore.GetProviderKeysRedacted(provider)
	if err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider not found: %v", err))
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider keys: %v", err))
		return
	}

	SendJSON(ctx, ListProviderKeysResponse{Keys: keys, Total: len(keys)})
}

func (h *ProviderHandler) getProviderKey(ctx *fasthttp.RequestCtx) {
	provider, err := getProviderFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid provider: %v", err))
		return
	}

	keyID, err := getKeyIDFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}

	key, err := h.inMemoryStore.GetProviderKeyRedacted(provider, keyID)
	if err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider key not found: %v", err))
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider key: %v", err))
		return
	}

	SendJSON(ctx, key)
}

func (h *ProviderHandler) createProviderKey(ctx *fasthttp.RequestCtx) {
	provider, err := getProviderFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid provider: %v", err))
		return
	}

	var key schemas.Key
	if err := sonic.Unmarshal(ctx.PostBody(), &key); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}

	providerConfig, err := h.inMemoryStore.GetProviderConfigRaw(provider)
	if err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider not found: %v", err))
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider config: %v", err))
		return
	}

	if providerConfig.CustomProviderConfig != nil && providerConfig.CustomProviderConfig.IsKeyLess {
		SendError(ctx, fasthttp.StatusBadRequest, "Cannot add keys to a keyless provider")
		return
	}

	baseProvider := provider
	if providerConfig.CustomProviderConfig != nil && providerConfig.CustomProviderConfig.BaseProviderType != "" {
		baseProvider = providerConfig.CustomProviderConfig.BaseProviderType
	}

	if !bifrost.CanProviderKeyValueBeEmpty(baseProvider) && key.Value.GetValue() == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "Key value must not be empty")
		return
	}

	if err := validateProviderKeyURL(baseProvider, key); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}

	if err := key.BlacklistedModels.Validate(); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid blacklisted_models: %v", err))
		return
	}

	if err := key.Aliases.Validate(baseProvider); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid aliases: %v", err))
		return
	}

	if key.ID == "" {
		key.ID = uuid.NewString()
	}
	if key.Enabled == nil {
		key.Enabled = bifrost.Ptr(true)
	}

	if err := h.inMemoryStore.AddProviderKey(ctx, provider, key); err != nil {
		logger.Warn("Failed to create key for provider %s: %v", provider, err)
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider not found: %v", err))
			return
		}
		if errors.Is(err, lib.ErrAlreadyExists) {
			SendError(ctx, fasthttp.StatusConflict, "API key names must be unique across providers. Choose a different name")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to create provider key: %v", err))
		return
	}

	if providerConfig.CustomProviderConfig == nil || !providerConfig.CustomProviderConfig.IsKeyLess {
		if err := h.modelsManager.OnKeyAdded(ctx, provider, key); err != nil {
			logger.Warn("Catalog refresh failed for provider %s after key create: %v", provider, err)
		}
	}

	redactedKey, err := h.inMemoryStore.GetProviderKeyRedacted(provider, key.ID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get created provider key: %v", err))
		return
	}

	SendJSON(ctx, redactedKey)
}

func (h *ProviderHandler) updateProviderKey(ctx *fasthttp.RequestCtx) {
	provider, err := getProviderFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid provider: %v", err))
		return
	}

	keyID, err := getKeyIDFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}

	var updateKey schemas.Key
	if err := sonic.Unmarshal(ctx.PostBody(), &updateKey); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}

	providerConfig, err := h.inMemoryStore.GetProviderConfigRaw(provider)
	if err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider not found: %v", err))
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider config: %v", err))
		return
	}

	if providerConfig.CustomProviderConfig != nil && providerConfig.CustomProviderConfig.IsKeyLess {
		SendError(ctx, fasthttp.StatusBadRequest, "Cannot update keys on a keyless provider")
		return
	}

	oldRawKey, err := h.inMemoryStore.GetProviderKeyRaw(provider, keyID)
	if err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider key not found: %v", err))
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider key: %v", err))
		return
	}

	updateKey.ID = keyID
	mergedKey, err := h.mergeUpdatedKey(*oldRawKey, updateKey)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}

	baseProvider := provider
	if providerConfig.CustomProviderConfig != nil && providerConfig.CustomProviderConfig.BaseProviderType != "" {
		baseProvider = providerConfig.CustomProviderConfig.BaseProviderType
	}

	if !bifrost.CanProviderKeyValueBeEmpty(baseProvider) && mergedKey.Value.GetValue() == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "Key value must not be empty")
		return
	}

	if err := mergedKey.BlacklistedModels.Validate(); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid blacklisted_models: %v", err))
		return
	}

	if err := mergedKey.Aliases.Validate(baseProvider); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid aliases: %v", err))
		return
	}

	if err := validateProviderKeyURL(baseProvider, mergedKey); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}

	if err := h.inMemoryStore.UpdateProviderKey(ctx, provider, keyID, mergedKey); err != nil {
		logger.Warn("Failed to update key %s for provider %s: %v", keyID, provider, err)
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider key not found: %v", err))
			return
		}
		if errors.Is(err, lib.ErrAlreadyExists) {
			SendError(ctx, fasthttp.StatusConflict, "API key names must be unique across providers. Choose a different name")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update provider key: %v", err))
		return
	}

	if providerConfig.CustomProviderConfig == nil || !providerConfig.CustomProviderConfig.IsKeyLess {
		if err := h.modelsManager.OnKeyUpdated(ctx, provider, mergedKey); err != nil {
			logger.Warn("Catalog refresh failed for provider %s after key update: %v", provider, err)
		}
	}

	redactedKey, err := h.inMemoryStore.GetProviderKeyRedacted(provider, keyID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get updated provider key: %v", err))
		return
	}

	SendJSON(ctx, redactedKey)
}

// RotateProviderKeyRequest is the body of
// POST /api/providers/{provider}/keys/{key_id}/rotate. The value must be the new
// credential in plaintext — masked previews are rejected because they exist
// precisely to avoid being persisted.
type RotateProviderKeyRequest struct {
	Value string `json:"value"`
}

// Provider key rotation refresh outcomes. The credential is already persisted
// when these are reported, so refresh_status and warnings are additive result
// fields rather than HTTP errors.
const (
	KeyRefreshStatusRefreshed = "refreshed"
	KeyRefreshStatusFailed    = "failed"
	KeyRefreshStatusSkipped   = "skipped"
)

// RotateProviderKeyResponse is the success body of the rotation endpoint.
// refresh_status reports whether the model catalog refresh ran; warnings carry
// the readable refresh failure reason when it failed. Neither field ever
// includes the old/new credential.
type RotateProviderKeyResponse struct {
	Message       string       `json:"message"`
	Key           *schemas.Key `json:"key"`
	RefreshStatus string       `json:"refresh_status"`
	Warnings      []string     `json:"warnings,omitempty"`
}

// rotateProviderKey handles
// POST /api/providers/{provider}/keys/{key_id}/rotate.
//
// It replaces the credential of an existing key in place, keeping the key's
// identity intact: schemas.Key.ID and Name are untouched (ID is persisted as
// TableKey.KeyID, the identifier virtual-key provider configs are built from).
// Recreating the key instead would silently orphan every VK that points at it.
// Rotation therefore bypasses mergeUpdatedKey entirely — that helper exists to
// preserve stored secrets when a client echoes a masked preview back on PUT,
// which is exactly the behaviour rotation must not inherit.
func (h *ProviderHandler) rotateProviderKey(ctx *fasthttp.RequestCtx) {
	provider, err := getProviderFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid provider: %v", err))
		return
	}

	keyID, err := getKeyIDFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}

	var payload RotateProviderKeyRequest
	if err := sonic.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	if strings.TrimSpace(payload.Value) == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "value is required: paste the new credential")
		return
	}
	if schemas.NewSecretVar(payload.Value).IsMaskedPlaceholder() {
		SendError(ctx, fasthttp.StatusBadRequest, "masked previews cannot be rotated: paste the new credential in plaintext")
		return
	}

	providerConfig, err := h.inMemoryStore.GetProviderConfigRaw(provider)
	if err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, "Provider not found; refresh the provider list and try again")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider config: %v", err))
		return
	}
	if providerConfig.CustomProviderConfig != nil && providerConfig.CustomProviderConfig.IsKeyLess {
		SendError(ctx, fasthttp.StatusBadRequest, "Cannot rotate keys on a keyless provider; this provider does not use credentials")
		return
	}

	oldRawKey, err := h.inMemoryStore.GetProviderKeyRaw(provider, keyID)
	if err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, "Provider key not found; refresh the key list and try again")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider key: %v", err))
		return
	}
	// A rotation that writes the current credential is almost always a client
	// bug (e.g. it re-submitted the value it read back). Reject it explicitly
	// instead of no-op'ing so the caller learns the rotation did not happen.
	if oldRawKey.Value.GetValue() == payload.Value {
		SendError(ctx, fasthttp.StatusBadRequest, "new value must differ from the current credential: enter a different key")
		return
	}

	// Copy the raw key so every non-credential field (ID, Name, weight,
	// models, aliases, provider-specific config, enabled flag) is preserved
	// byte-for-byte; only Value changes.
	rotatedKey := *oldRawKey
	rotatedKey.Value = schemas.SecretVar{Val: payload.Value, SecretType: schemas.SecretTypePlainText}

	if err := h.inMemoryStore.UpdateProviderKey(ctx, provider, keyID, rotatedKey); err != nil {
		logAudit("provider_key.rotate", auditActorAdmin, h.rotateOperator(ctx), auditOutcomeFail,
			"provider", string(provider), "key_id", keyID, "error", err.Error())
		logger.Warn("Failed to rotate key %s for provider %s: %v", keyID, provider, err)
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, "Provider key not found; refresh the key list and try again")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to rotate provider key: %v", err))
		return
	}

	refreshStatus := KeyRefreshStatusSkipped
	var warnings []string
	var refreshErr error
	if providerConfig.CustomProviderConfig == nil || !providerConfig.CustomProviderConfig.IsKeyLess {
		if h.modelsManager == nil {
			refreshStatus = KeyRefreshStatusSkipped
		} else if err := h.modelsManager.OnKeyUpdated(ctx, provider, rotatedKey); err != nil {
			refreshErr = err
			refreshStatus = KeyRefreshStatusFailed
			warnings = append(warnings, fmt.Sprintf("credential saved, but model refresh failed: %v", err))
		} else if rotatedKey.Enabled != nil && !*rotatedKey.Enabled {
			// OnKeyUpdated intentionally skips the upstream fetch for disabled
			// keys; surface that so the UI does not imply validation happened.
			refreshStatus = KeyRefreshStatusSkipped
		} else {
			refreshStatus = KeyRefreshStatusRefreshed
		}
	}

	redactedKey, err := h.inMemoryStore.GetProviderKeyRedacted(provider, keyID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get rotated provider key: %v", err))
		return
	}

	// Audit trail: who rotated which key, when, and whether the catalog refresh
	// succeeded. The credential itself never enters the log — only identifiers
	// and the refresh error reason.
	operator := h.rotateOperator(ctx)
	logAudit("provider_key.rotate", auditActorAdmin, operator, auditOutcomeOK,
		"provider", string(provider), "key_id", keyID, "refresh_status", refreshStatus)
	persistAuditEvent(ctx, h.dbStore, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    operator,
		Action:     "provider_key.rotate",
		TargetType: "provider_key",
		TargetID:   keyID,
		Summary:    fmt.Sprintf("rotated provider key for %s (refresh_status=%s)", provider, refreshStatus),
		After:      map[string]any{"provider": string(provider), "key_id": keyID, "refresh_status": refreshStatus},
	})
	if refreshErr != nil {
		logAuditWarn("provider_key.rotate.refresh_failed", auditActorAdmin, operator, auditOutcomeFail,
			"provider", string(provider), "key_id", keyID, "error", refreshErr.Error())
	}

	SendJSON(ctx, RotateProviderKeyResponse{
		Message:       "Provider key rotated",
		Key:           redactedKey,
		RefreshStatus: refreshStatus,
		Warnings:      warnings,
	})
}

// rotateOperator resolves a human-readable actor for the rotation audit log.
// Admin-protected routes set IsLocalAdminContextKey; when the auth middleware
// also stored the configured admin username we prefer it, otherwise the
// generic local-admin marker is recorded rather than an empty field.
func (h *ProviderHandler) rotateOperator(ctx *fasthttp.RequestCtx) string {
	if isAdmin, ok := ctx.UserValue(schemas.IsLocalAdminContextKey).(bool); !ok || !isAdmin {
		return "unknown"
	}
	if h.dbStore != nil {
		if cfg, err := h.dbStore.GetAuthConfig(ctx); err == nil && cfg != nil && cfg.AdminUserName != nil {
			if name := strings.TrimSpace(cfg.AdminUserName.GetValue()); name != "" {
				return name
			}
		}
	}
	return "local-admin"
}

func (h *ProviderHandler) deleteProviderKey(ctx *fasthttp.RequestCtx) {
	provider, err := getProviderFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid provider: %v", err))
		return
	}

	keyID, err := getKeyIDFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}

	providerConfig, err := h.inMemoryStore.GetProviderConfigRaw(provider)
	if err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider not found: %v", err))
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider config: %v", err))
		return
	}

	if providerConfig.CustomProviderConfig != nil && providerConfig.CustomProviderConfig.IsKeyLess {
		SendError(ctx, fasthttp.StatusBadRequest, "Cannot delete keys on a keyless provider")
		return
	}

	redactedKey, err := h.inMemoryStore.GetProviderKeyRedacted(provider, keyID)
	if err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider key not found: %v", err))
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider key: %v", err))
		return
	}

	if err := h.inMemoryStore.RemoveProviderKey(ctx, provider, keyID); err != nil {
		logger.Warn("Failed to delete key %s for provider %s: %v", keyID, provider, err)
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider key not found: %v", err))
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to delete provider key: %v", err))
		return
	}

	if err := h.modelsManager.OnKeyDeleted(ctx, provider, keyID); err != nil {
		logger.Warn("Catalog refresh failed for provider %s after key delete: %v", provider, err)
	}

	SendJSON(ctx, redactedKey)
}

// refreshProviderModels handles POST /api/providers/{provider}/refresh-models.
// Re-runs list-models across every enabled key of the provider and returns the
// provider's keys with their freshly resolved discovery status.
func (h *ProviderHandler) refreshProviderModels(ctx *fasthttp.RequestCtx) {
	provider, err := getProviderFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid provider: %v", err))
		return
	}

	if _, err := h.inMemoryStore.GetProviderConfigRaw(provider); err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider not found: %v", err))
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider config: %v", err))
		return
	}

	if err := h.modelsManager.RefreshLiveModelsForAllKeys(ctx, provider); err != nil {
		if errors.Is(err, ErrRefreshInProgress) {
			SendError(ctx, fasthttp.StatusConflict, err.Error())
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to refresh models: %v", err))
		return
	}

	// Read back after the refresh so the caller sees the statuses this pass
	// produced rather than the ones it started from.
	keys, err := h.inMemoryStore.GetProviderKeysRedacted(provider)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider keys: %v", err))
		return
	}

	SendJSON(ctx, ListProviderKeysResponse{Keys: keys, Total: len(keys)})
}

// refreshProviderKeyModels handles
// POST /api/providers/{provider}/keys/{key_id}/refresh-models. Re-runs
// list-models for one key and returns it with its freshly resolved status.
func (h *ProviderHandler) refreshProviderKeyModels(ctx *fasthttp.RequestCtx) {
	provider, err := getProviderFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid provider: %v", err))
		return
	}

	keyID, err := getKeyIDFromCtx(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}

	if _, err := h.inMemoryStore.GetProviderKeyRedacted(provider, keyID); err != nil {
		if errors.Is(err, lib.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, fmt.Sprintf("Provider key not found: %v", err))
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider key: %v", err))
		return
	}

	if err := h.modelsManager.RefreshLiveModelsForKey(ctx, provider, keyID); err != nil {
		if errors.Is(err, ErrRefreshInProgress) {
			SendError(ctx, fasthttp.StatusConflict, err.Error())
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to refresh models: %v", err))
		return
	}

	refreshedKey, err := h.inMemoryStore.GetProviderKeyRedacted(provider, keyID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get provider key: %v", err))
		return
	}

	SendJSON(ctx, refreshedKey)
}

// mergeUpdatedKey merges an updated key with the old raw version, preserving
// stored values for masked placeholders. A placeholder without a stored
// counterpart is rejected so it can never reach persistence.
func (h *ProviderHandler) mergeUpdatedKey(oldRawKey, updateKey schemas.Key) (schemas.Key, error) {
	mergedKey := updateKey
	preserve := func(incoming, stored *schemas.SecretVar, field string) error {
		if !incoming.IsMaskedPlaceholder() {
			return nil
		}
		if stored == nil || !stored.IsSet() {
			return fmt.Errorf("masked preview cannot be used for %s without a stored value", field)
		}
		*incoming = *stored
		return nil
	}

	if err := preserve(&mergedKey.Value, &oldRawKey.Value, "value"); err != nil {
		return schemas.Key{}, err
	}

	if mergedKey.AzureKeyConfig != nil {
		var endpoint, clientID, clientSecret, tenantID *schemas.SecretVar
		if oldRawKey.AzureKeyConfig != nil {
			endpoint = &oldRawKey.AzureKeyConfig.Endpoint
			clientID = oldRawKey.AzureKeyConfig.ClientID
			clientSecret = oldRawKey.AzureKeyConfig.ClientSecret
			tenantID = oldRawKey.AzureKeyConfig.TenantID
		}
		for _, item := range []struct {
			incoming *schemas.SecretVar
			stored   *schemas.SecretVar
			field    string
		}{
			{&mergedKey.AzureKeyConfig.Endpoint, endpoint, "azure_key_config.endpoint"},
			{mergedKey.AzureKeyConfig.ClientID, clientID, "azure_key_config.client_id"},
			{mergedKey.AzureKeyConfig.ClientSecret, clientSecret, "azure_key_config.client_secret"},
			{mergedKey.AzureKeyConfig.TenantID, tenantID, "azure_key_config.tenant_id"},
		} {
			if err := preserve(item.incoming, item.stored, item.field); err != nil {
				return schemas.Key{}, err
			}
		}
	}

	if mergedKey.VertexKeyConfig != nil {
		var projectID, projectNumber, region, authCredentials *schemas.SecretVar
		if oldRawKey.VertexKeyConfig != nil {
			projectID = &oldRawKey.VertexKeyConfig.ProjectID
			projectNumber = &oldRawKey.VertexKeyConfig.ProjectNumber
			region = &oldRawKey.VertexKeyConfig.Region
			authCredentials = &oldRawKey.VertexKeyConfig.AuthCredentials
		}
		for _, item := range []struct {
			incoming *schemas.SecretVar
			stored   *schemas.SecretVar
			field    string
		}{
			{&mergedKey.VertexKeyConfig.ProjectID, projectID, "vertex_key_config.project_id"},
			{&mergedKey.VertexKeyConfig.ProjectNumber, projectNumber, "vertex_key_config.project_number"},
			{&mergedKey.VertexKeyConfig.Region, region, "vertex_key_config.region"},
			{&mergedKey.VertexKeyConfig.AuthCredentials, authCredentials, "vertex_key_config.auth_credentials"},
		} {
			if err := preserve(item.incoming, item.stored, item.field); err != nil {
				return schemas.Key{}, err
			}
		}
	}

	if mergedKey.BedrockKeyConfig != nil {
		var accessKey, secretKey, sessionToken, region, arn, roleARN, externalID, sessionName, batchRoleARN *schemas.SecretVar
		if oldRawKey.BedrockKeyConfig != nil {
			accessKey = &oldRawKey.BedrockKeyConfig.AccessKey
			secretKey = &oldRawKey.BedrockKeyConfig.SecretKey
			sessionToken = oldRawKey.BedrockKeyConfig.SessionToken
			region = oldRawKey.BedrockKeyConfig.Region
			arn = oldRawKey.BedrockKeyConfig.ARN
			roleARN = oldRawKey.BedrockKeyConfig.RoleARN
			externalID = oldRawKey.BedrockKeyConfig.ExternalID
			sessionName = oldRawKey.BedrockKeyConfig.RoleSessionName
			batchRoleARN = oldRawKey.BedrockKeyConfig.BatchRoleARN
		}
		for _, item := range []struct {
			incoming *schemas.SecretVar
			stored   *schemas.SecretVar
			field    string
		}{
			{&mergedKey.BedrockKeyConfig.AccessKey, accessKey, "bedrock_key_config.access_key"},
			{&mergedKey.BedrockKeyConfig.SecretKey, secretKey, "bedrock_key_config.secret_key"},
			{mergedKey.BedrockKeyConfig.SessionToken, sessionToken, "bedrock_key_config.session_token"},
			{mergedKey.BedrockKeyConfig.Region, region, "bedrock_key_config.region"},
			{mergedKey.BedrockKeyConfig.ARN, arn, "bedrock_key_config.arn"},
			{mergedKey.BedrockKeyConfig.RoleARN, roleARN, "bedrock_key_config.role_arn"},
			{mergedKey.BedrockKeyConfig.ExternalID, externalID, "bedrock_key_config.external_id"},
			{mergedKey.BedrockKeyConfig.RoleSessionName, sessionName, "bedrock_key_config.session_name"},
			{mergedKey.BedrockKeyConfig.BatchRoleARN, batchRoleARN, "bedrock_key_config.batch_role_arn"},
		} {
			if err := preserve(item.incoming, item.stored, item.field); err != nil {
				return schemas.Key{}, err
			}
		}
	}

	if mergedKey.BedrockMantleKeyConfig != nil {
		var accessKey, secretKey, sessionToken, region, roleARN, externalID, sessionName *schemas.SecretVar
		if oldRawKey.BedrockMantleKeyConfig != nil {
			accessKey = &oldRawKey.BedrockMantleKeyConfig.AccessKey
			secretKey = &oldRawKey.BedrockMantleKeyConfig.SecretKey
			sessionToken = oldRawKey.BedrockMantleKeyConfig.SessionToken
			region = oldRawKey.BedrockMantleKeyConfig.Region
			roleARN = oldRawKey.BedrockMantleKeyConfig.RoleARN
			externalID = oldRawKey.BedrockMantleKeyConfig.ExternalID
			sessionName = oldRawKey.BedrockMantleKeyConfig.RoleSessionName
		}
		for _, item := range []struct {
			incoming *schemas.SecretVar
			stored   *schemas.SecretVar
			field    string
		}{
			{&mergedKey.BedrockMantleKeyConfig.AccessKey, accessKey, "bedrock_mantle_key_config.access_key"},
			{&mergedKey.BedrockMantleKeyConfig.SecretKey, secretKey, "bedrock_mantle_key_config.secret_key"},
			{mergedKey.BedrockMantleKeyConfig.SessionToken, sessionToken, "bedrock_mantle_key_config.session_token"},
			{mergedKey.BedrockMantleKeyConfig.Region, region, "bedrock_mantle_key_config.region"},
			{mergedKey.BedrockMantleKeyConfig.RoleARN, roleARN, "bedrock_mantle_key_config.role_arn"},
			{mergedKey.BedrockMantleKeyConfig.ExternalID, externalID, "bedrock_mantle_key_config.external_id"},
			{mergedKey.BedrockMantleKeyConfig.RoleSessionName, sessionName, "bedrock_mantle_key_config.session_name"},
		} {
			if err := preserve(item.incoming, item.stored, item.field); err != nil {
				return schemas.Key{}, err
			}
		}
	}

	if mergedKey.VLLMKeyConfig != nil {
		var stored *schemas.SecretVar
		if oldRawKey.VLLMKeyConfig != nil {
			stored = &oldRawKey.VLLMKeyConfig.URL
		}
		if err := preserve(&mergedKey.VLLMKeyConfig.URL, stored, "vllm_key_config.url"); err != nil {
			return schemas.Key{}, err
		}
	}

	// ReplicateKeyConfig has no sensitive fields — pass through as-is
	if updateKey.ReplicateKeyConfig == nil && oldRawKey.ReplicateKeyConfig != nil {
		mergedKey.ReplicateKeyConfig = oldRawKey.ReplicateKeyConfig
	}

	if mergedKey.OllamaKeyConfig != nil {
		var stored *schemas.SecretVar
		if oldRawKey.OllamaKeyConfig != nil {
			stored = &oldRawKey.OllamaKeyConfig.URL
		}
		if err := preserve(&mergedKey.OllamaKeyConfig.URL, stored, "ollama_key_config.url"); err != nil {
			return schemas.Key{}, err
		}
	}

	if mergedKey.SGLKeyConfig != nil {
		var stored *schemas.SecretVar
		if oldRawKey.SGLKeyConfig != nil {
			stored = &oldRawKey.SGLKeyConfig.URL
		}
		if err := preserve(&mergedKey.SGLKeyConfig.URL, stored, "sgl_key_config.url"); err != nil {
			return schemas.Key{}, err
		}
	}

	mergedKey.ConfigHash = oldRawKey.ConfigHash
	mergedKey.Status = oldRawKey.Status

	return mergedKey, nil
}

func getKeyIDFromCtx(ctx *fasthttp.RequestCtx) (string, error) {
	keyValue := ctx.UserValue("key_id")
	if keyValue == nil {
		return "", fmt.Errorf("missing key_id parameter")
	}

	keyID, ok := keyValue.(string)
	if !ok || keyID == "" {
		return "", fmt.Errorf("invalid key_id parameter")
	}

	decoded, err := url.PathUnescape(keyID)
	if err != nil {
		return "", fmt.Errorf("invalid key_id parameter encoding: %v", err)
	}

	return decoded, nil
}

// validateProviderKeyURL checks that provider keys carry the nested fields
// config.schema.json marks as required, so a create or merge can never persist
// a key missing them (a masked update against a stored key lacking the section
// would otherwise only surface later as a downstream 500).
func validateProviderKeyURL(provider schemas.ModelProvider, key schemas.Key) error {
	switch provider {
	case schemas.Ollama:
		if key.OllamaKeyConfig == nil || !key.OllamaKeyConfig.URL.IsSet() {
			return fmt.Errorf("ollama_key_config.url is required for Ollama keys")
		}
	case schemas.SGL:
		if key.SGLKeyConfig == nil || !key.SGLKeyConfig.URL.IsSet() {
			return fmt.Errorf("sgl_key_config.url is required for SGL keys")
		}
	case schemas.Azure:
		if key.AzureKeyConfig == nil || !key.AzureKeyConfig.Endpoint.IsSet() {
			return fmt.Errorf("azure_key_config.endpoint is required for Azure keys")
		}
	case schemas.Bedrock:
		if key.BedrockKeyConfig == nil || key.BedrockKeyConfig.Region == nil || !key.BedrockKeyConfig.Region.IsSet() {
			return fmt.Errorf("bedrock_key_config.region is required for Bedrock keys")
		}
	case schemas.BedrockMantle:
		if key.BedrockMantleKeyConfig == nil || key.BedrockMantleKeyConfig.Region == nil || !key.BedrockMantleKeyConfig.Region.IsSet() {
			return fmt.Errorf("bedrock_mantle_key_config.region is required for Bedrock Mantle keys")
		}
	case schemas.VLLM:
		if key.VLLMKeyConfig == nil || !key.VLLMKeyConfig.URL.IsSet() {
			return fmt.Errorf("vllm_key_config.url is required for VLLM keys")
		}
		if key.VLLMKeyConfig.ModelName == "" {
			return fmt.Errorf("vllm_key_config.model_name is required for VLLM keys")
		}
	}
	return nil
}
