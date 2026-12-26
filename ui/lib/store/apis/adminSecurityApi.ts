import { baseApi } from "./baseApi";

export type AdminAccountRole = "platform-admin" | "operator" | "finance" | "auditor";
export type AdminAccountStatus = "active" | "disabled";

export interface AdminAccount {
	id: string;
	username: string;
	display_name: string;
	role: AdminAccountRole;
	status: AdminAccountStatus;
	totp_enabled: boolean;
	last_login_at: string | null;
	created_at: string;
	updated_at: string;
}

export interface AdminListParams {
	search?: string;
	role?: AdminAccountRole;
	status?: AdminAccountStatus;
	limit?: number;
	offset?: number;
}

export interface AdminListResponse {
	admin_users: AdminAccount[];
	total: number;
	limit: number;
	offset: number;
}

export interface CreateAdminAccountRequest {
	username: string;
	display_name?: string;
	password: string;
	role: AdminAccountRole;
}

export interface UpdateAdminAccountRequest {
	display_name?: string;
	role?: AdminAccountRole;
	status?: AdminAccountStatus;
}

export interface ResetAdminPasswordRequest {
	password?: string;
	generate?: boolean;
}

export interface ResetAdminPasswordResponse {
	message: string;
	revoked: boolean;
	temporary_password?: string;
}

export interface AdminSessionInfo {
	id: number;
	kind: "admin" | "member";
	actor_type: string;
	actor: string;
	user_id: string | null;
	token_masked: string;
	created_at: string;
	expires_at: string;
	current: boolean;
	expired: boolean;
}

export interface AdminSessionsListResponse {
	sessions: AdminSessionInfo[];
	total: number;
	limit: number;
	offset: number;
	scope: "all" | "self";
}

export interface AdminSessionMeResponse {
	authenticated: boolean;
	id: string;
	username: string;
	display_name: string;
	role: AdminAccountRole;
	permissions: string[];
	legacy_admin: boolean;
	auth_bypassed: boolean;
	is_platform_admin: boolean;
	totp_enabled: boolean;
	totp_available: boolean;
	auth_enabled?: boolean;
}

export interface Login2FARequest {
	challenge_token: string;
	code: string;
}

export interface Login2FAResponse {
	message: string;
	role?: string;
	user?: AdminAccount;
}

export interface ChangeAdminPasswordRequest {
	current_password: string;
	new_password: string;
}

export interface TotpSetupResponse {
	secret: string;
	otpauth_uri: string;
	issuer: string;
	account: string;
	digits: number;
	period: number;
	algorithm: string;
}

export interface TotpEnableResponse {
	message: string;
	enabled: boolean;
	backup_codes: string[];
}

export interface TotpDisableRequest {
	password: string;
	code: string;
}

