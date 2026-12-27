package schema_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// getSchemaPath returns the absolute path to config.schema.json.
func getSchemaPath(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to get caller info")
	}
	schemaPath := filepath.Join(filepath.Dir(filename), "..", "config.schema.json")
	if _, err := os.Stat(schemaPath); err != nil {
		t.Fatalf("config.schema.json not found at %s", schemaPath)
	}
	return schemaPath
}

// navigateJSON traverses a nested JSON structure using a sequence of keys.
// Supports string keys for objects and int keys for arrays.
func navigateJSON(data interface{}, keys ...interface{}) (interface{}, bool) {
	current := data
	for _, key := range keys {
		switch k := key.(type) {
		case string:
			m, ok := current.(map[string]interface{})
			if !ok {
				return nil, false
			}
			current, ok = m[k]
			if !ok {
				return nil, false
			}
		case int:
			arr, ok := current.([]interface{})
			if !ok || k >= len(arr) {
				return nil, false
			}
			current = arr[k]
		default:
			return nil, false
		}
	}
	return current, true
}

// findPostgresPortType finds the port type in a store's postgres config branch.
// It handles both anyOf and oneOf schema patterns used by config_store and logs_store.
func findPostgresPortType(schema map[string]interface{}, storeName string) (string, bool) {
	configBlock, ok := navigateJSON(schema, "properties", storeName, "properties", "config")
	if !ok {
		return "", false
	}
	configMap, ok := configBlock.(map[string]interface{})
	if !ok {
		return "", false
	}

	var branches []interface{}
	if anyOf, exists := configMap["anyOf"]; exists {
		branches, _ = anyOf.([]interface{})
	} else if oneOf, exists := configMap["oneOf"]; exists {
		branches, _ = oneOf.([]interface{})
	}

	for _, branch := range branches {
		thenBlock, ok := navigateJSON(branch, "then")
		if !ok {
			continue
		}
		portType, ok := navigateJSON(thenBlock, "properties", "port", "type")
		if !ok {
			continue
		}
		if typeStr, ok := portType.(string); ok {
			return typeStr, true
		}
	}
	return "", false
}

