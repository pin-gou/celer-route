// Plugins types that match the Go backend structures

import type { CooldownCapacityConfig, CooldownEscalationConfig, CooldownHealthConfig, CooldownLearningConfig } from "@/lib/types/config";
import { z } from "zod";

export const SEMANTIC_CACHE_PLUGIN = "semantic_cache";
export const MAXIM_PLUGIN = "maxim";

export type PluginType = "llm" | "mcp" | "http";

export interface PluginStatus {
	name: string;
	status: string;
	logs: string[];
	types: PluginType[];
}

export interface Plugin {
	name: string;
	actualName?: string;
	enabled: boolean;
	config: any;
	isCustom: boolean;
	path?: string;
	status?: PluginStatus;
	placement?: string;
	order?: number;
}

export interface PluginsResponse {
	plugins: Plugin[];
	count: number;
}

export interface CreatePluginRequest {
	name: string;
	path: string;
	enabled: boolean;
	config: any;
	placement?: string;
	order?: number;
}

export interface UpdatePluginRequest {
	enabled: boolean;
	path?: string;
	config?: any;
	placement?: string;
	order?: number;
}

// ---------------------------------------------------------------------------
// RTK (built-in plugin) — form schema
// ---------------------------------------------------------------------------

export const RTK_PLUGIN = "rtk";

// zod schema for the RTK plugin's dedicated config form.
// Mirrors plugins/rtk/config.go's Config struct fields.
export const rtkConfigSchema = z.object({
	// Enabled enables or disables the RTK compression plugin.
	enabled: z.boolean().optional(),

	// Intensity controls the compression aggressiveness.
	intensity: z.enum(["minimal", "standard", "aggressive"]).optional(),

	// MaxLinesPerResult is the maximum number of lines to keep per tool result.
	max_lines_per_result: z.number().int().min(0).optional(),

	// MaxCharsPerResult is the maximum number of characters to keep per tool result.
	max_chars_per_result: z.number().int().min(0).optional(),

	// DedupThreshold is the number of consecutive identical lines before deduplication.
	dedup_threshold: z.number().int().min(0).optional(),

	// EnableGrouping enables fuzzy grouping of near-equivalent consecutive lines.
	enable_grouping: z.boolean().optional(),

	// GroupingThreshold is the minimum run length of near-equivalent lines before grouping.
	grouping_threshold: z.number().int().min(0).optional(),

	// EnabledFilters whitelists filter IDs to load.
	enabled_filters: z.array(z.string()).optional(),

	// DisabledFilters blacklists filter IDs from loading.
	disabled_filters: z.array(z.string()).optional(),

	// RawOutputRetention controls when raw tool outputs are persisted to disk.
	raw_output_retention: z.enum(["never", "failures", "always", "all"]).optional(),

	// RawOutputMaxBytes caps the persisted raw output size.
	raw_output_max_bytes: z.number().int().min(0).optional(),

	// RawOutputDir overrides the on-disk root for raw-output persistence.
	// Empty string = use <appDir>/rtk/raw-output/ (server-side default).
	raw_output_dir: z.string().optional(),

	// RawOutputTTLHours controls how long raw-output files live on disk before
	// the janitor reaps them. 0 disables the janitor. Default 24, range [0, 168].
	raw_output_ttl_hours: z.number().int().min(0).max(168).optional(),

	// Pipeline defines the ordered list of compression engines to run. The UI
	// no longer exposes this as an editor — PipelineSection in rtkFragment
	// surfaces two fixed-order checkboxes (RTK + Caveman) and ConfigForm
	// derives the array on submit. The wire shape is preserved so persisted
	// configs and server-side defaults stay compatible.
	pipeline: z
		.array(
			z.object({
				id: z.string(),
				config: z.unknown().optional(),
			}),
		)
		.default([{ id: "rtk" }]),

	// MinTokensToCompress is the minimum estimated request token count required to trigger compression.
	min_tokens_to_compress: z.number().int().min(0).default(0),

	// SkipReadFileTools is a tool-name whitelist whose results bypass the RTK
	// pipeline entirely when the call's arguments carry a path-like key
	// (file_path / filePath / filepath / path / target_path / offset_path / file).
	// Default list targets Read/Glob/Grep/list_dir/find_files family.
	skip_read_file_tools: z.array(z.string()).optional(),

	// ShellToolsOnly limits RTK compression to command-line / shell tool
	// outputs only (bash, sh, exec, run, terminal, ...). When true, every
	// non-shell tool output bypasses the pipeline verbatim — a strictly
	// broader skip than skip_read_file_tools, which is ignored while this
	// is on. The UI surfaces this by hiding the skip_read_file_tools
	// field when the switch is on (the field is preserved on the wire so
	// toggling the shell switch off restores the prior configuration).
	// Default true — operators explicitly opt back in to compress
	// non-shell tool outputs by toggling this off.
	shell_tools_only: z.boolean().default(true),

	// EnableRenderers enables semantic renderers (opt-in, default true on fresh install).
	// When true, structured outputs (git diff, test suites, terraform plan,
	// JSON tables) are rewritten to a more compact form after line filtering.
	// Renderers are fail-open — a panic or no-op leaves the original text unchanged.
	enable_renderers: z.boolean().default(true),

	// DisabledRenderers is an optional blacklist of detection types whose
	// renderers should be skipped. Empty (default) enables every registered
	// renderer when enable_renderers is true.
	disabled_renderers: z.array(z.string()).optional(),

	// Caveman — the prose-compression engine. Opt-in (enabled defaults to
	// false); when enabled it compresses user-role message text via
	// rule-based transformations and participates in the pipeline as the
	// "caveman" engine.
	caveman: z
		.object({
			enabled: z.boolean().optional(),
			intensity: z.enum(["lite", "full", "ultra"]).optional(),
			min_message_length: z.number().int().min(0).optional(),
			skip_rules: z.array(z.string()).optional(),
			preserve_patterns: z.array(z.string()).optional(),
		})
		.optional(),
});

