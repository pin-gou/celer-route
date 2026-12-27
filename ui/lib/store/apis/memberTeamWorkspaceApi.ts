import { baseApi } from "./baseApi";
import type { AlertEvent, AlertEventSilenceRequest, AlertRule, AlertSeverity } from "./alertingApi";
import type { AuditLogDetailResponse, AuditLogListParams, AuditLogListResponse } from "./auditLogsApi";
import type { KeyRequest, KeyRequestKind, KeyRequestListParams, KeyRequestListResponse, KeyRequestStatus } from "./keyRequestsApi";
import type {
	EmailDeliveryStatus,
	TeamInvitation,
	TeamInvitationListResponse,
	TeamMember,
	TeamMemberListResponse,
	TeamRole,
} from "./teamsApi";
import type { TeamModelPolicy, UpsertTeamModelPolicyRequest } from "./teamModelPoliciesApi";

// Team-scoped member workspace (P1): /api/member/teams/{team_id}/...
// The member session cookie identifies the caller; non-members fold to 404
// and ordinary members get 403 on owner/admin actions server-side.

export interface MemberTeamWorkspaceBudget {
	id: string;
	max_limit: number;
	current_usage: number;
	reset_duration: string;
	last_reset: string;
	effective_max: number;
}

export interface MemberTeamWorkspaceSharedKey {
	id: string;
	name: string;
	is_active: boolean;
	status: "active" | "disabled" | "expired";
	expires_at: string | null;
}

export interface MemberTeamWorkspacePricingProfile {
	team_id: string;
	mode: "standard" | "actual";
	margin_multiplier: number;
	configured: boolean;
}

export interface MemberTeamWorkspaceHealthDay {
	date: string;
	request_count: number;
	success: number;
	error: number;
	cancelled: number;
	prompt_tokens: number;
	total_tokens: number;
	total_cost: number;
}

export interface MemberTeamWorkspaceHealth {
	available: boolean;
	window_days?: number;
	window_start?: string;
	window_end?: string;
	total_requests?: number;
	success_rate?: number;
	error_rate?: number;
	average_latency_ms?: number;
	prompt_tokens?: number;
	completion_tokens?: number;
	total_tokens?: number;
	total_cost?: number;
	cost_basis?: string;
	cost_currency?: string;
	daily?: MemberTeamWorkspaceHealthDay[];
}

export interface MemberTeamExpiringVirtualKey {
	id: string;
	name: string;
	owner_type: "team" | "member" | string;
	status: "expiring_soon" | "expired" | "disabled" | string;
	expires_at: string;
}

export interface MemberTeamOnboardingPipeline {
	active_members: number;
	pending_invitations: number;
	expiring_soon_invitations: number;
	expiring_window_hours?: number;
	expired_invitations: number;
	pending_join_requests: number;
}

export interface MemberTeamWorkspaceOverview {
	id: string;
	name: string;
	description: string;
	my_role: TeamRole;
	member_count: number;
	invited_count: number;
	/** Additive J3 safe onboarding pipeline counts (no token/link/email). */
	onboarding_pipeline?: MemberTeamOnboardingPipeline;
	budgets: MemberTeamWorkspaceBudget[];
	rate_limit?: {
		id: string;
		token_max_limit?: number | null;
		token_reset_duration?: string | null;
		request_max_limit?: number | null;
		request_reset_duration?: string | null;
	} | null;
	model_policies: TeamModelPolicy[];
	model_policy_summary: {
		policy_count: number;
		restricted_provider_count: number;
	};
	shared_template_virtual_keys: MemberTeamWorkspaceSharedKey[];
	/** Additive P5b lightweight key governance summary (expiring/expired, safe fields only). */
	expiring_virtual_keys?: MemberTeamExpiringVirtualKey[];
	expiring_virtual_keys_window_days?: number;
	team_pricing_profile: MemberTeamWorkspacePricingProfile;
	/** Additive P3 team health summary (7-day, team-scoped aggregates). */
	health?: MemberTeamWorkspaceHealth;
}

export interface MemberTeamWorkspaceOverviewResponse {
	overview: MemberTeamWorkspaceOverview;
}

export interface MemberTeamInvitationCreateRequest {
	email: string;
	role?: TeamRole;
	ttl_seconds?: number;
}

export interface MemberTeamInvitationCreateResponse {
	invitation: TeamInvitation;
	link: string;
	token: string;
	email_status?: string;
	email_delivery?: EmailDeliveryStatus;
}

