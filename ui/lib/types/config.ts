// Configuration types that match the Go backend structures

import { KnownProvidersNames } from "@/lib/constants/logs";
import { SecretVar } from "./schemas";

// Known provider names - all supported standard providers
export type KnownProvider = (typeof KnownProvidersNames)[number];

// Base provider names - all supported base providers
export type BaseProvider = "openai" | "anthropic" | "cohere" | "gemini" | "bedrock" | "replicate" | "fireworks";

// Branded type for custom provider names to prevent collision with known providers
export type CustomProviderName = string & { readonly __brand: "CustomProviderName" };

// ModelProvider union - either known providers or branded custom providers
export type ModelProviderName = KnownProvider | CustomProviderName;

// Helper function to check if a provider name is a known provider
export const isKnownProvider = (provider: string): provider is KnownProvider => {
	return KnownProvidersNames.includes(provider.toLowerCase() as KnownProvider);
};

// ModelFamily matching Go's schemas.ModelFamily — 1st-tier family routing enum
export type ModelFamily =
	| "anthropic"
	| "openai"
	| "mistral"
	| "cohere"
	| "gemini"
	| "gemma"
	| "llama"
	| "imagen"
	| "veo"
	| "nova"
	| "titan";

export const ModelFamilyValues: ModelFamily[] = [
	"anthropic",
	"openai",
	"mistral",
	"cohere",
	"gemini",
	"gemma",
	"llama",
	"imagen",
	"veo",
	"nova",
	"titan",
];

// AliasConfig matching Go's schemas.AliasConfig.
// Go embeds AzureAliasCfg/VertexAliasCfg/BedrockAliasCfg/ReplicateAliasCfg as
// pointer structs which flatten on the wire — sub-config fields live at the
// top level of the JSON object.
export interface AliasConfig {
	model_id: string;
	model_name?: string;
	model_family?: ModelFamily;
	description?: string;
	region?: SecretVar;
	// Azure overrides
	api_version?: string;
	anthropic_version?: string;
	endpoint?: SecretVar;
	// Shared per-alias project override (Vertex GCP project; Bedrock / Bedrock Mantle
	// project sent via OpenAI-Project / anthropic-workspace-id). Kept top-level in Go
	// so the flat project_id key doesn't collide across embedded sub-configs.
	project_id?: SecretVar;
	// Vertex overrides
	project_number?: SecretVar;
	force_single_region?: boolean;
	// Bedrock overrides
	inference_profile_arn?: SecretVar;
	// Replicate overrides
	use_deployments_endpoint?: boolean;
	use_anthropic_endpoints?: boolean;
}

// AzureKeyConfig matching Go's schemas.AzureKeyConfig
export interface AzureKeyConfig {
	endpoint: SecretVar;
	client_id?: SecretVar;
	client_secret?: SecretVar;
	tenant_id?: SecretVar;
	scopes?: string[];
}

export const DefaultAzureKeyConfig: AzureKeyConfig = {
	endpoint: { value: "", ref: "" },
	client_id: { value: "", ref: "" },
	client_secret: { value: "", ref: "" },
	tenant_id: { value: "", ref: "" },
	scopes: [],
} as const satisfies Required<AzureKeyConfig>;

// VertexKeyConfig matching Go's schemas.VertexKeyConfig
export interface VertexKeyConfig {
	project_id: SecretVar;
	project_number?: SecretVar;
	region: SecretVar;
	auth_credentials?: SecretVar;
	force_single_region?: boolean;
}

export const DefaultVertexKeyConfig: VertexKeyConfig = {
	project_id: { value: "", ref: "" },
	project_number: { value: "", ref: "" },
	region: { value: "", ref: "" },
	auth_credentials: { value: "", ref: "" },
	force_single_region: false,
} as const satisfies Required<VertexKeyConfig>;

export interface S3BucketConfig {
	bucket_name: string;
	prefix?: string;
	is_default?: boolean;
}

export interface BatchS3Config {
	buckets?: S3BucketConfig[];
}

// BedrockEndpoints matching Go's schemas.BedrockEndpoints. Each value is an interface VPC
// endpoint's DNS name, dialled instead of the public regional host for that AWS service.
export interface BedrockEndpoints {
	runtime?: SecretVar;
	control_plane?: SecretVar;
	mantle?: SecretVar;
	agent_runtime?: SecretVar;
	s3?: SecretVar;
}

