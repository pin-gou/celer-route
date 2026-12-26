import { baseApi } from "./baseApi";

// Reports surface — wraps transports/celer-route-http/handlers/reports_*.go.
// Covers: standard-prices (pricing-book admin), gateway-delta (loss/gain
// analysis), cost allocation (summary / trend / details / forecast /
// by-member / by-vk), cache-savings, budget projection, and idle-keys.

// ── Standard prices ─────────────────────────────────────────────────

export interface StandardPriceRow {
	id: string;
	provider: string;
	model: string;
	currency: string;
	input_cost_per_million: number;
	output_cost_per_million: number;
	cache_read_cost_per_million?: number | null;
	cost_per_request?: number | null;
	fx_rate: number;
	effective_from: string;
	created_at: string;
	updated_at: string;
}

export interface StandardPriceUpsertRequest {
	provider: string;
	model: string;
	currency?: string;
	input_cost_per_million: number;
	output_cost_per_million: number;
	cache_read_cost_per_million?: number | null;
	cost_per_request?: number | null;
	fx_rate?: number;
	effective_from?: string | null;
}

export interface StandardPriceListParams {
	provider?: string;
	model?: string;
	limit?: number;
	offset?: number;
}

export interface StandardPriceListResponse {
	rows: StandardPriceRow[];
	total: number;
	log_store_configured?: boolean;
}

export interface StandardPriceSyncItem {
	provider: string;
	model: string;
	action: "create" | "skip";
	reason?: string;
	input_cost_per_million: number;
	output_cost_per_million: number;
	cache_read_cost_per_million?: number | null;
	cost_per_request?: number | null;
}

export interface StandardPriceSyncRequest {
	multiplier?: number;
	dry_run?: boolean;
}

export interface StandardPriceSyncResponse {
	created: number;
	proposed?: number;
	skipped?: number;
	dry_run?: boolean;
	multiplier?: number;
	items?: StandardPriceSyncItem[];
	as_of: string;
}

export interface StandardPricePreviewParams {
	provider: string;
	model: string;
	input_cost_per_million: number;
	output_cost_per_million: number;
	cache_read_cost_per_million?: number;
	cost_per_request?: number;
	lookback_days?: number;
}

export interface StandardPricePreviewImpact {
	logs_affected: number;
	requests: number;
	prompt_tokens: number;
	completion_tokens: number;
	cached_read_tokens: number;
	current_cost: number;
	proposed_cost: number;
	delta: number;
	computed: boolean;
}

export interface StandardPricePreviewResponse {
	provider: string;
	model: string;
	currency: string;
	proposed: { input: number; output: number };
	active_row?: StandardPriceRow | null;
	window: { start: string; end: string };
	impact: StandardPricePreviewImpact;
	preview_note?: string;
}

// ── Team pricing profiles ──────────────────────────────────────────

export type TeamPricingMode = "standard" | "actual";

export interface TeamPricingProfile {
	id?: string;
	team_id: string;
	mode: TeamPricingMode;
	margin_multiplier: number;
	created_at?: string;
	updated_at?: string;
}

export interface TeamPricingProfileListResponse {
	rows: TeamPricingProfile[];
}

export interface TeamPricingProfileUpsertRequest {
	mode: TeamPricingMode;
	margin_multiplier: number;
}

// ── Gateway delta ──────────────────────────────────────────────────

export interface GatewayDeltaRow {
	id: string;
	name?: string;
	provider?: string;
	model?: string;
	requests: number;
	tokens: number;
	cost_actual: number;
	cost_standard: number;
	delta: number;
	share_pct?: number;
	has_standard_price: boolean;
}

export interface GatewayDeltaCoverage {
	models_priced: number;
	models_total: number;
	priced_actual_cost: number;
	actual_cost_coverage_pct: number;
	unpriced_actual_cost: number;
}

