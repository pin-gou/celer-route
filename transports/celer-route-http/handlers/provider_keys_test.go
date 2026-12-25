package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	bifrost "github.com/pin-gou/celer-route/core"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
	"gorm.io/gorm"
)

// TestMergeUpdatedKey_Value locks in the invariant that a masked key preview can
// never be persisted as the real key value. The provider keys API renders keys
// redacted on GET; when a client echoes that placeholder back on update, the
// stored credential must be preserved. This is the write-side guard for
// issue #4353 (a masked "*"-laden preview leaking into the config store and
// later breaking JSON re-parsing on governance reload).
func TestMergeUpdatedKey_Value(t *testing.T) {
	h := &ProviderHandler{}
	merge := func(oldRaw, update schemas.Key) schemas.Key {
		t.Helper()
		merged, err := h.mergeUpdatedKey(oldRaw, update)
		if err != nil {
			t.Fatalf("mergeUpdatedKey returned error: %v", err)
		}
		return merged
	}

	const rawValue = "sk-realkey1234567890abcdefghij"

	newRaw := func() schemas.Key {
		return schemas.Key{ID: "key-1", Value: *schemas.NewSecretVar(rawValue)}
	}
	redactedOf := func(raw schemas.Key) schemas.Key {
		return schemas.Key{ID: "key-1", Value: *raw.Value.Redacted()}
	}

	t.Run("echoed current redaction preserves stored value", func(t *testing.T) {
		oldRaw := newRaw()
		oldRedacted := redactedOf(oldRaw)
		// Client sends back exactly what GET rendered.
		update := schemas.Key{ID: "key-1", Value: oldRedacted.Value}

		merged := merge(oldRaw, update)
		if merged.Value.GetValue() != rawValue {
			t.Fatalf("expected stored raw value preserved, got %q", merged.Value.GetValue())
		}
	})

	t.Run("mismatched mask still preserves stored value", func(t *testing.T) {
		// A redacted preview whose bytes differ from the server's current
		// redaction (e.g. a stale render, a different asterisk count, or a
		// preview from another replica). The old exact-match guard let this
		// through and persisted the mask; the fix must still preserve.
		oldRaw := newRaw()
		oldRedacted := redactedOf(oldRaw)
		mismatched := "diff" + strings.Repeat("*", 24) + "XYZW" // redacted-shaped, != oldRedacted
		if !schemas.NewSecretVar(mismatched).IsRedacted() {
			t.Fatalf("test setup: %q is not recognized as redacted", mismatched)
		}
		if mismatched == oldRedacted.Value.GetValue() {
			t.Fatalf("test setup: mismatched mask unexpectedly equals current redaction")
		}
		update := schemas.Key{ID: "key-1", Value: *schemas.NewSecretVar(mismatched)}

		merged := merge(oldRaw, update)
		if merged.Value.GetValue() != rawValue {
			t.Fatalf("masked preview must not be persisted; expected %q, got %q", rawValue, merged.Value.GetValue())
		}
		if strings.Contains(merged.Value.GetValue(), "*") {
			t.Fatalf("merged value still contains mask characters: %q", merged.Value.GetValue())
		}
	})

	t.Run("genuine new plaintext value is applied", func(t *testing.T) {
		oldRaw := newRaw()
		const newValue = "sk-brandnewkey0987654321zyxwvu"
		update := schemas.Key{ID: "key-1", Value: *schemas.NewSecretVar(newValue)}

		merged := merge(oldRaw, update)
		if merged.Value.GetValue() != newValue {
			t.Fatalf("expected new plaintext value applied, got %q", merged.Value.GetValue())
		}
	})

	t.Run("genuine env ref is applied not preserved", func(t *testing.T) {
		oldRaw := newRaw()
		// env refs report IsRedacted() but are an intentional change.
		update := schemas.Key{ID: "key-1", Value: *schemas.NewSecretVar("env.SOME_NEW_KEY")}

		merged := merge(oldRaw, update)
		if !merged.Value.IsFromEnv() || merged.Value.GetRawRef() != "env.SOME_NEW_KEY" {
			t.Fatalf("expected env ref applied, got ref=%q fromEnv=%v", merged.Value.GetRawRef(), merged.Value.IsFromEnv())
		}
		if merged.Value.GetValue() == rawValue {
			t.Fatalf("stored raw value leaked into an env-ref update")
		}
	})

	t.Run("empty value is not treated as redacted", func(t *testing.T) {
		// Empty non-secret values must stay empty so the downstream
		// "must not be empty" validation still fires. The merge must not
		// silently resurrect the stored value here.
		oldRaw := newRaw()
		update := schemas.Key{ID: "key-1", Value: *schemas.NewSecretVar("")}

		merged := merge(oldRaw, update)
		if merged.Value.GetValue() != "" {
			t.Fatalf("expected empty value preserved for validation, got %q", merged.Value.GetValue())
		}
	})
}