export interface MemberTeamInvitationResendResponse {
	token: string;
	link: string;
	expires_at: string;
	email_status?: string;
	email_delivery?: EmailDeliveryStatus;
}

export interface MemberTeamInvitationBatchItemInput {
	email: string;
	role?: TeamRole;
}

export interface MemberTeamInvitationBatchResult {
	ok: boolean;
	email: string;
	role?: string;
	status_code?: number;
	code?: string;
	reason?: string;
	invitation?: TeamInvitation;
	invitation_id?: string;
	/** Manual fallback token/link; shown only for successful items, never persisted by the UI. */
	token?: string;
	link?: string;
	email_status?: string;
	email_delivery?: EmailDeliveryStatus;
}

export interface MemberTeamInvitationBatchResponse {
	results: MemberTeamInvitationBatchResult[];
	total: number;
	succeeded: number;
	failed: number;
}

export interface MemberTeamInvitationBatchRequest {
	invitees: MemberTeamInvitationBatchItemInput[];
	role?: TeamRole;
	ttl_seconds?: number;
}

export interface MemberTeamKeyRequestListParams extends Pick<KeyRequestListParams, "status" | "kind" | "limit" | "offset"> {}

export interface MemberTeamKeyRequestDecisionRequest {
	decision_note?: string;
	virtual_key_id?: string;
}

export interface MemberTeamKeyRequestDecisionResponse {
	key_request: KeyRequest;
	message: string;
	member_quota_applied?: boolean;
}

// D5 team-scoped member quota (team_member_quotas). A row sets an additional
// limit for one member inside this team only; it is AND-ed with the member's
// personal cross-team total and the team budget.
export interface MemberTeamMemberQuota {
	id: string;
	team_id: string;
	user_id: string;
	email?: string;
	display_name?: string;
	member_status?: string;
	max_limit: number;
	current_usage: number;
	reset_duration: string;
	last_reset: string;
	created_by_user_id?: string | null;
	created_at: string;
	updated_at: string;
}

export interface MemberTeamMemberQuotaListResponse {
	quotas: MemberTeamMemberQuota[];
	total: number;
}

export interface MemberTeamMemberQuotaUpsertRequest {
	max_limit: number;
	reset_duration: string;
}

export interface MemberTeamMemberQuotaUpsertResponse {
	message: string;
	quota: MemberTeamMemberQuota;
}

export interface MemberTeamAlertEventsListParams {
	state?: "firing" | "resolved";
	severity?: AlertSeverity;
	acknowledged?: "true" | "false";
	event?: string;
	status?: string;
	limit?: number;
	offset?: number;
}

export interface MemberTeamAlertEventsListResponse {
	events: AlertEvent[];
	total: number;
	limit: number;
	offset: number;
}

export interface MemberTeamAlertRulesListParams {
	severity?: AlertSeverity;
	status?: "enabled" | "disabled";
	limit?: number;
	offset?: number;
}

export interface MemberTeamAlertRulesListResponse {
	rules: AlertRule[];
	total: number;
	limit: number;
	offset: number;
}

const teamPath = (teamID: string) => `/member/teams/${encodeURIComponent(teamID)}`;