// BedrockKeyConfig matching Go's schemas.BedrockKeyConfig
export interface BedrockKeyConfig {
	access_key?: SecretVar;
	secret_key?: SecretVar;
	session_token?: SecretVar;
	region?: SecretVar;
	arn?: SecretVar;
	project_id?: SecretVar;
	batch_s3_config?: BatchS3Config;
	endpoints?: BedrockEndpoints;
}

// Default BedrockKeyConfig
export const DefaultBedrockKeyConfig: BedrockKeyConfig = {
	access_key: { value: "", ref: "" },
	secret_key: { value: "", ref: "" },
	session_token: undefined as unknown as SecretVar,
	region: { value: "us-east-1", ref: "" },
	arn: { value: "", ref: "" },
	project_id: { value: "", ref: "" },
	batch_s3_config: undefined as unknown as BatchS3Config,
	endpoints: undefined as unknown as BedrockEndpoints,
} as const satisfies Required<BedrockKeyConfig>;

// BedrockMantleKeyConfig matching Go's schemas.BedrockMantleKeyConfig
export interface BedrockMantleKeyConfig {
	access_key?: SecretVar;
	secret_key?: SecretVar;
	session_token?: SecretVar;
	region?: SecretVar;
	role_arn?: SecretVar;
	external_id?: SecretVar;
	session_name?: SecretVar;
	project_id?: SecretVar;
	endpoints?: BedrockEndpoints;
}

// Default BedrockMantleKeyConfig
export const DefaultBedrockMantleKeyConfig: BedrockMantleKeyConfig = {
	access_key: { value: "", ref: "" },
	secret_key: { value: "", ref: "" },
	session_token: undefined as unknown as SecretVar,
	region: { value: "us-east-1", ref: "" },
	role_arn: undefined as unknown as SecretVar,
	external_id: undefined as unknown as SecretVar,
	session_name: undefined as unknown as SecretVar,
	project_id: undefined as unknown as SecretVar,
	endpoints: undefined as unknown as BedrockEndpoints,
} as const satisfies Required<BedrockMantleKeyConfig>;

// VLLMKeyConfig matching Go's schemas.VLLMKeyConfig
export interface VLLMKeyConfig {
	url: SecretVar;
	model_name: string;
}

// Default VLLMKeyConfig
export const DefaultVLLMKeyConfig: VLLMKeyConfig = {
	url: { value: "", ref: "" },
	model_name: "",
} as const satisfies Required<VLLMKeyConfig>;

// ReplicateKeyConfig matching Go's schemas.ReplicateKeyConfig
export interface ReplicateKeyConfig {
	use_deployments_endpoint: boolean;
}

// Default ReplicateKeyConfig
export const DefaultReplicateKeyConfig: ReplicateKeyConfig = {
	use_deployments_endpoint: false,
} as const satisfies Required<ReplicateKeyConfig>;

// OllamaKeyConfig matching Go's schemas.OllamaKeyConfig
export interface OllamaKeyConfig {
	url: SecretVar;
}

// Default OllamaKeyConfig
export const DefaultOllamaKeyConfig: OllamaKeyConfig = {
	url: { value: "", ref: "" },
} as const satisfies Required<OllamaKeyConfig>;

// SGLKeyConfig matching Go's schemas.SGLKeyConfig
export interface SGLKeyConfig {
	url: SecretVar;
}

// Default SGLKeyConfig
export const DefaultSGLKeyConfig: SGLKeyConfig = {
	url: { value: "", ref: "" },
} as const satisfies Required<SGLKeyConfig>;

// Key structure matching Go's schemas.Key
export interface ModelProviderKey {
	id: string;
	name: string;
	value?: SecretVar;
	models?: string[];
	blacklisted_models?: string[];
	weight: number;
	enabled?: boolean;
	use_for_batch_api?: boolean;
	use_anthropic_endpoints?: boolean;
	aliases?: Record<string, AliasConfig>;
	azure_key_config?: AzureKeyConfig;
	vertex_key_config?: VertexKeyConfig;
	bedrock_key_config?: BedrockKeyConfig;
	bedrock_mantle_key_config?: BedrockMantleKeyConfig;
	vllm_key_config?: VLLMKeyConfig;
	replicate_key_config?: ReplicateKeyConfig;
	ollama_key_config?: OllamaKeyConfig;
	sgl_key_config?: SGLKeyConfig;
	config_hash?: string; // Present when config is synced from config.json
	status?: "unknown" | "success" | "list_models_failed";
	description?: string;
}

