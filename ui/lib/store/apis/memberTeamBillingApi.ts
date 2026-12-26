import { baseApi } from "./baseApi";

// Team-scoped read-only billing surface (P4a):
// /api/member/teams/{team_id}/billing/...
// Only team owner/admin member sessions are allowed; ordinary members get 403
// and non-members/cross-team callers are folded to 404 by the backend.

export type MemberTeamBillingPriceMode = "standard" | "actual";

export interface MemberTeamBillingPeriod {
	start: string;
	end: string;
}

export interface MemberTeamBillingPricingProfile {
	team_id: string;
	mode: MemberTeamBillingPriceMode;
	margin_multiplier: number;
	configured: boolean;
}

export interface MemberTeamBillingBasis {
	currency: string;
	budget_deduction: string;
	team_billing: string;
	delta: string;
	pricing_cutoff?: string;
	period_timezone?: string;
	fallback_no_price?: string;
}

export interface MemberTeamBillingTotals {
	requests: number;
	tokens: number;
	prompt_tokens: number;
	completion_tokens: number;
	cost?: number;
	cost_standard: number;
	cost_billed: number;
	cost_actual: number;
	delta: number;
}

export interface MemberTeamBillingRow {
	id: string;
	name?: string;
	provider?: string;
	model?: string;
	user_id?: string;
	virtual_key_id?: string;
	requests: number;
	tokens: number;
	prompt_tokens?: number;
	completion_tokens?: number;
	cost?: number;
	cost_standard: number;
	cost_billed: number;
	cost_actual: number;
	delta: number;
	share_pct?: number;
	unpriced_requests?: number;
}

export interface MemberTeamBillingSummaryResponse {
	team_id: string;
	team_name?: string;
	period: MemberTeamBillingPeriod;
	currency: string;
	price_mode: MemberTeamBillingPriceMode;
	pricing_as_of: string;
	pricing_profile: MemberTeamBillingPricingProfile;
	billing_basis?: MemberTeamBillingBasis;
	available: boolean;
	total: MemberTeamBillingTotals;
	unpriced_requests?: number;
	standard_price_fallback?: boolean;
	note?: string;
}

export interface MemberTeamBillingBreakdownResponse {
	team_id: string;
	team_name?: string;
	period: MemberTeamBillingPeriod;
	currency: string;
	price_mode: MemberTeamBillingPriceMode;
	pricing_as_of: string;
	pricing_profile: MemberTeamBillingPricingProfile;
	billing_basis?: MemberTeamBillingBasis;
	available: boolean;
	total: MemberTeamBillingTotals;
	rows: MemberTeamBillingRow[];
	unpriced_requests?: number;
	standard_price_fallback?: boolean;
	note?: string;
}

export interface MemberTeamBillingTrendBucket {
	timestamp: string;
	requests: number;
	tokens: number;
	prompt_tokens?: number;
	completion_tokens?: number;
	cost_actual: number;
	cost_standard: number;
	cost_billed: number;
	delta: number;
}

export interface MemberTeamBillingTrendResponse {
	team_id: string;
	team_name?: string;
	period: MemberTeamBillingPeriod;
	currency: string;
	price_mode: MemberTeamBillingPriceMode;
	pricing_as_of: string;
	pricing_profile: MemberTeamBillingPricingProfile;
	billing_basis?: MemberTeamBillingBasis;
	available: boolean;
	cost_actual: number;
	cost_standard: number;
	cost_billed: number;
	delta: number;
	series: {
		buckets: MemberTeamBillingTrendBucket[];
		bucket_size_seconds: number;
		dimension?: string;
	};
	note?: string;
}

export interface MemberTeamBillingDetailRow {
	id: string;
	request_id: string;
	timestamp: string;
	provider: string;
	model: string;
	virtual_key_id?: string | null;
	virtual_key_name?: string | null;
	status: string;
	prompt_tokens: number;
	completion_tokens: number;
	total_tokens: number;
	cost?: number | null;
	cost_standard: number;
	cost_billed: number;
	cost_actual: number;
	delta: number;
	cost_accuracy?: string;
	latency_ms?: number | null;
	team_id?: string | null;
	team_name?: string | null;
	user_id?: string | null;
	user_name?: string | null;
}

