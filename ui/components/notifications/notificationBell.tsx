import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/utils";
import {
	getErrorMessage,
	useAdminNotificationUnreadCountQuery,
	useListAdminNotificationsQuery,
	useListMemberNotificationsQuery,
	useMarkAdminNotificationReadMutation,
	useMarkAllAdminNotificationsReadMutation,
	useMarkAllMemberNotificationsReadMutation,
	useMarkMemberNotificationReadMutation,
	useMemberNotificationUnreadCountQuery,
} from "@/lib/store";
import type { NotificationItem } from "@/lib/store/apis/notificationsApi";
import { safeInternalNotificationLink } from "@/lib/utils/notifications";
import { useNavigate } from "@tanstack/react-router";
import { Bell, CheckCheck, ChevronLeft, ChevronRight, Loader2 } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

const NOTIFICATION_POLL_MS = 30_000;
const NOTIFICATION_PAGE_SIZE = 10;

interface NotificationBellProps {
	audience: "user" | "admin";
	testIdPrefix: string;
	className?: string;
	contentSide?: "top" | "right" | "bottom" | "left";
	contentAlign?: "start" | "center" | "end";
}

function formatNotificationTime(raw: string): string {
	const date = new Date(raw);
	if (Number.isNaN(date.getTime())) return raw;
	return date.toLocaleString();
}

