import { baseApi } from "./baseApi";

// Admin audit center: GET /api/audit-logs (filter + paginate) and
// GET /api/audit-logs/{id}. Rows are append-only; there is no write API.

export interface AuditLogEntry {
	id: string;
	actor_type: "admin" | "member" | "system" | string;
	actor_id: string;
	actor_email: string | null;
	action: string;
	target_type: string;
	target_id: string | null;
	team_id: string | null;
	summary: string;
	before_json: string | null;
	after_json: string | null;
	request_id: string | null;
	ip: string | null;
	created_at: string;
}

export interface AuditLogListParams {
	action?: string;
	actor_type?: string;
	actor_id?: string;
	actor_email?: string;
	target_type?: string;
	target_id?: string;
	team_id?: string;
	start_time?: string;
	end_time?: string;
	limit?: number;
	offset?: number;
}

export interface AuditLogListResponse {
	audit_logs: AuditLogEntry[];
	total: number;
	limit: number;
	offset: number;
}

export interface AuditLogDetailResponse {
	audit_log: AuditLogEntry;
}

export const auditLogsApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		listAuditLogs: builder.query<AuditLogListResponse, AuditLogListParams | void>({
			query: (params) => {
				const out: Record<string, string | number> = {};
				if (params) {
					if (params.action) out.action = params.action;
					if (params.actor_type) out.actor_type = params.actor_type;
					if (params.actor_id) out.actor_id = params.actor_id;
					if (params.actor_email) out.actor_email = params.actor_email;
					if (params.target_type) out.target_type = params.target_type;
					if (params.target_id) out.target_id = params.target_id;
					if (params.team_id) out.team_id = params.team_id;
					if (params.start_time) out.start_time = params.start_time;
					if (params.end_time) out.end_time = params.end_time;
					if (params.limit !== undefined) out.limit = params.limit;
					if (params.offset !== undefined) out.offset = params.offset;
				}
				return { url: "/audit-logs", method: "GET", params: out };
			},
			providesTags: (result) =>
				result
					? [...result.audit_logs.map((row) => ({ type: "AuditLogs" as const, id: row.id })), { type: "AuditLogs" as const, id: "LIST" }]
					: [{ type: "AuditLogs" as const, id: "LIST" }],
		}),
		getAuditLog: builder.query<AuditLogDetailResponse, string>({
			query: (id) => ({ url: `/audit-logs/${encodeURIComponent(id)}`, method: "GET" }),
			providesTags: (_r, _e, id) => [{ type: "AuditLogs", id }],
		}),
	}),
});

export const { useListAuditLogsQuery, useGetAuditLogQuery } = auditLogsApi;