export type RTKConfig = z.infer<typeof rtkConfigSchema>;

// DefaultSkipReadFileTools mirrors `DefaultSkipReadFileTools` in
// `plugins/rtk/skipreadfile.go` (case-insensitive match covers both
// PascalCase Claude Code names and snake_case OpenCode / generic MCP
// server names). Mirror is required because the JSON schema only
// describes the field; the gateway applies these defaults server-side
// when the field is unset (`plugins/rtk/config.go` applyConfigDefaults).
// An explicit `[]` from the operator disables the skip list; treat
// `undefined` from the wire as "unset" and pre-fill with these names so
// the UI surfaces what the gateway will actually run.
export const DEFAULT_SKIP_READ_FILE_TOOLS = [
	"read_file",
	"Read",
	"Glob",
	"Grep",
	"get_file_info",
	"list_dir",
	"find_files",
	"read_file_range",
	"ReadFile",
	"ReadRange",
	"GetFileInfo",
	"ListDir",
	"FindFiles",
	"search_files",
	"read_pdf",
	"ReadPdf",
] as const satisfies readonly string[];

// ---------------------------------------------------------------------------
// Governance (built-in plugin) — form schema
// ---------------------------------------------------------------------------

export const OTEL_PLUGIN = "otel";

// ---------------------------------------------------------------------------
// Provider cooldown (built-in plugin) — form schema + monitoring types
// ---------------------------------------------------------------------------

export const PROVIDER_COOLDOWN_PLUGIN = "provider-cooldown";

// zod schema for the provider-cooldown plugin's dedicated config form.
// Mirrors config.schema.json's allOf/if/then rules for name=provider-cooldown:
//   - default_ttl_seconds: integer >= 1 && <= 86400 (1 day)
//   - ttl_overrides:       Record<provider, number >= 1>
//   - quota_patterns:      array of non-empty strings, at least 1
export const providerCooldownConfigSchema = z.object({
	default_ttl_seconds: z.number().int().min(1).max(86400),
	ttl_overrides: z.record(z.string(), z.number().int().min(1)),
	quota_patterns: z.array(z.string().min(1)).min(1),
});