export interface MemberTeamBillingDetailsResponse {
	team_id: string;
	team_name?: string;
	period: MemberTeamBillingPeriod;
	currency: string;
	price_mode: MemberTeamBillingPriceMode;
	pricing_as_of: string;
	pricing_profile: MemberTeamBillingPricingProfile;
	billing_basis?: MemberTeamBillingBasis;
	available: boolean;
	page: {
		rows: MemberTeamBillingDetailRow[];
		total: number;
		limit: number;
		offset?: number;
		note?: string;
	};
}

export interface MemberTeamBillingProjection {
	rate_per_hour: number;
	predicted_used_at_exhaustion: number;
	hours_to_exhaustion?: number | null;
	window_ends_at?: string | null;
	risk_level: string;
}

export interface MemberTeamBillingForecastBudget {
	budget_id: string;
	max_limit: number;
	current_usage: number;
	effective_max: number;
	reset_duration: string;
	last_reset: string;
	usage_percent: number;
	risk_level: string;
	has_projection: boolean;
	used_amount?: number;
	max_amount?: number;
	sampled_at?: string;
	sample_count?: number;
	projection?: MemberTeamBillingProjection;
	reason_code?: string;
	reason?: string;
}

export interface MemberTeamBillingForecastQuota {
	id: string;
	user_id: string;
	email?: string;
	display_name?: string;
	member_status?: string;
	max_limit: number;
	current_usage: number;
	reset_duration: string;
	last_reset: string;
	usage_percent: number;
	risk_level: string;
	has_projection: boolean;
	reason_code?: string;
	reason?: string;
}

export interface MemberTeamBillingForecastResponse {
	team_id: string;
	team_name?: string;
	generated_at: string;
	currency: string;
	budget_basis?: string;
	available: boolean;
	degraded?: boolean;
	reason_code?: string;
	note?: string;
	risk_thresholds?: Record<string, number>;
	budgets: MemberTeamBillingForecastBudget[];
	member_quotas: MemberTeamBillingForecastQuota[];
}

export interface MemberTeamBillingStatementResponse {
	team_id: string;
	team_name?: string;
	month: string;
	period: MemberTeamBillingPeriod & { month?: string };
	currency: string;
	price_mode: MemberTeamBillingPriceMode;
	pricing_as_of: string;
	pricing_profile: MemberTeamBillingPricingProfile;
	generated_at: string;
	billing_basis?: MemberTeamBillingBasis;
	available: boolean;
	total: MemberTeamBillingTotals;
	unpriced_requests?: number;
	standard_price_fallback?: boolean;
	by_member: MemberTeamBillingRow[];
	by_provider: MemberTeamBillingRow[];
	by_model: MemberTeamBillingRow[];
	budget_watermarks?: MemberTeamBillingForecastResponse;
	note?: string;
}

export interface MemberTeamBillingWindowParams {
	start?: string;
	end?: string;
}

export interface MemberTeamBillingDetailsParams extends MemberTeamBillingWindowParams {
	limit?: number;
	offset?: number;
	user_id?: string;
	provider?: string;
	model?: string;
	virtual_key_id?: string;
	status?: string;
}

const teamBillingPath = (teamID: string) => `/member/teams/${encodeURIComponent(teamID)}/billing`;

function windowParams(start?: string, end?: string): Record<string, string> {
	const params: Record<string, string> = {};
	if (start) params.start_time = start;
	if (end) params.end_time = end;
	return params;
}