export interface GatewayDeltaResponse {
	period: { start: string; end: string };
	currency: string;
	accuracy: string;
	total: {
		requests?: number;
		tokens?: number;
		cost_actual?: number;
		cost_standard?: number;
		delta?: number;
		share_pct?: number;
	};
	coverage: GatewayDeltaCoverage;
	providers: GatewayDeltaRow[];
	models: GatewayDeltaRow[];
	note?: string;
}

export interface GatewayDeltaParams {
	start?: string;
	end?: string;
	accuracy?: string;
	dimension?: "provider" | "model";
}

// ── Cost allocation ───────────────────────────────────────────────

export type CostPriceMode = "standard" | "actual";

export interface CostSummaryParams {
	start?: string;
	end?: string;
	dimension?: string;
	price_mode?: CostPriceMode;
	include_actual?: boolean;
}

export interface CostSummaryRow {
	id: string;
	name?: string;
	requests?: number;
	tokens?: number;
	cost?: number;
	cost_standard?: number;
	cost_billed?: number;
	cost_actual?: number;
	delta?: number;
	share_pct?: number;
}

export interface CostSummaryResponse {
	dimension: string;
	period: { start: string; end: string };
	price_mode?: CostPriceMode;
	pricing_as_of?: string;
	currency: string;
	total: {
		cost?: number;
		cost_standard?: number;
		cost_billed?: number;
		cost_actual?: number;
		delta?: number;
	};
	rows: CostSummaryRow[];
	note?: string;
}

export interface CostTrendParams {
	start?: string;
	end?: string;
	dimension?: string;
	price_mode?: CostPriceMode;
}

export interface CostTrendResponse {
	dimension: string;
	period: { start: string; end: string };
	price_mode?: CostPriceMode;
	pricing_as_of?: string;
	cost_standard?: number;
	cost_billed?: number;
	series: unknown;
	currency: string;
}

export interface CostDetailsParams {
	start?: string;
	end?: string;
	dimension?: string;
	dimension_id?: string;
	price_mode?: CostPriceMode;
	limit?: number;
	offset?: number;
}

export interface CostDetailsResponse {
	dimension: string;
	dimension_id: string;
	period: { start: string; end: string };
	price_mode?: CostPriceMode;
	pricing_as_of?: string;
	currency?: string;
	page: {
		rows: Array<Record<string, unknown>>;
		total: number;
		limit: number;
		note?: string;
	};
}

export interface CostForecastResponse {
	period: { start: string; end: string };
	observed_total: number;
	deprecated?: boolean;
	has_projection?: boolean;
	projection_endpoint?: string;
	projected_total?: number;
	risk: string;
	currency: string;
	note?: string;
}

export interface CostByMemberResponse {
	team_id: string;
	period: { start: string; end: string };
	rows: Array<{ id: string; name?: string; requests?: number; tokens?: number; cost?: number }>;
	currency: string;
	note?: string;
}

export interface CostByVKResponse {
	team_id: string;
	period: { start: string; end: string };
	rows: Array<{ id: string; name?: string; requests?: number; tokens?: number; cost?: number }>;
	currency: string;
}

// ── Cache savings ─────────────────────────────────────────────────

export interface CacheSavingsParams {
	start?: string;
	end?: string;
}

export interface CacheSavingsTracker {
	hits: number;
	misses: number;
	hit_rate: number;
	saved_input_tokens?: number;
	saved_cost?: number;
}

export interface CacheSavingsResponse {
	period: { start: string; end: string };
	currency: string;
	hits: number;
	direct_hits: number;
	semantic_hits: number;
	requests: number;
	hit_rate: number;
	saved_input_tokens: number;
	estimated_saved_cost: number;
	actual_cost: number;
	prompt_tokens: number;
	tracker?: CacheSavingsTracker | null;
	note?: string;
}

