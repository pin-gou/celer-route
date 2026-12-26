import { baseApi, clearAuthStorage } from "./baseApi";

export interface LoginRequest {
	username: string;
	password: string;
	totp_code?: string;
}

export interface LoginResponse {
	message: string;
	role?: string;
	legacy?: boolean;
	user?: import("./adminSecurityApi").AdminAccount;
	totp_required?: boolean;
	challenge_token?: string;
}

export interface IsAuthEnabledResponse {
	is_auth_enabled: boolean;
	has_valid_token: boolean;
	auth_type?: "sso" | "password" | "none";
}

export interface LogoutResponse {
	message: string;
}

// Member session — Phase 1 identity.
// The cookie that backs it is distinct from the admin "token" cookie
// (server cookie name `bf_member_session`); admin and member sessions
// can therefore coexist on the same browser without colliding. The
// `/api/member/auth-status` endpoint intentionally returns 200 (not
// 401) on a missing cookie so the SPA can call it unconditionally
// without surfacing an error in the network panel. The member portal
// lives under /member/* (login is /member, signed-in landing /member/home).
export interface MemberLoginRequest {
	email: string;
	password: string;
}

export interface MemberUserView {
	id: string;
	email: string;
	display_name: string;
	status: "pending" | "active" | "disabled";
	role: "admin" | "member";
	last_login_at: string | null;
	created_at: string;
	updated_at: string;
}

export interface MemberTeamMembership {
	id: string;
	name: string;
	role: string;
	/** Active / invited / removed — present on the raw membership shape. */
	status?: string;
	team_id?: string;
	team_name?: string;
	role_in_team?: string;
}

// GET /api/member/teams — teams the member is not already an active member of.
// The join_team request picker uses this list; only id + name are exposed.
export interface MemberJoinableTeamsResponse {
	teams: { id: string; name: string }[];
}

// DELETE /api/member/teams/{team_id} — member self-leave. On success the
// membership becomes status=removed and every team-scoped VK owned by the
// member for that team is deactivated; the response lists those key ids.
export interface LeaveMemberTeamResponse {
	message: string;
	disabled_virtual_keys: string[];
}

export interface MemberLoginResponse {
	message: string;
	user: MemberUserView;
}

export interface MemberMeResponse {
	user: MemberUserView;
	teams: MemberTeamMembership[];
	is_admin: boolean;
}

export interface MemberAuthStatusResponse {
	authenticated: boolean;
	auth_type: string;
}

// Member self-service account endpoints (Phase 6). Profile updates only
// accept display_name — email/role/status are deliberately not editable by
// the member. Password change and logout-all both revoke every member
// session for the caller and clear the cookie server-side.
export interface UpdateMemberProfileRequest {
	display_name: string;
}

export interface UpdateMemberProfileResponse {
	user: MemberUserView;
}

export interface ChangeMemberPasswordRequest {
	current_password: string;
	new_password: string;
}

export interface MemberAccountMessageResponse {
	message: string;
}

// Phase-2 portal surfaces. Wire shape mirrors
// transports/celer-route-http/handlers/memberportal.go exactly so the
// member portal views can render against the live store without any
// field-by-field rename churn.
export interface MemberVirtualKey {
	id: string;
	name: string;
	/** Set when the key is owned by a team (legacy assignment). */
	team_id: string | null;
	/** Set when the key inherits a team's governance (self-service keys). */
	scope_team_id: string | null;
	/** Display name of the governing team; empty when the key has no team. */
	team_name: string;
	is_active: boolean;
	expires_at: string | null;
	updated_at: string;
}

export interface MemberInactiveVirtualKey extends MemberVirtualKey {
	/** Why the key is no longer active; disabled takes precedence over expired. */
	status: "disabled" | "expired";
}

export interface MemberVirtualKeysResponse {
	virtual_keys: MemberVirtualKey[];
	count: number;
	/** Additive read-only partition of disabled/expired keys owned by the member. */
	inactive_virtual_keys?: MemberInactiveVirtualKey[];
}

