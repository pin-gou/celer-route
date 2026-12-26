import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from "@/components/ui/alertDialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";
import { getErrorMessage, useDisableMemberVirtualKeyMutation, useMemberMeQuery, useMemberVirtualKeysQuery } from "@/lib/store";
import type { MemberVirtualKey } from "@/lib/store/apis/sessionApi";
import { localizeSecurityErrorMessage } from "@/lib/utils/securityErrorMessages";
import { Link } from "@tanstack/react-router";
import { Calendar, ExternalLink, KeyRound, Plus, RefreshCw, RefreshCcw, Settings2, ShieldCheck, Trash2, Users } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { CreateMemberKeySheet } from "./createMemberKeySheet";
import { RotateMemberKeySheet } from "./rotateMemberKeySheet";
import { SelfTestSheet } from "./selfTestSheet";

const dateFormatter = new Intl.DateTimeFormat(undefined, {
	year: "numeric",
	month: "short",
	day: "2-digit",
	hour: "2-digit",
	minute: "2-digit",
});

function formatExpiry(value: string | null): string {
	if (!value) return "—";
	const d = new Date(value);
	if (Number.isNaN(d.getTime())) return "—";
	return dateFormatter.format(d);
}

// Member-self view — list the VKs that the current member owns. No
// provider-key metadata is rendered here; the backend strips it
// (handlers/memberportal.go §listVirtualKeys comment). Keys may come from an
// administrator assignment or be created by the member; the list merges both.
// When empty we surface a hand-off to create a key or /member/setup-guide.
export default function MyKeysView() {
	const { t } = useTranslation("governance-ui");
	const { copy } = useCopyToClipboard({ toastOnSuccess: false });
	const { data, isLoading, isError, error, refetch, isFetching } = useMemberVirtualKeysQuery();
	const me = useMemberMeQuery();
	const [disableKey, { isLoading: isDisabling }] = useDisableMemberVirtualKeyMutation();
	const [createOpen, setCreateOpen] = useState(false);
	const [rotateTarget, setRotateTarget] = useState<MemberVirtualKey | null>(null);
	const [disableTarget, setDisableTarget] = useState<MemberVirtualKey | null>(null);
	const [selfTestTarget, setSelfTestTarget] = useState<MemberVirtualKey | null>(null);

	const vks = data?.virtual_keys ?? [];
	const inactiveVks = data?.inactive_virtual_keys ?? [];

	const onCopyID = (vk: MemberVirtualKey) => {
		copy(vk.id);
	};

	const onConfirmDisable = async () => {
		if (!disableTarget || isDisabling) return;
		try {
			await disableKey({ vkID: disableTarget.id }).unwrap();
			toast.success(t("users.memberKeys.disable.success"));
			setDisableTarget(null);
		} catch (e) {
			toast.error(localizeSecurityErrorMessage(getErrorMessage(e), t));
		}
	};

	return (
		<div className="mx-auto max-w-4xl space-y-6 p-8" data-testid="member-keys">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold" data-testid="member-keys-title">
						<KeyRound className="h-6 w-6" />
						{t("users.memberKeys.title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("users.memberKeys.subtitle")}</p>
				</div>
				<div className="flex items-center gap-2">
					<Button onClick={() => setCreateOpen(true)} data-testid="member-key-create-open">
						<Plus className="mr-2 h-4 w-4" />
						{t("users.memberKeys.create.open")}
					</Button>
					<Button asChild variant="outline" data-testid="member-keys-setup-link">
						<Link to="/member/setup-guide">
							<Settings2 className="mr-2 h-4 w-4" />
							{t("users.memberKeys.openSetupGuide")}
						</Link>
					</Button>
					<Button variant="outline" onClick={() => refetch()} isLoading={isFetching} data-testid="member-keys-refresh">
						<RefreshCw className="mr-2 h-4 w-4" />
						{t("users.memberPortal.retry")}
					</Button>
				</div>
			</header>

			<Card>
				<CardHeader>
					<CardTitle className="text-base">{t("users.memberKeys.yourKeys")}</CardTitle>
					<CardDescription>{t("users.memberKeys.countLabel", { count: vks.length })}</CardDescription>
				</CardHeader>
				<CardContent>
					{isLoading ? (
						<div className="flex min-h-[20vh] items-center justify-center" data-testid="member-keys-loading">
							<RefreshCw className="text-muted-foreground h-5 w-5 animate-spin" />
						</div>
					) : isError ? (
						<div className="text-muted-foreground text-sm" data-testid="member-keys-error">
							{getErrorMessage(error)}
						</div>
					) : vks.length === 0 ? (
						<div className="space-y-3 py-4 text-center" data-testid="member-keys-empty">
							<Users className="text-muted-foreground mx-auto h-8 w-8" />
							<p className="text-sm">{t("users.memberKeys.empty")}</p>
							<p className="text-muted-foreground text-xs">{t("users.memberKeys.emptyHint")}</p>
							<div className="flex justify-center gap-2 pt-2">
								<Button variant="outline" onClick={() => setCreateOpen(true)} data-testid="member-keys-empty-create">
									<Plus className="mr-2 h-4 w-4" />
									{t("users.memberKeys.create.open")}
								</Button>
								<Button asChild variant="outline">
									<Link to="/member/setup-guide" data-testid="member-keys-empty-setup">
										{t("users.memberKeys.openSetupGuide")}
									</Link>
								</Button>
							</div>
						</div>
					) : (
						<ul className="divide-border divide-y" data-testid="member-keys-list">
							{vks.map((vk) => (
								<li key={vk.id} className="flex flex-wrap items-center justify-between gap-3 py-3" data-testid={`member-keys-row-${vk.id}`}>
									<div className="min-w-0 flex-1">
										<div className="flex items-center gap-2">
											<span className="font-medium">{vk.name}</span>
											{!vk.is_active && (
												<span className="text-muted-foreground text-xs uppercase">{t("users.memberPortal.status_disabled")}</span>
											)}
										</div>
										<div className="text-muted-foreground mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-xs">
											<span data-testid={`member-keys-id-${vk.id}`}>
												{t("users.memberKeys.idLabel")}: {vk.id}
											</span>
											{/* team_name comes from the endpoint (governance team, ScopeTeam → Team).
											    When empty, say so explicitly instead of guessing from the
											    member's memberships. table.ownerNone is reused as the
											    localized "unassigned" label. */}
											<span data-testid={`member-keys-team-${vk.id}`}>
												· {vk.team_name ? t("users.memberKeys.teamLabel", { team: vk.team_name }) : t("table.ownerNone")}
											</span>
											<span className="flex items-center gap-1">
												<Calendar className="h-3 w-3" />
												{t("users.memberKeys.expiresLabel", { when: formatExpiry(vk.expires_at) })}
											</span>
										</div>
									</div>
									<div className="flex flex-wrap items-center gap-2">
										<Button
											variant="outline"
											size="sm"
											onClick={() => setSelfTestTarget(vk)}
											disabled={!vk.is_active}
											data-testid={`member-keys-self-test-${vk.id}`}
										>
											<ShieldCheck className="mr-1 h-4 w-4" />
											{t("users.memberKeys.selfTest.action")}
										</Button>
										<Button
											size="sm"
											onClick={() => setRotateTarget(vk)}
											disabled={!vk.is_active}
											data-testid={`member-keys-rotate-${vk.id}`}
										>
											<RefreshCcw className="mr-1 h-4 w-4" />
											{t("users.memberKeys.rotate.action")}
										</Button>
										<Button
											variant="outline"
											size="sm"
											className="text-destructive hover:text-destructive"
											onClick={() => setDisableTarget(vk)}
											disabled={!vk.is_active}
											data-testid={`member-keys-disable-${vk.id}`}
										>
											<Trash2 className="mr-1 h-4 w-4" />
											{t("users.memberKeys.disable.action")}
										</Button>
										<Button variant="ghost" size="sm" onClick={() => onCopyID(vk)} data-testid={`member-keys-copy-${vk.id}`}>
											{t("users.memberKeys.copyId")}
										</Button>
									</div>
								</li>
							))}
						</ul>
					)}
				</CardContent>
			</Card>

			{inactiveVks.length > 0 && (
				<Card data-testid="member-keys-inactive-section">
					<CardHeader>
						<CardTitle className="text-base">{t("users.memberKeys.inactive.title")}</CardTitle>
						<CardDescription>{t("users.memberKeys.inactive.description")}</CardDescription>
					</CardHeader>
					<CardContent>
						<ul className="divide-border divide-y" data-testid="member-keys-inactive-list">
							{inactiveVks.map((vk) => (
								<li
									key={vk.id}
									className="flex flex-wrap items-start justify-between gap-3 py-3"
									data-testid={`member-keys-inactive-row-${vk.id}`}
								>
									<div className="min-w-0 flex-1">
										<div className="flex items-center gap-2">
											<span className="text-muted-foreground font-medium">{vk.name}</span>
											<span className="text-muted-foreground text-xs uppercase" data-testid={`member-keys-inactive-status-${vk.id}`}>
												{vk.status === "expired"
													? t("users.memberKeys.inactive.statusExpired")
													: t("users.memberKeys.inactive.statusDisabled")}
											</span>
										</div>
										<div className="text-muted-foreground mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-xs">
											<span data-testid={`member-keys-inactive-id-${vk.id}`}>
												{t("users.memberKeys.idLabel")}: {vk.id}
											</span>
											<span data-testid={`member-keys-inactive-team-${vk.id}`}>
												· {vk.team_name ? t("users.memberKeys.teamLabel", { team: vk.team_name }) : t("table.ownerNone")}
											</span>
											<span className="flex items-center gap-1">
												<Calendar className="h-3 w-3" />
												{t("users.memberKeys.expiresLabel", { when: formatExpiry(vk.expires_at) })}
											</span>
										</div>
										<p className="text-muted-foreground mt-1 text-xs" data-testid={`member-keys-inactive-reason-${vk.id}`}>
											{t("users.memberKeys.inactive.cannotReenable")}
										</p>
									</div>
								</li>
							))}
						</ul>
						<p className="text-muted-foreground mt-2 text-xs" data-testid="member-keys-inactive-hint">
							{t("users.memberKeys.inactive.createNewHint")}
						</p>
					</CardContent>
				</Card>
			)}

			<Card>
				<CardHeader>
					<CardTitle className="text-base">{t("users.memberKeys.usageHintTitle")}</CardTitle>
					<CardDescription>{t("users.memberKeys.usageHintDesc")}</CardDescription>
				</CardHeader>
				<CardContent>
					<Button asChild variant="outline" data-testid="member-keys-usage-link">
						<Link to="/member/usage">
							<ExternalLink className="mr-2 h-4 w-4" />
							{t("users.memberKeys.openUsage")}
						</Link>
					</Button>
				</CardContent>
			</Card>

			{/* Non-blocking hint when the member has no active VK — a soft
			    pointer to /member/home to confirm they are still on
			    a team. We render this below the main card rather than
			    gate the page, since some members legitimately have
			    multiple VKs but no team rows. */}
			{me.data && me.data.teams.length === 0 && vks.length === 0 ? (
				<p className="text-muted-foreground text-xs">{t("users.memberKeys.noTeamHint")}</p>
			) : null}

			<CreateMemberKeySheet open={createOpen} onOpenChange={setCreateOpen} onCreated={() => refetch()} />
			<SelfTestSheet
				open={!!selfTestTarget}
				onOpenChange={(open) => {
					if (!open) setSelfTestTarget(null);
				}}
				keys={vks}
				initialKeyID={selfTestTarget?.id ?? null}
			/>
			<RotateMemberKeySheet
				open={!!rotateTarget}
				onOpenChange={(open) => {
					if (!open) setRotateTarget(null);
				}}
				vk={rotateTarget}
				onRotated={() => refetch()}
			/>

			<AlertDialog open={!!disableTarget} onOpenChange={(open) => !open && setDisableTarget(null)}>
				<AlertDialogContent data-testid="member-key-disable-dialog">
					<AlertDialogHeader>
						<AlertDialogTitle>{t("users.memberKeys.disable.title")}</AlertDialogTitle>
						<AlertDialogDescription>
							{t("users.memberKeys.disable.confirmDescription", { name: disableTarget?.name ?? "" })}
						</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel data-testid="member-key-disable-cancel">{t("users.memberKeys.create.cancel")}</AlertDialogCancel>
						<AlertDialogAction
							className="bg-destructive hover:bg-destructive/90"
							onClick={(e) => {
								e.preventDefault();
								void onConfirmDisable();
							}}
							disabled={isDisabling}
							data-testid="member-key-disable-confirm"
						>
							{isDisabling ? t("users.memberKeys.disable.disabling") : t("users.memberKeys.disable.confirm")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</div>
	);
}