export type ProviderCooldownConfig = z.infer<typeof providerCooldownConfigSchema>;

// ---------------------------------------------------------------------------
// Logging (built-in plugin) — form schema
// ---------------------------------------------------------------------------

export const LOGGING_PLUGIN = "logging";

// zod schema for the logging plugin's dedicated config form.
// Mirrors plugins/logging/main.go's Config struct fields.
// All 4 fields are optional — the backend applies defaults for absent fields.
export const loggingConfigSchema = z.object({
	disable_content_logging: z.boolean().optional(),
	retain_content_in_object_storage: z.boolean().optional(),
	allow_per_request_content_storage_override: z.boolean().optional(),
	logging_headers: z.array(z.string()).optional(),
});

export type LoggingConfig = z.infer<typeof loggingConfigSchema>;

// ---------------------------------------------------------------------------
// Semantic Cache (built-in plugin) — form schema
// ---------------------------------------------------------------------------

// zod schema for the semantic_cache plugin's dedicated config form.
// Mirrors plugins/semanticcache/main.go's Config struct fields.
// Uses .refine() for allOf conditional validation:
//   - when provider is set, embedding_model is required and dimension >= 2
//   - dimension is always >= 1
export const semanticCacheConfigSchema = z
	.object({
		provider: z.string().optional(),
		embedding_model: z.string().optional(),
		dimension: z.number().int().min(1).optional(),
		ttl: z.union([z.string(), z.number()]).optional(),
		threshold: z.number().min(0).max(1).optional(),
		vector_store_namespace: z.string().optional(),
		default_cache_key: z.string().optional(),
		conversation_history_threshold: z.number().int().min(0).optional(),
		cache_by_model: z.boolean().default(true),
		cache_by_provider: z.boolean().default(true),
		exclude_system_prompt: z.boolean().default(false),
	})
	.refine(
		(data) => {
			if (!data.provider || data.provider.length === 0) return true;
			// When provider is set, embedding_model must be non-empty
			if (!data.embedding_model || data.embedding_model.length === 0) return false;
			// When provider is set, dimension must be >= 2
			if (data.dimension !== undefined && data.dimension < 2) return false;
			return true;
		},
		{ message: "When provider is set, embedding_model is required and dimension must be >= 2" },
	);

export type SemanticCacheConfig = z.infer<typeof semanticCacheConfigSchema>;

// ---------------------------------------------------------------------------
// Mocker (built-in plugin) — form schema
// ---------------------------------------------------------------------------

export const MOCKER_PLUGIN = "mocker";

// Zod schema for the mocker plugin's config.
// Uses a JSON editor in the UI, so the schema validates the parsed JSON.
export const globalLatencySchema = z.object({
	min: z.string(),
	max: z.string(),
	type: z.enum(["fixed", "uniform"]).optional(),
});

export type GlobalLatency = z.infer<typeof globalLatencySchema>;

export const mockerRuleSchema = z.object({
	name: z.string().optional(),
	conditions: z.record(z.string(), z.unknown()).optional(),
	responses: z
		.array(
			z.object({
				status_code: z.number().int().min(100).max(599).optional(),
				body: z.unknown().optional(),
				headers: z.record(z.string(), z.string()).optional(),
			}),
		)
		.optional(),
	priority: z.number().int().min(-1000).max(1000).optional(),
	probability: z.number().min(0).max(1).optional(),
});

export type MockerRule = z.infer<typeof mockerRuleSchema>;

export const mockerConfigSchema = z.object({
	enabled: z.boolean().optional(),
	global_latency: globalLatencySchema.optional(),
	rules: z.array(mockerRuleSchema).optional(),
	default_behavior: z.enum(["passthrough", "error", "success"]).optional(),
});

export type MockerConfig = z.infer<typeof mockerConfigSchema>;

// ---------------------------------------------------------------------------
// Plugin fragment i18n label mapping
// ---------------------------------------------------------------------------