// POST /api/member/virtual-keys — self-service creation from the team's
// shared provider configuration. Identity comes from the member session;
// only routing hints are accepted. `value` is plaintext in the 201
// response and is never returned again, so the UI must show it once. The
// 201 virtual_key payload is deliberately trimmed (R9): it never carries
// provider key metadata, MCP configs or internal columns.
export interface CreateMemberVirtualKeyRequest {
	name?: string;
	team_id?: string;
	/** RFC3339 timestamp; omitted means the key never expires. */
	expires_at?: string;
}

// One-time reveal shape shared by member create (201) and rotate responses.
// Mirrors handlers.memberVirtualKeySecretView: basic identifying/ownership
// fields plus the plaintext value — no provider_configs/keys/mcp_configs/
// config_hash metadata. Optional fields keep older gateway responses usable.
export interface MemberVirtualKeyCreated {
	id: string;
	name: string;
	value: string;
	team_id: string | null;
	scope_team_id?: string | null;
	team_name?: string;
	is_active?: boolean;
	expires_at: string | null;
	updated_at?: string;
}

export interface CreateMemberVirtualKeyResponse {
	message: string;
	virtual_key: MemberVirtualKeyCreated;
}

// POST /api/member/virtual-keys/{vk_id}/rotate — returns the newly generated
// plaintext value exactly once. Ownership is enforced server-side; missing and
// foreign keys both collapse to 404.
export interface RotateMemberVirtualKeyResponse {
	message: string;
	virtual_key: MemberVirtualKeyCreated;
}

// POST /api/member/virtual-keys/{vk_id}/disable — idempotent; the response
// carries only basic fields (never the secret value).
export interface DisableMemberVirtualKeyResponse {
	message: string;
	virtual_key: MemberVirtualKey;
}

export interface MemberVirtualKeyQuotaResponse {
	virtual_key_id: string;
	name: string;
	is_active: boolean;
	team_id: string | null;
	expires_at: string | null;
}

export interface MemberUsageBucket {
	timestamp: string;
	total_cost?: number;
	by_model?: Record<string, number>;
	prompt_tokens?: number;
	completion_tokens?: number;
	total_tokens?: number;
	count?: number;
	success?: number;
	error?: number;
}

export interface MemberUsageResponse {
	user_id: string;
	email: string;
	last_login_at: string | null;
	usage: {
		vk_count?: number;
		period_start?: string;
		period_end?: string;
		total_cost?: number;
		cost_buckets?: MemberUsageBucket[];
		bucket_size_seconds?: number;
		models?: string[];
		prompt_tokens?: number;
		completion_tokens?: number;
		total_tokens?: number;
		token_buckets?: MemberUsageBucket[];
		request_count?: number;
	};
}

// Member quota wire shapes mirror GET /api/member/quota. The budget embeds
// TableBudget fields flat; per_model_usage is only populated when the gateway
// has log persistence.
export interface MemberQuotaModelSpend {
	model: string;
	provider?: string;
	total_requests: number;
	total_tokens: number;
	total_cost: number;
}

export interface MemberQuotaBudget {
	id: string;
	max_limit: number;
	reset_duration: string;
	current_usage: number;
	last_reset?: string;
	per_model_usage?: MemberQuotaModelSpend[];
}

export interface MemberQuotaScope {
	model_config_id: string;
	model_name: string;
	provider: string | null;
	budgets: MemberQuotaBudget[];
	rate_limit?: {
		id: string;
		token_max_limit?: number;
		token_reset_duration?: string;
		request_max_limit?: number;
		request_reset_duration?: string;
	} | null;
}

export interface MemberTeamQuotaBudget {
	id: string;
	max_limit: number;
	current_usage: number;
	reset_duration: string;
	last_reset?: string;
}

// Read-only waterline of a team's shared budget (GET /api/member/quota
// team_scopes). Only active teams are returned; provider key metadata is
// never exposed on this shape.
export interface MemberTeamQuotaScope {
	team_id: string;
	team_name: string;
	budgets: MemberTeamQuotaBudget[];
	rate_limit?: {
		id: string;
		token_max_limit?: number;
		token_reset_duration?: string;
		request_max_limit?: number;
		request_reset_duration?: string;
	} | null;
}