func TestSchemaWebhookAlertEvents(t *testing.T) {
	compiled := compileSchema(t)

	alertEvents := []string{
		"alert.budget_threshold",
		"alert.spend_rate",
		"alert.error_rate",
		"alert.rate_limit_rate",
		"alert.latency_p95",
		"budget.exceeded",
	}
	for _, event := range alertEvents {
		t.Run("accepts "+event, func(t *testing.T) {
			cfg := fmt.Sprintf(`{
				"webhooks": [
					{"name": "alerts", "url": "https://93.184.216.34/hook", "events": [%q]}
				]
			}`, event)
			if err := validateConfig(t, compiled, cfg); err != nil {
				t.Fatalf("webhooks[].events should accept %q, got: %v", event, err)
			}
		})
	}

	t.Run("accepts legacy async events alongside alert events", func(t *testing.T) {
		cfg := `{
			"webhooks": [
				{
					"name": "all-events",
					"url": "https://93.184.216.34/hook",
					"events": [
						"async_job.completed",
						"async_job.failed",
						"alert.budget_threshold",
						"alert.spend_rate",
						"alert.error_rate",
						"alert.rate_limit_rate",
						"alert.latency_p95",
						"budget.exceeded"
					]
				}
			]
		}`
		if err := validateConfig(t, compiled, cfg); err != nil {
			t.Fatalf("legacy and alert events should validate together, got: %v", err)
		}
	})

	t.Run("still rejects unknown event", func(t *testing.T) {
		cfg := `{
			"webhooks": [
				{"name": "bad", "url": "https://93.184.216.34/hook", "events": ["bogus.event"]}
			]
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Fatal("unknown webhook event must be rejected")
		}
	})
}

func TestSchemaLogsStorePortType(t *testing.T) {
	schemaPath := getSchemaPath(t)
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("failed to read schema: %v", err)
	}

	var schema map[string]interface{}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("failed to parse schema: %v", err)
	}

	t.Run("logs_store port type is string", func(t *testing.T) {
		portType, found := findPostgresPortType(schema, "logs_store")
		if !found {
			t.Fatal("could not find logs_store postgres port type in schema")
		}
		if portType != "string" {
			t.Errorf("logs_store.config.port type = %q, want %q (Go code uses *schemas.SecretVar)", portType, "string")
		}
	})

	t.Run("config_store port type is string", func(t *testing.T) {
		portType, found := findPostgresPortType(schema, "config_store")
		if !found {
			t.Fatal("could not find config_store postgres port type in schema")
		}
		if portType != "string" {
			t.Errorf("config_store.config.port type = %q, want %q (Go code uses *schemas.SecretVar)", portType, "string")
		}
	})

	t.Run("both store port types are consistent", func(t *testing.T) {
		logsPortType, logsFound := findPostgresPortType(schema, "logs_store")
		configPortType, configFound := findPostgresPortType(schema, "config_store")
		if !logsFound || !configFound {
			t.Fatal("both store port types must be found in schema")
		}
		if logsPortType != configPortType {
			t.Errorf("port type mismatch: logs_store=%q, config_store=%q", logsPortType, configPortType)
		}
	})
}

func TestSchemaPostgresPasswordCommand(t *testing.T) {
	compiled := compileSchema(t)

	config := `{
		"config_store": {
			"enabled": true,
			"type": "postgres",
			"config": {
				"host": "db.example.com",
				"port": "5432",
				"user": "bifrost",
				"password_command": {
					"command": "aws",
					"args": ["rds", "generate-db-auth-token"],
					"timeout": "10s"
				},
				"db_name": "bifrost",
				"ssl_mode": "require",
				"conn_max_lifetime": "10m"
			}
		},
		"logs_store": {
			"enabled": true,
			"type": "postgres",
			"config": {
				"host": "db.example.com",
				"port": "5432",
				"user": "bifrost",
				"password_command": {
					"command": "aws",
					"args": ["rds", "generate-db-auth-token"],
					"timeout": "10s"
				},
				"db_name": "bifrost",
				"ssl_mode": "require",
				"conn_max_lifetime": "10m"
			}
		}
	}`

	if err := validateConfig(t, compiled, config); err != nil {
		t.Fatalf("postgres password_command config should be valid, got: %v", err)
	}
}

func TestSchemaPostgresPasswordCommandValidation(t *testing.T) {
	compiled := compileSchema(t)

	tests := []struct {
		name   string
		config string
	}{
		{
			name: "config_store rejects password and password_command together",
			config: postgresStoreConfig("config_store", `"password": "secret",
				"password_command": {"command": "aws"}`),
		},
		{
			name: "logs_store rejects password and password_command together",
			config: postgresStoreConfig("logs_store", `"password": "secret",
				"password_command": {"command": "aws"}`),
		},
		{
			name:   "config_store rejects empty password command",
			config: postgresStoreConfig("config_store", `"password_command": {"command": ""}`),
		},
		{
			name:   "config_store rejects inline args in password command",
			config: postgresStoreConfig("config_store", `"password_command": {"command": "aws rds"}`),
		},
		{
			name:   "config_store rejects zero password command timeout",
			config: postgresStoreConfig("config_store", `"password_command": {"command": "aws", "timeout": "0s"}`),
		},
		{
			name:   "logs_store rejects zero password command timeout",
			config: postgresStoreConfig("logs_store", `"password_command": {"command": "aws", "timeout": "0s"}`),
		},
		{
			name: "config_store rejects zero conn max lifetime",
			config: postgresStoreConfig("config_store", `"password_command": {"command": "aws"},
				"conn_max_lifetime": "0s"`),
		},
		{
			name: "logs_store rejects zero conn max lifetime",
			config: postgresStoreConfig("logs_store", `"password_command": {"command": "aws"},
				"conn_max_lifetime": "0s"`),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateConfig(t, compiled, tt.config); err == nil {
				t.Fatal("config should be invalid")
			}
		})
	}
}

func TestSchemaLogsStoreWriterConfig(t *testing.T) {
	compiled := compileSchema(t)

	validConfig := `{
		"logs_store": {
			"enabled": true,
			"type": "sqlite",
			"config": {
				"path": "/tmp/logs.db"
			},
			"writer": {
				"max_batch_size": 500,
				"batch_interval": "2s",
				"max_batch_bytes": 1048576,
				"write_queue_capacity": 2000,
				"deferred_usage_concurrency": 3
			}
		}
	}`
	if err := validateConfig(t, compiled, validConfig); err != nil {
		t.Fatalf("logs_store.writer config should be valid, got: %v", err)
	}

	tests := []struct {
		name   string
		writer string
	}{
		{
			name:   "rejects zero max batch size",
			writer: `"max_batch_size": 0`,
		},
		{
			name:   "rejects zero batch interval",
			writer: `"batch_interval": "0s"`,
		},
		{
			name:   "rejects zero max batch bytes",
			writer: `"max_batch_bytes": 0`,
		},
		{
			name:   "rejects zero write queue capacity",
			writer: `"write_queue_capacity": 0`,
		},
		{
			name:   "rejects zero deferred usage concurrency",
			writer: `"deferred_usage_concurrency": 0`,
		},
		{
			name:   "rejects unknown writer field",
			writer: `"unknown": 1`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := fmt.Sprintf(`{
				"logs_store": {
					"enabled": true,
					"type": "sqlite",
					"config": {
						"path": "/tmp/logs.db"
					},
					"writer": {
						%s
					}
				}
			}`, tt.writer)
			if err := validateConfig(t, compiled, config); err == nil {
				t.Fatal("config should be invalid")
			}
		})
	}
}

func postgresStoreConfig(storeName string, passwordFields string) string {
	return fmt.Sprintf(`{
		"%s": {
			"enabled": true,
			"type": "postgres",
			"config": {
				"host": "db.example.com",
				"port": "5432",
				"user": "bifrost",
				%s,
				"db_name": "bifrost",
				"ssl_mode": "require"
			}
		}
	}`, storeName, passwordFields)
}

// compileSchema loads and compiles the config.schema.json for validation tests.
func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	schemaPath := getSchemaPath(t)
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("failed to read schema: %v", err)
	}
	schemaDoc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("failed to parse schema JSON: %v", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("config.schema.json", schemaDoc); err != nil {
		t.Fatalf("failed to add schema resource: %v", err)
	}
	compiled, err := c.Compile("config.schema.json")
	if err != nil {
		t.Fatalf("failed to compile schema: %v", err)
	}
	return compiled
}

// validateConfig unmarshals a JSON config string and validates it against the schema.
func validateConfig(t *testing.T, schema *jsonschema.Schema, configJSON string) error {
	t.Helper()
	var v interface{}
	if err := json.Unmarshal([]byte(configJSON), &v); err != nil {
		t.Fatalf("invalid test JSON: %v", err)
	}
	return schema.Validate(v)
}

func TestSchemaKeyAliases(t *testing.T) {
	schema := loadSchema(t)

	t.Run("base_key $def includes aliases field", func(t *testing.T) {
		_, found := navigateJSON(schema, "$defs", "base_key", "properties", "aliases")
		if !found {
			t.Error("$defs/base_key is missing 'aliases' property — aliases replaced per-provider deployments maps")
		}
	})

	t.Run("vertex_key $def includes project_number field", func(t *testing.T) {
		_, found := navigateJSON(schema, "$defs", "vertex_key", "allOf", 1, "properties", "vertex_key_config", "properties", "project_number")
		if !found {
			t.Error("$defs/vertex_key is missing 'project_number' property — VertexKeyConfig Go struct defines this field")
		}
	})

	t.Run("vertex_key_config does not include deployments field", func(t *testing.T) {
		_, found := navigateJSON(schema, "$defs", "vertex_key", "allOf", 1, "properties", "vertex_key_config", "properties", "deployments")
		if found {
			t.Error("$defs/vertex_key still has 'deployments' in vertex_key_config — deployments were moved to top-level key aliases")
		}
	})

	t.Run("key with aliases validates successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"providers": {
				"vertex": {
					"keys": [{
						"name": "test",
						"value": "",
						"weight": 1,
						"models": ["gemini-2.0-flash"],
						"aliases": {"gemini-2.0-flash": "gemini-2.0-flash-001"},
						"vertex_key_config": {
							"project_id": "my-project",
							"region": "us-central1",
							"auth_credentials": "",
							"project_number": "123456"
						}
					}]
				}
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("key with aliases should be valid, got: %v", err)
		}
	})

	t.Run("azure key with aliases validates successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"providers": {
				"azure": {
					"keys": [{
						"name": "test",
						"value": "my-api-key",
						"weight": 1,
						"models": ["gpt-4o"],
						"aliases": {"gpt-4o": "gpt-4o-deployment"},
						"azure_key_config": {
							"endpoint": "https://my-resource.openai.azure.com",
							"api_version": "2024-02-01"
						}
					}]
				}
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("azure key with aliases should be valid, got: %v", err)
		}
	})
}

func TestSchemaGovernanceModelConfigs(t *testing.T) {
	schemaPath := getSchemaPath(t)
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("failed to read schema: %v", err)
	}
	var schema map[string]interface{}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("failed to parse schema: %v", err)
	}

	t.Run("governance includes model_configs property", func(t *testing.T) {
		_, found := navigateJSON(schema, "properties", "governance", "properties", "model_configs")
		if !found {
			t.Error("governance is missing 'model_configs' property — GovernanceData struct and per-model rate limiting depend on it")
		}
	})

	t.Run("governance with model_configs validates successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"governance": {
				"rate_limits": [{"id": "rl-1", "token_max_limit": 1000000, "token_reset_duration": "1m"}],
				"model_configs": [{"id": "mc-1", "model_name": "gemini-2.0-flash", "provider": "vertex", "rate_limit_id": "rl-1"}]
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("governance with model_configs should be valid, got: %v", err)
		}
	})
}

// loadSchema reads and parses config.schema.json into a generic map.
func loadSchema(t *testing.T) map[string]interface{} {
	t.Helper()
	data, err := os.ReadFile(getSchemaPath(t))
	if err != nil {
		t.Fatalf("failed to read schema: %v", err)
	}
	var schema map[string]interface{}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("failed to parse schema: %v", err)
	}
	return schema
}

func TestSchemaClientMCPFields(t *testing.T) {
	schema := loadSchema(t)
	fields := []string{
		"allowed_headers",
		"mcp_agent_depth",
		"mcp_tool_execution_timeout",
		"mcp_code_mode_binding_level",
		"mcp_tool_sync_interval",
		"mcp_disable_auto_tool_inject",
		"mcp_enable_temp_token_auth",
	}
	for _, field := range fields {
		t.Run("client has "+field, func(t *testing.T) {
			_, found := navigateJSON(schema, "properties", "client", "properties", field)
			if !found {
				t.Errorf("client is missing '%s' property — ClientConfig Go struct defines this field", field)
			}
		})
	}

	t.Run("client MCP fields validate successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"client": {
				"allowed_headers": ["X-Custom-Header"],
				"mcp_agent_depth": 5,
				"mcp_tool_execution_timeout": 60,
				"mcp_code_mode_binding_level": "server",
				"mcp_tool_sync_interval": 10,
				"mcp_disable_auto_tool_inject": false,
				"mcp_enable_temp_token_auth": true
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("client with MCP fields should be valid, got: %v", err)
		}
	})
}

func TestSchemaProviderRawRequest(t *testing.T) {
	schema := loadSchema(t)

	for _, def := range []string{"provider", "provider_with_bedrock_config", "provider_with_vllm_config", "provider_with_azure_config", "provider_with_vertex_config"} {
		t.Run(def+" has send_back_raw_request", func(t *testing.T) {
			_, found := navigateJSON(schema, "$defs", def, "properties", "send_back_raw_request")
			if !found {
				t.Errorf("$defs/%s is missing 'send_back_raw_request' property — ProviderConfig Go struct defines this field", def)
			}
		})
		t.Run(def+" has custom_provider_config", func(t *testing.T) {
			_, found := navigateJSON(schema, "$defs", def, "properties", "custom_provider_config")
			if !found {
				t.Errorf("$defs/%s is missing 'custom_provider_config' property — ProviderConfig Go struct defines this field", def)
			}
		})
	}

	t.Run("provider with send_back_raw_request validates successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"providers": {
				"openai": {
					"keys": [{"name": "test", "value": "sk-test", "weight": 1, "models": ["gpt-4"]}],
					"send_back_raw_request": true,
					"send_back_raw_response": true
				}
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("provider with send_back_raw_request should be valid, got: %v", err)
		}
	})

	t.Run("provider with custom_provider_config validates successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"providers": {
				"openai": {
					"keys": [{"name": "test", "value": "sk-test", "weight": 1, "models": ["gpt-4"]}],
					"custom_provider_config": {
						"base_provider_type": "openai",
						"is_key_less": false,
						"allowed_requests": {
							"chat_completion": true,
							"chat_completion_stream": true
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("provider with custom_provider_config should be valid, got: %v", err)
		}
	})
}

// TestSchemaProviderMaxConcurrentRequestsPerKey pins the config version of the
// per-key in-flight gate: every provider variant must accept the field (they all
// set additionalProperties:false, so a missing branch rejects the whole config),
// zero must stay valid as the default, and negatives must be rejected.
func TestSchemaProviderMaxConcurrentRequestsPerKey(t *testing.T) {
	schema := loadSchema(t)

	for _, def := range []string{
		"provider",
		"provider_with_bedrock_config",
		"provider_with_bedrock_mantle_config",
		"provider_with_vllm_config",
		"provider_with_replicate_config",
		"provider_with_azure_config",
		"provider_with_azure_ai_config",
		"provider_with_vertex_config",
		"provider_with_ollama_config",
		"provider_with_sgl_config",
		"provider_with_deepseek_config",
		"provider_with_fireworks_config",
	} {
		t.Run(def+" has max_concurrent_requests_per_key", func(t *testing.T) {
			_, found := navigateJSON(schema, "$defs", def, "properties", "max_concurrent_requests_per_key")
			if !found {
				t.Errorf("$defs/%s is missing 'max_concurrent_requests_per_key' property — ProviderConfig Go struct defines this field", def)
			}
		})
	}

	compiled := compileSchema(t)

	valid := `{
		"providers": {
			"openai": {
				"keys": [{"name": "test", "value": "sk-test", "weight": 1, "models": ["gpt-4"]}],
				"max_concurrent_requests_per_key": 4
			}
		}
	}`
	if err := validateConfig(t, compiled, valid); err != nil {
		t.Errorf("provider with max_concurrent_requests_per_key should be valid, got: %v", err)
	}

	zero := `{
		"providers": {
			"openai": {
				"keys": [{"name": "test", "value": "sk-test", "weight": 1, "models": ["gpt-4"]}],
				"max_concurrent_requests_per_key": 0
			}
		}
	}`
	if err := validateConfig(t, compiled, zero); err != nil {
		t.Errorf("max_concurrent_requests_per_key = 0 (disabled) should be valid, got: %v", err)
	}

	negative := `{
		"providers": {
			"openai": {
				"keys": [{"name": "test", "value": "sk-test", "weight": 1, "models": ["gpt-4"]}],
				"max_concurrent_requests_per_key": -1
			}
		}
	}`
	if err := validateConfig(t, compiled, negative); err == nil {
		t.Error("negative max_concurrent_requests_per_key should be rejected by the schema")
	}
}

func TestSchemaGovernanceProviders(t *testing.T) {
	schema := loadSchema(t)

	t.Run("governance includes providers property", func(t *testing.T) {
		_, found := navigateJSON(schema, "properties", "governance", "properties", "providers")
		if !found {
			t.Error("governance is missing 'providers' property — GovernanceConfig Go struct defines this field")
		}
	})

	t.Run("governance with providers validates successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"governance": {
				"providers": [
					{"name": "openai", "budget_id": "b-1", "send_back_raw_request": true}
				]
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("governance with providers should be valid, got: %v", err)
		}
	})
}

func TestSchemaMCPToolSyncInterval(t *testing.T) {
	schema := loadSchema(t)

	t.Run("mcp includes tool_sync_interval property", func(t *testing.T) {
		_, found := navigateJSON(schema, "properties", "mcp", "properties", "tool_sync_interval")
		if !found {
			t.Error("mcp is missing 'tool_sync_interval' property — MCPConfig Go struct defines this field")
		}
	})

	t.Run("mcp with tool_sync_interval validates successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"mcp": {
				"client_configs": [],
				"tool_sync_interval": "10m"
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("mcp with tool_sync_interval should be valid, got: %v", err)
		}
	})
}

func TestSchemaMCPToolManagerCodeMode(t *testing.T) {
	schema := loadSchema(t)

	t.Run("mcp_tool_manager_config includes code_mode_binding_level", func(t *testing.T) {
		_, found := navigateJSON(schema, "$defs", "mcp_tool_manager_config", "properties", "code_mode_binding_level")
		if !found {
			t.Error("$defs/mcp_tool_manager_config is missing 'code_mode_binding_level' — MCPToolManagerConfig Go struct defines this field")
		}
	})

	t.Run("tool_manager_config with code_mode_binding_level validates successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"mcp": {
				"client_configs": [],
				"tool_manager_config": {
					"tool_execution_timeout": 30,
					"max_agent_depth": 10,
					"code_mode_binding_level": "tool"
				}
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("tool_manager_config with code_mode_binding_level should be valid, got: %v", err)
		}
		var root struct {
			MCP schemas.MCPConfig `json:"mcp"`
		}
		if err := json.Unmarshal([]byte(config), &root); err != nil {
			t.Errorf("failed to unmarshal mcp config: %v", err)
		}
		if root.MCP.ToolManagerConfig == nil {
			t.Fatal("tool_manager_config missing after unmarshal")
		}
		if root.MCP.ToolManagerConfig.ToolExecutionTimeout.D() != 30*time.Second {
			t.Errorf("tool_execution_timeout should be 30 seconds, got: %v", root.MCP.ToolManagerConfig.ToolExecutionTimeout.D())
		}
	})
}

func TestSchemaMCPClientConfigFields(t *testing.T) {
	schema := loadSchema(t)

	fields := []string{
		"client_id",
		"is_code_mode_client",
		"connection_string",
		"auth_type",
		"headers",
		"tools_to_execute",
		"tools_to_auto_execute",
		"tool_sync_interval",
	}
	for _, field := range fields {
		t.Run("mcp_client_config has "+field, func(t *testing.T) {
			_, found := navigateJSON(schema, "$defs", "mcp_client_config", "properties", field)
			if !found {
				t.Errorf("$defs/mcp_client_config is missing '%s' property — MCPClientConfig Go struct defines this field", field)
			}
		})
	}

	// oauth_config_id is server-managed state, not a declarative input: the
	// config.json loader explicitly warns and nulls it (see
	// transports/celer-route-http/lib/config.go, "ignoring oauth_config_id …
	// cannot be set via config.json"). Documenting it in the config schema
	// would advertise a knob that is silently ignored, so the schema must NOT
	// carry it. This assertion guards the contract in both directions.
	t.Run("mcp_client_config omits the server-managed oauth_config_id", func(t *testing.T) {
		if _, found := navigateJSON(schema, "$defs", "mcp_client_config", "properties", "oauth_config_id"); found {
			t.Error("$defs/mcp_client_config must not expose 'oauth_config_id': it is server-managed and cannot be set via config.json")
		}
	})

	t.Run("mcp_client_config with new fields validates (stdio)", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"mcp": {
				"client_configs": [{
					"client_id": "mcp-1",
					"name": "test-mcp",
					"is_code_mode_client": false,
					"connection_type": "stdio",
					"auth_type": "none",
					"tools_to_execute": ["*"],
					"tools_to_auto_execute": [],
					"stdio_config": {
						"command": "npx",
						"args": ["-y", "@modelcontextprotocol/server-filesystem"]
					}
				}]
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("mcp_client_config with new fields (stdio) should be valid, got: %v", err)
		}
	})

	t.Run("mcp_client_config with SSE connection validates", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"mcp": {
				"client_configs": [{
					"name": "sse-client",
					"connection_type": "sse",
					"connection_string": "http://localhost:8080/sse",
					"auth_type": "headers",
					"headers": {"Authorization": "Bearer token123"}
				}]
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("mcp_client_config with SSE connection should be valid, got: %v", err)
		}
	})
}

func TestSchemaMCPConnectionTypeSSE(t *testing.T) {
	schema := loadSchema(t)

	t.Run("connection_type enum includes sse", func(t *testing.T) {
		enumVal, found := navigateJSON(schema, "$defs", "mcp_client_config", "properties", "connection_type", "enum")
		if !found {
			t.Fatal("could not find connection_type enum in mcp_client_config")
		}
		enumArr, ok := enumVal.([]interface{})
		if !ok {
			t.Fatal("connection_type enum is not an array")
		}
		hasSSE := false
		for _, v := range enumArr {
			if s, ok := v.(string); ok && s == "sse" {
				hasSSE = true
				break
			}
		}
		if !hasSSE {
			t.Error("connection_type enum does not include 'sse' — MCPConnectionType supports SSE")
		}
	})
}

func TestSchemaAllowedOriginsWildcard(t *testing.T) {
	schemaPath := getSchemaPath(t)
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("failed to read schema: %v", err)
	}
	var schema map[string]interface{}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("failed to parse schema: %v", err)
	}

	t.Run("allowed_origins uses anyOf not oneOf", func(t *testing.T) {
		items, found := navigateJSON(schema, "properties", "client", "properties", "allowed_origins", "items")
		if !found {
			t.Fatal("could not find allowed_origins.items in schema")
		}
		itemsMap, ok := items.(map[string]interface{})
		if !ok {
			t.Fatal("allowed_origins.items is not an object")
		}
		if _, hasOneOf := itemsMap["oneOf"]; hasOneOf {
			t.Error("allowed_origins.items uses 'oneOf' — should use 'anyOf' because '*' matches both const and format:uri subschemas")
		}
		if _, hasAnyOf := itemsMap["anyOf"]; !hasAnyOf {
			t.Error("allowed_origins.items should use 'anyOf'")
		}
	})

	t.Run("allowed_origins wildcard validates successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"client": {
				"allowed_origins": ["*"]
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("allowed_origins with '*' should be valid, got: %v", err)
		}
	})
}

func TestSchemaBedrockKeyConfigSTSFields(t *testing.T) {
	schema := loadSchema(t)

	stsFields := []string{"role_arn", "external_id", "session_name"}
	for _, field := range stsFields {
		t.Run("$defs/bedrock_key has "+field, func(t *testing.T) {
			_, found := navigateJSON(schema, "$defs", "bedrock_key", "allOf", 1, "properties", "bedrock_key_config", "properties", field)
			if !found {
				t.Errorf("$defs/bedrock_key bedrock_key_config is missing '%s' — BedrockKeyConfig Go struct defines this field for STS AssumeRole", field)
			}
		})
	}

	t.Run("$defs/bedrock_key has batch_s3_config", func(t *testing.T) {
		_, found := navigateJSON(schema, "$defs", "bedrock_key", "allOf", 1, "properties", "bedrock_key_config", "properties", "batch_s3_config")
		if !found {
			t.Error("$defs/bedrock_key bedrock_key_config is missing 'batch_s3_config' — BedrockKeyConfig Go struct defines this field for batch operations")
		}
	})

	t.Run("bedrock config with STS fields validates successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"providers": {
				"bedrock": {
					"keys": [
						{
							"name": "cross-account",
							"weight": 1,
							"models": ["us.anthropic.claude-sonnet-4-20250514-v1:0"],
							"bedrock_key_config": {
								"region": "us-west-2",
								"role_arn": "arn:aws:iam::123456789012:role/BedrockAccessRole",
								"session_name": "bifrost-cross-account",
								"external_id": "my-external-id"
							}
						}
					]
				}
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("bedrock config with STS AssumeRole fields should be valid, got: %v", err)
		}
	})

	t.Run("bedrock config with batch_s3_config validates successfully", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"providers": {
				"bedrock": {
					"keys": [
						{
							"name": "batch-key",
							"weight": 1,
							"models": ["us.anthropic.claude-sonnet-4-20250514-v1:0"],
							"bedrock_key_config": {
								"region": "us-east-1",
								"batch_s3_config": {
									"buckets": [
										{"bucket_name": "my-batch-bucket", "prefix": "bifrost/", "is_default": true},
										{"bucket_name": "my-secondary-bucket"}
									]
								}
							}
						}
					]
				}
			}
		}`
		if err := validateConfig(t, compiled, config); err != nil {
			t.Errorf("bedrock config with batch_s3_config should be valid, got: %v", err)
		}
	})

	t.Run("bedrock config with unknown fields is rejected", func(t *testing.T) {
		compiled := compileSchema(t)
		config := `{
			"providers": {
				"bedrock": {
					"keys": [
						{
							"name": "bad-key",
							"weight": 1,
							"models": ["us.anthropic.claude-sonnet-4-20250514-v1:0"],
							"bedrock_key_config": {
								"region": "us-east-1",
								"unknown_field": "should-fail"
							}
						}
					]
				}
			}
		}`
		if err := validateConfig(t, compiled, config); err == nil {
			t.Error("bedrock config with unknown fields should fail schema validation (additionalProperties: false)")
		}
	})
}