export const PROMPTS_PLUGIN = "prompts";
export const MODELCATALOGRESOLVER_PLUGIN = "modelcatalogresolver";
export const JSONPARSER_PLUGIN = "jsonparser";

// Maps plugin name → i18n key for the display name in fragment headers.
export const pluginFragmentLabels: Record<string, string> = {
	logging: "pluginNames.logging",
	semantic_cache: "pluginNames.semanticCache",
	mocker: "pluginNames.mocker",
	compat: "pluginNames.compat",
	prompts: "pluginNames.prompts",
	modelcatalogresolver: "pluginNames.modelcatalogresolver",
	jsonparser: "pluginNames.jsonparser",
};

// One entry in the cooldown state list surfaced by GET
// /api/plugins/provider-cooldown/state.
//
// `reason` carries the CooldownKind that triggered the mark: either
// `"rate_limit"` or `"quota"`. Unclassified legacy marks leave it
// empty — UI should fall back to a generic "冷却中" label.
export interface CooldownStateEntry {
	provider: string;
	keyId: string;
	keyName?: string;
	model?: string;
	expireAt: string;
	/**
	 * Remaining cooldown in NANOSECONDS (Go serializes `time.Duration` as an
	 * integer). Absent on older servers; `expireAt` is the fallback then.
	 */
	remaining?: number;
	reason: string;
}

// Per-kind counter pair used inside CooldownStats.byKind and
// CooldownStats.perProvider[<provider>]. Both fields are lifetime
// monotonic counters.
export interface KindCounters {
	markCount: number;
	suppressedCount: number;
}

// Per-provider breakdown of CooldownStats. Only providers that have
// experienced at least one classified mark/suppressed event appear;
// providers with no classified traffic are omitted (not "all zeros").
export interface ProviderKindCounters {
	rate_limit: KindCounters;
	quota: KindCounters;
}

// Rollup of CooldownStats broken down by CooldownKind. The two kinds
// are independent — a workload hitting rate_limit will not appear under
// quota, and vice versa.
export interface ByKindCounters {
	rate_limit: KindCounters;
	quota: KindCounters;
}

// Per-(provider, key) observability rollup surfaced under
// CooldownStats.perKey. Rows are keyed by "<provider>::<keyID>"; a keyless
// provider (whose sentinel key has no ID) collapses to "<provider>::".
//
// markCount / suppressedCount / successCount are lifetime monotonic
// counters. Unlike the byKind / perProvider breakdowns, suppressedCount here
// also covers unclassified (legacy quota_patterns) suppressions, so it sums
// to the aggregate suppressedCount. lastMarkAt / lastSuccessAt are absent
// until the event happens. cooldownRemaining is the remaining time (ns) on
// the key's longest still-active cooldown, derived from the same snapshot
// the GET /state endpoint serves; absent when the key is not cooling down.
export interface PerKeyStats {
	markCount: number;
	suppressedCount: number;
	successCount: number;
	lastMarkAt?: string;
	lastSuccessAt?: string;
	cooldownRemaining?: number;
}

// Lifetime counters + point-in-time active count surfaced by GET
// /api/plugins/provider-cooldown/stats.
//
// The legacy fields (markCount / suppressedCount / activeCount) cover
// ALL marks including unclassified ones; byKind / perProvider split
// the SAME counters by CooldownKind (and by provider). Sum of byKind
// {rate_limit, quota} ≤ markCount when some marks were unclassified.
//
// perProviderScopeKey / perProviderScopeModel further split perProvider
// by mark scope, so a provider with mixed-scope rules no longer needs
// to explain "为什么总 304 但按模型细分只有 300" — the missing 4 sits in
// perProviderScopeKey. For every provider the two sub-buckets sum to
// perProvider (modulo unclassified legacy marks).
//
// perKey breaks the same observation down per (provider, key) so an
// operator can tell which credential is absorbing the cooldowns.
export interface CooldownStats {
	markCount: number;
	suppressedCount: number;
	activeCount: number;
	byKind?: ByKindCounters;
	perProvider?: Record<string, ProviderKindCounters>;
	perProviderModel?: Record<string, Record<string, ProviderKindCounters>>;
	perProviderScopeKey?: Record<string, ProviderKindCounters>;
	perProviderScopeModel?: Record<string, ProviderKindCounters>;
	perKey?: Record<string, PerKeyStats>;
	/** The capacity gate's own lifetime counters (see CapacityCounters). */
	capacity?: CapacityCounters;
}

