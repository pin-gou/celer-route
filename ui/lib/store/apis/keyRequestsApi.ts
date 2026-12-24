import { baseApi } from "./baseApi";

// Key-request wire surface — wraps
// transports/celer-route-http/handlers/keyrequests.go. Members submit
// join_team / extend_quota / add_vk requests (extend_quota carries the
// requested reset window) and can cancel their own pending rows; admins
// list every row and approve/reject from the governance queue. Field names
// mirror keyRequestView() exactly.

export type KeyRequestKind = "join_team" | "extend_quota" | "add_vk";
export type KeyRequestStatus = "pending" | "approved" | "rejected" | "cancelled";

export interface KeyRequest {
	id: string;
	user_id: string;
	team_id: string;
	team_name?: string;
	kind: KeyRequestKind;
	purpose: string;
	requested_models?: string[] | null;
	budget_limit?: number | null;
	reset_duration?: string | null;
	status: KeyRequestStatus;
	approved_by_user_id?: string | null;
	decision_note?: string | null;
	virtual_key_id?: string | null;
	virtual_key_name?: string | null;
	created_at: string;
	updated_at: string;
}

export interface KeyRequestSubmitRequest {
	kind: KeyRequestKind;
	purpose: string;
	team_id: string;
	requested_models?: string[];
	budget_limit?: number;
	reset_duration?: string;
}

export interface KeyRequestListParams {
	status?: KeyRequestStatus;
	kind?: KeyRequestKind;
	team_id?: string;
	user_id?: string;
	limit?: number;
	offset?: number;
}

export interface KeyRequestListResponse {
	key_requests: KeyRequest[];
	total: number;
	limit: number;
	offset: number;
}

export interface KeyRequestMutationResponse {
	key_request: KeyRequest;
	message: string;
}

export interface ApproveKeyRequestRequest {
	virtual_key_id?: string;
	decision_note?: string;
	budget_limit?: number;
	reset_duration?: string;
}

export interface ApproveKeyRequestResponse extends KeyRequestMutationResponse {
	member_quota_applied?: boolean;
}

export interface RejectKeyRequestRequest {
	decision_note: string;
}

export const keyRequestsApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		submitKeyRequest: builder.mutation<KeyRequestMutationResponse, KeyRequestSubmitRequest>({
			query: (body) => ({ url: "/member/key-requests", method: "POST", body }),
			invalidatesTags: ["KeyRequests", "MemberSession"],
		}),
		listMyKeyRequests: builder.query<KeyRequestListResponse, KeyRequestListParams | void>({
			query: (params) => {
				const out: Record<string, string | number> = {};
				if (params?.status) out.status = params.status;
				if (params?.kind) out.kind = params.kind;
				if (params?.limit !== undefined) out.limit = params.limit;
				if (params?.offset !== undefined) out.offset = params.offset;
				return { url: "/member/key-requests", params: out };
			},
			providesTags: (result) =>
				result
					? [
							...result.key_requests.map((r) => ({ type: "KeyRequests" as const, id: `team:${r.team_id}` })),
							{ type: "KeyRequests" as const, id: "mine" },
						]
					: [{ type: "KeyRequests" as const, id: "mine" }],
		}),
		cancelKeyRequest: builder.mutation<KeyRequestMutationResponse, string>({
			query: (reqID) => ({
				url: `/member/key-requests/${encodeURIComponent(reqID)}/cancel`,
				method: "POST",
			}),
			invalidatesTags: ["KeyRequests", "MemberSession"],
		}),
		listAllKeyRequests: builder.query<KeyRequestListResponse, KeyRequestListParams | void>({
			query: (params) => {
				const out: Record<string, string | number> = {};
				if (params?.status) out.status = params.status;
				if (params?.kind) out.kind = params.kind;
				if (params?.team_id) out.team_id = params.team_id;
				if (params?.user_id) out.user_id = params.user_id;
				if (params?.limit !== undefined) out.limit = params.limit;
				if (params?.offset !== undefined) out.offset = params.offset;
				return { url: "/governance/key-requests", params: out };
			},
			providesTags: (result) =>
				result
					? [
							...result.key_requests.map((r) => ({ type: "KeyRequests" as const, id: `team:${r.team_id}` })),
							{ type: "KeyRequests" as const, id: "admin" },
						]
					: [{ type: "KeyRequests" as const, id: "admin" }],
		}),
		approveKeyRequest: builder.mutation<ApproveKeyRequestResponse, { reqID: string; body: ApproveKeyRequestRequest }>({
			query: ({ reqID, body }) => ({
				url: `/governance/key-requests/${encodeURIComponent(reqID)}/approve`,
				method: "POST",
				body,
			}),
			invalidatesTags: ["KeyRequests", "TeamMembers", "Teams", "MemberSession"],
		}),
		rejectKeyRequest: builder.mutation<KeyRequestMutationResponse, { reqID: string; body: RejectKeyRequestRequest }>({
			query: ({ reqID, body }) => ({
				url: `/governance/key-requests/${encodeURIComponent(reqID)}/reject`,
				method: "POST",
				body,
			}),
			invalidatesTags: ["KeyRequests", "TeamMembers", "Teams", "MemberSession"],
		}),
	}),
});

export const {
	useSubmitKeyRequestMutation,
	useListMyKeyRequestsQuery,
	useCancelKeyRequestMutation,
	useListAllKeyRequestsQuery,
	useApproveKeyRequestMutation,
	useRejectKeyRequestMutation,
} = keyRequestsApi;