// TestSchemaLiveModelsSyncInterval pins the 0-or->=60 contract on
// framework.pricing.live_models_sync_interval. This schema is the source of
// truth users author against, so it has to reject the same values the config
// API rejects (ConfigHandler.updateConfig) and the file resolver silently
// clamps (ResolveFrameworkPricingConfig). A bare "minimum": 0 accepted 1-59
// and left the user with a config that validated and then behaved as 60.
func TestSchemaLiveModelsSyncInterval(t *testing.T) {
	compiled := compileSchema(t)

	tests := []struct {
		name      string
		value     string
		wantError bool
	}{
		{name: "zero disables the background refresh", value: "0"},
		{name: "the minimum enabled interval is accepted", value: "60"},
		{name: "the default is accepted", value: "3600"},
		{name: "below the minimum but above zero is rejected", value: "59", wantError: true},
		{name: "one second is rejected", value: "1", wantError: true},
		{name: "negative is rejected", value: "-1", wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := `{"framework":{"pricing":{"live_models_sync_interval":` + tt.value + `}}}`
			err := validateConfig(t, compiled, config)
			if tt.wantError && err == nil {
				t.Errorf("live_models_sync_interval=%s should be rejected, got no error", tt.value)
			}
			if !tt.wantError && err != nil {
				t.Errorf("live_models_sync_interval=%s should be valid, got: %v", tt.value, err)
			}
		})
	}
}