// D5 team-scoped member quota visible to the member only for active teams
// they currently belong to. Additional limit on top of the personal total.
export interface MemberTeamScopedQuota {
	quota_id: string;
	team_id: string;
	team_name: string;
	max_limit: number;
	current_usage: number;
	reset_duration: string;
	last_reset?: string;
	updated_at?: string;
}

export interface MemberQuotaResponse {
	user_id: string;
	scopes: MemberQuotaScope[];
	team_scopes?: MemberTeamQuotaScope[];
	team_member_quotas?: MemberTeamScopedQuota[];
	team_member_quota_note?: string;
	note: string;
}

// Per-team provider/model constraints derived from the team's shared template
// key and model policies. Provider keys are never included — only the
// effective allowed/blacklisted model lists and whether the template can issue
// working member keys yet.
export interface MemberTeamProviderAccess {
	provider: string;
	allowed_models: string[];
	blacklisted_models: string[];
}

export interface MemberTeamAccess {
	team_id: string;
	team_name: string;
	shared_config_ready: boolean;
	providers: MemberTeamProviderAccess[];
}

export interface MemberModelTeamRef {
	team_id: string;
	team_name: string;
}

export interface MemberModelCapabilities {
	modality?: string;
	input_modalities?: string[];
	output_modalities?: string[];
	supported_parameters?: string[];
	tools?: boolean;
	tool_choice?: boolean;
	vision?: boolean;
}

export interface MemberModelPricing {
	currency: string;
	basis: string;
	input_per_token?: string;
	output_per_token?: string;
	input_cache_read_per_token?: string;
	input_cache_write_per_token?: string;
	request_per_call?: string;
}

export interface MemberModelEntry {
	id: string;
	model: string;
	provider: string;
	provider_display_name: string;
	teams: MemberModelTeamRef[];
	context_length?: number;
	max_input_tokens?: number;
	max_output_tokens?: number;
	is_deprecated?: boolean;
	capabilities?: MemberModelCapabilities;
	pricing?: MemberModelPricing;
}

export interface MemberModelTeamSummary {
	team_id: string;
	team_name: string;
	shared_config_ready: boolean;
	provider_count: number;
	model_count: number;
}

export interface MemberModelsResponse {
	models: MemberModelEntry[];
	total: number;
	teams: MemberModelTeamSummary[];
	pricing_note: string;
	availability_note: string;
}

export interface MemberSetupGuideErrorCode {
	status: number;
	code: string;
	meaning: string;
}

export interface MemberSetupGuideClientConfig {
	id: string;
	label: string;
	language: string;
	snippet: string;
}

export interface MemberSetupGuideResponse {
	base_url: string;
	compatible_with: "openai";
	available_keys: { id: string; name: string }[];
	example_request: string;
	docs: string;
	team_access?: MemberTeamAccess[];
	// Additive P3 fields (existing fields above stay compatible).
	models?: MemberModelEntry[];
	teams?: MemberModelTeamSummary[];
	model_naming?: {
		format: string;
		description: string;
		examples?: string[];
	};
	error_codes?: MemberSetupGuideErrorCode[];
	client_configs?: MemberSetupGuideClientConfig[];
	pricing_note?: string;
	models_note?: string;
}