func TestMergeUpdatedKey_ProviderConfigMaskedPreviews(t *testing.T) {
	h := &ProviderHandler{}
	merge := func(oldRaw, update schemas.Key) schemas.Key {
		t.Helper()
		merged, err := h.mergeUpdatedKey(oldRaw, update)
		if err != nil {
			t.Fatalf("mergeUpdatedKey returned error: %v", err)
		}
		return merged
	}
	secret := func(value string) schemas.SecretVar { return *schemas.NewSecretVar(value) }
	secretPtr := func(value string) *schemas.SecretVar { return schemas.NewSecretVar(value) }
	staleMaskValue := func(prefix, suffix string) string {
		return prefix + strings.Repeat("*", 24) + suffix
	}
	staleMask := func(prefix, suffix string) schemas.SecretVar {
		return secret(staleMaskValue(prefix, suffix))
	}

	oldRaw := schemas.Key{
		AzureKeyConfig: &schemas.AzureKeyConfig{
			Endpoint:     secret("https://current.azure.example.com"),
			ClientSecret: secretPtr("azure-client-secret-current"),
		},
		VertexKeyConfig: &schemas.VertexKeyConfig{
			AuthCredentials: secret("vertex-auth-credentials-current"),
		},
		BedrockKeyConfig: &schemas.BedrockKeyConfig{
			AccessKey:    secret("bedrock-access-key-current"),
			SessionToken: secretPtr("bedrock-session-token-current"),
		},
		BedrockMantleKeyConfig: &schemas.BedrockMantleKeyConfig{
			SecretKey: secret("mantle-secret-key-current"),
		},
		VLLMKeyConfig:   &schemas.VLLMKeyConfig{URL: secret("https://current.vllm.example.com")},
		OllamaKeyConfig: &schemas.OllamaKeyConfig{URL: secret("https://current.ollama.example.com")},
		SGLKeyConfig:    &schemas.SGLKeyConfig{URL: secret("https://current.sgl.example.com")},
	}
	update := schemas.Key{
		AzureKeyConfig: &schemas.AzureKeyConfig{
			Endpoint:     staleMask("azur", "0001"),
			ClientSecret: secretPtr(staleMaskValue("azcs", "0002")),
		},
		VertexKeyConfig: &schemas.VertexKeyConfig{
			AuthCredentials: staleMask("vert", "0003"),
		},
		BedrockKeyConfig: &schemas.BedrockKeyConfig{
			AccessKey:    staleMask("beda", "0004"),
			SessionToken: secretPtr(staleMaskValue("beds", "0005")),
		},
		BedrockMantleKeyConfig: &schemas.BedrockMantleKeyConfig{
			SecretKey: staleMask("mant", "0006"),
		},
		VLLMKeyConfig:   &schemas.VLLMKeyConfig{URL: staleMask("vllm", "0007")},
		OllamaKeyConfig: &schemas.OllamaKeyConfig{URL: staleMask("olla", "0008")},
		SGLKeyConfig:    &schemas.SGLKeyConfig{URL: staleMask("sgla", "0009")},
	}

	merged := merge(oldRaw, update)
	checks := []struct {
		name string
		got  string
		want string
	}{
		{"azure endpoint", merged.AzureKeyConfig.Endpoint.GetValue(), oldRaw.AzureKeyConfig.Endpoint.GetValue()},
		{"azure client secret", merged.AzureKeyConfig.ClientSecret.GetValue(), oldRaw.AzureKeyConfig.ClientSecret.GetValue()},
		{"vertex credentials", merged.VertexKeyConfig.AuthCredentials.GetValue(), oldRaw.VertexKeyConfig.AuthCredentials.GetValue()},
		{"bedrock access key", merged.BedrockKeyConfig.AccessKey.GetValue(), oldRaw.BedrockKeyConfig.AccessKey.GetValue()},
		{"bedrock session token", merged.BedrockKeyConfig.SessionToken.GetValue(), oldRaw.BedrockKeyConfig.SessionToken.GetValue()},
		{"mantle secret key", merged.BedrockMantleKeyConfig.SecretKey.GetValue(), oldRaw.BedrockMantleKeyConfig.SecretKey.GetValue()},
		{"vllm url", merged.VLLMKeyConfig.URL.GetValue(), oldRaw.VLLMKeyConfig.URL.GetValue()},
		{"ollama url", merged.OllamaKeyConfig.URL.GetValue(), oldRaw.OllamaKeyConfig.URL.GetValue()},
		{"sgl url", merged.SGLKeyConfig.URL.GetValue(), oldRaw.SGLKeyConfig.URL.GetValue()},
	}
	for _, check := range checks {
		if check.got != check.want {
			t.Errorf("%s: expected stored value %q, got %q", check.name, check.want, check.got)
		}
	}

	update.VLLMKeyConfig.URL = secret("env.NEW_VLLM_URL")
	merged = merge(oldRaw, update)
	if !merged.VLLMKeyConfig.URL.IsFromEnv() || merged.VLLMKeyConfig.URL.GetRawRef() != "env.NEW_VLLM_URL" {
		t.Fatalf("expected nested env ref applied, got ref=%q", merged.VLLMKeyConfig.URL.GetRawRef())
	}
}