// Default ModelProviderKey
export const DefaultModelProviderKey: ModelProviderKey = {
	id: "",
	name: "",
	value: {
		value: "",
		ref: "",
	},
	models: [],
	blacklisted_models: [],
	weight: 1.0,
	enabled: true,
};

// NetworkConfig matching Go's schemas.NetworkConfig
export interface NetworkConfig {
	base_url?: string;
	is_key_less?: boolean;
	extra_headers?: Record<string, string>;
	default_request_timeout_in_seconds: number;
	max_retries: number;
	retry_backoff_initial: number; // Duration in milliseconds
	retry_backoff_max: number; // Duration in milliseconds
	insecure_skip_verify?: boolean;
	ca_cert_pem?: SecretVar;
	stream_idle_timeout_in_seconds?: number;
	keep_alive_timeout_in_seconds?: number;
	max_conns_per_host?: number;
	enforce_http2?: boolean;
	http2_ping_interval_in_seconds?: number;
	beta_header_overrides?: Record<string, boolean>;
	allow_private_network?: boolean;
}

// ConcurrencyAndBufferSize matching Go's schemas.ConcurrencyAndBufferSize
export interface ConcurrencyAndBufferSize {
	concurrency: number;
	buffer_size: number;
}

// Proxy types matching Go's schemas.ProxyType
export type ProxyType = "none" | "http" | "socks5" | "environment";

// ProxyConfig matching Go's schemas.ProxyConfig
export interface ProxyConfig {
	type: ProxyType;
	url?: SecretVar;
	username?: SecretVar;
	password?: SecretVar;
	ca_cert_pem?: SecretVar;
}

// Request types matching Go's schemas.RequestType
export type RequestType =
	| "list_models"
	| "text_completion"
	| "text_completion_stream"
	| "chat_completion"
	| "chat_completion_stream"
	| "responses"
	| "responses_stream"
	| "responses_retrieve"
	| "responses_delete"
	| "responses_cancel"
	| "responses_input_items"
	| "embedding"
	| "rerank"
	| "speech"
	| "speech_stream"
	| "transcription"
	| "transcription_stream"
	| "image_generation"
	| "image_generation_stream"
	| "image_edit"
	| "image_edit_stream"
	| "image_variation"
	| "ocr"
	| "ocr_stream"
	| "video_generation"
	| "video_retrieve"
	| "video_download"
	| "video_delete"
	| "video_list"
	| "video_remix"
	| "count_tokens"
	| "batch_create"
	| "batch_list"
	| "batch_retrieve"
	| "batch_cancel"
	| "batch_results"
	| "file_upload"
	| "file_list"
	| "file_retrieve"
	| "file_delete"
	| "file_content"
	| "mcp_tool_execution"
	| "container_create"
	| "container_list"
	| "container_retrieve"
	| "container_delete"
	| "container_file_create"
	| "container_file_list"
	| "container_file_retrieve"
	| "container_file_content"
	| "container_file_delete"
	| "websocket_responses"
	| "realtime";

// AllowedRequests matching Go's schemas.AllowedRequests
export interface AllowedRequests {
	text_completion: boolean;
	text_completion_stream: boolean;
	chat_completion: boolean;
	chat_completion_stream: boolean;
	responses: boolean;
	responses_stream: boolean;
	responses_retrieve?: boolean;
	responses_delete?: boolean;
	responses_cancel?: boolean;
	responses_input_items?: boolean;
	embedding: boolean;
	speech: boolean;
	speech_stream: boolean;
	transcription: boolean;
	transcription_stream: boolean;
	image_generation: boolean;
	image_generation_stream: boolean;
	image_edit: boolean;
	image_edit_stream: boolean;
	image_variation: boolean;
	ocr?: boolean;
	ocr_stream?: boolean;
	count_tokens: boolean;
	list_models: boolean;
	rerank: boolean;
	video_generation: boolean;
	video_retrieve: boolean;
	video_download: boolean;
	video_delete: boolean;
	video_list: boolean;
	video_remix: boolean;
	websocket_responses: boolean;
	realtime: boolean;
}

