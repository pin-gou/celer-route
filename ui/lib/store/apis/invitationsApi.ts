import { baseApi } from "./baseApi";

// Public invitation-accept surface for /invite/$token. All endpoints are
// unauthenticated: the token in the path is the proof of authorization, and
// the accept page must work before the invitee has any session.

export type InvitationStatus = "pending" | "accepted" | "declined" | "expired" | "revoked";

export interface PublicInvitation {
	team_id: string;
	team_name?: string;
	role_in_team: string;
	status: InvitationStatus;
	expires_at: string;
	/** Additive account hint (only visible to token holders). */
	existing_account?: boolean;
	requires_current_password?: boolean;
}

export interface InvitationByTokenResponse {
	invitation: PublicInvitation;
	usable: boolean;
}

export interface AcceptInvitationRequest {
	password?: string;
	current_password?: string;
	display_name?: string;
}

export interface AcceptedInvitationUser {
	id: string;
	email: string;
	display_name: string;
	status: string;
	role: string;
}

export interface AcceptInvitationResponse {
	message: string;
	user?: AcceptedInvitationUser;
	team_id: string;
	/** Additive J3 onboarding hint: resolved team name and granted team role. */
	team_name?: string;
	role_in_team?: string;
	existing_account?: boolean;
	accepted_via?: string;
}

export interface DeclineInvitationResponse {
	message: string;
}

export const invitationsApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		getInvitationByToken: builder.query<InvitationByTokenResponse, string>({
			query: (token) => ({
				url: `/invitations/${encodeURIComponent(token)}`,
				method: "GET",
			}),
		}),

		acceptInvitation: builder.mutation<AcceptInvitationResponse, { token: string; body: AcceptInvitationRequest }>({
			query: ({ token, body }) => ({
				url: `/invitations/${encodeURIComponent(token)}/accept`,
				method: "POST",
				body,
			}),
		}),

		declineInvitation: builder.mutation<DeclineInvitationResponse, string>({
			query: (token) => ({
				url: `/invitations/${encodeURIComponent(token)}/decline`,
				method: "POST",
			}),
		}),
	}),
});

export const { useGetInvitationByTokenQuery, useAcceptInvitationMutation, useDeclineInvitationMutation } = invitationsApi;