export const adminSecurityApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		getAdminSessionMe: builder.query<AdminSessionMeResponse, void>({
			query: () => ({ url: "/session/me", method: "GET" }),
			providesTags: ["AdminSession"],
		}),
		login2FA: builder.mutation<Login2FAResponse, Login2FARequest>({
			query: (body) => ({ url: "/session/login/2fa", method: "POST", body }),
			invalidatesTags: ["AdminSession", "Sessions"],
		}),
		changeAdminPassword: builder.mutation<{ message: string; revoked_count: number }, ChangeAdminPasswordRequest>({
			query: (body) => ({ url: "/session/password", method: "POST", body }),
			invalidatesTags: ["AdminSession", "AdminSessions"],
		}),
		totpSetup: builder.mutation<TotpSetupResponse, void>({
			query: () => ({ url: "/session/2fa/setup", method: "POST" }),
			invalidatesTags: ["AdminSession"],
		}),
		totpEnable: builder.mutation<TotpEnableResponse, { code: string }>({
			query: (body) => ({ url: "/session/2fa/enable", method: "POST", body }),
			invalidatesTags: ["AdminSession"],
		}),
		totpDisable: builder.mutation<{ message: string; enabled: boolean }, TotpDisableRequest>({
			query: (body) => ({ url: "/session/2fa/disable", method: "POST", body }),
			invalidatesTags: ["AdminSession"],
		}),
		listAdminAccounts: builder.query<AdminListResponse, AdminListParams | void>({
			query: (params) => {
				const out: Record<string, string | number> = {};
				if (params?.search) out.search = params.search;
				if (params?.role) out.role = params.role;
				if (params?.status) out.status = params.status;
				if (params?.limit !== undefined) out.limit = params.limit;
				if (params?.offset !== undefined) out.offset = params.offset;
				return { url: "/admin-users", params: out };
			},
			providesTags: (result) =>
				result
					? [...result.admin_users.map((u) => ({ type: "AdminUsers" as const, id: u.id })), { type: "AdminUsers" as const, id: "LIST" }]
					: [{ type: "AdminUsers" as const, id: "LIST" }],
		}),
		createAdminAccount: builder.mutation<{ message: string; admin_user: AdminAccount }, CreateAdminAccountRequest>({
			query: (body) => ({ url: "/admin-users", method: "POST", body }),
			invalidatesTags: [{ type: "AdminUsers", id: "LIST" }],
		}),
		updateAdminAccount: builder.mutation<{ message: string; admin_user: AdminAccount }, { id: string; body: UpdateAdminAccountRequest }>({
			query: ({ id, body }) => ({ url: `/admin-users/${encodeURIComponent(id)}`, method: "PUT", body }),
			invalidatesTags: (_r, _err, { id }) => [
				{ type: "AdminUsers", id },
				{ type: "AdminUsers", id: "LIST" },
			],
		}),
		resetAdminPassword: builder.mutation<ResetAdminPasswordResponse, { id: string; body: ResetAdminPasswordRequest }>({
			query: ({ id, body }) => ({ url: `/admin-users/${encodeURIComponent(id)}/reset-password`, method: "POST", body }),
			invalidatesTags: (_r, _err, { id }) => [{ type: "AdminUsers", id }, { type: "AdminUsers", id: "LIST" }, "AdminSessions"],
		}),
		deleteAdminAccount: builder.mutation<{ message: string }, string>({
			query: (id) => ({ url: `/admin-users/${encodeURIComponent(id)}`, method: "DELETE" }),
			invalidatesTags: (_r, _err, id) => [{ type: "AdminUsers", id }, { type: "AdminUsers", id: "LIST" }, "AdminSessions"],
		}),
		listAdminSessions: builder.query<AdminSessionsListResponse, { kind?: "admin" | "member"; limit?: number; offset?: number } | void>({
			query: (params) => {
				const out: Record<string, string | number> = {};
				if (params?.kind) out.kind = params.kind;
				if (params?.limit !== undefined) out.limit = params.limit;
				if (params?.offset !== undefined) out.offset = params.offset;
				return { url: "/sessions", params: out };
			},
			providesTags: ["AdminSessions"],
		}),
		revokeAdminSession: builder.mutation<{ message: string; current: boolean; session_kind: string }, number>({
			query: (id) => ({ url: `/sessions/${id}`, method: "DELETE" }),
			invalidatesTags: ["AdminSessions"],
		}),
		revokeOtherAdminSessions: builder.mutation<{ message: string; revoked_count: number }, void>({
			query: () => ({ url: "/sessions/revoke-others", method: "POST" }),
			invalidatesTags: ["AdminSessions"],
		}),
	}),
});

export const {
	useGetAdminSessionMeQuery,
	useLogin2FAMutation,
	useChangeAdminPasswordMutation,
	useTotpSetupMutation,
	useTotpEnableMutation,
	useTotpDisableMutation,
	useListAdminAccountsQuery,
	useCreateAdminAccountMutation,
	useUpdateAdminAccountMutation,
	useResetAdminPasswordMutation,
	useDeleteAdminAccountMutation,
	useListAdminSessionsQuery,
	useRevokeAdminSessionMutation,
	useRevokeOtherAdminSessionsMutation,
} = adminSecurityApi;