// CustomProviderConfig matching Go's schemas.CustomProviderConfig
export interface CustomProviderConfig {
	base_provider_type: KnownProvider;
	is_key_less?: boolean;
	allowed_requests?: AllowedRequests;
	request_path_overrides?: Record<string, string>;
}

// OpenAIConfig holds OpenAI-specific provider configuration.
export interface OpenAIConfig {
	disable_store?: boolean;
}

// CooldownPolicyMatch is a single predicate contributing to a cooldown rule.
// At least one field must be set per match — empty matches are no-ops and
// rejected by the schema. message_contains / type / code are case-insensitive;
// type and code match exactly. Multiple message_contains values are OR-combined.
export interface CooldownPolicyMatch {
	status_code?: number;
	message_contains?: string[];
	type?: string[];
	code?: string[];
	// Optional pin for which upstream budget this match cools. "rpm" = request
	// rate, "tpm" = token rate. Omit for automatic detection from the provider
	// error body. Only valid on a rate_limit rule.
	dimension?: "rpm" | "tpm";
}

// CooldownPolicyRule groups one or more matches and the TTL applied when the
// rule fires. match_mode "any" (default) requires any single match to succeed;
// "all" requires every match to succeed. ttl_seconds is the cooldown duration.
// Set enabled=false to retain the rule's match data for later re-enable without
// applying the cooldown. nil/absent enabled means the rule is active.
export interface CooldownPolicyRule {
	match: CooldownPolicyMatch[];
	match_mode?: "any" | "all";
	ttl_seconds: number;
	enabled?: boolean;
	scope?: "key" | "model";
	// Rate-limit-only dimension split. 0/absent falls back to ttl_seconds.
	// Declared here (and in the zod schema) so a value configured through
	// config.json/API survives a save from this form instead of being stripped.
	rpm_ttl_seconds?: number;
	tpm_ttl_seconds?: number;
}

// CooldownEscalationConfig mirrors schemas.CooldownEscalationConfig: a key's
// cooldown TTL grows while it keeps failing. max_multiplier is clamped to
// 1..16 by the backend; an unset value takes the backend default (4).
//
// `chronic` is the optional long-backoff sub-section. Neither form on this page
// edits it (it is configured via config.json / API), but it is declared here and
// in the zod schema so a stored block survives a save instead of being stripped.
export interface CooldownEscalationConfig {
	enabled?: boolean;
	max_multiplier?: number;
	chronic?: CooldownChronicConfig;
}

// CooldownChronicConfig mirrors schemas.CooldownChronicConfig: a (provider, key,
// model) whose EWMA success rate stays below success_rate_threshold gets a
// jittered chronic_max_ttl_seconds backoff, and the chronic mark is only lifted
// after recovery_successes consecutive successes. Only effective when the parent
// escalation section is enabled. Unset numeric fields take backend defaults
// (threshold 0.3, min_samples 10, ttl 1800, jitter 0, recovery 3).
export interface CooldownChronicConfig {
	enabled?: boolean;
	success_rate_threshold?: number;
	min_samples?: number;
	chronic_max_ttl_seconds?: number;
	jitter_ratio?: number;
	recovery_successes?: number;
}

// CooldownCapacityConfig mirrors schemas.CooldownCapacityConfig: real token and
// request usage is summed over a rolling window and further requests are gated
// once limit*headroom is crossed. An unset (0) numeric field takes the backend
// default (window 60, headroom 0.9); token_limit / request_limit of 0 mean
// "no limit". `scope: "key"` keeps an independent budget per
// (provider, key, model) triple, so one exhausted credential is rotated past
// instead of blocking the whole provider.
export interface CooldownCapacityConfig {
	enabled?: boolean;
	token_limit?: number;
	request_limit?: number;
	window_seconds?: number;
	headroom?: number;
	scope?: "provider" | "provider_model" | "key";
	action?: "fallback" | "reject";
	/**
	 * Per-credential budget overrides keyed by the key's NAME, for
	 * `scope: "key"` only. An omitted field inherits the provider-level value;
	 * an explicit 0 means unlimited for that credential.
	 */
	key_limits?: Record<string, CooldownCapacityKeyLimit>;
}