// ── Budget projection ─────────────────────────────────────────────
// GET /api/governance/budgets/{id}/projection — US17. Mirrors
// handlers/alerting.go budgetProjection + BudgetProjection: with ≥2
// hourly budget_snapshots it fits a line and reports the predicted
// exhaustion time + risk; otherwise it degrades to used/max + risk
// (has_projection=false) with a reason string.

export interface BudgetProjection {
	rate_per_hour: number;
	predicted_used_at_exhaustion: number;
	hours_to_exhaustion?: number;
	window_ends_at?: string;
	risk_level: string;
}

export interface BudgetRiskThresholds {
	high_usage_percent?: number;
	medium_usage_percent?: number;
	high_hours_to_exhaustion?: number;
	medium_hours_to_exhaustion?: number;
}

export interface BudgetProjectionResponse {
	budget_id: string;
	used_amount: number;
	max_amount: number;
	usage_percent: number;
	risk_level: string;
	sampled_at?: string;
	sample_count?: number;
	projection?: BudgetProjection;
	has_projection: boolean;
	reason?: string;
	/** Stable localizable reason code (no_snapshots / no_window_snapshots / insufficient_samples / non_positive_rate). */
	reason_code?: string;
	/** Risk classification thresholds advertised by the projection endpoint. */
	risk_thresholds?: BudgetRiskThresholds;
}

// ── Idle keys ─────────────────────────────────────────────────────

export interface IdleKeysParams {
	idle_days?: number;
	limit?: number;
	offset?: number;
	search?: string;
	only_active?: boolean;
}

export interface IdleKeyRow {
	id: string;
	name: string;
	description?: string;
	is_active: boolean;
	team_id?: string | null;
	team_name?: string | null;
	user_id?: string | null;
	user_name?: string | null;
	customer_id?: string | null;
	last_used_at?: string | null;
	created_at: string;
	updated_at: string;
}

export interface IdleKeysResponse {
	period: { now: string; threshold: string };
	threshold: string;
	total: number;
	rows: IdleKeyRow[];
	limit: number;
	offset: number;
	search?: string;
	only_active?: boolean;
}

// ── Reconciliation ────────────────────────────────────────────────
// Wraps transports/celer-route-http/handlers/reports_reconciliation.go.
// A batch pairs the gateway's Σactual (cost side) with the provider's
// Σactual (usage API / uploaded invoice / manual entry). Applying a batch
// only ever scales the actual-side datasheet; standard_prices is untouched.

export type ReconciliationSource = "usage_api" | "invoice_upload" | "manual";
export type ReconciliationStatus = "pending" | "matched" | "applied" | "error" | "unsupported";

export interface ReconciliationBatch {
	id: string;
	provider: string;
	period_start: string;
	period_end: string;
	source: ReconciliationSource;
	gateway_cost: number;
	provider_cost: number;
	delta: number;
	status: ReconciliationStatus;
	notes?: string | null;
	created_at: string;
	updated_at: string;
}

export interface ReconciliationItem {
	id: number;
	reconciliation_id: string;
	model: string;
	gateway_requests: number;
	gateway_tokens: number;
	gateway_cost: number;
	provider_requests: number;
	provider_tokens: number;
	provider_cost: number;
	token_delta_pct?: number | null;
	price_delta_pct?: number | null;
	created_at: string;
	updated_at: string;
}

export interface ReconciliationListParams {
	provider?: string;
	status?: string;
	source?: string;
	period_start?: string;
	period_end?: string;
	limit?: number;
	offset?: number;
}

export interface ReconciliationListResponse {
	reconciliations: ReconciliationBatch[];
	total: number;
	limit: number;
	offset: number;
	currency: string;
}

export interface ReconciliationUsageAPIClientStatus {
	provider: string;
	enabled: boolean;
	configured: boolean;
	status: "disabled" | "not_configured" | "enabled" | string;
	credential_source?: string;
	custom_base_url?: boolean;
	detail?: string;
}

