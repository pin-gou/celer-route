import { baseApi } from "./baseApi";

// Member invitation inbox (J4): /api/member/invitations*
// All endpoints use the member session cookie. The server matches invitations
// by the authenticated member's normalized email and purpose=team_invite, and
// never returns invitation tokens or links.

export type MemberInvitationStatus = "pending" | "accepted" | "declined" | "revoked" | "expired";

export interface MemberInvitationInviter {
	display_name: string;
	kind?: "member" | "admin" | "unknown" | string;
}

export interface MemberInvitation {
	id: string;
	team_id: string;
	team_name: string;
	role_in_team: string;
	inviter: MemberInvitationInviter;
	status: MemberInvitationStatus;
	actionable: boolean;
	can_accept: boolean;
	can_decline: boolean;
	created_at: string;
	expires_at: string;
}

export type MemberInvitationStatusFilter = MemberInvitationStatus | "all";

export interface MemberInvitationListParams {
	status?: MemberInvitationStatusFilter;
	limit?: number;
	offset?: number;
}

export interface MemberInvitationListResponse {
	invitations: MemberInvitation[];
	total: number;
	pending_count: number;
	limit: number;
	offset: number;
}

export interface MemberInvitationAcceptResponse {
	message: string;
	team_id: string;
	team_name: string;
	role_in_team: string;
	existing_account?: boolean;
	accepted_via?: string;
}

export interface MemberInvitationDeclineResponse {
	message: string;
	team_id?: string;
	status?: MemberInvitationStatus;
}

export const memberInvitationsApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		listMemberInvitations: builder.query<MemberInvitationListResponse, MemberInvitationListParams | void>({
			query: (params) => {
				const out: Record<string, string | number> = {};
				if (params?.status) out.status = params.status;
				if (params?.limit !== undefined) out.limit = params.limit;
				if (params?.offset !== undefined) out.offset = params.offset;
				return { url: "/member/invitations", method: "GET", params: out };
			},
			providesTags: (result) =>
				result
					? [
							...result.invitations.map((inv) => ({ type: "MemberInvitations" as const, id: inv.id })),
							{ type: "MemberInvitations" as const, id: "LIST" },
						]
					: [{ type: "MemberInvitations" as const, id: "LIST" }],
		}),
		acceptMemberInvitation: builder.mutation<MemberInvitationAcceptResponse, string>({
			query: (id) => ({
				url: `/member/invitations/${encodeURIComponent(id)}/accept`,
				method: "POST",
			}),
			invalidatesTags: (_result, _error, id) => [
				{ type: "MemberInvitations", id },
				{ type: "MemberInvitations", id: "LIST" },
				"MemberSession",
				"MemberTeamWorkspace",
			],
		}),
		declineMemberInvitation: builder.mutation<MemberInvitationDeclineResponse, string>({
			query: (id) => ({
				url: `/member/invitations/${encodeURIComponent(id)}/decline`,
				method: "POST",
			}),
			invalidatesTags: (_result, _error, id) => [
				{ type: "MemberInvitations", id },
				{ type: "MemberInvitations", id: "LIST" },
			],
		}),
	}),
});

export const { useListMemberInvitationsQuery, useAcceptMemberInvitationMutation, useDeclineMemberInvitationMutation } =
	memberInvitationsApi;