// TestSchemaBudgetQuarterStartMonth pins the schema to the value range the Go
// layer actually accepts. BudgetResetConfig.QuarterStartMonth is a plain int, so
// an omitted quarter_start_month and an explicit 0 are indistinguishable after
// unmarshal - validateBudget therefore has to treat 0 as "unset", and the schema
// has to let that value through or config.json rejects a value the runtime
// documents as valid and handles correctly.
func TestSchemaBudgetQuarterStartMonth(t *testing.T) {
	compiled := compileSchema(t)

	budgetConfig := func(resetConfig string) string {
		return `{
			"governance": {
				"budgets": [{
					"id": "b-1",
					"max_limit": 100,
					"reset_duration": "1Q",
					"reset_config": ` + resetConfig + `
				}]
			}
		}`
	}

	t.Run("explicit zero is accepted as the unset value", func(t *testing.T) {
		if err := validateConfig(t, compiled, budgetConfig(`{"quarter_start_month": 0}`)); err != nil {
			t.Errorf("quarter_start_month 0 is documented as January and accepted by validateBudget, so the schema must accept it, got: %v", err)
		}
	})

	t.Run("an omitted quarter start is accepted", func(t *testing.T) {
		if err := validateConfig(t, compiled, budgetConfig(`{}`)); err != nil {
			t.Errorf("an empty reset_config should be valid, got: %v", err)
		}
	})

	t.Run("the 1-12 range still validates", func(t *testing.T) {
		for _, month := range []int{1, 4, 7, 10, 12} {
			cfg := budgetConfig(fmt.Sprintf(`{"quarter_start_month": %d}`, month))
			if err := validateConfig(t, compiled, cfg); err != nil {
				t.Errorf("quarter_start_month %d should be valid, got: %v", month, err)
			}
		}
	})

	t.Run("out of range months are still rejected", func(t *testing.T) {
		for _, month := range []int{-1, 13} {
			cfg := budgetConfig(fmt.Sprintf(`{"quarter_start_month": %d}`, month))
			if err := validateConfig(t, compiled, cfg); err == nil {
				t.Errorf("quarter_start_month %d is outside 1-12 and must be rejected", month)
			}
		}
	})

	// $defs/budget_line is a second copy of the same shape, reached through
	// customers, access profiles and provider configs. A budget written there
	// deserializes into the same Go struct, so the two copies have to agree on
	// which values they accept.
	t.Run("the budget_line copy accepts the same range", func(t *testing.T) {
		lineConfig := func(month string) string {
			return `{
				"governance": {
					"customers": [{
						"id": "c-1",
						"name": "Acme",
						"budgets": [{
							"id": "b-1",
							"max_limit": 100,
							"reset_duration": "1Q",
							"reset_config": {"quarter_start_month": ` + month + `}
						}]
					}]
				}
			}`
		}

		if err := validateConfig(t, compiled, lineConfig("0")); err != nil {
			t.Errorf("quarter_start_month 0 must be accepted here exactly as it is under governance.budgets, got: %v", err)
		}
		if err := validateConfig(t, compiled, lineConfig("4")); err != nil {
			t.Errorf("quarter_start_month 4 should be valid, got: %v", err)
		}
		if err := validateConfig(t, compiled, lineConfig("13")); err == nil {
			t.Error("quarter_start_month 13 is outside 1-12 and must be rejected")
		}
	})
}