export interface ReconciliationScheduleProviderResult {
	provider: string;
	status: string;
	reconciliation_id?: string;
	skipped?: boolean;
	error_summary?: string;
}

export interface ReconciliationScheduleRunSummary {
	period_start: string;
	period_end: string;
	started_at: string;
	completed_at: string;
	status: string;
	succeeded: number;
	failed: number;
	skipped: number;
	results?: ReconciliationScheduleProviderResult[];
	partial_success?: boolean;
}

export interface ReconciliationScheduleStatus {
	enabled: boolean;
	period: string;
	interval_seconds: number;
	default_disabled?: boolean;
	last_run?: ReconciliationScheduleRunSummary;
}

export interface ReconciliationCapabilities {
	usage_api_available: boolean;
	usage_api_providers: string[];
	configured_usage_api_providers?: string[];
	usage_api_clients?: ReconciliationUsageAPIClientStatus[];
	usage_api_global_enabled?: boolean;
	usage_api_config_source?: string;
	usage_api_config_editable?: boolean;
	usage_api_default_disabled?: boolean;
	schedule?: ReconciliationScheduleStatus;
	invoice_upload_supported: boolean;
	manual_supported: boolean;
	recommended_source: string;
	recommended_sources: string[];
	currency: string;
	note?: string;
}

export interface ReconciliationDetailResponse {
	reconciliation: ReconciliationBatch;
	items: ReconciliationItem[];
	currency: string;
}

export interface ReconciliationInvoiceUploadRequest {
	provider: string;
	period?: string;
	file: File;
}

export interface ReconciliationManualItemRequest {
	model: string;
	provider_requests?: number;
	provider_tokens?: number;
	provider_cost: number;
}

export interface ReconciliationManualRequest {
	provider: string;
	period?: string;
	period_start?: string;
	period_end?: string;
	items: ReconciliationManualItemRequest[];
}

export interface ReconciliationRunRequest {
	provider: string;
	period?: string;
	period_start?: string;
	period_end?: string;
}

export interface ReconciliationProviderBatchResponse {
	reconciliation: ReconciliationBatch;
	reconciliation_id: string;
	reused: boolean;
	items: ReconciliationItem[];
	matched_models: number;
	rows: number;
	source?: string;
	currency: string;
}

export interface ReconciliationRunResponse {
	id: string;
	provider: string;
	period: { start: string; end: string };
	status: string;
	source: string;
	result?: Record<string, unknown>;
	currency: string;
	reconciliation?: ReconciliationBatch | null;
	usage_api_configured?: boolean;
	requires_invoice_upload?: boolean;
	reused?: boolean;
	skipped?: boolean;
	error_summary?: string;
	message?: string;
}

export interface DatasheetCorrection {
	provider: string;
	model: string;
	mode: string;
	input_cost_per_token_before: number;
	input_cost_per_token_after: number;
	output_cost_per_token_before: number;
	output_cost_per_token_after: number;
	gateway_cost: number;
	provider_cost: number;
	price_delta_pct: number;
}

export interface ReconciliationPreviewResponse {
	reconciliation_id: string;
	dry_run: boolean;
	can_apply: boolean;
	blocked_reason?: string;
	correction_ratio: number;
	datasheet_changes: DatasheetCorrection[];
	logs_affected: number;
	note?: string;
}

export interface ReconciliationApplyResponse {
	reconciliation: ReconciliationBatch;
	datasheet_rows_written: number;
	changed_rows: DatasheetCorrection[];
	logs_affected_estimate: number;
	requires_cost_recalc: boolean;
	pricing_cache_reloaded: boolean;
	pricing_cache_reload_error?: string;
	sync_overwrite_protected: boolean;
	standard_prices_modified: boolean;
	note?: string;
	result: ReconciliationPreviewResponse;
}

