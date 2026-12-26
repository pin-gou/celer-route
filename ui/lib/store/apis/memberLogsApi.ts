import { baseApi } from "./baseApi";

// Member/team self-service log metadata (P3 / D6). Wire shapes mirror
// handlers/memberlogs.go exactly; the backend projects a strict whitelist and
// never returns prompt/response payloads or provider key metadata.

export interface MemberLogErrorSummary {
	status_code: number;
	category: string;
	message: string;
}

export interface MemberLogEntry {
	id: string;
	request_id: string;
	timestamp: string;
	created_at: string;
	model: string;
	provider: string;
	provider_display_name?: string;
	alias?: string | null;
	object?: string;
	status: string;
	stop_reason?: string | null;
	latency_ms?: number | null;
	prompt_tokens: number;
	completion_tokens: number;
	total_tokens: number;
	cost?: number | null;
	cost_currency: string;
	cost_basis: string;
	cost_accuracy?: string;
	stream: boolean;
	virtual_key_id?: string | null;
	virtual_key_name?: string | null;
	team_id?: string | null;
	team_name?: string | null;
	user_id?: string | null;
	user_display_name?: string;
	content_hidden: boolean;
	payload_stripped: boolean;
	error?: MemberLogErrorSummary | null;
}

export interface MemberLogFilters {
	status?: string;
	error?: boolean;
	model?: string;
	provider?: string;
	request_id?: string;
	virtual_key_id?: string;
	start_time?: string;
	end_time?: string;
}

export interface MemberLogsResponse {
	logs: MemberLogEntry[];
	total: number;
	limit: number;
	offset: number;
	team_id?: string;
	cost_basis: string;
	cost_currency: string;
}

export interface MemberLogDetailResponse {
	log: MemberLogEntry;
	team_id?: string;
	cost_basis: string;
	cost_currency: string;
}

function buildMemberLogParams(filters: MemberLogFilters, limit: number, offset: number): Record<string, string | number> {
	const params: Record<string, string | number> = { limit, offset };
	if (filters.status) params.status = filters.status;
	if (filters.error) params.error = "true";
	if (filters.model) params.model = filters.model;
	if (filters.provider) params.provider = filters.provider;
	if (filters.request_id) params.request_id = filters.request_id;
	if (filters.virtual_key_id) params.virtual_key_id = filters.virtual_key_id;
	if (filters.start_time) params.start_time = filters.start_time;
	if (filters.end_time) params.end_time = filters.end_time;
	return params;
}

export const memberLogsApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		getMemberLogs: builder.query<MemberLogsResponse, { filters: MemberLogFilters; limit: number; offset: number }>({
			query: ({ filters, limit, offset }) => ({
				url: "/member/logs",
				method: "GET",
				params: buildMemberLogParams(filters, limit, offset),
			}),
			providesTags: ["Logs"],
			keepUnusedDataFor: 15,
		}),
		getMemberLogDetail: builder.query<MemberLogDetailResponse, string>({
			query: (logID) => ({ url: `/member/logs/${encodeURIComponent(logID)}`, method: "GET" }),
			providesTags: ["Logs"],
			keepUnusedDataFor: 15,
		}),
		getMemberTeamLogs: builder.query<MemberLogsResponse, { teamID: string; filters: MemberLogFilters; limit: number; offset: number }>({
			query: ({ teamID, filters, limit, offset }) => ({
				url: `/member/teams/${encodeURIComponent(teamID)}/logs`,
				method: "GET",
				params: buildMemberLogParams(filters, limit, offset),
			}),
			providesTags: ["Logs"],
			keepUnusedDataFor: 15,
		}),
		getMemberTeamLogDetail: builder.query<MemberLogDetailResponse, { teamID: string; logID: string }>({
			query: ({ teamID, logID }) => ({
				url: `/member/teams/${encodeURIComponent(teamID)}/logs/${encodeURIComponent(logID)}`,
				method: "GET",
			}),
			providesTags: ["Logs"],
			keepUnusedDataFor: 15,
		}),
	}),
});

export const { useGetMemberLogsQuery, useGetMemberLogDetailQuery, useGetMemberTeamLogsQuery, useGetMemberTeamLogDetailQuery } =
	memberLogsApi;