export interface CooldownCapacityKeyLimit {
	token_limit?: number;
	request_limit?: number;
	/**
	 * Per-model overrides for this credential, keyed by model name. They win
	 * over the credential-level values above, which in turn win over the
	 * provider-level `token_limit` / `request_limit`. `scope: "key"` only.
	 */
	models?: Record<string, CooldownCapacityModelLimit>;
}

/** The budget one (key, model) pair may carry. Same shapes as the layers above. */
export interface CooldownCapacityModelLimit {
	token_limit?: number;
	request_limit?: number;
}

// CooldownLearningConfig mirrors schemas.CooldownLearningConfig: the read-only
// learner that estimates the provider's effective per-window limit from
// upstream rate-limit feedback. Unset numeric fields take backend defaults
// (window 60, max_samples 50, min_samples 5).
export interface CooldownLearningConfig {
	enabled?: boolean;
	window_seconds?: number;
	max_samples?: number;
	min_samples?: number;
}

// CooldownHealthConfig mirrors schemas.CooldownHealthConfig: each key's
// observed success rate folds into an EWMA and the key pool scales that key's
// Weight by it. Unset numeric fields take backend defaults (half_life 120,
// min_samples 5, min_weight_factor 0.05). min_weight_factor can never be zero.
export interface CooldownHealthConfig {
	enabled?: boolean;
	half_life_seconds?: number;
	min_samples?: number;
	min_weight_factor?: number;
}

// CooldownPolicy attaches rate_limit / quota rules to a single provider. quota
// is checked before rate_limit. nil falls back to the built-in default for
// that provider (see docs).
//
// capacity / escalation / learning / health are optional per-provider
// overrides of the plugin-level capability defaults: absent means "inherit the
// plugin default", `{ enabled: false }` means "explicitly off for this
// provider".
export interface CooldownPolicy {
	rate_limit?: CooldownPolicyRule;
	quota?: CooldownPolicyRule;
	capacity?: CooldownCapacityConfig;
	escalation?: CooldownEscalationConfig;
	learning?: CooldownLearningConfig;
	health?: CooldownHealthConfig;
}

// ProviderConfig matching Go's lib.ProviderConfig
export interface ModelProviderConfig {
	network_config?: NetworkConfig;
	concurrency_and_buffer_size?: ConcurrencyAndBufferSize;
	proxy_config?: ProxyConfig;
	send_back_raw_request?: boolean;
	send_back_raw_response?: boolean;
	store_raw_request_response?: boolean;
	custom_provider_config?: CustomProviderConfig;
	openai_config?: OpenAIConfig;
	cooldown_policy?: CooldownPolicy;
	default_parameters?: Record<string, Record<string, string | number | boolean>>;
	// Per-API-key in-flight concurrency cap. 0 = disabled (no limit).
	max_concurrent_requests_per_key?: number;
	status?: "unknown" | "success" | "list_models_failed";
	description?: string;
}

// DefaultParamDefinition mirrors the Go schemas.DefaultParamDefinition.
// It describes one request parameter a provider supports configuring as a
// per-model default. Defined by the static per-provider schema catalog.
export interface DefaultParamDefinition {
	key: string;
	label: string;
	options: string[];
	// Model name patterns (case-insensitive exact or substring) that accept this
	// parameter. Empty means all models of the provider. Only models matching a
	// pattern expose the editor and receive the injected default.
	model_patterns?: string[];
}

// ProviderResponse matching Go's ProviderResponse
export interface ModelProvider extends ModelProviderConfig {
	name: ModelProviderName;
	provider_status: ProviderStatus;
	config_hash?: string; // Present when config is synced from config.json

	// True when the provider is inherently keyless (no API key needed).
	// Set by the server for built-in keyless providers (opencode) and custom
	// providers with custom_provider_config.is_key_less=true.
	is_key_less?: boolean;

	// Aggregate fields from ProviderResponse (read-only, computed server-side)
	keys_count?: number;
	models_count?: number;
	keys_health_status?: string;
	keys_enabled?: boolean;
	hourly_requests?: number;
	hourly_errors?: number;
	last_used_at?: string;
	last_error_at?: string;
	uptime?: number;
	avg_latency_ms?: number;

	// Per-provider registry of supported default request parameters.
	// Populated from the static schema catalog; empty for providers that
	// have not registered any default-param support.
	default_parameters_definitions?: DefaultParamDefinition[];
}