export const reportsApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		listStandardPrices: builder.query<StandardPriceListResponse, StandardPriceListParams | void>({
			query: (params) => {
				const out: Record<string, string | number> = {};
				if (params?.provider) out.provider = params.provider;
				if (params?.model) out.model = params.model;
				if (params?.limit !== undefined) out.limit = params.limit;
				if (params?.offset !== undefined) out.offset = params.offset;
				return { url: "/reports/standard-prices", params: out };
			},
			providesTags: (result) =>
				result
					? [...result.rows.map((r) => ({ type: "StandardPrices" as const, id: r.id })), { type: "StandardPrices" as const, id: "LIST" }]
					: [{ type: "StandardPrices" as const, id: "LIST" }],
		}),

		upsertStandardPrice: builder.mutation<StandardPriceRow, StandardPriceUpsertRequest>({
			query: (body) => ({ url: "/reports/standard-prices", method: "PUT", body }),
			invalidatesTags: [{ type: "StandardPrices", id: "LIST" }],
		}),

		deleteStandardPrice: builder.mutation<{ ok: boolean }, string>({
			query: (id) => ({ url: `/reports/standard-prices/${encodeURIComponent(id)}`, method: "DELETE" }),
			invalidatesTags: (_r, _e, id) => [
				{ type: "StandardPrices", id },
				{ type: "StandardPrices", id: "LIST" },
			],
		}),

		syncStandardPrices: builder.mutation<StandardPriceSyncResponse, StandardPriceSyncRequest | void>({
			query: (arg) => {
				const params: Record<string, string | number> = { multiplier: arg?.multiplier ?? 1.0 };
				if (arg?.dry_run) params.dry_run = "true";
				return { url: "/reports/standard-prices/sync", method: "POST", params };
			},
			invalidatesTags: (_result, _error, arg) => (arg?.dry_run ? [] : [{ type: "StandardPrices", id: "LIST" }]),
		}),

		getStandardPricePreview: builder.query<StandardPricePreviewResponse, StandardPricePreviewParams>({
			query: (params) => {
				const out: Record<string, string | number> = {
					provider: params.provider,
					model: params.model,
					input_cost_per_million: params.input_cost_per_million,
					output_cost_per_million: params.output_cost_per_million,
				};
				if (params.cache_read_cost_per_million !== undefined) out.cache_read_cost_per_million = params.cache_read_cost_per_million;
				if (params.cost_per_request !== undefined) out.cost_per_request = params.cost_per_request;
				if (params.lookback_days !== undefined) out.lookback_days = params.lookback_days;
				return { url: "/reports/standard-prices/preview", params: out };
			},
		}),

		listTeamPricingProfiles: builder.query<TeamPricingProfileListResponse, void>({
			query: () => ({ url: "/reports/team-pricing-profiles", method: "GET" }),
			providesTags: (result) =>
				result?.rows?.length
					? [
							...result.rows.map((row) => ({ type: "TeamPricingProfiles" as const, id: row.team_id })),
							{ type: "TeamPricingProfiles" as const, id: "LIST" },
						]
					: [{ type: "TeamPricingProfiles" as const, id: "LIST" }],
		}),

		upsertTeamPricingProfile: builder.mutation<TeamPricingProfile, { teamID: string; body: TeamPricingProfileUpsertRequest }>({
			query: ({ teamID, body }) => ({
				url: `/reports/team-pricing-profiles/${encodeURIComponent(teamID)}`,
				method: "PUT",
				body,
			}),
			invalidatesTags: (_result, _error, { teamID }) => [
				{ type: "TeamPricingProfiles", id: teamID },
				{ type: "TeamPricingProfiles", id: "LIST" },
			],
		}),

		deleteTeamPricingProfile: builder.mutation<{ ok: boolean }, string>({
			query: (teamID) => ({
				url: `/reports/team-pricing-profiles/${encodeURIComponent(teamID)}`,
				method: "DELETE",
			}),
			invalidatesTags: (_result, _error, teamID) => [
				{ type: "TeamPricingProfiles", id: teamID },
				{ type: "TeamPricingProfiles", id: "LIST" },
			],
		}),

		getGatewayDelta: builder.query<GatewayDeltaResponse, GatewayDeltaParams | void>({
			query: (params) => {
				const out: Record<string, string> = {};
				if (params?.start) out.start_time = params.start;
				if (params?.end) out.end_time = params.end;
				if (params?.accuracy) out.accuracy = params.accuracy;
				return { url: "/reports/gateway-delta", params: out };
			},
			providesTags: ["GatewayDelta"],
		}),

		// ── Cost allocation ───────────────────────────────────────
		getCostSummary: builder.query<CostSummaryResponse, CostSummaryParams | void>({
			query: (params) => {
				const out: Record<string, string> = {};
				if (params?.start) out.start_time = params.start;
				if (params?.end) out.end_time = params.end;
				if (params?.dimension) out.dimension = params.dimension;
				if (params?.price_mode) out.price_mode = params.price_mode;
				if (params?.include_actual) out.include_actual = "true";
				return { url: "/reports/cost/summary", params: out };
			},
			providesTags: ["GatewayDelta"],
		}),

		getCostTrend: builder.query<CostTrendResponse, CostTrendParams | void>({
			query: (params) => {
				const out: Record<string, string> = {};
				if (params?.start) out.start_time = params.start;
				if (params?.end) out.end_time = params.end;
				if (params?.dimension) out.dimension = params.dimension;
				if (params?.price_mode) out.price_mode = params.price_mode;
				return { url: "/reports/cost/trend", params: out };
			},
			providesTags: ["GatewayDelta"],
		}),

		getCostDetails: builder.query<CostDetailsResponse, CostDetailsParams | void>({
			query: (params) => {
				const out: Record<string, string | number> = {};
				if (params?.start) out.start_time = params.start;
				if (params?.end) out.end_time = params.end;
				if (params?.dimension) out.dimension = params.dimension;
				if (params?.dimension_id) out.dimension_id = params.dimension_id;
				if (params?.price_mode) out.price_mode = params.price_mode;
				if (params?.limit) out.limit = params.limit;
				if (params?.offset) out.offset = params.offset;
				return { url: "/reports/cost/details", params: out };
			},
			providesTags: ["GatewayDelta"],
		}),

		getCostForecast: builder.query<CostForecastResponse, CostSummaryParams | void>({
			query: (params) => {
				const out: Record<string, string> = {};
				if (params?.start) out.start_time = params.start;
				if (params?.end) out.end_time = params.end;
				return { url: "/reports/cost/forecast", params: out };
			},
			providesTags: ["GatewayDelta"],
		}),

		// Routes are /api/reports/team/{id}/cost-by-member|by-vk
		// (handlers/reports_cost.go RegisterRoutes). The window params are
		// start_time / end_time — parseReportWindow does not read `start`/`end`.
		getCostByMember: builder.query<CostByMemberResponse, { teamId: string; start?: string; end?: string }>({
			query: ({ teamId, ...rest }) => {
				const out: Record<string, string> = {};
				if (rest.start) out.start_time = rest.start;
				if (rest.end) out.end_time = rest.end;
				return { url: `/reports/team/${encodeURIComponent(teamId)}/cost-by-member`, params: out };
			},
			providesTags: ["GatewayDelta"],
		}),

		getCostByVK: builder.query<CostByVKResponse, { teamId: string; start?: string; end?: string }>({
			query: ({ teamId, ...rest }) => {
				const out: Record<string, string> = {};
				if (rest.start) out.start_time = rest.start;
				if (rest.end) out.end_time = rest.end;
				return { url: `/reports/team/${encodeURIComponent(teamId)}/cost-by-vk`, params: out };
			},
			providesTags: ["GatewayDelta"],
		}),

		// ── Cache savings ─────────────────────────────────────────
		getCacheSavings: builder.query<CacheSavingsResponse, CacheSavingsParams | void>({
			query: (params) => {
				const out: Record<string, string> = {};
				if (params?.start) out.start_time = params.start;
				if (params?.end) out.end_time = params.end;
				return { url: "/reports/cache/savings", params: out };
			},
			providesTags: ["GatewayDelta"],
		}),

		// ── Budget projection ──────────────────────────────────────
		getBudgetProjection: builder.query<BudgetProjectionResponse, string>({
			query: (budgetId) => ({ url: `/governance/budgets/${encodeURIComponent(budgetId)}/projection` }),
			providesTags: ["GatewayDelta"],
		}),

		// ── Idle keys ─────────────────────────────────────────────
		listIdleKeys: builder.query<IdleKeysResponse, IdleKeysParams | void>({
			query: (params) => {
				const out: Record<string, string | number> = {};
				if (params?.idle_days) out.idle_days = params.idle_days;
				if (params?.limit) out.limit = params.limit;
				if (params?.offset) out.offset = params.offset;
				if (params?.search) out.search = params.search;
				if (params?.only_active) out.only_active = "true";
				return { url: "/reports/idle-keys", params: out };
			},
			providesTags: ["GatewayDelta"],
		}),

		// ── Reconciliation ────────────────────────────────────────
		listReconciliations: builder.query<ReconciliationListResponse, ReconciliationListParams | void>({
			query: (params) => {
				const out: Record<string, string | number> = {};
				if (params?.provider) out.provider = params.provider;
				if (params?.status) out.status = params.status;
				if (params?.source) out.source = params.source;
				if (params?.period_start) out.period_start = params.period_start;
				if (params?.period_end) out.period_end = params.period_end;
				if (params?.limit !== undefined) out.limit = params.limit;
				if (params?.offset !== undefined) out.offset = params.offset;
				return { url: "/reports/reconciliations", params: out };
			},
			providesTags: (result) =>
				result
					? [
							...result.reconciliations.map((r) => ({ type: "Reconciliation" as const, id: r.id })),
							{ type: "Reconciliation" as const, id: "LIST" },
						]
					: [{ type: "Reconciliation" as const, id: "LIST" }],
		}),

		getReconciliationCapabilities: builder.query<ReconciliationCapabilities, void>({
			query: () => ({ url: "/reports/reconciliations/capabilities" }),
			providesTags: [{ type: "Reconciliation", id: "CAPABILITIES" }],
		}),

		getReconciliation: builder.query<ReconciliationDetailResponse, string>({
			query: (id) => ({ url: `/reports/reconciliations/${encodeURIComponent(id)}` }),
			providesTags: (_result, _error, id) => [
				{ type: "Reconciliation", id },
				{ type: "Reconciliation", id: "LIST" },
			],
		}),

		uploadReconciliationInvoice: builder.mutation<ReconciliationProviderBatchResponse, ReconciliationInvoiceUploadRequest>({
			query: ({ provider, period, file }) => {
				const formData = new FormData();
				formData.append("provider", provider);
				if (period) formData.append("period", period);
				formData.append("file", file);
				return { url: "/reports/reconciliations", method: "POST", body: formData };
			},
			invalidatesTags: (result) => [
				{ type: "Reconciliation", id: "LIST" },
				...(result?.reconciliation_id ? [{ type: "Reconciliation" as const, id: result.reconciliation_id }] : []),
			],
		}),

		createManualReconciliation: builder.mutation<ReconciliationProviderBatchResponse, ReconciliationManualRequest>({
			query: (body) => ({ url: "/reports/reconciliations/manual", method: "POST", body }),
			invalidatesTags: (result) => [
				{ type: "Reconciliation", id: "LIST" },
				...(result?.reconciliation_id ? [{ type: "Reconciliation" as const, id: result.reconciliation_id }] : []),
			],
		}),

		runReconciliation: builder.mutation<ReconciliationRunResponse, ReconciliationRunRequest>({
			query: (body) => ({ url: "/reports/reconciliations/run", method: "POST", body }),
			invalidatesTags: (result) => [
				{ type: "Reconciliation", id: "LIST" },
				...(result?.id ? [{ type: "Reconciliation" as const, id: result.id }] : []),
			],
		}),

		previewReconciliation: builder.mutation<ReconciliationPreviewResponse, string>({
			query: (id) => ({ url: `/reports/reconciliations/${encodeURIComponent(id)}/preview`, method: "POST" }),
			invalidatesTags: (_result, _error, id) => [
				{ type: "Reconciliation", id },
				{ type: "Reconciliation", id: "LIST" },
			],
		}),

		applyReconciliation: builder.mutation<ReconciliationApplyResponse, string>({
			query: (id) => ({ url: `/reports/reconciliations/${encodeURIComponent(id)}/apply`, method: "POST" }),
			invalidatesTags: (_result, _error, id) => [
				{ type: "Reconciliation", id },
				{ type: "Reconciliation", id: "LIST" },
			],
		}),
	}),
});

