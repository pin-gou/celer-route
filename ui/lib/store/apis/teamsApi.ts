import { baseApi } from "./baseApi";

// Team-detail surface for /workspace/governance/teams/[id]. Re-uses the
// existing teams types from governanceApi for read paths; only the
// team-scoped endpoints Batch C-D needs (members list + invitation CRUD)
// live here. Members list is a new handler added in Batch C-D
// (handlers/invitations.go:listTeamMembers).

export interface TeamMember {
	id: string;
	team_id: string;
	user_id: string;
	role_in_team: string;
	status: "invited" | "active" | "removed";
	joined_at: string;
	email?: string;
	display_name?: string;
	user_status?: "pending" | "active" | "disabled";
}

export interface TeamMemberListResponse {
	members: TeamMember[];
	total: number;
}

export interface EmailDeliveryStatus {
	event_type?: string;
	status: string;
	reason?: string;
	delivery_id?: string;
	attempts?: number;
	last_error?: string;
	next_retry_at?: string | null;
	sent_at?: string | null;
	updated_at?: string | null;
}

export interface TeamInvitation {
	id: string;
	team_id: string;
	email: string;
	role_in_team: string;
	status: "pending" | "accepted" | "declined" | "revoked" | "expired";
	/** True when the underlying row is still pending (e.g. past-expiry pending can be resent). */
	resendable?: boolean;
	token?: string;
	expires_at: string;
	created_at: string;
	accepted_at?: string | null;
	/** Additive transactional email delivery state (queued/sent/failed/disabled/not_configured/not_sent). */
	email_status?: string;
	email_delivery?: EmailDeliveryStatus;
}

export interface TeamInvitationListResponse {
	invitations: TeamInvitation[];
	total: number;
	limit: number;
	offset: number;
}

export type TeamRole = "owner" | "admin" | "member";

export interface CreateTeamInvitationRequest {
	email: string;
	role?: TeamRole;
	ttl_seconds?: number;
}

export interface CreateTeamInvitationResponse {
	invitation: TeamInvitation;
	link: string;
	token: string;
	email_status?: string;
	email_delivery?: EmailDeliveryStatus;
}

export interface ResendTeamInvitationResponse {
	token: string;
	link: string;
	expires_at: string;
	email_status?: string;
	email_delivery?: EmailDeliveryStatus;
}

export const teamsApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		listTeamMembers: builder.query<TeamMemberListResponse, string>({
			query: (teamID) => ({ url: `/governance/teams/${encodeURIComponent(teamID)}/members`, method: "GET" }),
			providesTags: (_r, _e, teamID) => [{ type: "TeamMembers", id: teamID }],
		}),

		listTeamInvitations: builder.query<TeamInvitationListResponse, { teamID: string; status?: string }>({
			query: ({ teamID, status }) => ({
				url: `/governance/teams/${encodeURIComponent(teamID)}/invitations`,
				method: "GET",
				params: status ? { status } : {},
			}),
			providesTags: (_r, _e, { teamID }) => [{ type: "TeamInvitations", id: teamID }],
		}),

		createTeamInvitation: builder.mutation<CreateTeamInvitationResponse, { teamID: string; body: CreateTeamInvitationRequest }>({
			query: ({ teamID, body }) => ({
				url: `/governance/teams/${encodeURIComponent(teamID)}/invitations`,
				method: "POST",
				body,
			}),
			invalidatesTags: (_r, _e, { teamID }) => [
				{ type: "TeamInvitations", id: teamID },
				{ type: "TeamMembers", id: teamID },
			],
		}),

		revokeTeamInvitation: builder.mutation<{ invitation: TeamInvitation }, { teamID: string; invitationID: string }>({
			query: ({ teamID, invitationID }) => ({
				url: `/governance/teams/${encodeURIComponent(teamID)}/invitations/${encodeURIComponent(invitationID)}/revoke`,
				method: "POST",
			}),
			invalidatesTags: (_r, _e, { teamID }) => [{ type: "TeamInvitations", id: teamID }],
		}),

		// POST .../invitations/{inv_id}/resend. Only pending invitations can be
		// resent (409 otherwise); the backend rotates the token and resets expiry
		// to now + 7d, so the list must refetch to show the new token/expiry.
		resendTeamInvitation: builder.mutation<ResendTeamInvitationResponse, { teamID: string; invitationID: string }>({
			query: ({ teamID, invitationID }) => ({
				url: `/governance/teams/${encodeURIComponent(teamID)}/invitations/${encodeURIComponent(invitationID)}/resend`,
				method: "POST",
			}),
			invalidatesTags: (_r, _e, { teamID }) => [{ type: "TeamInvitations", id: teamID }],
		}),

		// PUT .../members/{user_id}. owner/admin/member are all accepted; the
		// backend rejects demoting the last active owner with 409.
		updateTeamMemberRole: builder.mutation<
			{ message: string; member: TeamMember },
			{ teamID: string; userID: string; role_in_team: TeamRole }
		>({
			query: ({ teamID, userID, role_in_team }) => ({
				url: `/governance/teams/${encodeURIComponent(teamID)}/members/${encodeURIComponent(userID)}`,
				method: "PUT",
				body: { role_in_team },
			}),
			invalidatesTags: (_r, _e, { teamID }) => [{ type: "TeamMembers", id: teamID }],
		}),

		// DELETE .../members/{user_id}. Offboarding is a soft delete and also
		// deactivates the member's team-scoped API keys, so the key list must be
		// invalidated alongside the roster.
		removeTeamMember: builder.mutation<{ message: string; disabled_virtual_keys: string[] }, { teamID: string; userID: string }>({
			query: ({ teamID, userID }) => ({
				url: `/governance/teams/${encodeURIComponent(teamID)}/members/${encodeURIComponent(userID)}`,
				method: "DELETE",
			}),
			invalidatesTags: (_r, _e, { teamID }) => [{ type: "TeamMembers", id: teamID }, { type: "VirtualKeys" }],
		}),
	}),
});

export const {
	useListTeamMembersQuery,
	useListTeamInvitationsQuery,
	useCreateTeamInvitationMutation,
	useRevokeTeamInvitationMutation,
	useResendTeamInvitationMutation,
	useUpdateTeamMemberRoleMutation,
	useRemoveTeamMemberMutation,
} = teamsApi;