// ListProvidersResponse matching Go's ListProvidersResponse
export interface ListProvidersResponse {
	providers?: ModelProvider[];
	total: number;
}

// AddProviderRequest matching Go's AddProviderRequest
export interface AddProviderRequest {
	provider: ModelProviderName;
	network_config?: NetworkConfig;
	concurrency_and_buffer_size?: ConcurrencyAndBufferSize;
	proxy_config?: ProxyConfig;
	send_back_raw_request?: boolean;
	send_back_raw_response?: boolean;
	store_raw_request_response?: boolean;
	custom_provider_config?: CustomProviderConfig;
	openai_config?: OpenAIConfig;
	default_parameters?: Record<string, Record<string, string | number | boolean>>;
}

// UpdateProviderRequest matching Go's UpdateProviderRequest
export interface UpdateProviderRequest {
	network_config: NetworkConfig;
	concurrency_and_buffer_size: ConcurrencyAndBufferSize;
	proxy_config?: ProxyConfig;
	send_back_raw_request?: boolean;
	send_back_raw_response?: boolean;
	store_raw_request_response?: boolean;
	custom_provider_config?: CustomProviderConfig;
	openai_config?: OpenAIConfig;
	default_parameters?: Record<string, Record<string, string | number | boolean>>;
	// Per-provider cooldown policy. Sent explicitly so the user can clear an
	// override (by submitting null) — undefined means "leave as-is".
	cooldown_policy?: CooldownPolicy | null;
	// Per-API-key in-flight concurrency cap. 0 = disabled. The backend field
	// is a *int — omitting it keeps the stored value, so sending the number
	// explicitly is always safe.
	max_concurrent_requests_per_key?: number;
}

export interface CreateProviderKeyRequest extends ModelProviderKey {}

export interface UpdateProviderKeyRequest extends ModelProviderKey {}

export interface ListProviderKeysResponse {
	keys: ModelProviderKey[];
	total: number;
}

// BifrostErrorResponse matching Go's schemas.BifrostError
export interface BifrostErrorResponse {
	event_id?: string;
	type?: string;
	is_bifrost_error: boolean;
	status_code?: number;
	error: {
		message: string;
		type?: string;
		code?: string;
		param?: string;
	};
}

// LatestReleaseResponse matching Go's LatestReleaseResponse
export interface LatestReleaseResponse {
	name: string;
	changelogUrl: string;
}

export interface FrameworkConfig {
	id: number;
	pricing_url: string;
	pricing_sync_interval: number;
	model_parameters_url: string;
	mcp_library_url?: string;
	mcp_library_sync_interval?: number;
	/** Seconds between background re-fetches of each provider's model list. 0 disables it. */
	live_models_sync_interval?: number;
}

/** Seconds between background model-list refreshes when the user has not set one. */
export const DEFAULT_LIVE_MODELS_SYNC_INTERVAL = 3600;
/** Sentinel for "never refresh the model list in the background". */
export const LIVE_MODELS_SYNC_DISABLED = 0;
/** Server-side floor for a non-zero live models sync interval, in seconds. */
export const MIN_LIVE_MODELS_SYNC_INTERVAL = 60;

// Auth config
export interface AuthConfig {
	admin_username: SecretVar;
	admin_password: SecretVar;
	is_enabled: boolean;
	/** Write-only: required only when this PUT request creates the very first admin account
	 *  (no admin account exists yet). Provided by the operator via setup_token in config.json
	 *  or the BIFROST_SETUP_TOKEN env var. Never persisted or returned by GET /api/config. */
	setup_token?: string;
}

// Global proxy type (for global proxy configuration, not per-provider)
export type GlobalProxyType = "http" | "socks5" | "tcp";

// Global proxy configuration matching Go's tables.GlobalProxyConfig
export interface GlobalProxyConfig {
	enabled: boolean;
	type: GlobalProxyType;
	url: string;
	username?: string;
	password?: string;
	ca_cert_pem?: string;
	no_proxy?: string;
	timeout?: number;
	skip_tls_verify?: boolean;
	enable_for_scim: boolean;
	enable_for_inference: boolean;
	enable_for_api: boolean;
}

// Default GlobalProxyConfig
export const DefaultGlobalProxyConfig: GlobalProxyConfig = {
	enabled: false,
	type: "http",
	url: "",
	username: "",
	password: "",
	no_proxy: "",
	timeout: 30,
	skip_tls_verify: false,
	enable_for_scim: false,
	enable_for_inference: false,
	enable_for_api: false,
};