// exportGatewayDeltaUrl is a helper, not an RTK Query endpoint — moving it
// outside the injectEndpoints() block keeps the auto-generated hook types
// happy. The window.open() call below uses the same path so callers
// don't need it at runtime; we keep it as a pure URL builder for tests
// and headless export flows.
export const buildGatewayDeltaExportUrl = (params: GatewayDeltaParams | void): string => {
	const search = new URLSearchParams();
	if (params?.start) search.set("start_time", params.start);
	if (params?.end) search.set("end_time", params.end);
	if (params?.accuracy) search.set("accuracy", params.accuracy);
	const q = search.toString();
	return `/api/reports/gateway-delta/export${q ? `?${q}` : ""}`;
};

// buildCostExportUrl mirrors the summary query parameters so the CSV matches
// what the admin is looking at (window, dimension, price_mode, actual fields).
export const buildCostExportUrl = (params: CostSummaryParams | void): string => {
	const search = new URLSearchParams();
	if (params?.start) search.set("start_time", params.start);
	if (params?.end) search.set("end_time", params.end);
	if (params?.dimension) search.set("dimension", params.dimension);
	if (params?.price_mode) search.set("price_mode", params.price_mode);
	if (params?.include_actual) search.set("include_actual", "true");
	const q = search.toString();
	return `/api/reports/cost/export${q ? `?${q}` : ""}`;
};

