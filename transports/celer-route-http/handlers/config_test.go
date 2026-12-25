package handlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"reflect"
	"strings"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	configstoreTables "github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

func TestGetPasswordPolicyFailures(t *testing.T) {
	tests := []struct {
		name     string
		password string
		want     []string
	}{
		{
			name:     "valid password",
			password: "StrongPass1!",
			want:     []string{},
		},
		{
			name:     "missing all requirements",
			password: "",
			want: []string{
				"at least 12 characters",
				"one uppercase letter",
				"one lowercase letter",
				"one number",
				"one special character",
			},
		},
		{
			name:     "missing character classes",
			password: "weakpassword",
			want: []string{
				"one uppercase letter",
				"one number",
				"one special character",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := getPasswordPolicyFailures(tt.password)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("getPasswordPolicyFailures() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestValidateApplicationLogSettings(t *testing.T) {
	tests := []struct {
		name           string
		logLevel       string
		logOutputStyle string
		wantErr        bool
		errSubstr      string
	}{
		{name: "both empty (follow boot args)", logLevel: "", logOutputStyle: ""},
		{name: "valid level only", logLevel: "debug", logOutputStyle: ""},
		{name: "valid style only", logLevel: "", logOutputStyle: "pretty"},
		{name: "valid both", logLevel: "warn", logOutputStyle: "json"},
		{name: "error level valid", logLevel: "error", logOutputStyle: "json"},
		{name: "invalid level rejected", logLevel: "verbose", logOutputStyle: "", wantErr: true, errSubstr: "log_level"},
		{name: "invalid style rejected", logLevel: "info", logOutputStyle: "text", wantErr: true, errSubstr: "log_output_style"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateApplicationLogSettings(tt.logLevel, tt.logOutputStyle)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("validateApplicationLogSettings(%q, %q) = nil, want error", tt.logLevel, tt.logOutputStyle)
				}
				if tt.errSubstr != "" && !strings.Contains(err.Error(), tt.errSubstr) {
					t.Fatalf("validateApplicationLogSettings(%q, %q) error = %q, want substr %q", tt.logLevel, tt.logOutputStyle, err.Error(), tt.errSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("validateApplicationLogSettings(%q, %q) = %v, want nil", tt.logLevel, tt.logOutputStyle, err)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Phase 3 (S1/T3): storage_encryption read-only posture in GET /api/config
// ---------------------------------------------------------------------------

type storageEncryptionStubConfigStore struct {
	configstore.ConfigStore
	clientConfig    *configstore.ClientConfig
	frameworkConfig *configstoreTables.TableFrameworkConfig
	authConfig      *configstore.AuthConfig
	metadata        map[string]any

	counts    configstore.PlaintextRowCounts
	countErr  error
	countCall int
}

func (s *storageEncryptionStubConfigStore) GetClientConfig(context.Context) (*configstore.ClientConfig, error) {
	return s.clientConfig, nil
}

func (s *storageEncryptionStubConfigStore) GetFrameworkConfig(context.Context) (*configstoreTables.TableFrameworkConfig, error) {
	return s.frameworkConfig, nil
}

func (s *storageEncryptionStubConfigStore) GetAuthConfig(context.Context) (*configstore.AuthConfig, error) {
	return s.authConfig, nil
}

func (s *storageEncryptionStubConfigStore) GetProxyConfig(context.Context) (*configstoreTables.GlobalProxyConfig, error) {
	return nil, nil
}

func (s *storageEncryptionStubConfigStore) GetRestartRequiredConfig(context.Context) (*configstoreTables.RestartRequiredConfig, error) {
	return nil, nil
}

func (s *storageEncryptionStubConfigStore) GetClientMetadata(context.Context) (map[string]any, error) {
	return s.metadata, nil
}

func (s *storageEncryptionStubConfigStore) CountPlaintextRows(context.Context) (configstore.PlaintextRowCounts, error) {
	s.countCall++
	return s.counts, s.countErr
}

type storageEncryptionStubConfigManager struct{}

func (storageEncryptionStubConfigManager) UpdateAuthConfig(context.Context, *configstore.AuthConfig) error {
	return nil
}
func (storageEncryptionStubConfigManager) ValidateSetupToken(string) bool { return false }
func (storageEncryptionStubConfigManager) IsSetupTokenConfigured() bool   { return false }
func (storageEncryptionStubConfigManager) ReloadClientConfigFromConfigStore(context.Context) error {
	return nil
}
func (storageEncryptionStubConfigManager) UpdateSyncConfig(context.Context) error         { return nil }
func (storageEncryptionStubConfigManager) ForceReloadPricing(context.Context) error       { return nil }
func (storageEncryptionStubConfigManager) UpdateDropExcessRequests(context.Context, bool) {}
func (storageEncryptionStubConfigManager) UpdateMCPToolManagerConfig(context.Context, int, int, string, bool) error {
	return nil
}
func (storageEncryptionStubConfigManager) ReloadPlugin(context.Context, string, *string, any, *schemas.PluginPlacement, *int) error {
	return nil
}
func (storageEncryptionStubConfigManager) RemovePlugin(context.Context, string) error { return nil }
func (storageEncryptionStubConfigManager) ReloadProxyConfig(context.Context, *configstoreTables.GlobalProxyConfig) error {
	return nil
}
func (storageEncryptionStubConfigManager) ReloadHeaderFilterConfig(context.Context, *configstoreTables.GlobalHeaderFilterConfig) error {
	return nil
}

// configureStorageEncryptionTestState installs a deterministic encryption
// posture for one test and restores the package-global defaults afterwards so
// other handler tests are unaffected.
func configureStorageEncryptionTestState(t *testing.T, key string, salt []byte, allowPlaintext bool) {
	t.Helper()
	testLog := testLogger{}
	t.Cleanup(func() {
		encrypt.SetAllowPlaintextStorage(false)
		encrypt.Init("", testLog)
	})
	encrypt.SetAllowPlaintextStorage(allowPlaintext)
	if salt != nil {
		encrypt.InitWithSalt(key, salt, testLog)
	} else {
		encrypt.Init(key, testLog)
	}
}

func runGetConfigForTest(t *testing.T, h *ConfigHandler, fromDB bool) (int, map[string]any, string) {
	t.Helper()
	var req fasthttp.Request
	if fromDB {
		req.SetRequestURI("/api/config?from_db=true")
	} else {
		req.SetRequestURI("/api/config")
	}
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&req, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}, nil)
	h.getConfig(ctx)

	var payload map[string]any
	if err := json.Unmarshal(ctx.Response.Body(), &payload); err != nil {
		t.Fatalf("failed to decode GET /api/config response: %v (body: %s)", err, ctx.Response.Body())
	}
	return ctx.Response.StatusCode(), payload, string(ctx.Response.Body())
}

func newStorageEncryptionTestHandler(store configstore.ConfigStore) *ConfigHandler {
	cfg := &lib.Config{
		ClientConfig: &configstore.ClientConfig{},
		ConfigStore:  store,
	}
	return NewConfigHandler(storageEncryptionStubConfigManager{}, cfg)
}

func storageEncryptionObject(t *testing.T, payload map[string]any) map[string]any {
	t.Helper()
	raw, ok := payload["storage_encryption"]
	if !ok {
		t.Fatalf("GET /api/config response is missing storage_encryption: %#v", payload)
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("storage_encryption is not an object: %#v", raw)
	}
	return obj
}

func TestGetConfigStorageEncryption_DefaultsWhenConfigStoreNil(t *testing.T) {
	prevLogger := logger
	SetLogger(testLogger{})
	t.Cleanup(func() { SetLogger(prevLogger) })

	configureStorageEncryptionTestState(t, "", nil, false)
	status, payload, body := runGetConfigForTest(t, newStorageEncryptionTestHandler(nil), false)
	if status != fasthttp.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", status, body)
	}
	enc := storageEncryptionObject(t, payload)
	if enc["enabled"] != false {
		t.Fatalf("expected enabled=false, got %#v", enc["enabled"])
	}
	if enc["plaintext_storage_allowed"] != false {
		t.Fatalf("expected plaintext_storage_allowed=false, got %#v", enc["plaintext_storage_allowed"])
	}
	if v, present := enc["custom_salt_configured"]; !present || v != nil {
		t.Fatalf("expected custom_salt_configured=null with no encryption state, got present=%v value=%#v", present, v)
	}
	if _, ok := enc["plaintext_row_count"]; ok {
		t.Fatalf("expected plaintext_row_count to be omitted when ConfigStore is nil, got %#v", enc["plaintext_row_count"])
	}
	if _, ok := enc["plaintext_rows_by_table"]; ok {
		t.Fatalf("expected plaintext_rows_by_table to be omitted when ConfigStore is nil, got %#v", enc["plaintext_rows_by_table"])
	}
}

func TestGetConfigStorageEncryption_PlaintextOptInWithoutKey(t *testing.T) {
	prevLogger := logger
	SetLogger(testLogger{})
	t.Cleanup(func() { SetLogger(prevLogger) })

	configureStorageEncryptionTestState(t, "", nil, true)
	status, payload, body := runGetConfigForTest(t, newStorageEncryptionTestHandler(nil), false)
	if status != fasthttp.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", status, body)
	}
	enc := storageEncryptionObject(t, payload)
	if enc["enabled"] != false {
		t.Fatalf("expected enabled=false, got %#v", enc["enabled"])
	}
	if enc["plaintext_storage_allowed"] != true {
		t.Fatalf("expected plaintext_storage_allowed=true, got %#v", enc["plaintext_storage_allowed"])
	}
	if v, present := enc["custom_salt_configured"]; !present || v != nil {
		t.Fatalf("expected custom_salt_configured=null, got present=%v value=%#v", present, v)
	}
}

func TestGetConfigStorageEncryption_EnabledWithCustomSaltAndCounts(t *testing.T) {
	prevLogger := logger
	SetLogger(testLogger{})
	t.Cleanup(func() { SetLogger(prevLogger) })

	const testKey = "storage-encryption-test-passphrase-32b"
	salt := []byte("0123456789abcdef")
	configureStorageEncryptionTestState(t, testKey, salt, false)

	store := &storageEncryptionStubConfigStore{
		clientConfig: &configstore.ClientConfig{},
		counts: configstore.PlaintextRowCounts{
			"config_keys":      2,
			"config_providers": 1,
			"sessions":         0,
		},
	}

	for _, fromDB := range []bool{false, true} {
		name := "default"
		if fromDB {
			name = "from_db"
		}
		t.Run(name, func(t *testing.T) {
			status, payload, body := runGetConfigForTest(t, newStorageEncryptionTestHandler(store), fromDB)
			if status != fasthttp.StatusOK {
				t.Fatalf("expected status 200, got %d: %s", status, body)
			}
			enc := storageEncryptionObject(t, payload)
			if enc["enabled"] != true {
				t.Fatalf("expected enabled=true, got %#v", enc["enabled"])
			}
			if enc["plaintext_storage_allowed"] != false {
				t.Fatalf("expected plaintext_storage_allowed=false, got %#v", enc["plaintext_storage_allowed"])
			}
			if enc["custom_salt_configured"] != true {
				t.Fatalf("expected custom_salt_configured=true, got %#v", enc["custom_salt_configured"])
			}
			if got, ok := enc["plaintext_row_count"].(float64); !ok || got != 3 {
				t.Fatalf("expected plaintext_row_count=3, got %#v", enc["plaintext_row_count"])
			}
			byTable, ok := enc["plaintext_rows_by_table"].(map[string]any)
			if !ok {
				t.Fatalf("expected plaintext_rows_by_table object, got %#v", enc["plaintext_rows_by_table"])
			}
			if len(byTable) != 2 || byTable["config_keys"] != float64(2) || byTable["config_providers"] != float64(1) {
				t.Fatalf("expected only non-zero tables (config_keys=2, config_providers=1), got %#v", byTable)
			}
			if _, present := byTable["sessions"]; present {
				t.Fatalf("expected zero-count table to be omitted, got %#v", byTable)
			}

			// Never expose key or salt material (raw or derived bytes).
			for _, secret := range []string{
				testKey,
				string(salt),
				base64.StdEncoding.EncodeToString(salt),
			} {
				if strings.Contains(body, secret) {
					t.Fatalf("GET /api/config leaked secret %q in response: %s", secret, body)
				}
			}
			if state := encrypt.State(); state != nil {
				for _, derived := range [][]byte{state.LegacyKey, state.CustomKey} {
					if len(derived) > 0 && strings.Contains(body, base64.StdEncoding.EncodeToString(derived)) {
						t.Fatalf("GET /api/config leaked derived key material in response")
					}
				}
			}
		})
	}
}

func TestGetConfigStorageEncryption_EnabledWithoutCustomSalt(t *testing.T) {
	prevLogger := logger
	SetLogger(testLogger{})
	t.Cleanup(func() { SetLogger(prevLogger) })

	configureStorageEncryptionTestState(t, "storage-encryption-test-passphrase-32b", nil, false)
	status, payload, body := runGetConfigForTest(t, newStorageEncryptionTestHandler(nil), false)
	if status != fasthttp.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", status, body)
	}
	enc := storageEncryptionObject(t, payload)
	if enc["custom_salt_configured"] != false {
		t.Fatalf("expected custom_salt_configured=false, got %#v", enc["custom_salt_configured"])
	}
}

func TestGetConfigStorageEncryption_CountFailureIsBestEffort(t *testing.T) {
	prevLogger := logger
	SetLogger(testLogger{})
	t.Cleanup(func() { SetLogger(prevLogger) })

	configureStorageEncryptionTestState(t, "storage-encryption-test-passphrase-32b", nil, false)
	store := &storageEncryptionStubConfigStore{
		clientConfig: &configstore.ClientConfig{},
		countErr:     errors.New("count unavailable"),
	}
	status, payload, body := runGetConfigForTest(t, newStorageEncryptionTestHandler(store), false)
	if status != fasthttp.StatusOK {
		t.Fatalf("expected status 200 when count fails, got %d: %s", status, body)
	}
	enc := storageEncryptionObject(t, payload)
	if enc["enabled"] != true {
		t.Fatalf("expected enabled=true, got %#v", enc["enabled"])
	}
	if _, ok := enc["plaintext_row_count"]; ok {
		t.Fatalf("expected plaintext_row_count omitted on count failure, got %#v", enc["plaintext_row_count"])
	}
	if _, ok := enc["plaintext_rows_by_table"]; ok {
		t.Fatalf("expected plaintext_rows_by_table omitted on count failure, got %#v", enc["plaintext_rows_by_table"])
	}
	if store.countCall != 1 {
		t.Fatalf("expected CountPlaintextRows to be called once, got %d", store.countCall)
	}
}