// Global header filter configuration matching Go's tables.GlobalHeaderFilterConfig
// Controls which headers with the x-bf-eh-* prefix are forwarded to LLM providers
export interface GlobalHeaderFilterConfig {
	allowlist?: string[]; // If non-empty, only these headers are allowed
	denylist?: string[]; // Headers to always block
}

// Default GlobalHeaderFilterConfig
export const DefaultGlobalHeaderFilterConfig: GlobalHeaderFilterConfig = {
	allowlist: [],
	denylist: [],
};

// Restart required configuration
export interface RestartRequiredConfig {
	required: boolean;
	reason?: string;
}

// celer-route Config
export type PluginSpanFilterMode = "include" | "exclude";

export interface PluginSpanFilter {
	mode: PluginSpanFilterMode;
	plugins: string[];
}

/** Read-only storage encryption posture derived by the server from runtime state. */
export interface StorageEncryptionStatus {
	enabled: boolean;
	plaintext_storage_allowed: boolean;
	/** Nullable: null/undefined when encryption state is uninitialized (no key configured). */
	custom_salt_configured?: boolean | null;
	/** Best-effort plaintext row count; omitted when counting is unavailable. */
	plaintext_row_count?: number;
	/** Best-effort per-table breakdown (only non-zero tables); omitted when counting is unavailable. */
	plaintext_rows_by_table?: Record<string, number>;
}

export interface AdminAccess {
	role: string;
	permissions: string[];
	legacy_admin: boolean;
	auth_bypassed: boolean;
	username: string;
	user_id: string;
	display_name?: string;
	totp_enabled: boolean;
	totp_available: boolean;
}

export interface BifrostConfig {
	client_config: CoreConfig;
	framework_config: FrameworkConfig;
	auth_config?: AuthConfig;
	storage_encryption?: StorageEncryptionStatus;
	admin_access?: AdminAccess;
	/** Present only while no admin account exists yet. True when the operator
	 *  configured a bootstrap setup_token (config.json / BIFROST_SETUP_TOKEN) that
	 *  the first PUT /api/config must include; false means the HTTP path cannot
	 *  create the first admin and the operator should use the celer-route-admin
	 *  CLI instead. */
	setup_token_configured?: boolean;
	proxy_config?: GlobalProxyConfig;
	restart_required?: RestartRequiredConfig;
	is_db_connected: boolean;
	is_cache_connected: boolean;
	is_logs_connected: boolean;
	is_object_storage_connected?: boolean;
	is_git_available: boolean;
	auth_token?: string;
	metadata?: Record<string, unknown>;
	env_label?: string;
	/** Effective application log level (persisted client_config override applied over the boot-time LOG_LEVEL / -log-level default). */
	runtime_log_level?: string;
	/** Effective application log output style (persisted client_config override applied over the boot-time -log-style default). */
	runtime_log_output_style?: string;
}

export interface CompatConfig {
	convert_text_to_chat: boolean;
	convert_chat_to_responses: boolean;
	should_drop_params: boolean;
	should_convert_params: boolean;
}

// Core celer-route configuration types
export interface CoreConfig {
	drop_excess_requests: boolean;
	initial_pool_size: number;
	prometheus_labels: string[];
	enable_logging: boolean;
	disable_content_logging: boolean;
	retain_content_in_object_storage: boolean;
	allow_per_request_content_storage_override: boolean;
	allow_per_request_raw_override: boolean;
	allow_direct_keys: boolean;
	disable_db_pings_in_health: boolean;
	dump_errors_in_console_logs: boolean;
	/** Application console log level (debug/info/warn/error). Empty = follow boot args (LOG_LEVEL / -log-level). Applied live, no restart. */
	log_level?: "" | "debug" | "info" | "warn" | "error";
	/** Application console log output format (json/pretty). Empty = follow boot args (-log-style). Applied live, no restart. */
	log_output_style?: "" | "json" | "pretty";
	log_retention_days: number;
	payload_retention_days: number;
	enforce_auth_on_inference: boolean;
	dual_credential_conflict_behavior?: "error" | "prefer_vk" | "prefer_idp";
	allowed_origins: string[];
	allowed_headers: string[];
	max_request_body_size_mb: number;
	compat: CompatConfig;
	mcp_agent_depth: number;
	mcp_tool_execution_timeout: number;
	mcp_code_mode_binding_level?: string;
	mcp_tool_sync_interval: number;
	mcp_disable_auto_tool_inject: boolean;
	mcp_enable_temp_token_auth: boolean;
	async_job_result_ttl: number;
	required_headers: string[];
	logging_headers: string[];
	whitelisted_routes: string[];
	hide_deleted_virtual_keys_in_filters: boolean;
	routing_chain_max_depth: number;
	header_filter_config?: GlobalHeaderFilterConfig;
	mcp_external_client_url?: SecretVar;
	celer_route_base_url?: SecretVar;
	mcp_server_auth_mode?: "headers" | "both" | "oauth";
	oauth2_server_config?: {
		issuer_url?: SecretVar;
		auth_code_ttl?: number;
		access_token_ttl?: number;
		disable_vk_identity?: boolean;
	};
}