export const memberTeamWorkspaceApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		getMemberTeamOverview: builder.query<MemberTeamWorkspaceOverviewResponse, string>({
			query: (teamID) => ({ url: `${teamPath(teamID)}/overview`, method: "GET" }),
			providesTags: (_r, _e, teamID) => [{ type: "MemberTeamWorkspace", id: teamID }],
		}),
		listMemberTeamMembers: builder.query<TeamMemberListResponse, string>({
			query: (teamID) => ({ url: `${teamPath(teamID)}/members`, method: "GET" }),
			providesTags: (_r, _e, teamID) => [
				{ type: "MemberTeamWorkspace", id: teamID },
				{ type: "TeamMembers", id: `member:${teamID}` },
			],
		}),
		updateMemberTeamMemberRole: builder.mutation<
			{ message: string; member: TeamMember },
			{ teamID: string; userID: string; role_in_team: TeamRole }
		>({
			query: ({ teamID, userID, role_in_team }) => ({
				url: `${teamPath(teamID)}/members/${encodeURIComponent(userID)}`,
				method: "PUT",
				body: { role_in_team },
			}),
			invalidatesTags: (_r, _e, { teamID }) => [
				{ type: "MemberTeamWorkspace", id: teamID },
				{ type: "TeamMembers", id: `member:${teamID}` },
			],
		}),
		removeMemberTeamMember: builder.mutation<{ message: string; disabled_virtual_keys: string[] }, { teamID: string; userID: string }>({
			query: ({ teamID, userID }) => ({
				url: `${teamPath(teamID)}/members/${encodeURIComponent(userID)}`,
				method: "DELETE",
			}),
			invalidatesTags: (_r, _e, { teamID }) => [
				{ type: "MemberTeamWorkspace", id: teamID },
				{ type: "TeamMembers", id: `member:${teamID}` },
				{ type: "VirtualKeys" },
			],
		}),
		listMemberTeamInvitations: builder.query<TeamInvitationListResponse, { teamID: string; status?: string }>({
			query: ({ teamID, status }) => ({
				url: `${teamPath(teamID)}/invitations`,
				method: "GET",
				params: status ? { status } : {},
			}),
			providesTags: (_r, _e, { teamID }) => [{ type: "TeamInvitations", id: `member:${teamID}` }],
		}),
		createMemberTeamInvitation: builder.mutation<
			MemberTeamInvitationCreateResponse,
			{ teamID: string; body: MemberTeamInvitationCreateRequest }
		>({
			query: ({ teamID, body }) => ({
				url: `${teamPath(teamID)}/invitations`,
				method: "POST",
				body,
			}),
			invalidatesTags: (_r, _e, { teamID }) => [
				{ type: "TeamInvitations", id: `member:${teamID}` },
				{ type: "MemberTeamWorkspace", id: teamID },
			],
		}),
		batchCreateMemberTeamInvitations: builder.mutation<
			MemberTeamInvitationBatchResponse,
			{ teamID: string; body: MemberTeamInvitationBatchRequest }
		>({
			query: ({ teamID, body }) => ({
				url: `${teamPath(teamID)}/invitations/batch`,
				method: "POST",
				body,
			}),
			invalidatesTags: (_r, _e, { teamID }) => [
				{ type: "TeamInvitations", id: `member:${teamID}` },
				{ type: "MemberTeamWorkspace", id: teamID },
			],
		}),
		resendMemberTeamInvitation: builder.mutation<MemberTeamInvitationResendResponse, { teamID: string; invitationID: string }>({
			query: ({ teamID, invitationID }) => ({
				url: `${teamPath(teamID)}/invitations/${encodeURIComponent(invitationID)}/resend`,
				method: "POST",
			}),
			invalidatesTags: (_r, _e, { teamID }) => [{ type: "TeamInvitations", id: `member:${teamID}` }],
		}),
		revokeMemberTeamInvitation: builder.mutation<{ invitation: TeamInvitation }, { teamID: string; invitationID: string }>({
			query: ({ teamID, invitationID }) => ({
				url: `${teamPath(teamID)}/invitations/${encodeURIComponent(invitationID)}/revoke`,
				method: "POST",
			}),
			invalidatesTags: (_r, _e, { teamID }) => [{ type: "TeamInvitations", id: `member:${teamID}` }],
		}),
		listMemberTeamKeyRequests: builder.query<
			KeyRequestListResponse,
			{ teamID: string; status?: KeyRequestStatus; kind?: KeyRequestKind; limit?: number; offset?: number }
		>({
			query: ({ teamID, status, kind, limit, offset }) => {
				const params: Record<string, string | number> = {};
				if (status) params.status = status;
				if (kind) params.kind = kind;
				if (limit !== undefined) params.limit = limit;
				if (offset !== undefined) params.offset = offset;
				return { url: `${teamPath(teamID)}/key-requests`, method: "GET", params };
			},
			providesTags: (_r, _e, { teamID }) => [{ type: "KeyRequests", id: `member-team:${teamID}` }],
		}),
		approveMemberTeamKeyRequest: builder.mutation<
			MemberTeamKeyRequestDecisionResponse,
			{ teamID: string; reqID: string; body?: MemberTeamKeyRequestDecisionRequest }
		>({
			query: ({ teamID, reqID, body }) => ({
				url: `${teamPath(teamID)}/key-requests/${encodeURIComponent(reqID)}/approve`,
				method: "POST",
				body: body ?? {},
			}),
			invalidatesTags: (_r, _e, { teamID }) => [
				{ type: "KeyRequests", id: `member-team:${teamID}` },
				{ type: "TeamMembers", id: `member:${teamID}` },
				{ type: "MemberTeamWorkspace", id: teamID },
			],
		}),
		rejectMemberTeamKeyRequest: builder.mutation<
			MemberTeamKeyRequestDecisionResponse,
			{ teamID: string; reqID: string; body: { decision_note: string } }
		>({
			query: ({ teamID, reqID, body }) => ({
				url: `${teamPath(teamID)}/key-requests/${encodeURIComponent(reqID)}/reject`,
				method: "POST",
				body,
			}),
			invalidatesTags: (_r, _e, { teamID }) => [
				{ type: "KeyRequests", id: `member-team:${teamID}` },
				{ type: "MemberTeamWorkspace", id: teamID },
			],
		}),
		listMemberTeamModelPolicies: builder.query<TeamModelPolicy[], string>({
			query: (teamID) => ({ url: `${teamPath(teamID)}/model-policies`, method: "GET" }),
			providesTags: (_r, _e, teamID) => [{ type: "TeamModelPolicies", id: `member:${teamID}` }],
		}),
		upsertMemberTeamModelPolicy: builder.mutation<
			TeamModelPolicy,
			{ teamID: string; provider: string; body: UpsertTeamModelPolicyRequest }
		>({
			query: ({ teamID, provider, body }) => ({
				url: `${teamPath(teamID)}/model-policies/${encodeURIComponent(provider)}`,
				method: "PUT",
				body,
			}),
			invalidatesTags: (_r, _e, { teamID }) => [
				{ type: "TeamModelPolicies", id: `member:${teamID}` },
				{ type: "MemberTeamWorkspace", id: teamID },
			],
		}),
		deleteMemberTeamModelPolicy: builder.mutation<void, { teamID: string; provider: string }>({
			query: ({ teamID, provider }) => ({
				url: `${teamPath(teamID)}/model-policies/${encodeURIComponent(provider)}`,
				method: "DELETE",
			}),
			invalidatesTags: (_r, _e, { teamID }) => [
				{ type: "TeamModelPolicies", id: `member:${teamID}` },
				{ type: "MemberTeamWorkspace", id: teamID },
			],
		}),
		listMemberTeamQuotas: builder.query<MemberTeamMemberQuotaListResponse, string>({
			query: (teamID) => ({ url: `${teamPath(teamID)}/quotas`, method: "GET" }),
			providesTags: (_r, _e, teamID) => [{ type: "MemberTeamWorkspace", id: teamID }],
		}),
		upsertMemberTeamQuota: builder.mutation<
			MemberTeamMemberQuotaUpsertResponse,
			{ teamID: string; userID: string; body: MemberTeamMemberQuotaUpsertRequest }
		>({
			query: ({ teamID, userID, body }) => ({
				url: `${teamPath(teamID)}/quotas/${encodeURIComponent(userID)}`,
				method: "PUT",
				body,
			}),
			invalidatesTags: (_r, _e, { teamID }) => [{ type: "MemberTeamWorkspace", id: teamID }, { type: "MemberSession" }],
		}),
		deleteMemberTeamQuota: builder.mutation<{ message: string }, { teamID: string; userID: string }>({
			query: ({ teamID, userID }) => ({
				url: `${teamPath(teamID)}/quotas/${encodeURIComponent(userID)}`,
				method: "DELETE",
			}),
			invalidatesTags: (_r, _e, { teamID }) => [{ type: "MemberTeamWorkspace", id: teamID }, { type: "MemberSession" }],
		}),
		listMemberTeamAlertEvents: builder.query<MemberTeamAlertEventsListResponse, { teamID: string } & MemberTeamAlertEventsListParams>({
			query: ({ teamID, state, severity, acknowledged, event, status, limit, offset }) => {
				const params: Record<string, string | number> = {};
				if (state) params.state = state;
				if (severity) params.severity = severity;
				if (acknowledged) params.acknowledged = acknowledged;
				if (event) params.event = event;
				if (status) params.status = status;
				if (limit !== undefined) params.limit = limit;
				if (offset !== undefined) params.offset = offset;
				return { url: `${teamPath(teamID)}/alert-events`, method: "GET", params };
			},
			providesTags: (_r, _e, { teamID }) => [{ type: "AlertEvents", id: `member-team:${teamID}` }],
		}),
		getMemberTeamAlertEvent: builder.query<AlertEvent, { teamID: string; eventID: string }>({
			query: ({ teamID, eventID }) => ({
				url: `${teamPath(teamID)}/alert-events/${encodeURIComponent(eventID)}`,
				method: "GET",
			}),
			providesTags: (_r, _e, { teamID, eventID }) => [
				{ type: "AlertEvents", id: `member-team:${teamID}` },
				{ type: "AlertEvents", id: eventID },
			],
		}),
		ackMemberTeamAlertEvent: builder.mutation<AlertEvent, { teamID: string; eventID: string }>({
			query: ({ teamID, eventID }) => ({
				url: `${teamPath(teamID)}/alert-events/${encodeURIComponent(eventID)}/ack`,
				method: "POST",
			}),
			invalidatesTags: (_r, _e, { teamID, eventID }) => [
				{ type: "AlertEvents", id: `member-team:${teamID}` },
				{ type: "AlertEvents", id: eventID },
			],
		}),
		silenceMemberTeamAlertEvent: builder.mutation<AlertEvent, { teamID: string; eventID: string; body: AlertEventSilenceRequest }>({
			query: ({ teamID, eventID, body }) => ({
				url: `${teamPath(teamID)}/alert-events/${encodeURIComponent(eventID)}/silence`,
				method: "POST",
				body,
			}),
			invalidatesTags: (_r, _e, { teamID, eventID }) => [
				{ type: "AlertEvents", id: `member-team:${teamID}` },
				{ type: "AlertEvents", id: eventID },
			],
		}),
		listMemberTeamAuditLogs: builder.query<AuditLogListResponse, { teamID: string } & AuditLogListParams>({
			query: ({ teamID, ...params }) => {
				const out: Record<string, string | number> = {};
				if (params.action) out.action = params.action;
				if (params.actor_type) out.actor_type = params.actor_type;
				if (params.actor_id) out.actor_id = params.actor_id;
				if (params.actor_email) out.actor_email = params.actor_email;
				if (params.target_type) out.target_type = params.target_type;
				if (params.target_id) out.target_id = params.target_id;
				if (params.start_time) out.start_time = params.start_time;
				if (params.end_time) out.end_time = params.end_time;
				if (params.limit !== undefined) out.limit = params.limit;
				if (params.offset !== undefined) out.offset = params.offset;
				return { url: `${teamPath(teamID)}/audit-logs`, method: "GET", params: out };
			},
			providesTags: (_r, _e, { teamID }) => [{ type: "MemberTeamWorkspace", id: `audit:${teamID}` }],
		}),
		getMemberTeamAuditLog: builder.query<AuditLogDetailResponse, { teamID: string; auditID: string }>({
			query: ({ teamID, auditID }) => ({
				url: `${teamPath(teamID)}/audit-logs/${encodeURIComponent(auditID)}`,
				method: "GET",
			}),
		}),
		listMemberTeamAlertRules: builder.query<MemberTeamAlertRulesListResponse, { teamID: string } & MemberTeamAlertRulesListParams>({
			query: ({ teamID, severity, status, limit, offset }) => {
				const params: Record<string, string | number> = {};
				if (severity) params.severity = severity;
				if (status) params.status = status;
				if (limit !== undefined) params.limit = limit;
				if (offset !== undefined) params.offset = offset;
				return { url: `${teamPath(teamID)}/alert-rules`, method: "GET", params };
			},
			providesTags: (_r, _e, { teamID }) => [{ type: "MemberTeamWorkspace", id: `alerts:${teamID}` }],
		}),
	}),
});