export function NotificationBell({ audience, testIdPrefix, className, contentSide, contentAlign = "end" }: NotificationBellProps) {
	const { t } = useTranslation("governance-ui");
	const navigate = useNavigate();
	const isMember = audience === "user";
	const [open, setOpen] = useState(false);
	const [offset, setOffset] = useState(0);
	const [unreadOnly, setUnreadOnly] = useState(false);

	// Lightweight unread-count polling for the bell badge. skipPollingIfUnfocused
	// pauses requests while the tab is hidden/unfocused; the member shell unmounts
	// and admin logout resets the RTK cache so no requests continue after logout.
	const memberUnread = useMemberNotificationUnreadCountQuery(undefined, {
		skip: !isMember,
		pollingInterval: NOTIFICATION_POLL_MS,
		skipPollingIfUnfocused: true,
	});
	const adminUnread = useAdminNotificationUnreadCountQuery(undefined, {
		skip: isMember,
		pollingInterval: NOTIFICATION_POLL_MS,
		skipPollingIfUnfocused: true,
	});
	const unreadCount = isMember ? (memberUnread.data?.unread_count ?? 0) : (adminUnread.data?.unread_count ?? 0);

	const params = { limit: NOTIFICATION_PAGE_SIZE, offset, unread_only: unreadOnly };
	const memberList = useListMemberNotificationsQuery(params, { skip: !open || !isMember });
	const adminList = useListAdminNotificationsQuery(params, { skip: !open || isMember });
	const activeList = isMember ? memberList : adminList;
	const items = activeList.data?.items ?? [];
	const total = activeList.data?.total ?? 0;
	const isLoading = activeList.isLoading;
	const isFetching = activeList.isFetching;
	const listError = activeList.error;

	const [markMemberRead, { isLoading: markingMemberRead }] = useMarkMemberNotificationReadMutation();
	const [markAdminRead, { isLoading: markingAdminRead }] = useMarkAdminNotificationReadMutation();
	const [markAllMember, { isLoading: markingAllMember }] = useMarkAllMemberNotificationsReadMutation();
	const [markAllAdmin, { isLoading: markingAllAdmin }] = useMarkAllAdminNotificationsReadMutation();
	const isMarkingRead = markingMemberRead || markingAdminRead;
	const isMarkingAll = markingAllMember || markingAllAdmin;

	const onOpenChange = (next: boolean) => {
		setOpen(next);
		if (next) {
			setOffset(0);
		}
	};

	const onSelectUnreadOnly = (next: boolean) => {
		setUnreadOnly(next);
		setOffset(0);
	};

	const onItemClick = async (item: NotificationItem) => {
		if (!item.is_read) {
			try {
				if (isMember) {
					await markMemberRead(item.id).unwrap();
				} else {
					await markAdminRead(item.id).unwrap();
				}
			} catch (e) {
				toast.error(getErrorMessage(e));
			}
		}
		const target = safeInternalNotificationLink(item.link);
		if (!target) return;
		setOpen(false);
		navigate({ href: target });
	};

	const onMarkAllRead = async () => {
		try {
			if (isMember) {
				await markAllMember().unwrap();
			} else {
				await markAllAdmin().unwrap();
			}
			toast.success(t("notifications.markAllSuccess"));
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const startIndex = total === 0 ? 0 : offset + 1;
	const endIndex = Math.min(offset + items.length, total);
	const canPrev = offset > 0;
	const canNext = offset + NOTIFICATION_PAGE_SIZE < total;

	return (
		<Popover open={open} onOpenChange={onOpenChange}>
			<PopoverTrigger asChild>
				<Button
					type="button"
					variant="ghost"
					size="icon"
					className={cn("relative h-8 w-8", className)}
					data-testid={`${testIdPrefix}-bell`}
					aria-label={t("notifications.bellLabel")}
					title={t("notifications.bellLabel")}
				>
					<Bell className="h-4 w-4" />
					{unreadCount > 0 && (
						<span
							className="absolute -top-0.5 -right-0.5 min-w-[16px] rounded-full bg-red-500 px-1 text-[10px] leading-4 font-medium text-white"
							data-testid={`${testIdPrefix}-unread-badge`}
						>
							{unreadCount > 99 ? "99+" : unreadCount}
						</span>
					)}
				</Button>
			</PopoverTrigger>
			<PopoverContent side={contentSide} align={contentAlign} className="w-[360px] p-0" data-testid={`${testIdPrefix}-panel`}>
				<div className="border-border flex items-center justify-between gap-2 border-b px-3 py-2">
					<div>
						<p className="text-sm font-semibold" data-testid={`${testIdPrefix}-title`}>
							{t("notifications.title")}
						</p>
						<p className="text-muted-foreground text-xs">{t("notifications.unreadSummary", { count: unreadCount })}</p>
					</div>
					<Button
						type="button"
						variant="ghost"
						size="sm"
						className="h-7 gap-1 px-2 text-xs"
						disabled={unreadCount === 0 || isMarkingAll}
						onClick={onMarkAllRead}
						isLoading={isMarkingAll}
						data-testid={`${testIdPrefix}-mark-all-read`}
					>
						<CheckCheck className="h-3.5 w-3.5" />
						{t("notifications.markAllRead")}
					</Button>
				</div>
				<div className="border-border flex items-center gap-1 border-b px-3 py-1.5">
					<Button
						type="button"
						size="sm"
						variant={unreadOnly ? "ghost" : "secondary"}
						className="h-6 px-2 text-xs"
						onClick={() => onSelectUnreadOnly(false)}
						data-testid={`${testIdPrefix}-filter-all`}
					>
						{t("notifications.filterAll")}
					</Button>
					<Button
						type="button"
						size="sm"
						variant={unreadOnly ? "secondary" : "ghost"}
						className="h-6 px-2 text-xs"
						onClick={() => onSelectUnreadOnly(true)}
						data-testid={`${testIdPrefix}-filter-unread`}
					>
						{t("notifications.filterUnread")}
					</Button>
				</div>
				<div className="max-h-[360px] overflow-y-auto" data-testid={`${testIdPrefix}-list`}>
					{isLoading ? (
						<div className="flex items-center justify-center py-8" data-testid={`${testIdPrefix}-loading`}>
							<Loader2 className="text-muted-foreground h-4 w-4 animate-spin" />
						</div>
					) : listError ? (
						<div className="text-muted-foreground px-3 py-6 text-center text-xs" data-testid={`${testIdPrefix}-error`}>
							{t("notifications.loadFailed")}
						</div>
					) : items.length === 0 ? (
						<div className="text-muted-foreground px-3 py-8 text-center text-xs" data-testid={`${testIdPrefix}-empty`}>
							{unreadOnly ? t("notifications.emptyUnread") : t("notifications.empty")}
						</div>
					) : (
						<ul className="divide-border divide-y">
							{items.map((item) => {
								const hasSafeLink = Boolean(safeInternalNotificationLink(item.link));
								return (
									<li key={item.id}>
										<button
											type="button"
											className="hover:bg-accent/50 flex w-full items-start gap-2 px-3 py-2 text-left transition-colors"
											onClick={() => void onItemClick(item)}
											disabled={isMarkingRead}
											data-testid={`${testIdPrefix}-item-${item.id}`}
											data-read={item.is_read ? "true" : "false"}
											data-has-link={hasSafeLink ? "true" : "false"}
										>
											<span
												className={`mt-1.5 h-2 w-2 shrink-0 rounded-full ${item.is_read ? "bg-transparent" : "bg-primary"}`}
												aria-hidden="true"
											/>
											<span className="min-w-0 flex-1">
												<span
													className={`block truncate text-sm ${item.is_read ? "text-muted-foreground" : "text-foreground font-medium"}`}
												>
													{item.title}
												</span>
												{item.body && <span className="text-muted-foreground mt-0.5 line-clamp-2 block text-xs">{item.body}</span>}
												<span className="text-muted-foreground mt-1 block text-[11px]">{formatNotificationTime(item.created_at)}</span>
											</span>
										</button>
									</li>
								);
							})}
						</ul>
					)}
				</div>
				<div className="border-border flex items-center justify-between border-t px-3 py-2">
					<span className="text-muted-foreground text-xs" data-testid={`${testIdPrefix}-page-info`}>
						{t("notifications.pageInfo", { start: startIndex, end: endIndex, total })}
					</span>
					<div className="flex items-center gap-1">
						<Button
							type="button"
							variant="outline"
							size="icon"
							className="h-6 w-6"
							disabled={!canPrev || isFetching}
							onClick={() => setOffset((v) => Math.max(0, v - NOTIFICATION_PAGE_SIZE))}
							data-testid={`${testIdPrefix}-prev`}
							aria-label={t("notifications.previousPage")}
						>
							<ChevronLeft className="h-3.5 w-3.5" />
						</Button>
						<Button
							type="button"
							variant="outline"
							size="icon"
							className="h-6 w-6"
							disabled={!canNext || isFetching}
							onClick={() => setOffset((v) => v + NOTIFICATION_PAGE_SIZE)}
							data-testid={`${testIdPrefix}-next`}
							aria-label={t("notifications.nextPage")}
						>
							<ChevronRight className="h-3.5 w-3.5" />
						</Button>
					</div>
				</div>
			</PopoverContent>
		</Popover>
	);
}