// buildReconciliationExportUrl points at the batch overview + items CSV.
export const buildReconciliationExportUrl = (reconciliationId: string): string =>
	`/api/reports/reconciliations/${encodeURIComponent(reconciliationId)}/export`;

export const {
	useListStandardPricesQuery,
	useUpsertStandardPriceMutation,
	useDeleteStandardPriceMutation,
	useSyncStandardPricesMutation,
	useGetStandardPricePreviewQuery,
	useLazyGetStandardPricePreviewQuery,
	useListTeamPricingProfilesQuery,
	useUpsertTeamPricingProfileMutation,
	useDeleteTeamPricingProfileMutation,
	useGetGatewayDeltaQuery,
	useGetCostSummaryQuery,
	useGetCostTrendQuery,
	useGetCostDetailsQuery,
	useGetCostForecastQuery,
	useGetCostByMemberQuery,
	useGetCostByVKQuery,
	useGetCacheSavingsQuery,
	useGetBudgetProjectionQuery,
	useListIdleKeysQuery,
	useListReconciliationsQuery,
	useGetReconciliationCapabilitiesQuery,
	useGetReconciliationQuery,
	useUploadReconciliationInvoiceMutation,
	useCreateManualReconciliationMutation,
	useRunReconciliationMutation,
	usePreviewReconciliationMutation,
	useApplyReconciliationMutation,
} = reportsApi;