export interface CooldownStateResponse {
	state: CooldownStateEntry[];
}

export interface CooldownStatsResponse {
	stats: CooldownStats;
}

/**
 * The capacity gate's lifetime counters, surfaced under `stats.capacity`.
 *
 * These are NOT the cooldown counters: `markCount` here means "the gate
 * refused this request before it was sent", whereas `CooldownStats.markCount`
 * means "a key was cooled down after an upstream 429". They are deliberately
 * separate because the two halves of self-healing answer different questions.
 *
 * `tokenMarkCount` / `requestMarkCount` split the refusals by the budget that
 * tripped; a request whose both budgets were over counts in BOTH, so the two
 * can sum to more than `markCount`. `allowedCount` is the number of gate
 * evaluations that let the request through — the denominator that makes
 * `markCount` readable.
 */
export interface CapacityCounters {
	markCount: number;
	tokenMarkCount: number;
	requestMarkCount: number;
	allowedCount: number;
	/** Only providers with at least one gate evaluation appear. */
	perProvider: Record<string, CapacityProviderCounters>;
}

/** One provider's slice of {@link CapacityCounters}. */
export interface CapacityProviderCounters {
	markCount: number;
	tokenMarkCount: number;
	requestMarkCount: number;
	allowedCount: number;
}

export interface UnfreezeCooldownResponse {
	message: string;
	provider: string;
	keyId: string;
	model?: string;
}

// Where a capacity entry's limits come from: the plugin-level default or the
// provider's own cooldown_policy.capacity override.
export type CapacityUsageSource = "default" | "provider";

// Which configuration layer produced the thresholds this row is compared
// against. The gate resolves most-specific-first:
//   base      → the provider-level token_limit / request_limit
//   key       → capacity.key_limits[key].{token,request}_limit
//   key_model → capacity.key_limits[key].models[model].{token,request}_limit
export type CapacityLimitSource = "base" | "key" | "key_model";

// One live accounting row surfaced by GET
// /api/plugins/provider-cooldown/capacity-usage. `threshold_*` is the
// effective gate threshold (limit * headroom), so used/threshold is what the
// UI should render as the consumed fraction. retry_after_seconds > 0 means the
// gate is currently engaged for this row. `keyId` is set only under the
// `scope: "key"` granularity, where every credential keeps its own window;
// apart from `provider` every scope also keeps the model.
export interface CapacityUsageEntry {
	provider: string;
	model: string;
	keyId?: string;
	/** Credential display name when the gate has resolved it (scope "key"). */
	keyName?: string;
	scope: "provider" | "provider_model" | "key";
	windowSeconds: number;
	usedTokens: number;
	usedRequests: number;
	tokenLimit: number;
	requestLimit: number;
	headroom: number;
	thresholdTokens: number;
	thresholdRequests: number;
	/** Which override layer supplied the thresholds above. */
	limitSource?: CapacityLimitSource;
	retryAfterSeconds: number;
	source: CapacityUsageSource;
}

export interface CapacityUsageResponse {
	plugin: string;
	count: number;
	entries: CapacityUsageEntry[];
}

export type LearnedLimitConfidence = "insufficient" | "low" | "medium" | "high";

/**
 * The learning level an estimate was measured at.
 *
 * - `provider_model`: the aggregate budget of every credential serving one
 *   model. This is what a `provider_model` (or `provider`) capacity gate
 *   enforces.
 * - `key_model`: one credential's own budget. This is what a `key`-scoped gate
 *   enforces.
 *
 * The two must never be mixed: an aggregate number adopted into a key-scoped
 * gate multiplies the budget by the number of keys.
 */