export const memberTeamBillingApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		getMemberTeamBillingSummary: builder.query<MemberTeamBillingSummaryResponse, { teamID: string } & MemberTeamBillingWindowParams>({
			query: ({ teamID, start, end }) => ({
				url: `${teamBillingPath(teamID)}/summary`,
				method: "GET",
				params: windowParams(start, end),
			}),
			providesTags: (_r, _e, { teamID }) => [{ type: "MemberTeamWorkspace", id: `billing:${teamID}` }],
		}),
		getMemberTeamBillingTrend: builder.query<MemberTeamBillingTrendResponse, { teamID: string } & MemberTeamBillingWindowParams>({
			query: ({ teamID, start, end }) => ({
				url: `${teamBillingPath(teamID)}/trend`,
				method: "GET",
				params: windowParams(start, end),
			}),
			providesTags: (_r, _e, { teamID }) => [{ type: "MemberTeamWorkspace", id: `billing:${teamID}` }],
		}),
		getMemberTeamBillingByMember: builder.query<MemberTeamBillingBreakdownResponse, { teamID: string } & MemberTeamBillingWindowParams>({
			query: ({ teamID, start, end }) => ({
				url: `${teamBillingPath(teamID)}/by-member`,
				method: "GET",
				params: windowParams(start, end),
			}),
			providesTags: (_r, _e, { teamID }) => [{ type: "MemberTeamWorkspace", id: `billing:${teamID}` }],
		}),
		getMemberTeamBillingByProvider: builder.query<MemberTeamBillingBreakdownResponse, { teamID: string } & MemberTeamBillingWindowParams>({
			query: ({ teamID, start, end }) => ({
				url: `${teamBillingPath(teamID)}/by-provider`,
				method: "GET",
				params: windowParams(start, end),
			}),
			providesTags: (_r, _e, { teamID }) => [{ type: "MemberTeamWorkspace", id: `billing:${teamID}` }],
		}),
		getMemberTeamBillingByModel: builder.query<MemberTeamBillingBreakdownResponse, { teamID: string } & MemberTeamBillingWindowParams>({
			query: ({ teamID, start, end }) => ({
				url: `${teamBillingPath(teamID)}/by-model`,
				method: "GET",
				params: windowParams(start, end),
			}),
			providesTags: (_r, _e, { teamID }) => [{ type: "MemberTeamWorkspace", id: `billing:${teamID}` }],
		}),
		getMemberTeamBillingDetails: builder.query<MemberTeamBillingDetailsResponse, { teamID: string } & MemberTeamBillingDetailsParams>({
			query: ({ teamID, start, end, limit, offset, user_id, provider, model, virtual_key_id, status }) => {
				const params: Record<string, string | number> = windowParams(start, end);
				if (limit !== undefined) params.limit = limit;
				if (offset !== undefined) params.offset = offset;
				if (user_id) params.user_id = user_id;
				if (provider) params.provider = provider;
				if (model) params.model = model;
				if (virtual_key_id) params.virtual_key_id = virtual_key_id;
				if (status) params.status = status;
				return { url: `${teamBillingPath(teamID)}/details`, method: "GET", params };
			},
			providesTags: (_r, _e, { teamID }) => [{ type: "MemberTeamWorkspace", id: `billing:${teamID}` }],
		}),
		getMemberTeamBillingForecast: builder.query<MemberTeamBillingForecastResponse, string>({
			query: (teamID) => ({ url: `${teamBillingPath(teamID)}/forecast`, method: "GET" }),
			providesTags: (_r, _e, teamID) => [{ type: "MemberTeamWorkspace", id: `billing:${teamID}` }],
		}),
		getMemberTeamBillingStatement: builder.query<MemberTeamBillingStatementResponse, { teamID: string; month?: string }>({
			query: ({ teamID, month }) => ({
				url: `${teamBillingPath(teamID)}/statement`,
				method: "GET",
				params: month ? { month } : {},
			}),
			providesTags: (_r, _e, { teamID }) => [{ type: "MemberTeamWorkspace", id: `billing:${teamID}` }],
		}),
	}),
});

export const buildMemberTeamBillingStatementExportUrl = (params: {
	teamID: string;
	month?: string;
	start?: string;
	end?: string;
}): string => {
	const search = new URLSearchParams();
	if (params.month) search.set("month", params.month);
	else {
		if (params.start) search.set("start_time", params.start);
		if (params.end) search.set("end_time", params.end);
	}
	const q = search.toString();
	return `${teamBillingPath(params.teamID)}/statement.csv${q ? `?${q}` : ""}`;
};

export const {
	useGetMemberTeamBillingSummaryQuery,
	useGetMemberTeamBillingTrendQuery,
	useGetMemberTeamBillingByMemberQuery,
	useGetMemberTeamBillingByProviderQuery,
	useGetMemberTeamBillingByModelQuery,
	useGetMemberTeamBillingDetailsQuery,
	useGetMemberTeamBillingForecastQuery,
	useGetMemberTeamBillingStatementQuery,
} = memberTeamBillingApi;