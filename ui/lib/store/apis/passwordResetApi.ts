import { baseApi } from "./baseApi";

// Public password-reset token surface (/reset-password/$token). All endpoints
// are unauthenticated: the token in the path is the proof of authorization.
// Password-reset tokens are disjoint from team invitation tokens.

export interface PublicPasswordReset {
	status: "pending" | "accepted" | "declined" | "expired" | "revoked";
	expires_at: string;
}

export interface PasswordResetByTokenResponse {
	password_reset: PublicPasswordReset;
	usable: boolean;
}

export interface AcceptPasswordResetResponse {
	message: string;
	user?: { id: string; email: string; display_name: string; status: string; role: string };
}

export interface DeclinePasswordResetResponse {
	message: string;
}

export const passwordResetApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		getPasswordResetByToken: builder.query<PasswordResetByTokenResponse, string>({
			query: (token) => ({
				url: `/password-resets/${encodeURIComponent(token)}`,
				method: "GET",
			}),
		}),

		acceptPasswordReset: builder.mutation<AcceptPasswordResetResponse, { token: string; password: string }>({
			query: ({ token, password }) => ({
				url: `/password-resets/${encodeURIComponent(token)}/accept`,
				method: "POST",
				body: { password },
			}),
		}),

		declinePasswordReset: builder.mutation<DeclinePasswordResetResponse, string>({
			query: (token) => ({
				url: `/password-resets/${encodeURIComponent(token)}/decline`,
				method: "POST",
			}),
		}),
	}),
});

export const { useGetPasswordResetByTokenQuery, useAcceptPasswordResetMutation, useDeclinePasswordResetMutation } = passwordResetApi;