export const DefaultCoreConfig: CoreConfig = {
	drop_excess_requests: false,
	initial_pool_size: 1000,
	prometheus_labels: [],
	enable_logging: true,
	disable_content_logging: false,
	retain_content_in_object_storage: false,
	allow_per_request_content_storage_override: false,
	allow_per_request_raw_override: false,
	allow_direct_keys: false,
	disable_db_pings_in_health: false,
	dump_errors_in_console_logs: false,
	log_level: "",
	log_output_style: "",
	log_retention_days: 365,
	payload_retention_days: 0,
	enforce_auth_on_inference: false,
	dual_credential_conflict_behavior: "prefer_idp",
	allowed_origins: [],
	max_request_body_size_mb: 100,
	compat: { convert_text_to_chat: false, convert_chat_to_responses: false, should_drop_params: false, should_convert_params: false },
	mcp_agent_depth: 10,
	mcp_tool_execution_timeout: 30,
	mcp_code_mode_binding_level: "server",
	mcp_tool_sync_interval: 10,
	mcp_disable_auto_tool_inject: false,
	mcp_enable_temp_token_auth: false,
	async_job_result_ttl: 3600,
	allowed_headers: [],
	required_headers: [],
	logging_headers: [],
	whitelisted_routes: [],
	hide_deleted_virtual_keys_in_filters: false,
	routing_chain_max_depth: 10,
};

// Semantic cache configuration types
interface BaseCacheConfig {
	ttl: number;
	threshold: number;
	conversation_history_threshold?: number;
	exclude_system_prompt?: boolean;
	cache_by_model: boolean;
	cache_by_provider: boolean;
	vector_store_namespace?: string;
	default_cache_key?: string;
	created_at?: string;
	updated_at?: string;
}

export interface DirectCacheConfig extends BaseCacheConfig {
	dimension: 1;
	provider?: undefined;
	embedding_model?: undefined;
}

export interface ProviderBackedCacheConfig extends BaseCacheConfig {
	provider: ModelProviderName;
	embedding_model: string;
	dimension: number;
}

export type CacheConfig = DirectCacheConfig | ProviderBackedCacheConfig;

export interface EditorCacheConfig extends BaseCacheConfig {
	provider?: ModelProviderName;
	embedding_model?: string;
	dimension?: number;
}

// Maxim configuration types
export interface MaximConfig {
	api_key: string;
	log_repo_id: string;
}

// Form-specific custom provider config that allows any string for base_provider_type
export interface FormCustomProviderConfig extends Omit<CustomProviderConfig, "base_provider_type"> {
	base_provider_type: string;
}

// Form-specific provider type that allows any string for name
export interface FormModelProvider extends Omit<ModelProvider, "name" | "custom_provider_config"> {
	name: string;
	custom_provider_config?: FormCustomProviderConfig;
}

// Utility types for form handling
export interface ProviderFormData {
	provider: FormModelProvider;
	keys: ModelProviderKey[];
	network_config?: {
		baseURL?: string;
		defaultRequestTimeoutInSeconds: number;
		maxRetries: number;
	};
	concurrency_and_buffer_size?: {
		concurrency: number;
		bufferSize: number;
	};
	custom_provider_config?: FormCustomProviderConfig;
}

// Status types
export type ProviderStatus = "active" | "error" | "deleted";