func TestMergeUpdatedKey_RejectsMaskWithoutStoredCounterpart(t *testing.T) {
	h := &ProviderHandler{}
	mask := *schemas.NewSecretVar("abcd" + strings.Repeat("*", 24) + "wxyz")

	tests := []struct {
		name    string
		oldRaw  schemas.Key
		update  schemas.Key
		wantErr string
	}{
		{
			name:    "missing config section",
			oldRaw:  schemas.Key{},
			update:  schemas.Key{VLLMKeyConfig: &schemas.VLLMKeyConfig{URL: mask}},
			wantErr: "vllm_key_config.url",
		},
		{
			name: "missing optional field",
			oldRaw: schemas.Key{BedrockKeyConfig: &schemas.BedrockKeyConfig{
				AccessKey: *schemas.NewSecretVar("stored-access-key"),
			}},
			update: schemas.Key{BedrockKeyConfig: &schemas.BedrockKeyConfig{
				SessionToken: schemas.NewSecretVar(mask.GetValue()),
			}},
			wantErr: "bedrock_key_config.session_token",
		},
		{
			name: "empty stored value",
			oldRaw: schemas.Key{VLLMKeyConfig: &schemas.VLLMKeyConfig{
				URL: *schemas.NewSecretVar(""),
			}},
			update:  schemas.Key{VLLMKeyConfig: &schemas.VLLMKeyConfig{URL: mask}},
			wantErr: "vllm_key_config.url",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := h.mergeUpdatedKey(tt.oldRaw, tt.update)
			if err == nil {
				t.Fatal("expected masked preview without stored counterpart to fail")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error to name %q, got %q", tt.wantErr, err)
			}
		})
	}
}