// TestSchemaResetConfigRequiresQuarterlyDuration pins the quarterly-only rule the
// reset_config description already states. validateResetConfig rejects a quarter
// definition on any non-quarterly duration, so without this constraint a
// config.json passes schema validation and only fails later at reconciliation -
// the slowest possible place to learn the file is wrong.
func TestSchemaResetConfigRequiresQuarterlyDuration(t *testing.T) {
	compiled := compileSchema(t)

	// governance.budgets and $defs/budget_line are separate copies of the same
	// shape, so both need the constraint and both are checked here.
	scopes := map[string]func(string) string{
		"governance.budgets": func(budget string) string {
			return `{"governance": {"budgets": [` + budget + `]}}`
		},
		"$defs/budget_line via customers": func(budget string) string {
			return `{"governance": {"customers": [{"id": "c-1", "name": "Acme", "budgets": [` + budget + `]}]}}`
		},
	}

	for name, wrap := range scopes {
		t.Run(name, func(t *testing.T) {
			quarterly := `{"id": "b-1", "max_limit": 100, "reset_duration": "1Q", "reset_config": {"quarter_start_month": 4}}`
			if err := validateConfig(t, compiled, wrap(quarterly)); err != nil {
				t.Errorf("reset_config on a 1Q budget must stay valid, got: %v", err)
			}

			for _, duration := range []string{"1M", "1h", "1Y"} {
				cfg := wrap(`{"id": "b-1", "max_limit": 100, "reset_duration": "` + duration + `", "reset_config": {"quarter_start_month": 4}}`)
				if err := validateConfig(t, compiled, cfg); err == nil {
					t.Errorf("reset_config with reset_duration %q must be rejected: validateResetConfig refuses it at reconciliation", duration)
				}
			}

			// A quarter definition with no duration at all is the same mistake with
			// the evidence missing, so it has to be rejected too.
			orphan := wrap(`{"id": "b-1", "max_limit": 100, "reset_config": {"quarter_start_month": 4}}`)
			if err := validateConfig(t, compiled, orphan); err == nil {
				t.Error("reset_config with no reset_duration must be rejected")
			}

			// Budgets without a quarter definition are unaffected by the constraint.
			plain := wrap(`{"id": "b-1", "max_limit": 100, "reset_duration": "1M"}`)
			if err := validateConfig(t, compiled, plain); err != nil {
				t.Errorf("a budget with no reset_config must stay valid on any duration, got: %v", err)
			}
		})
	}
}