export const {
	useGetMemberTeamOverviewQuery,
	useListMemberTeamMembersQuery,
	useUpdateMemberTeamMemberRoleMutation,
	useRemoveMemberTeamMemberMutation,
	useListMemberTeamInvitationsQuery,
	useCreateMemberTeamInvitationMutation,
	useBatchCreateMemberTeamInvitationsMutation,
	useResendMemberTeamInvitationMutation,
	useRevokeMemberTeamInvitationMutation,
	useListMemberTeamKeyRequestsQuery,
	useApproveMemberTeamKeyRequestMutation,
	useRejectMemberTeamKeyRequestMutation,
	useListMemberTeamModelPoliciesQuery,
	useUpsertMemberTeamModelPolicyMutation,
	useDeleteMemberTeamModelPolicyMutation,
	useListMemberTeamQuotasQuery,
	useUpsertMemberTeamQuotaMutation,
	useDeleteMemberTeamQuotaMutation,
	useListMemberTeamAlertEventsQuery,
	useGetMemberTeamAlertEventQuery,
	useAckMemberTeamAlertEventMutation,
	useSilenceMemberTeamAlertEventMutation,
	useListMemberTeamAlertRulesQuery,
	useListMemberTeamAuditLogsQuery,
	useGetMemberTeamAuditLogQuery,
} = memberTeamWorkspaceApi;