export type LearnedLimitScope = "provider_model" | "key_model";

// One estimate surfaced by GET /api/plugins/provider-cooldown/learned-limits.
// `estimatedTokenLimit` is null when the token sample count has not reached
// min_samples yet (confidence "insufficient"); `estimatedRequestLimit` behaves
// the same way for the request budget, which is learned from RPM rejections.
export interface LearnedLimitEntry {
	provider: string;
	model: string;
	/** Older servers omit it; treat a missing value as `provider_model`. */
	scope: LearnedLimitScope;
	/** Credential display name for a `key_model` entry; empty otherwise. */
	keyName: string | null;
	sampleCount: number;
	keyCount: number;
	estimatedTokenLimit: number | null;
	windowSeconds: number;
	lowerBound: number | null;
	upperBound: number | null;
	confidence: LearnedLimitConfidence;
	/** How many RPM rejections back the request estimate. */
	requestSampleCount: number;
	estimatedRequestLimit: number | null;
	requestLowerBound: number | null;
	requestUpperBound: number | null;
	requestConfidence: LearnedLimitConfidence;
	/** Dominant limiter dimension among the samples behind the token estimate. */
	limiterDimension?: "rpm" | "tpm" | "unknown" | null;
	/** Retained sample count per limiter dimension (`rpm` / `tpm` / `unknown`). */
	dimensionSampleCounts?: Record<string, number> | null;
	firstSeen: string;
	lastSeen: string;
}

export interface LearnedLimitsResponse {
	plugin: string;
	count: number;
	windowSeconds: number;
	limits: LearnedLimitEntry[];
}

// The provider-cooldown plugin config's optional capability sections, as read
// back from Plugin.config. Absent sections mean "not configured at plugin
// level", so the frontend constants apply.
//
// `capacity` is only read now: it is the deprecated fleet-wide default still
// honoured for providers without their own `cooldown_policy.capacity`. The
// plugin page no longer edits it — see providerCooldownPluginConfigFormSchema.
export interface ProviderCooldownCapabilityDefaults {
	escalation?: CooldownEscalationConfig;
	capacity?: CooldownCapacityConfig;
	learning?: CooldownLearningConfig;
	health?: CooldownHealthConfig;
}

// Process-lifetime compression counters surfaced by GET
// /api/context/rtk/stats. Token savings and compression ratio are derived
// server-side so the UI never has to guard against divide-by-zero on a
// freshly-started instance.
//
// engineBreakdown carries the per-engine lifetime view when at least one
// pipeline engine has executed; omitted when empty so the UI can detect
// "no engine activity yet" without inspecting the array length. The
// entries are sorted server-side by engine id for stable rendering.
export interface RtkStats {
	invocations: number;
	compressedCount: number;
	originalTokens: number;
	compressedTokens: number;
	tokensSaved: number;
	compressionRatio: number;
	engineBreakdown?: RtkEngineStat[];
}

// RtkEngineStat mirrors Go plugins/rtk/metrics.go EngineEngineStat. The
// lifetime compression ratio is derived server-side so a freshly registered
// engine never surfaces NaN/Inf on the wire.
export interface RtkEngineStat {
	id: string;
	invocations: number;
	inputBytes: number;
	outputBytes: number;
	compressedBy: number;
}

export interface RtkStatsResponse {
	stats: RtkStats;
}

// Time-bucketed histogram of compression stats, returned by
// GET /api/context/rtk/stats/histogram. Used by the dashboard RTK chart.
export interface RtkHistogramBucket {
	timestamp: number;
	invocations: number;
	compressed_count: number;
	original_tokens: number;
	compressed_tokens: number;
	tokens_saved: number;
	compression_ratio: number;
}

export interface RtkStatsHistogramResponse {
	plugin: string;
	buckets: RtkHistogramBucket[];
	bucket_size_seconds: number;
	totals: RtkHistogramBucket;
	lifetime_totals: RtkStats;
}