// providerCooldownPluginConfig builds a full root config.json containing a
// single provider-cooldown plugin entry with the given config block, so the
// allOf/if/then plugin schema branch for name=provider-cooldown is exercised.
func providerCooldownPluginConfig(configBlock string) string {
	return `{
		"plugins": [{
			"name": "provider-cooldown",
			"enabled": true,
			"config": ` + configBlock + `
		}]
	}`
}

// TestSchemaProviderCooldownConfig pins the dedicated config.schema.json
// validation rules for the provider-cooldown plugin (allOf/if/then branch).
// Each invalid fixture must be rejected; the corresponding valid fixture must
// still pass.
//
// Red-phase expectation: the dedicated allOf/if/then branch does not exist yet,
// so every "must be rejected" fixture currently validates successfully and the
// test fails. The dev phase adds the schema branch to turn it green.
func TestSchemaProviderCooldownConfig(t *testing.T) {
	compiled := compileSchema(t)

	// Valid control fixture — exercised first so a blanket pass/fail of every
	// case distinguishes "schema branch missing" from "branch rejects this".
	validConfig := providerCooldownPluginConfig(`{
		"default_ttl_seconds": 600,
		"ttl_overrides": {"openai": 300},
		"quota_patterns": ["insufficient_quota"],
		"capacity": {
			"enabled": true,
			"token_limit": 200000,
			"request_limit": 500,
			"window_seconds": 60,
			"headroom": 0.9,
			"scope": "provider_model",
			"action": "fallback"
		},
		"escalation": {
			"enabled": true,
			"max_multiplier": 2
		},
		"learning": {
			"enabled": true,
			"window_seconds": 60,
			"max_samples": 50,
			"min_samples": 5
		}
	}`)
	if err := validateConfig(t, compiled, validConfig); err != nil {
		t.Fatalf("valid provider-cooldown config should validate, got: %v", err)
	}

	// A disabled learning block must also validate: it is inert at runtime
	// and is the documented default state.
	disabledLearning := providerCooldownPluginConfig(`{
		"default_ttl_seconds": 600,
		"ttl_overrides": {"openai": 300},
		"quota_patterns": ["insufficient_quota"],
		"learning": {"enabled": false, "window_seconds": 60, "max_samples": 50, "min_samples": 5}
	}`)
	if err := validateConfig(t, compiled, disabledLearning); err != nil {
		t.Fatalf("a disabled provider-cooldown learning block should validate, got: %v", err)
	}

	// A disabled / limit-less capacity block must also validate: it is inert
	// at runtime and is the documented default state.
	disabledCapacity := providerCooldownPluginConfig(`{
		"default_ttl_seconds": 600,
		"ttl_overrides": {"openai": 300},
		"quota_patterns": ["insufficient_quota"],
		"capacity": {"enabled": false, "token_limit": 0, "request_limit": 0}
	}`)
	if err := validateConfig(t, compiled, disabledCapacity); err != nil {
		t.Fatalf("a disabled provider-cooldown capacity block should validate, got: %v", err)
	}

	tests := []struct {
		name   string
		config string
	}{
		{
			name: "unknown capacity scope is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"capacity": {"enabled": true, "token_limit": 1000, "scope": "cluster"}
			}`),
		},
		{
			name: "unknown capacity action is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"capacity": {"enabled": true, "token_limit": 1000, "action": "explode"}
			}`),
		},
		{
			name: "escalation max_multiplier above the maximum is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"escalation": {"enabled": true, "max_multiplier": 99}
			}`),
		},
		{
			name: "capacity window below the minimum is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"capacity": {"enabled": true, "token_limit": 1000, "window_seconds": 5}
			}`),
		},
		{
			name: "capacity headroom above the maximum is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"capacity": {"enabled": true, "token_limit": 1000, "headroom": 1.5}
			}`),
		},
		{
			name: "negative capacity token_limit is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"capacity": {"enabled": true, "token_limit": -1}
			}`),
		},
		{
			name: "unknown capacity key is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"capacity": {"enabled": true, "token_budget": 1000}
			}`),
		},
		{
			name: "unknown learning key is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"learning": {"enabled": true, "suggest": true}
			}`),
		},
		{
			name: "learning window below the minimum is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"learning": {"enabled": true, "window_seconds": 5}
			}`),
		},
		{
			name: "learning window above the maximum is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"learning": {"enabled": true, "window_seconds": 100000}
			}`),
		},
		{
			name: "learning max_samples below the minimum is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"learning": {"enabled": true, "max_samples": 1}
			}`),
		},
		{
			name: "learning min_samples above the maximum is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"learning": {"enabled": true, "min_samples": 1000}
			}`),
		},
		{
			name: "non-boolean learning enabled is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": ["insufficient_quota"],
				"learning": {"enabled": "yes"}
			}`),
		},
		{
			name: "negative default_ttl_seconds is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": -1
			}`),
		},
		{
			name: "zero default_ttl_seconds is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 0
			}`),
		},
		{
			name: "negative ttl_overrides value is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": -300}
			}`),
		},
		{
			name: "zero ttl_overrides value is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 0}
			}`),
		},
		{
			name: "empty quota_patterns array is rejected",
			config: providerCooldownPluginConfig(`{
				"default_ttl_seconds": 600,
				"ttl_overrides": {"openai": 300},
				"quota_patterns": []
			}`),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateConfig(t, compiled, tt.config); err == nil {
				t.Error("config should be rejected by the provider-cooldown schema branch")
			}
		})
	}
}

// TestSchemaProviderCooldownPolicy pins the per-provider cooldown_policy
// schema on the provider_config branch. Accepts valid fixtures; rejects
// invalid ones (negative TTL, missing match, unknown match field).
func TestSchemaProviderCooldownPolicy(t *testing.T) {
	compiled := compileSchema(t)

	t.Run("valid rate_limit policy accepts", func(t *testing.T) {
		cfg := `{
			"providers": {
				"sensenova": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"rate_limit": {
							"match": [{"status_code": 429}, {"type": ["rate_limit_error"]}],
							"match_mode": "any",
							"ttl_seconds": 30
						},
						"quota": {
							"match": [{"message_contains": ["workspace allocated quota"]}],
							"ttl_seconds": 600
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err != nil {
			t.Errorf("expected cooldown_policy to validate, got: %v", err)
		}
	})

	t.Run("valid all-mode match accepts", func(t *testing.T) {
		cfg := `{
			"providers": {
				"openai": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"quota": {
							"match_mode": "all",
							"match": [
								{"status_code": 429},
								{"code": ["insufficient_quota"]}
							],
							"ttl_seconds": 600
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err != nil {
			t.Errorf("expected all-mode policy to validate, got: %v", err)
		}
	})

	t.Run("enabled=false retains match data and validates", func(t *testing.T) {
		cfg := `{
			"providers": {
				"openai": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"rate_limit": {
							"enabled": false,
							"match": [{"status_code": 429}],
							"ttl_seconds": 60
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err != nil {
			t.Errorf("expected enabled=false cooldown rule to validate, got: %v", err)
		}
	})

	t.Run("ttl_seconds <= 0 is rejected", func(t *testing.T) {
		cfg := `{
			"providers": {
				"sensenova": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"rate_limit": {
							"match": [{"status_code": 429}],
							"ttl_seconds": 0
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Error("ttl_seconds: 0 must be rejected")
		}
	})

	t.Run("dimension TTLs on rate_limit are accepted", func(t *testing.T) {
		cfg := `{
			"providers": {
				"sensenova": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"rate_limit": {
							"match": [{"status_code": 429}],
							"ttl_seconds": 30,
							"rpm_ttl_seconds": 90,
							"tpm_ttl_seconds": 40
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err != nil {
			t.Errorf("expected dimension TTLs to validate, got: %v", err)
		}
	})

	t.Run("negative dimension TTL is rejected", func(t *testing.T) {
		cfg := `{
			"providers": {
				"sensenova": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"rate_limit": {
							"match": [{"status_code": 429}],
							"ttl_seconds": 30,
							"rpm_ttl_seconds": -1
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Error("negative rpm_ttl_seconds must be rejected")
		}
	})

	t.Run("match array is required", func(t *testing.T) {
		cfg := `{
			"providers": {
				"sensenova": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"rate_limit": {
							"ttl_seconds": 30
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Error("missing match array must be rejected")
		}
	})

	t.Run("match array must be non-empty", func(t *testing.T) {
		cfg := `{
			"providers": {
				"sensenova": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"rate_limit": {
							"match": [],
							"ttl_seconds": 30
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Error("empty match array must be rejected")
		}
	})

	t.Run("unknown match_mode is rejected", func(t *testing.T) {
		cfg := `{
			"providers": {
				"sensenova": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"rate_limit": {
							"match": [{"status_code": 429}],
							"match_mode": "sometimes",
							"ttl_seconds": 30
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Error("invalid match_mode must be rejected")
		}
	})

	t.Run("unknown match field is rejected", func(t *testing.T) {
		cfg := `{
			"providers": {
				"sensenova": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"rate_limit": {
							"match": [{"header_contains": ["foo"]}],
							"ttl_seconds": 30
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Error("unknown match field must be rejected by additionalProperties:false")
		}
	})

	t.Run("retry_after_mode accepts documented values", func(t *testing.T) {
		cfg := `{
			"providers": {
				"sensenova": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"rate_limit": {
							"match": [{"status_code": 429}],
							"ttl_seconds": 30,
							"retry_after_mode": "cap"
						},
						"quota": {
							"match": [{"code": ["insufficient_quota"]}],
							"ttl_seconds": 600,
							"retry_after_mode": "exact"
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err != nil {
			t.Errorf("expected retry_after_mode cap/exact to validate, got: %v", err)
		}
	})

	t.Run("unknown retry_after_mode is rejected", func(t *testing.T) {
		cfg := `{
			"providers": {
				"sensenova": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"rate_limit": {
							"match": [{"status_code": 429}],
							"ttl_seconds": 30,
							"retry_after_mode": "sometimes"
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Error("invalid retry_after_mode must be rejected by the enum")
		}
	})

	t.Run("capability sections on a provider policy accept", func(t *testing.T) {
		cfg := `{
			"providers": {
				"openai": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"capacity": {
							"enabled": true,
							"token_limit": 200000,
							"request_limit": 500,
							"window_seconds": 60,
							"headroom": 0.9,
							"scope": "provider_model",
							"action": "fallback"
						},
						"escalation": {"enabled": true, "max_multiplier": 2},
						"learning": {
							"enabled": true,
							"window_seconds": 120,
							"max_samples": 50,
							"min_samples": 5
						}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err != nil {
			t.Errorf("expected provider capability sections to validate, got: %v", err)
		}
	})

	t.Run("capacity enabled=false with no limits accepts", func(t *testing.T) {
		cfg := `{
			"providers": {
				"openai": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"capacity": {"enabled": false}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err != nil {
			t.Errorf("expected an explicitly disabled capacity section to validate, got: %v", err)
		}
	})

	t.Run("provider capacity window below the minimum is rejected", func(t *testing.T) {
		cfg := `{
			"providers": {
				"openai": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"capacity": {"enabled": true, "token_limit": 1000, "window_seconds": 1}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Error("provider capacity window_seconds: 1 must be rejected")
		}
	})

	t.Run("provider escalation max_multiplier above the maximum is rejected", func(t *testing.T) {
		cfg := `{
			"providers": {
				"openai": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"escalation": {"enabled": true, "max_multiplier": 99}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Error("provider escalation max_multiplier: 99 must be rejected")
		}
	})

	t.Run("provider learning min_samples above the maximum is rejected", func(t *testing.T) {
		cfg := `{
			"providers": {
				"openai": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"learning": {"enabled": true, "min_samples": 1000}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Error("provider learning min_samples: 1000 must be rejected")
		}
	})

	t.Run("unknown provider capacity key is rejected", func(t *testing.T) {
		cfg := `{
			"providers": {
				"openai": {
					"keys": [{"name": "k1", "weight": 1, "models": ["m1"]}],
					"cooldown_policy": {
						"capacity": {"enabled": true, "token_limit": 1000, "token_budget": 5}
					}
				}
			}
		}`
		if err := validateConfig(t, compiled, cfg); err == nil {
			t.Error("unknown provider capacity key must be rejected by additionalProperties:false")
		}
	})
}

func TestSchemaExternalNotificationChannels(t *testing.T) {
	compiled := compileSchema(t)

	valid := []struct {
		name string
		cfg  string
	}{
		{
			name: "absent notifications defaults to disabled",
			cfg:  `{}`,
		},
		{
			name: "disabled channels with empty fields",
			cfg:  `{"notifications":{"smtp":{"enabled":false},"slack":{"enabled":false}}}`,
		},
		{
			name: "smtp enabled with env secret reference",
			cfg:  `{"notifications":{"smtp":{"enabled":true,"host":"smtp.example.com","port":587,"username":"bot","password":"env.SMTP_PASSWORD","from":"alerts@example.com","reply_to":"ops@example.com","tls_mode":"starttls","admin_recipients":["admin@example.com"]},"delivery":{"max_attempts":3,"retry_backoff_initial_seconds":30,"retry_backoff_max_seconds":300,"attempt_timeout_seconds":10}}}`,
		},
		{
			name: "slack enabled with secret object",
			cfg:  `{"notifications":{"slack":{"enabled":true,"webhook_url":{"ref":"env.SLACK_WEBHOOK_URL","type":"env"},"channel":"#alerts","username":"celer-route"}}}`,
		},
		{
			name: "transactional email with public base url",
			cfg:  `{"notifications":{"smtp":{"enabled":true,"host":"smtp.example.com","port":587,"from":"alerts@example.com"},"public_base_url":"https://portal.example.com","transactional_enabled":true}}`,
		},
		{
			name: "transactional email explicitly disabled",
			cfg:  `{"notifications":{"smtp":{"enabled":false},"public_base_url":"https://portal.example.com","transactional_enabled":false}}`,
		},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateConfig(t, compiled, tc.cfg); err != nil {
				t.Fatalf("config should be valid: %v", err)
			}
		})
	}

	invalid := []struct {
		name string
		cfg  string
	}{
		{name: "unknown notifications field", cfg: `{"notifications":{"pager":{"enabled":true}}}`},
		{name: "unknown smtp field (no insecure skip)", cfg: `{"notifications":{"smtp":{"enabled":false,"insecure_skip_verify":true}}}`},
		{name: "invalid tls mode", cfg: `{"notifications":{"smtp":{"enabled":false,"tls_mode":"none"}}}`},
		{name: "invalid smtp port", cfg: `{"notifications":{"smtp":{"enabled":false,"port":0}}}`},
		{name: "unknown slack field (no allow_private_network)", cfg: `{"notifications":{"slack":{"enabled":false,"allow_private_network":true}}}`},
		{name: "secret object unknown field", cfg: `{"notifications":{"slack":{"enabled":false,"webhook_url":{"value":"x","extra":1}}}}`},
		{name: "attempt timeout over max", cfg: `{"notifications":{"delivery":{"attempt_timeout_seconds":121}}}`},
		{name: "public base url wrong type", cfg: `{"notifications":{"public_base_url":123}}`},
		{name: "transactional enabled wrong type", cfg: `{"notifications":{"transactional_enabled":"yes"}}`},
		{name: "unknown transactional field", cfg: `{"notifications":{"transactional":{"enabled":true}}}`},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateConfig(t, compiled, tc.cfg); err == nil {
				t.Fatalf("config should be invalid: %s", tc.cfg)
			}
		})
	}
}

func TestSchemaReconciliationUsageAPIAndSchedule(t *testing.T) {
	compiled := compileSchema(t)

	valid := []struct {
		name string
		cfg  string
	}{
		{name: "absent reconciliation defaults disabled", cfg: `{}`},
		{
			name: "disabled reconciliation with staged fields",
			cfg:  `{"reconciliation":{"usage_api":{"enabled":false,"openai":{"enabled":true,"api_key":"env.OPENAI_USAGE_KEY","base_url":"https://api.openai.com"}},"schedule":{"enabled":false,"interval_seconds":3600,"period":"previous_month"}}}`,
		},
		{
			name: "enabled openai with secret object and schedule",
			cfg:  `{"reconciliation":{"usage_api":{"enabled":true,"openai":{"enabled":true,"api_key":{"ref":"env.OPENAI_USAGE_KEY","type":"env"}}},"schedule":{"enabled":true,"interval_seconds":21600,"period":"previous_month"}}}`,
		},
		{
			name: "enabled anthropic and deepseek",
			cfg:  `{"reconciliation":{"usage_api":{"enabled":true,"anthropic":{"enabled":true,"api_key":"env.ANTHROPIC_ADMIN_KEY"},"deepseek":{"enabled":true,"api_key":"vault.recon/deepseek"}}}}`,
		},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateConfig(t, compiled, tc.cfg); err != nil {
				t.Fatalf("config should be valid: %v", err)
			}
		})
	}

	invalid := []struct {
		name string
		cfg  string
	}{
		{name: "unknown reconciliation field", cfg: `{"reconciliation":{"pager":{"enabled":true}}}`},
		{name: "unknown usage_api provider field", cfg: `{"reconciliation":{"usage_api":{"enabled":false,"openai":{"enabled":false,"organization":"x"}}}}`},
		{name: "unknown provider field allow_private_network", cfg: `{"reconciliation":{"usage_api":{"enabled":false,"openai":{"enabled":false,"allow_private_network":true}}}}`},
		{name: "unknown schedule field", cfg: `{"reconciliation":{"schedule":{"enabled":false,"cron":"0 0 * * *"}}}`},
		{name: "invalid schedule period", cfg: `{"reconciliation":{"schedule":{"enabled":false,"period":"current_month"}}}`},
		{name: "schedule interval below min", cfg: `{"reconciliation":{"schedule":{"enabled":false,"interval_seconds":30}}}`},
		{name: "schedule interval above max", cfg: `{"reconciliation":{"schedule":{"enabled":false,"interval_seconds":700000}}}`},
		{name: "secret object unknown field", cfg: `{"reconciliation":{"usage_api":{"enabled":false,"openai":{"enabled":false,"api_key":{"value":"x","extra":1}}}}}`},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateConfig(t, compiled, tc.cfg); err == nil {
				t.Fatalf("config should be invalid: %s", tc.cfg)
			}
		})
	}
}