// validateProviderKeyURL must enforce every nested field config.schema.json
// marks as required, so neither create nor a masked-update merge can persist a
// key missing them.
func TestValidateProviderKeyRequiredNestedFields(t *testing.T) {
	region := schemas.NewSecretVar("us-east-1")
	cases := []struct {
		name     string
		provider schemas.ModelProvider
		key      schemas.Key
		wantErr  string
	}{
		{"azure missing endpoint", schemas.Azure, schemas.Key{AzureKeyConfig: &schemas.AzureKeyConfig{}}, "azure_key_config.endpoint"},
		{"azure nil config", schemas.Azure, schemas.Key{}, "azure_key_config.endpoint"},
		{"azure ok", schemas.Azure, schemas.Key{AzureKeyConfig: &schemas.AzureKeyConfig{Endpoint: *schemas.NewSecretVar("https://x.openai.azure.com")}}, ""},
		{"bedrock missing region", schemas.Bedrock, schemas.Key{BedrockKeyConfig: &schemas.BedrockKeyConfig{}}, "bedrock_key_config.region"},
		{"bedrock ok", schemas.Bedrock, schemas.Key{BedrockKeyConfig: &schemas.BedrockKeyConfig{Region: region}}, ""},
		{"mantle missing region", schemas.BedrockMantle, schemas.Key{BedrockMantleKeyConfig: &schemas.BedrockMantleKeyConfig{}}, "bedrock_mantle_key_config.region"},
		{"mantle ok", schemas.BedrockMantle, schemas.Key{BedrockMantleKeyConfig: &schemas.BedrockMantleKeyConfig{Region: region}}, ""},
		{"vllm missing url", schemas.VLLM, schemas.Key{VLLMKeyConfig: &schemas.VLLMKeyConfig{ModelName: "m"}}, "vllm_key_config.url"},
		{"vllm missing model_name", schemas.VLLM, schemas.Key{VLLMKeyConfig: &schemas.VLLMKeyConfig{URL: *schemas.NewSecretVar("http://vllm:8000")}}, "vllm_key_config.model_name"},
		{"vllm ok", schemas.VLLM, schemas.Key{VLLMKeyConfig: &schemas.VLLMKeyConfig{URL: *schemas.NewSecretVar("http://vllm:8000"), ModelName: "m"}}, ""},
		{"openai unaffected", schemas.OpenAI, schemas.Key{}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateProviderKeyURL(tc.provider, tc.key)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

// refreshHandlerForTest builds a ProviderHandler with one keyed provider and a
// recording models manager.
func refreshHandlerForTest(mgr *mockModelsManager) *ProviderHandler {
	SetLogger(&mockLogger{})
	lib.SetLogger(&mockLogger{})
	return &ProviderHandler{
		inMemoryStore: &lib.Config{
			Providers: map[schemas.ModelProvider]configstore.ProviderConfig{
				"openai": {Keys: []schemas.Key{{ID: "key-1"}}},
			},
		},
		modelsManager: mgr,
	}
}

func TestRefreshProviderModels_DelegatesToModelsManager(t *testing.T) {
	mgr := &mockModelsManager{}
	h := refreshHandlerForTest(mgr)

	ctx := newTestRequestCtx("")
	ctx.SetUserValue("provider", "openai")
	h.refreshProviderModels(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("status got %d, want 200; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if len(mgr.refreshProviderCalls) != 1 || mgr.refreshProviderCalls[0] != "openai" {
		t.Fatalf("expected one provider-level refresh for openai, got %v", mgr.refreshProviderCalls)
	}
}

func TestRefreshProviderKeyModels_DelegatesToModelsManager(t *testing.T) {
	mgr := &mockModelsManager{}
	h := refreshHandlerForTest(mgr)

	ctx := newTestRequestCtx("")
	ctx.SetUserValue("provider", "openai")
	ctx.SetUserValue("key_id", "key-1")
	h.refreshProviderKeyModels(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("status got %d, want 200; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if len(mgr.refreshKeyCalls) != 1 || mgr.refreshKeyCalls[0].keyID != "key-1" {
		t.Fatalf("expected one refresh for key-1, got %v", mgr.refreshKeyCalls)
	}
}

// A refresh already running for the provider must surface as 409 rather than
// stacking another (enabled keys x 2) burst of upstream calls, so the UI can
// tell the user to wait instead of silently doubling the load.
func TestRefreshProviderModels_InFlightReturns409(t *testing.T) {
	mgr := &mockModelsManager{refreshErr: ErrRefreshInProgress}
	h := refreshHandlerForTest(mgr)

	ctx := newTestRequestCtx("")
	ctx.SetUserValue("provider", "openai")
	h.refreshProviderModels(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("status got %d, want 409; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

func TestRefreshProviderKeyModels_UnknownKeyReturns404(t *testing.T) {
	mgr := &mockModelsManager{}
	h := refreshHandlerForTest(mgr)

	ctx := newTestRequestCtx("")
	ctx.SetUserValue("provider", "openai")
	ctx.SetUserValue("key_id", "does-not-exist")
	h.refreshProviderKeyModels(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("status got %d, want 404; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if len(mgr.refreshKeyCalls) != 0 {
		t.Fatalf("expected no upstream refresh for an unknown key, got %v", mgr.refreshKeyCalls)
	}
}

func TestRefreshProviderModels_UnknownProviderReturns404(t *testing.T) {
	mgr := &mockModelsManager{}
	h := refreshHandlerForTest(mgr)

	ctx := newTestRequestCtx("")
	ctx.SetUserValue("provider", "does-not-exist")
	h.refreshProviderModels(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("status got %d, want 404; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if len(mgr.refreshProviderCalls) != 0 {
		t.Fatalf("expected no upstream refresh for an unknown provider, got %v", mgr.refreshProviderCalls)
	}
}

// test-models (batch) endpoint validation tests -------------------------------

func TestTestProviderModels_EmptyModels(t *testing.T) {
	h := &ProviderHandler{client: &bifrost.Bifrost{}}
	ctx := newTestRequestCtx(`{"models":[]}`)
	ctx.SetUserValue("provider", "openai")
	h.testProviderModels(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("status got %d, want 400; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

func TestTestProviderModels_AllEmptyAfterDedup(t *testing.T) {
	h := &ProviderHandler{client: &bifrost.Bifrost{}}
	ctx := newTestRequestCtx(`{"models":["", "  ", "\t"]}`)
	ctx.SetUserValue("provider", "openai")
	h.testProviderModels(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("status got %d, want 400; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

func TestTestProviderModels_TooMany(t *testing.T) {
	models := make([]string, maxTestModelsPerBatch+1)
	for i := range models {
		models[i] = fmt.Sprintf("model-%d", i)
	}
	body, _ := json.Marshal(TestModelsRequest{Models: models})

	h := &ProviderHandler{client: &bifrost.Bifrost{}}
	ctx := newTestRequestCtx(string(body))
	ctx.SetUserValue("provider", "openai")
	h.testProviderModels(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("status got %d, want 400; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

func TestTestProviderModels_NilClient(t *testing.T) {
	h := &ProviderHandler{}
	ctx := newTestRequestCtx(`{"models":["gpt-4"]}`)
	ctx.SetUserValue("provider", "openai")
	h.testProviderModels(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusInternalServerError {
		t.Fatalf("status got %d, want 500; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

// test-model endpoint validation tests ---------------------------------------

func TestTestProviderModel_MissingModel(t *testing.T) {
	h := &ProviderHandler{client: &bifrost.Bifrost{}}
	ctx := newTestRequestCtx(`{}`)
	ctx.SetUserValue("provider", "openai")
	h.testProviderModel(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("status got %d, want 400; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

func TestTestProviderModel_NilClient(t *testing.T) {
	h := &ProviderHandler{}
	ctx := newTestRequestCtx(`{"model":"gpt-4"}`)
	ctx.SetUserValue("provider", "openai")
	h.testProviderModel(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusInternalServerError {
		t.Fatalf("status got %d, want 500; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

func TestTestProviderModel_UnknownKey(t *testing.T) {
	SetLogger(&mockLogger{})
	lib.SetLogger(&mockLogger{})

	h := &ProviderHandler{
		client: &bifrost.Bifrost{},
		inMemoryStore: &lib.Config{
			Providers: map[schemas.ModelProvider]configstore.ProviderConfig{
				"openai": {Keys: []schemas.Key{{ID: "key-1"}}},
			},
		},
	}
	ctx := newTestRequestCtx(`{"model":"gpt-4","key_id":"does-not-exist"}`)
	ctx.SetUserValue("provider", "openai")
	h.testProviderModel(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("status got %d, want 404; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

// Regression for the custom-provider path: required-field validation must run
// against the resolved BASE provider, not the custom route name, or a custom
// provider based on Bedrock would skip the region requirement entirely.
func TestCreateProviderKey_CustomBedrockRequiresRegion(t *testing.T) {
	SetLogger(&mockLogger{})
	lib.SetLogger(&mockLogger{})

	h := &ProviderHandler{
		inMemoryStore: &lib.Config{
			Providers: map[schemas.ModelProvider]configstore.ProviderConfig{
				"aws-custom": {
					CustomProviderConfig: &schemas.CustomProviderConfig{
						BaseProviderType: schemas.Bedrock,
					},
				},
			},
		},
		modelsManager: &mockModelsManager{},
	}

	ctx := newTestRequestCtx(`{"value":"AKIAEXAMPLEKEY","weight":1.0,"bedrock_key_config":{}}`)
	ctx.SetUserValue("provider", "aws-custom")

	h.createProviderKey(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("custom-bedrock create without region: status got %d, want 400; body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if body := string(ctx.Response.Body()); !strings.Contains(body, "bedrock_key_config.region") {
		t.Fatalf("expected bedrock_key_config.region error, got %s", body)
	}
}

// --- P4a-2: credential rotation ------------------------------------------

// rotateTestStore models the two store calls lib.Config.UpdateProviderKey makes
// on the rotation path. tableRowID stands in for TableKey.ID, the numeric key
// that virtual-key provider configs reference — rotation must never change it.
type rotateTestStore struct {
	configstore.ConfigStore
	keys       map[string]schemas.Key
	tableRowID uint
}

func newRotateTestStore(keys ...schemas.Key) *rotateTestStore {
	s := &rotateTestStore{keys: map[string]schemas.Key{}, tableRowID: 42}
	for _, k := range keys {
		s.keys[k.ID] = k
	}
	return s
}

func (s *rotateTestStore) UpdateProviderKey(_ context.Context, provider schemas.ModelProvider, keyID string, key schemas.Key, _ ...*gorm.DB) error {
	existing, ok := s.keys[keyID]
	if !ok {
		return configstore.ErrNotFound
	}
	key.ID = existing.ID
	s.keys[keyID] = key
	return nil
}

func (s *rotateTestStore) GetProviderKey(_ context.Context, _ schemas.ModelProvider, keyID string) (*schemas.Key, error) {
	key, ok := s.keys[keyID]
	if !ok {
		return nil, configstore.ErrNotFound
	}
	cp := key
	return &cp, nil
}

func rotateHandlerForTest(t *testing.T, store *rotateTestStore, keys ...schemas.Key) *ProviderHandler {
	t.Helper()
	SetLogger(&mockLogger{})
	lib.SetLogger(&mockLogger{})
	if store == nil {
		store = newRotateTestStore(keys...)
	}
	return &ProviderHandler{
		dbStore: nil,
		inMemoryStore: &lib.Config{
			ConfigStore: store,
			Providers: map[schemas.ModelProvider]configstore.ProviderConfig{
				"openai": {Keys: keys},
				// A key that belongs to another provider: used by the 404 case.
				"anthropic": {Keys: []schemas.Key{{
					ID: "key-other", Name: "other", Value: *schemas.NewSecretVar("sk-anthropic-secret"),
				}}},
			},
		},
		modelsManager: &mockModelsManager{},
	}
}

func storedValue(s *rotateTestStore, keyID string) string {
	key := s.keys[keyID]
	return key.Value.GetValue()
}

func rotateCtx(provider, keyID, body string) *fasthttp.RequestCtx {
	ctx := newTestRequestCtx(body)
	ctx.SetUserValue("provider", provider)
	ctx.SetUserValue("key_id", keyID)
	return ctx
}

func TestRotateProviderKey_ReplacesValueKeepsIdentity(t *testing.T) {
	const oldSecret = "sk-oldcredential0123456789"
	oldKey := schemas.Key{
		ID: "key-1", Name: "primary", Weight: 0.5,
		Value: *schemas.NewSecretVar(oldSecret), Enabled: bifrost.Ptr(true),
	}
	store := newRotateTestStore(oldKey)
	h := rotateHandlerForTest(t, store, oldKey)

	const newSecret = "sk-newcredential9876543210"
	ctx := rotateCtx("openai", "key-1", `{"value":"`+newSecret+`"}`)
	h.rotateProviderKey(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}

	raw, err := h.inMemoryStore.GetProviderKeyRaw("openai", "key-1")
	if err != nil {
		t.Fatalf("reload raw key: %v", err)
	}
	if got := raw.Value.GetValue(); got != newSecret {
		t.Fatalf("in-memory value got %q, want the rotated credential", got)
	}
	if raw.ID != "key-1" || raw.Name != "primary" {
		t.Fatalf("identity drifted: id=%q name=%q", raw.ID, raw.Name)
	}
	if raw.Weight != 0.5 || raw.Enabled == nil || !*raw.Enabled {
		t.Fatalf("non-credential fields drifted: weight=%v enabled=%v", raw.Weight, raw.Enabled)
	}

	stored, ok := store.keys["key-1"]
	if !ok {
		t.Fatalf("store lost the key")
	}
	if stored.Value.GetValue() != newSecret {
		t.Fatalf("store value got %q, want the rotated credential", stored.Value.GetValue())
	}
	if stored.ID != "key-1" || stored.Name != "primary" {
		t.Fatalf("store identity drifted: id=%q name=%q", stored.ID, stored.Name)
	}

	body := string(ctx.Response.Body())
	if strings.Contains(body, newSecret) || strings.Contains(body, oldSecret) {
		t.Fatalf("response leaked a plaintext credential: %s", body)
	}
	if !strings.Contains(body, `"id":"key-1"`) {
		t.Fatalf("response should carry the redacted key view, got %s", body)
	}
}

func TestRotateProviderKey_RejectsMaskedPlaceholder(t *testing.T) {
	oldKey := schemas.Key{ID: "key-1", Name: "primary", Value: *schemas.NewSecretVar("sk-oldcredential0123456789")}
	store := newRotateTestStore(oldKey)
	h := rotateHandlerForTest(t, store, oldKey)

	masked := "abcd" + strings.Repeat("*", 24) + "wxyz"
	ctx := rotateCtx("openai", "key-1", `{"value":"`+masked+`"}`)
	h.rotateProviderKey(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("want 400, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if body := string(ctx.Response.Body()); !strings.Contains(body, "plaintext") {
		t.Fatalf("expected the plaintext requirement in the error, got %s", body)
	}
	if got := storedValue(store, "key-1"); got != "sk-oldcredential0123456789" {
		t.Fatalf("masked rotation must not write the store, value=%q", got)
	}
}

func TestRotateProviderKey_RejectsEmptyValue(t *testing.T) {
	oldKey := schemas.Key{ID: "key-1", Name: "primary", Value: *schemas.NewSecretVar("sk-oldcredential0123456789")}
	store := newRotateTestStore(oldKey)
	h := rotateHandlerForTest(t, store, oldKey)

	for _, body := range []string{`{"value":""}`, `{"value":"   "}`, `{}`} {
		ctx := rotateCtx("openai", "key-1", body)
		h.rotateProviderKey(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
			t.Fatalf("body %s: want 400, got %d", body, ctx.Response.StatusCode())
		}
	}
}

func TestRotateProviderKey_KeyNotOwnedByProviderReturns404(t *testing.T) {
	oldKey := schemas.Key{ID: "key-1", Name: "primary", Value: *schemas.NewSecretVar("sk-oldcredential0123456789")}
	store := newRotateTestStore(oldKey)
	h := rotateHandlerForTest(t, store, oldKey)

	ctx := rotateCtx("openai", "key-other", `{"value":"sk-replacement0123456789"}`)
	h.rotateProviderKey(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if got := storedValue(store, "key-1"); got != "sk-oldcredential0123456789" {
		t.Fatalf("a 404 must not mutate any key, value=%q", got)
	}
}

// The virtual-key join table keys on the numeric TableKey.ID, not on the
// KeyID string. Rotation writes through UpdateProviderKey → gorm Save on the
// existing primary key, so the row keeps its identity. The fake pins the
// contract at the handler boundary: the store sees an update for the same
// key, never a delete+create pair.
func TestRotateProviderKey_PreservesVirtualKeyKeyAssociation(t *testing.T) {
	oldKey := schemas.Key{ID: "key-1", Name: "primary", Value: *schemas.NewSecretVar("sk-oldcredential0123456789")}
	store := newRotateTestStore(oldKey)
	h := rotateHandlerForTest(t, store, oldKey)

	ctx := rotateCtx("openai", "key-1", `{"value":"sk-newcredential9876543210"}`)
	h.rotateProviderKey(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if len(store.keys) != 1 {
		t.Fatalf("rotation must update in place, store holds %d keys", len(store.keys))
	}
	if store.tableRowID != 42 {
		t.Fatalf("rotation changed the TableKey row id (VK join target): %d", store.tableRowID)
	}
	if _, ok := store.keys["key-1"]; !ok {
		t.Fatalf("rotation replaced the key id; VK provider configs would orphan")
	}
}

// --- Phase 8 (R3/R4/K4): rotation refresh status + warnings ---------------

type rotateResponseBody struct {
	Message       string      `json:"message"`
	Key           schemas.Key `json:"key"`
	RefreshStatus string      `json:"refresh_status"`
	Warnings      []string    `json:"warnings"`
}

func decodeRotateResponse(t *testing.T, ctx *fasthttp.RequestCtx) rotateResponseBody {
	t.Helper()
	var resp rotateResponseBody
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode rotate response: %v (body=%s)", err, ctx.Response.Body())
	}
	return resp
}

// rotateCaptureLogger records log lines so the rotation audit trail can be
// asserted without depending on stdout. It embeds mockLogger for the methods
// required by the schemas.Logger interface.
type rotateCaptureLogger struct {
	mockLogger
	mu    sync.Mutex
	infos []string
	warns []string
}

func (l *rotateCaptureLogger) Info(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.infos = append(l.infos, fmt.Sprintf(format, args...))
}

func (l *rotateCaptureLogger) Warn(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.warns = append(l.warns, fmt.Sprintf(format, args...))
}

func (l *rotateCaptureLogger) snapshot() (infos, warns []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.infos...), append([]string(nil), l.warns...)
}

func TestRotateProviderKey_RefreshedStatusOnSuccess(t *testing.T) {
	const oldSecret = "sk-oldcredential0123456789"
	oldKey := schemas.Key{ID: "key-1", Name: "primary", Value: *schemas.NewSecretVar(oldSecret)}
	store := newRotateTestStore(oldKey)
	h := rotateHandlerForTest(t, store, oldKey)
	modelsManager := &mockModelsManager{}
	h.modelsManager = modelsManager

	const newSecret = "sk-newcredential9876543210"
	ctx := rotateCtx("openai", "key-1", `{"value":"`+newSecret+`"}`)
	h.rotateProviderKey(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	resp := decodeRotateResponse(t, ctx)
	if resp.RefreshStatus != "refreshed" {
		t.Fatalf("refresh_status got %q, want refreshed", resp.RefreshStatus)
	}
	if len(resp.Warnings) != 0 {
		t.Fatalf("successful refresh should not emit warnings, got %v", resp.Warnings)
	}
	if len(modelsManager.onKeyUpdatedCalls) != 1 ||
		modelsManager.onKeyUpdatedCalls[0].provider != "openai" ||
		modelsManager.onKeyUpdatedCalls[0].keyID != "key-1" {
		t.Fatalf("OnKeyUpdated calls got %+v, want one call for openai/key-1", modelsManager.onKeyUpdatedCalls)
	}
	if strings.Contains(string(ctx.Response.Body()), newSecret) || strings.Contains(string(ctx.Response.Body()), oldSecret) {
		t.Fatalf("response leaked a plaintext credential: %s", ctx.Response.Body())
	}
}

func TestRotateProviderKey_FailedRefreshReturnsWarning(t *testing.T) {
	const oldSecret = "sk-oldcredential0123456789"
	oldKey := schemas.Key{ID: "key-1", Name: "primary", Value: *schemas.NewSecretVar(oldSecret)}
	store := newRotateTestStore(oldKey)
	h := rotateHandlerForTest(t, store, oldKey)
	modelsManager := &mockModelsManager{onKeyUpdatedErr: errors.New("catalog unavailable")}
	h.modelsManager = modelsManager

	const newSecret = "sk-newcredential9876543210"
	ctx := rotateCtx("openai", "key-1", `{"value":"`+newSecret+`"}`)
	h.rotateProviderKey(ctx)

	// The credential is already persisted, so the status stays 200 but the
	// refresh failure must be surfaced in the additive response fields.
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200 even when refresh fails, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if got := storedValue(store, "key-1"); got != newSecret {
		t.Fatalf("rotated credential should be persisted, got %q", got)
	}
	resp := decodeRotateResponse(t, ctx)
	if resp.RefreshStatus != "failed" {
		t.Fatalf("refresh_status got %q, want failed", resp.RefreshStatus)
	}
	if len(resp.Warnings) == 0 || !strings.Contains(strings.Join(resp.Warnings, " "), "catalog unavailable") {
		t.Fatalf("warnings should include the refresh failure reason, got %v", resp.Warnings)
	}
	body := string(ctx.Response.Body())
	if strings.Contains(body, newSecret) || strings.Contains(body, oldSecret) {
		t.Fatalf("response leaked a plaintext credential: %s", body)
	}
}

func TestRotateProviderKey_SkippedStatusForDisabledKey(t *testing.T) {
	const oldSecret = "sk-oldcredential0123456789"
	oldKey := schemas.Key{
		ID: "key-1", Name: "primary", Value: *schemas.NewSecretVar(oldSecret),
		Enabled: bifrost.Ptr(false),
	}
	store := newRotateTestStore(oldKey)
	h := rotateHandlerForTest(t, store, oldKey)
	modelsManager := &mockModelsManager{}
	h.modelsManager = modelsManager

	const newSecret = "sk-newcredential9876543210"
	ctx := rotateCtx("openai", "key-1", `{"value":"`+newSecret+`"}`)
	h.rotateProviderKey(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	resp := decodeRotateResponse(t, ctx)
	if resp.RefreshStatus != "skipped" {
		t.Fatalf("disabled key refresh_status got %q, want skipped", resp.RefreshStatus)
	}
	if len(resp.Warnings) != 0 {
		t.Fatalf("skipped refresh should not emit warnings, got %v", resp.Warnings)
	}
	if len(modelsManager.onKeyUpdatedCalls) != 1 {
		t.Fatalf("disabled key rotation should still invalidate the key config, got %d calls", len(modelsManager.onKeyUpdatedCalls))
	}
}

func TestRotateProviderKey_SkippedStatusWhenModelsManagerMissing(t *testing.T) {
	const oldSecret = "sk-oldcredential0123456789"
	oldKey := schemas.Key{ID: "key-1", Name: "primary", Value: *schemas.NewSecretVar(oldSecret)}
	store := newRotateTestStore(oldKey)
	h := rotateHandlerForTest(t, store, oldKey)
	h.modelsManager = nil

	ctx := rotateCtx("openai", "key-1", `{"value":"sk-newcredential9876543210"}`)
	h.rotateProviderKey(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	resp := decodeRotateResponse(t, ctx)
	if resp.RefreshStatus != "skipped" {
		t.Fatalf("missing models manager refresh_status got %q, want skipped", resp.RefreshStatus)
	}
}

func TestRotateProviderKey_RejectsSameValue(t *testing.T) {
	const oldSecret = "sk-oldcredential0123456789"
	oldKey := schemas.Key{ID: "key-1", Name: "primary", Value: *schemas.NewSecretVar(oldSecret)}
	store := newRotateTestStore(oldKey)
	h := rotateHandlerForTest(t, store, oldKey)

	ctx := rotateCtx("openai", "key-1", `{"value":"`+oldSecret+`"}`)
	h.rotateProviderKey(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("want 400, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if !strings.Contains(string(ctx.Response.Body()), "must differ") {
		t.Fatalf("expected same-value error to explain the conflict, got %s", ctx.Response.Body())
	}
	if got := storedValue(store, "key-1"); got != oldSecret {
		t.Fatalf("same-value rotation must not modify the store, value=%q", got)
	}
}

func TestRotateProviderKey_StructuredAuditLogWithoutCredential(t *testing.T) {
	const oldSecret = "sk-oldcredential0123456789"
	oldKey := schemas.Key{ID: "key-1", Name: "primary", Value: *schemas.NewSecretVar(oldSecret)}
	store := newRotateTestStore(oldKey)
	h := rotateHandlerForTest(t, store, oldKey)
	modelsManager := &mockModelsManager{onKeyUpdatedErr: errors.New("catalog unavailable")}
	h.modelsManager = modelsManager

	capture := &rotateCaptureLogger{}
	SetLogger(capture)
	t.Cleanup(func() { SetLogger(&mockLogger{}) })

	const newSecret = "sk-newcredential9876543210"
	ctx := rotateCtx("openai", "key-1", `{"value":"`+newSecret+`"}`)
	ctx.SetUserValue(schemas.IsLocalAdminContextKey, true)
	h.rotateProviderKey(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	infos, warns := capture.snapshot()
	all := strings.Join(append(infos, warns...), "\n")
	for _, want := range []string{
		"event=provider_key.rotate",
		"actor_type=admin",
		`actor_id="local-admin"`,
		"outcome=success",
		`provider="openai"`,
		`key_id="key-1"`,
		"at=",
	} {
		if !strings.Contains(all, want) {
			t.Fatalf("audit log missing %q:\n%s", want, all)
		}
	}
	if len(warns) == 0 || !strings.Contains(warns[0], "catalog unavailable") {
		t.Fatalf("refresh failure log should include the error reason, got %v", warns)
	}
	if !strings.Contains(warns[0], "event=provider_key.rotate.refresh_failed") || !strings.Contains(warns[0], "actor_type=admin") {
		t.Fatalf("refresh failure warn must use the structured audit helper, got %v", warns)
	}
	if strings.Contains(all, oldSecret) || strings.Contains(all, newSecret) {
		t.Fatalf("audit log leaked a plaintext credential:\n%s", all)
	}
}