export const sessionApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		// Check if auth is enabled
		isAuthEnabled: builder.query<IsAuthEnabledResponse, void>({
			query: () => ({
				url: "/session/is-auth-enabled",
				method: "GET",
			}),
			providesTags: ["Sessions"],
		}),
		// Login endpoint
		login: builder.mutation<LoginResponse, LoginRequest>({
			query: (credentials) => ({
				url: "/session/login",
				method: "POST",
				body: credentials,
			}),
			invalidatesTags: ["Sessions"],
		}),

		// Logout endpoint
		logout: builder.mutation<LogoutResponse, void>({
			async queryFn(_arg, _api, _extraOptions, baseQuery) {
				const passwordLogout = await baseQuery({
					url: "/session/logout",
					method: "POST",
				});

				const oauthLogout = await baseQuery({
					url: "/scim/oauth/logout",
					method: "POST",
				});

				if (passwordLogout.error && oauthLogout.error) {
					return { error: oauthLogout.error };
				}

				return { data: { message: "Logout successful" } };
			},
			// After logout, clear token and all cached data
			async onQueryStarted(arg, { dispatch, queryFulfilled }) {
				try {
					await queryFulfilled;
				} catch {
				} finally {
					clearAuthStorage();
					dispatch(baseApi.util.resetApiState());
				}
			},
			invalidatesTags: ["Sessions", "Config", "Providers", "Logs", "VirtualKeys", "Teams", "Customers", "Budgets", "RateLimits"],
		}),

		// ── Member session ───────────────────────────────────────────────
		// Member auth status — returns 200 always; `authenticated` carries the signal.
		memberAuthStatus: builder.query<MemberAuthStatusResponse, void>({
			query: () => ({ url: "/member/auth-status", method: "GET" }),
			providesTags: ["MemberSession"],
		}),
		memberLogin: builder.mutation<MemberLoginResponse, MemberLoginRequest>({
			query: (body) => ({ url: "/member/login", method: "POST", body }),
			invalidatesTags: ["MemberSession"],
		}),
		memberLogout: builder.mutation<{ message: string }, void>({
			query: () => ({ url: "/member/logout", method: "POST" }),
			invalidatesTags: ["MemberSession"],
		}),
		memberMe: builder.query<MemberMeResponse, void>({
			query: () => ({ url: "/member/me", method: "GET" }),
			providesTags: ["MemberSession"],
		}),
		// PUT /api/member/me — update the signed-in member's display_name.
		// MemberSession is invalidated so /member/me (and the shell header)
		// refresh immediately.
		updateMemberProfile: builder.mutation<UpdateMemberProfileResponse, UpdateMemberProfileRequest>({
			query: (body) => ({ url: "/member/me", method: "PUT", body }),
			invalidatesTags: ["MemberSession"],
		}),
		// POST /api/member/me/password — verifies current_password, changes
		// the hash, revokes all member sessions and clears the cookie. Cache
		// is reset because the caller must sign in again.
		changeMemberPassword: builder.mutation<MemberAccountMessageResponse, ChangeMemberPasswordRequest>({
			query: (body) => ({ url: "/member/me/password", method: "POST", body }),
			async onQueryStarted(_arg, { dispatch, queryFulfilled }) {
				try {
					await queryFulfilled;
				} catch {
					return;
				}
				dispatch(baseApi.util.resetApiState());
			},
		}),
		// POST /api/member/me/logout-all — revoke every member session for
		// the caller across devices and clear the cookie.
		memberLogoutAll: builder.mutation<MemberAccountMessageResponse, void>({
			query: () => ({ url: "/member/me/logout-all", method: "POST" }),
			async onQueryStarted(_arg, { dispatch, queryFulfilled }) {
				try {
					await queryFulfilled;
				} catch {
					return;
				}
				dispatch(baseApi.util.resetApiState());
			},
		}),
		memberJoinableTeams: builder.query<MemberJoinableTeamsResponse, void>({
			query: () => ({ url: "/member/teams", method: "GET" }),
			providesTags: ["MemberSession"],
		}),
		// DELETE /api/member/teams/{team_id} — leave a team. Invalidates the
		// member profile (teams list) and the key list so deactivated
		// team-scoped keys disappear immediately; usage/quota/setup-guide all
		// carry MemberSession too.
		leaveMemberTeam: builder.mutation<LeaveMemberTeamResponse, { teamID: string }>({
			query: ({ teamID }) => ({ url: `/member/teams/${encodeURIComponent(teamID)}`, method: "DELETE" }),
			invalidatesTags: ["MemberSession", "MemberVirtualKeys"],
		}),
		// ── Member portal surfaces (Phase-2 P0 unlock) ───────────────
		// GET /api/member/virtual-keys — list the active, non-expired
		// VKs owned by the current member plus the additive
		// inactive_virtual_keys partition (disabled/expired, read-only).
		// Provider-key metadata is stripped server-side; the response
		// never carries a value.
		memberVirtualKeys: builder.query<MemberVirtualKeysResponse, void>({
			query: () => ({ url: "/member/virtual-keys", method: "GET" }),
			providesTags: ["MemberSession", "MemberVirtualKeys"],
		}),
		// POST /api/member/virtual-keys — create a VK that inherits the
		// chosen team's shared provider configuration. The member tag is
		// invalidated so /member/me-derived state and the key list refresh
		// together (the list query is tagged with MemberSession).
		createMemberVirtualKey: builder.mutation<CreateMemberVirtualKeyResponse, CreateMemberVirtualKeyRequest>({
			query: (body) => ({ url: "/member/virtual-keys", method: "POST", body }),
			invalidatesTags: ["MemberSession", "MemberVirtualKeys"],
		}),
		// POST /api/member/virtual-keys/{vk_id}/rotate — only the owning
		// member may rotate; the new value is returned once in the response.
		rotateMemberVirtualKey: builder.mutation<RotateMemberVirtualKeyResponse, { vkID: string }>({
			query: ({ vkID }) => ({ url: `/member/virtual-keys/${encodeURIComponent(vkID)}/rotate`, method: "POST" }),
			invalidatesTags: ["MemberVirtualKeys"],
		}),
		// POST /api/member/virtual-keys/{vk_id}/disable — idempotent; refresh
		// the key list plus broader member views (usage/quota/setup guide).
		disableMemberVirtualKey: builder.mutation<DisableMemberVirtualKeyResponse, { vkID: string }>({
			query: ({ vkID }) => ({ url: `/member/virtual-keys/${encodeURIComponent(vkID)}/disable`, method: "POST" }),
			invalidatesTags: ["MemberVirtualKeys", "MemberSession"],
		}),
		// GET /api/member/virtual-keys/{vk_id}/quota — single-VK
		// ownership + lifetime. The handler collapses 404 for both
		// "missing" and "not yours" so this client treats anything
		// non-200 as "not visible to me".
		memberVirtualKeyQuota: builder.query<MemberVirtualKeyQuotaResponse, { vkID: string }>({
			query: ({ vkID }) => ({ url: `/member/virtual-keys/${encodeURIComponent(vkID)}/quota`, method: "GET" }),
			providesTags: (_r, _e, { vkID }) => [{ type: "MemberSession", id: `vk-quota:${vkID}` }],
		}),
		// GET /api/member/usage — current month cost + token histograms
		// for the member's own VKs. Returns empty usage fields when the
		// log store is not configured or the member has no VKs.
		memberUsage: builder.query<MemberUsageResponse, void>({
			query: () => ({ url: "/member/usage", method: "GET" }),
			providesTags: ["MemberSession"],
		}),
		// GET /api/member/quota — the current member's user-scoped model
		// configs and their budget waterline. Identity is the member
		// session; no user id is accepted from the client.
		memberQuota: builder.query<MemberQuotaResponse, void>({
			query: () => ({ url: "/member/quota", method: "GET" }),
			providesTags: ["MemberSession"],
		}),
		// GET /api/member/setup-guide — base URL + available VKs +
		// a curl example. Always public-from-the-member's-perspective
		// (still behind memberMiddleware); no provider credentials.
		memberSetupGuide: builder.query<MemberSetupGuideResponse, void>({
			query: () => ({ url: "/member/setup-guide", method: "GET" }),
			providesTags: ["MemberSession"],
		}),
		// GET /api/member/models — effective models narrowed by active team
		// shared config + model policies, enriched with catalog metadata.
		memberModels: builder.query<MemberModelsResponse, void>({
			query: () => ({ url: "/member/models", method: "GET" }),
			providesTags: ["MemberSession"],
		}),
	}),
});

export const {
	useIsAuthEnabledQuery,
	useLoginMutation,
	useLogoutMutation,
	useMemberAuthStatusQuery,
	useMemberLoginMutation,
	useMemberLogoutMutation,
	useMemberMeQuery,
	useUpdateMemberProfileMutation,
	useChangeMemberPasswordMutation,
	useMemberLogoutAllMutation,
	useMemberJoinableTeamsQuery,
	useLeaveMemberTeamMutation,
	useMemberVirtualKeysQuery,
	useCreateMemberVirtualKeyMutation,
	useRotateMemberVirtualKeyMutation,
	useDisableMemberVirtualKeyMutation,
	useMemberVirtualKeyQuotaQuery,
	useMemberUsageQuery,
	useMemberQuotaQuery,
	useMemberSetupGuideQuery,
	useMemberModelsQuery,
} = sessionApi;