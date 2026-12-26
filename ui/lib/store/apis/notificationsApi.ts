import { baseApi } from "./baseApi";

// In-app notification center (P2b / D4). Member endpoints use the member
// session cookie and only ever see audience='user' rows owned by the caller;
// admin endpoints use audience='admin'. Links are server-validated internal
// paths and the UI still applies its own same-origin whitelist before
// navigating.

export type NotificationAudience = "user" | "admin";

export interface NotificationItem {
	id: string;
	audience: NotificationAudience | string;
	user_id: string | null;
	team_id: string | null;
	kind: string;
	title: string;
	body: string;
	link: string | null;
	target_id: string | null;
	read_at: string | null;
	is_read: boolean;
	created_at: string;
}

export interface NotificationListParams {
	limit?: number;
	offset?: number;
	unread_only?: boolean;
}

export interface NotificationListResponse {
	items: NotificationItem[];
	total: number;
	unread_count: number;
	limit: number;
	offset: number;
}

export interface NotificationUnreadCountResponse {
	unread_count: number;
}

export interface NotificationMarkAllReadResponse {
	message: string;
	updated: number;
}

function notificationListQueryParams(params?: NotificationListParams): Record<string, string | number | boolean> {
	const out: Record<string, string | number | boolean> = {};
	if (!params) return out;
	if (params.limit !== undefined) out.limit = params.limit;
	if (params.offset !== undefined) out.offset = params.offset;
	if (params.unread_only) out.unread_only = "true";
	return out;
}

export const notificationsApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		listMemberNotifications: builder.query<NotificationListResponse, NotificationListParams | void>({
			query: (params) => ({
				url: "/member/notifications",
				method: "GET",
				params: notificationListQueryParams(params ?? undefined),
			}),
			providesTags: (result) =>
				result
					? [
							...result.items.map((item) => ({ type: "MemberNotifications" as const, id: item.id })),
							{ type: "MemberNotifications" as const, id: "LIST" },
							{ type: "MemberNotifications" as const, id: "UNREAD" },
						]
					: [
							{ type: "MemberNotifications" as const, id: "LIST" },
							{ type: "MemberNotifications" as const, id: "UNREAD" },
						],
		}),
		memberNotificationUnreadCount: builder.query<NotificationUnreadCountResponse, void>({
			query: () => ({ url: "/member/notifications/unread-count", method: "GET" }),
			providesTags: [{ type: "MemberNotifications", id: "UNREAD" }],
		}),
		markMemberNotificationRead: builder.mutation<{ message: string }, string>({
			query: (id) => ({ url: `/member/notifications/${encodeURIComponent(id)}/read`, method: "POST" }),
			invalidatesTags: (_result, _error, id) => [
				{ type: "MemberNotifications", id },
				{ type: "MemberNotifications", id: "LIST" },
				{ type: "MemberNotifications", id: "UNREAD" },
			],
		}),
		markAllMemberNotificationsRead: builder.mutation<NotificationMarkAllReadResponse, void>({
			query: () => ({ url: "/member/notifications/read-all", method: "POST" }),
			invalidatesTags: [
				{ type: "MemberNotifications", id: "LIST" },
				{ type: "MemberNotifications", id: "UNREAD" },
			],
		}),

		listAdminNotifications: builder.query<NotificationListResponse, NotificationListParams | void>({
			query: (params) => ({
				url: "/notifications",
				method: "GET",
				params: notificationListQueryParams(params ?? undefined),
			}),
			providesTags: (result) =>
				result
					? [
							...result.items.map((item) => ({ type: "AdminNotifications" as const, id: item.id })),
							{ type: "AdminNotifications" as const, id: "LIST" },
							{ type: "AdminNotifications" as const, id: "UNREAD" },
						]
					: [
							{ type: "AdminNotifications" as const, id: "LIST" },
							{ type: "AdminNotifications" as const, id: "UNREAD" },
						],
		}),
		adminNotificationUnreadCount: builder.query<NotificationUnreadCountResponse, void>({
			query: () => ({ url: "/notifications/unread-count", method: "GET" }),
			providesTags: [{ type: "AdminNotifications", id: "UNREAD" }],
		}),
		markAdminNotificationRead: builder.mutation<{ message: string }, string>({
			query: (id) => ({ url: `/notifications/${encodeURIComponent(id)}/read`, method: "POST" }),
			invalidatesTags: (_result, _error, id) => [
				{ type: "AdminNotifications", id },
				{ type: "AdminNotifications", id: "LIST" },
				{ type: "AdminNotifications", id: "UNREAD" },
			],
		}),
		markAllAdminNotificationsRead: builder.mutation<NotificationMarkAllReadResponse, void>({
			query: () => ({ url: "/notifications/read-all", method: "POST" }),
			invalidatesTags: [
				{ type: "AdminNotifications", id: "LIST" },
				{ type: "AdminNotifications", id: "UNREAD" },
			],
		}),
	}),
});

export const {
	useListMemberNotificationsQuery,
	useMemberNotificationUnreadCountQuery,
	useMarkMemberNotificationReadMutation,
	useMarkAllMemberNotificationsReadMutation,
	useListAdminNotificationsQuery,
	useAdminNotificationUnreadCountQuery,
	useMarkAdminNotificationReadMutation,
	useMarkAllAdminNotificationsReadMutation,
} = notificationsApi;