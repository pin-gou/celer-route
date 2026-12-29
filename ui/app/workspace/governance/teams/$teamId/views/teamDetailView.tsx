import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from "@/components/ui/dropdownMenu";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";
import { RbacOperation, RbacResource, useRbac } from "@/lib/rbac";
import {
	getErrorMessage,
	useDeleteTeamMutation,
	useGetTeamQuery,
	useGetUnsafeTeamVirtualKeysQuery,
	useGetVirtualKeysQuery,
	useListAllKeyRequestsQuery,
	useUpdateTeamMutation,
} from "@/lib/store";
import { TeamDeleteConfirmDialog, TeamFormDialog } from "@/app/workspace/governance/teams/views/teamDialogs";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { AlertTriangle, ArrowLeft, ArrowRight, Check, Copy, Info, KeyRound, MoreHorizontal, Pencil, RefreshCw, Trash2 } from "lucide-react";
import { parseAsString, useQueryState } from "nuqs";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import TeamBudgetSection from "./teamBudgetSection";
import TeamMemberUsageSection from "./teamMemberUsageSection";
import TeamModelPoliciesSection from "./teamModelPoliciesSection";
import TeamOverviewSection from "./teamOverviewSection";
import TeamPricingProfileSection from "./teamPricingProfileSection";
import { TeamErrorPage, TeamSectionEmptyState, TeamSectionErrorState, TeamSectionSkeleton } from "./teamSectionStates";

export const TEAM_DETAIL_TABS = ["overview", "model-policies", "budget", "shared-keys", "pricing-profile"] as const;
export type TeamDetailTab = (typeof TEAM_DETAIL_TABS)[number];

// Legacy in-page anchors used by the old quick-link card. Map them onto the
// URL-driven tabs so old links keep landing on the relevant section, while the
// fragment itself is dropped during canonicalization (nested scroll containers
// otherwise mis-position the native anchor jump).
export const TEAM_DETAIL_HASH_TO_TAB: Record<string, TeamDetailTab> = {
	"#team-member-usage": "overview",
	"#team-model-policies": "model-policies",
	"#team-budget-section": "budget",
	"#team-budget": "budget",
	"#team-shared-keys": "shared-keys",
	"#team-pricing-profile": "pricing-profile",
};

export function isTeamDetailTab(value: string | null | undefined): value is TeamDetailTab {
	return typeof value === "string" && (TEAM_DETAIL_TABS as readonly string[]).includes(value);
}

export function legacyHashToTab(hash: string): TeamDetailTab | null {
	if (!hash) return null;
	return TEAM_DETAIL_HASH_TO_TAB[hash] ?? TEAM_DETAIL_HASH_TO_TAB[`#${hash}`] ?? null;
}

function readLegacyHashTab(): TeamDetailTab | null {
	if (typeof window === "undefined") return null;
	return legacyHashToTab(window.location.hash);
}

// Reset the nested workspace scroll containers (not just `window`) so a tab
// switch always starts at the top of the newly selected section.
function resetAncestorScroll(root: HTMLElement | null) {
	if (typeof window === "undefined") return;
	let node: HTMLElement | null = root?.parentElement ?? null;
	while (node) {
		const style = window.getComputedStyle(node);
		if (/(auto|scroll)/.test(style.overflowY)) {
			node.scrollTop = 0;
		}
		node = node.parentElement;
	}
	if (document.scrollingElement) document.scrollingElement.scrollTop = 0;
	document.documentElement.scrollTop = 0;
	document.body.scrollTop = 0;
}

// A team-owned virtual key (TeamID set, no UserID) is how administrators
// express a "team package": its provider configs carry the provider keys the
// team purchased, and member self-service keys inherit them. Listing them
// here makes the prerequisite for member key creation visible.
function TeamSharedKeysSection({ teamId }: { teamId: string }) {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isError, error, refetch } = useGetVirtualKeysQuery({ team_id: teamId, limit: 100 });
	const {
		data: unsafeData,
		isLoading: unsafeLoading,
		isError: unsafeIsError,
		refetch: refetchUnsafe,
	} = useGetUnsafeTeamVirtualKeysQuery({ team_id: teamId, limit: 100 });

	const sharedKeys = (data?.virtual_keys ?? []).filter((vk) => vk.team_id === teamId && !vk.user_id);
	const unsafeKeys = unsafeData?.virtual_keys ?? [];
	const unsafeTotal = unsafeData?.total_count ?? unsafeKeys.length;

	return (
		<Card data-testid="team-shared-keys">
			<CardHeader>
				<div className="flex flex-wrap items-start justify-between gap-3">
					<div className="min-w-0 space-y-1">
						<h2 className="flex items-center gap-2 text-base leading-none font-semibold">
							<KeyRound className="h-4 w-4" />
							{t("teams.sharedKeys.title")}
						</h2>
						<CardDescription>{t("teams.sharedKeys.description")}</CardDescription>
						<div
							className="border-border bg-muted/40 flex items-start gap-2 rounded-sm border px-3 py-2"
							data-testid="team-shared-keys-budget-notice"
						>
							<Info className="text-muted-foreground mt-0.5 h-4 w-4 shrink-0" />
							<p className="text-muted-foreground text-sm">{t("teams.sharedKeys.budgetNotice")}</p>
						</div>
					</div>
					<div className="flex flex-wrap items-center gap-2">
						{sharedKeys.length > 0 && !isLoading && !isError ? (
							<Button asChild variant="outline" size="sm" data-testid="team-shared-keys-new">
								<Link to="/workspace/config/api-keys" search={{ create: "1", owner: "team", team_id: teamId, scope_team_id: teamId }}>
									{t("teams.sharedKeys.create")}
									<ArrowRight className="h-3 w-3" />
								</Link>
							</Button>
						) : null}
					</div>
				</div>
			</CardHeader>
			<CardContent className="space-y-3">
				{unsafeLoading ? (
					<div className="flex items-center gap-2" data-testid="team-shared-keys-unsafe-loading">
						<Skeleton className="h-4 w-48" aria-hidden="true" />
						<span className="sr-only">{t("teams.sharedKeys.unsafeLoading")}</span>
					</div>
				) : unsafeIsError ? (
					<div
						role="alert"
						className="flex flex-wrap items-center justify-between gap-2 rounded-sm border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-sm"
						data-testid="team-shared-keys-unsafe-error"
					>
						<span>{t("teams.sharedKeys.unsafeError")}</span>
						<Button
							type="button"
							variant="outline"
							size="sm"
							onClick={() => void refetchUnsafe?.()}
							data-testid="team-shared-keys-unsafe-retry"
						>
							{t("common:action.retry")}
						</Button>
					</div>
				) : unsafeTotal > 0 ? (
					<div
						className="space-y-2 rounded-sm border border-amber-500/40 bg-amber-500/5 px-3 py-2"
						data-testid="team-shared-keys-unsafe-notice"
					>
						<div className="flex items-center gap-2 text-sm font-medium">
							<AlertTriangle className="h-4 w-4 text-amber-500" />
							{t("teams.sharedKeys.unsafeNoticeTitle", { count: unsafeTotal })}
						</div>
						<p className="text-muted-foreground text-sm">{t("teams.sharedKeys.unsafeNoticeDesc")}</p>
						<ul className="space-y-1">
							{unsafeKeys.map((vk) => (
								<li key={vk.virtual_key_id} className="flex flex-wrap items-center justify-between gap-2">
									<div className="min-w-0">
										<p className="truncate text-sm font-medium">{vk.name || vk.virtual_key_id}</p>
										{vk.affected_providers.length > 0 && (
											<p className="text-muted-foreground text-xs">{vk.affected_providers.join(", ")}</p>
										)}
									</div>
									<Button asChild variant="outline" size="sm" data-testid={`team-shared-keys-unsafe-link-${vk.virtual_key_id}`}>
										<Link to="/workspace/config/api-keys" search={{ selected_vk: vk.virtual_key_id, edit: "1" }}>
											{t("teams.sharedKeys.unsafeFix")}
										</Link>
									</Button>
								</li>
							))}
						</ul>
					</div>
				) : null}
				{isLoading ? (
					<TeamSectionSkeleton rows={3} testId="team-shared-keys-loading" />
				) : isError ? (
					<TeamSectionErrorState
						testId="team-shared-keys-error"
						message={getErrorMessage(error)}
						onRetry={() => void refetch?.()}
						retryTestId="team-shared-keys-retry"
					/>
				) : sharedKeys.length === 0 ? (
					<TeamSectionEmptyState
						testId="team-shared-keys-empty"
						title={t("teams.sharedKeys.empty")}
						description={t("teams.sharedKeys.emptyHint")}
						action={
							<Button asChild size="sm" data-testid="team-shared-keys-create">
								<Link to="/workspace/config/api-keys" search={{ create: "1", owner: "team", team_id: teamId, scope_team_id: teamId }}>
									{t("teams.sharedKeys.create")}
									<ArrowRight className="h-3 w-3" />
								</Link>
							</Button>
						}
					/>
				) : (
					<ul className="divide-border divide-y">
						{sharedKeys.map((vk) => (
							<li key={vk.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
								<div className="min-w-0">
									<p className="truncate text-sm font-medium">{vk.name}</p>
									<p className="text-muted-foreground font-mono text-xs">{vk.id}</p>
								</div>
								<Button asChild variant="outline" size="sm" data-testid={`team-shared-key-${vk.id}`}>
									<Link to="/workspace/config/api-keys" search={{ selected_vk: vk.id }}>
										{t("teams.sharedKeys.configure")}
									</Link>
								</Button>
							</li>
						))}
					</ul>
				)}
			</CardContent>
		</Card>
	);
}

// TeamDetailView — the /workspace/governance/teams/$teamId landing.
// Used to stack five equal-weight cards under a mixed-semantics quick-link
// card. It is now a URL-driven tab landing (`?tab=`), with the members
// roster staying on its dedicated /members subroute and linked as one of the
// navigation items. Legacy `#team-*` anchors resolve to their matching tab.
export default function TeamDetailView() {
	const { teamId } = useParams({ from: "/workspace/governance/teams/$teamId" });
	const { t } = useTranslation("governance-ui");
	const navigate = useNavigate();
	const hasUpdateAccess = useRbac(RbacResource.Governance, RbacOperation.Update);
	const hasDeleteAccess = useRbac(RbacResource.Governance, RbacOperation.Delete);

	const {
		data: teamResp,
		isLoading: teamLoading,
		error: teamError,
		isFetching: teamFetching,
		refetch: refetchTeam,
	} = useGetTeamQuery(teamId);
	const team = teamResp?.team;
	const { data: pendingRequestsData } = useListAllKeyRequestsQuery({ team_id: teamId, status: "pending", limit: 1 });
	const pendingRequestCount = pendingRequestsData?.total ?? pendingRequestsData?.key_requests?.length ?? 0;
	const [updateTeam, { isLoading: isUpdating }] = useUpdateTeamMutation();
	const [deleteTeam, { isLoading: isDeleting }] = useDeleteTeamMutation();

	const [formOpen, setFormOpen] = useState(false);
	const [pendingDelete, setPendingDelete] = useState(false);
	const [modelPoliciesDirty, setModelPoliciesDirty] = useState(false);
	const [pendingLeave, setPendingLeave] = useState<TeamDetailTab | "members" | null>(null);

	const [tabParam, setTabParam] = useQueryState("tab", parseAsString);
	const [legacyHashTab, setLegacyHashTab] = useState<TeamDetailTab | null>(() => readLegacyHashTab());
	const { copy, copied } = useCopyToClipboard({ successMessage: t("teams.teamIdCopied") });
	const rootRef = useRef<HTMLDivElement>(null);

	const explicitTab = isTeamDetailTab(tabParam) ? tabParam : null;
	const activeTab: TeamDetailTab = explicitTab ?? legacyHashTab ?? "overview";

	useEffect(() => {
		setModelPoliciesDirty(false);
		setPendingLeave(null);
	}, [teamId]);

	useEffect(() => {
		if (!team || typeof document === "undefined") return;
		const previousTitle = document.title;
		document.title = t("teams.detailTitle", { name: team.name });
		return () => {
			document.title = previousTitle;
		};
	}, [team, t]);

	useEffect(() => {
		if (typeof window === "undefined") return;
		const applyLegacyHash = () => {
			const mapped = legacyHashToTab(window.location.hash);
			if (!mapped) return;
			setLegacyHashTab(mapped);
			// Canonicalize to `?tab=` and clear the fragment so refreshing or
			// sharing lands on the same tab without native anchor mis-scroll.
			navigate({
				to: "/workspace/governance/teams/$teamId",
				params: { teamId },
				search: (prev) => ({ ...prev, tab: mapped }),
				hash: "",
				replace: true,
			});
		};
		applyLegacyHash();
		window.addEventListener("hashchange", applyLegacyHash);
		return () => window.removeEventListener("hashchange", applyLegacyHash);
	}, [navigate, teamId]);

	const scrollToTop = () => {
		resetAncestorScroll(rootRef.current);
		if (typeof window !== "undefined" && typeof window.requestAnimationFrame === "function") {
			window.requestAnimationFrame(() => resetAncestorScroll(rootRef.current));
		}
	};

	const handleTabChange = (value: string) => {
		if (!isTeamDetailTab(value)) return;
		if (modelPoliciesDirty && value !== activeTab) {
			setPendingLeave(value);
			return;
		}
		setLegacyHashTab(null);
		void setTabParam(value);
		scrollToTop();
	};

	const leaveAfterDiscard = () => {
		const target = pendingLeave;
		setPendingLeave(null);
		setModelPoliciesDirty(false);
		if (!target) return;
		if (target === "members") {
			void navigate({ to: "/workspace/governance/teams/$teamId/members", params: { teamId } });
			return;
		}
		setLegacyHashTab(null);
		void setTabParam(target);
		scrollToTop();
	};

	const handleUpdateTeam = async (form: { name: string; customer_id: string }) => {
		try {
			await updateTeam({ teamId, data: { name: form.name, customer_id: form.customer_id } }).unwrap();
			toast.success(t("teams.updateSuccess"));
			setFormOpen(false);
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const handleDeleteTeam = async () => {
		try {
			await deleteTeam(teamId).unwrap();
			toast.success(t("teams.deleteSuccess"));
			setPendingDelete(false);
			void navigate({ to: "/workspace/governance/teams" });
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	if (teamLoading) {
		return (
			<div className="mx-auto flex h-full w-full max-w-6xl flex-col gap-6 p-6 md:p-8" data-testid="team-detail-loading" aria-busy="true">
				<span className="sr-only">{t("teams.loading")}</span>
				<div className="flex flex-wrap items-start justify-between gap-3">
					<div className="flex min-w-0 items-center gap-3">
						<Skeleton className="h-9 w-9 shrink-0" />
						<div className="min-w-0 space-y-2">
							<Skeleton className="h-7 w-48 max-w-full" />
							<Skeleton className="h-3 w-64 max-w-full" />
						</div>
					</div>
					<div className="flex flex-wrap items-center gap-2">
						<Skeleton className="h-7 w-24" />
						<Skeleton className="h-8 w-28" />
						<Skeleton className="h-9 w-9" />
					</div>
				</div>
				<div className="flex flex-wrap gap-2">
					{Array.from({ length: 6 }, (_, index) => (
						<Skeleton key={index} className="h-8 w-24" />
					))}
				</div>
				<Skeleton className="h-56 w-full" />
				<div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
					{Array.from({ length: 6 }, (_, index) => (
						<Skeleton key={index} className="h-28 w-full" />
					))}
				</div>
				<Skeleton className="h-40 w-full" />
			</div>
		);
	}

	if (teamError || !team) {
		return (
			<TeamErrorPage
				testId="team-detail-error"
				title={teamError ? t("teams.loadFailed") : t("teams.teamNotFound")}
				description={teamError ? getErrorMessage(teamError) : t("teams.teamNotFoundDesc")}
			>
				<Button asChild variant="outline">
					<Link to="/workspace/governance/teams" data-testid="team-detail-back-redirect">
						{t("teams.back")}
					</Link>
				</Button>
				{teamError ? (
					<Button type="button" onClick={() => void refetchTeam?.()} isLoading={teamFetching} data-testid="team-detail-retry">
						{!teamFetching && <RefreshCw className="h-4 w-4" />}
						{t("common:action.retry")}
					</Button>
				) : null}
			</TeamErrorPage>
		);
	}

	const membersTabClass = buttonVariants({
		variant: "ghost",
		size: "sm",
		className:
			"text-foreground dark:text-muted-foreground h-7 flex-1 rounded-sm px-2 py-1 text-sm font-medium whitespace-nowrap focus-visible:ring-[3px]",
	});

	return (
		<div ref={rootRef} className="mx-auto flex h-full w-full max-w-6xl flex-col gap-6 p-6 md:p-8" data-testid={`team-detail-${teamId}`}>
			<header className="flex flex-wrap items-start justify-between gap-3">
				<div className="flex min-w-0 items-start gap-3">
					<Button asChild variant="ghost" size="icon" className="shrink-0">
						<Link to="/workspace/governance/teams" data-testid="team-detail-back" aria-label={t("teams.back")} title={t("teams.back")}>
							<ArrowLeft className="h-4 w-4" />
						</Link>
					</Button>
					<div className="min-w-0">
						<h1 className="text-foreground text-2xl font-semibold break-words">{team.name}</h1>
						<div className="mt-1 flex flex-wrap items-center gap-1">
							<span className="text-muted-foreground font-mono text-xs break-all">{team.id}</span>
							<button
								type="button"
								onClick={() => void copy(team.id)}
								aria-label={t("teams.copyTeamId")}
								title={t("teams.copyTeamId")}
								data-testid="team-detail-copy-id"
								className="text-muted-foreground hover:text-foreground hover:bg-muted focus-visible:ring-ring inline-flex size-6 cursor-pointer items-center justify-center rounded transition-colors focus-visible:ring-2"
							>
								{copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
							</button>
						</div>
					</div>
				</div>
				<div className="flex flex-wrap items-center gap-2">
					{team.customer && <Badge variant="outline">{t("teams.customer", { name: team.customer.name })}</Badge>}
					<Button asChild variant="outline" size="sm">
						<Link
							to="/workspace/governance/key-requests"
							search={{ team_id: teamId, status: "pending" }}
							data-testid="team-detail-link-key-requests"
						>
							{pendingRequestCount > 0 ? t("teams.pendingKeyRequests", { count: pendingRequestCount }) : t("teams.viewKeyRequests")}
						</Link>
					</Button>
					<DropdownMenu>
						<DropdownMenuTrigger asChild>
							<Button
								variant="outline"
								size="icon"
								data-testid="team-detail-more-actions"
								aria-label={t("teams.moreActions")}
								title={t("teams.moreActions")}
							>
								<MoreHorizontal className="h-4 w-4" />
							</Button>
						</DropdownMenuTrigger>
						<DropdownMenuContent align="end">
							<DropdownMenuItem disabled={!hasUpdateAccess} onClick={() => setFormOpen(true)} data-testid="team-detail-action-edit">
								<Pencil className="mr-2 h-4 w-4" />
								{t("teams.action_edit")}
							</DropdownMenuItem>
							<DropdownMenuSeparator />
							<DropdownMenuItem
								disabled={!hasDeleteAccess}
								onClick={() => setPendingDelete(true)}
								className="text-destructive focus:text-destructive"
								data-testid="team-detail-action-delete"
							>
								<Trash2 className="mr-2 h-4 w-4" />
								{t("teams.action_delete")}
							</DropdownMenuItem>
						</DropdownMenuContent>
					</DropdownMenu>
				</div>
			</header>

			<Tabs value={activeTab} onValueChange={handleTabChange} className="flex flex-col gap-4" data-testid="team-detail-tabs">
				<TabsList className="h-auto w-full flex-wrap justify-start" aria-label={t("teams.tabs.label")}>
					<TabsTrigger value="overview" data-testid="team-detail-tab-overview">
						{t("teams.tabs.overview")}
					</TabsTrigger>
					<Link
						to="/workspace/governance/teams/$teamId/members"
						params={{ teamId }}
						data-testid="team-detail-manage-members"
						className={membersTabClass}
						onClick={(e) => {
							if (modelPoliciesDirty) {
								e.preventDefault();
								setPendingLeave("members");
							}
						}}
					>
						{t("teams.tabs.members")}
					</Link>
					<TabsTrigger value="model-policies" data-testid="team-detail-tab-model-policies">
						{t("teams.tabs.modelPolicies")}
					</TabsTrigger>
					<TabsTrigger value="budget" data-testid="team-detail-tab-budget">
						{t("teams.tabs.budget")}
					</TabsTrigger>
					<TabsTrigger value="shared-keys" data-testid="team-detail-tab-shared-keys">
						{t("teams.tabs.sharedKeys")}
					</TabsTrigger>
					<TabsTrigger value="pricing-profile" data-testid="team-detail-tab-pricing-profile">
						{t("teams.tabs.pricingProfile")}
					</TabsTrigger>
				</TabsList>

				<TabsContent value="overview" data-testid="team-detail-tab-content-overview">
					<div className="space-y-6">
						<TeamOverviewSection team={team} teamId={teamId} />
						<div id="team-member-usage" className="scroll-mt-4">
							<TeamMemberUsageSection teamId={teamId} />
						</div>
					</div>
				</TabsContent>

				<TabsContent value="model-policies" data-testid="team-detail-tab-content-model-policies">
					<div id="team-model-policies" className="scroll-mt-4">
						<TeamModelPoliciesSection teamID={teamId} onDirtyChange={setModelPoliciesDirty} />
					</div>
				</TabsContent>

				<TabsContent value="budget" data-testid="team-detail-tab-content-budget">
					<div id="team-budget-section" className="scroll-mt-4">
						<TeamBudgetSection team={team} />
					</div>
				</TabsContent>

				<TabsContent value="shared-keys" data-testid="team-detail-tab-content-shared-keys">
					<div id="team-shared-keys" className="scroll-mt-4">
						<TeamSharedKeysSection teamId={teamId} />
					</div>
				</TabsContent>

				<TabsContent value="pricing-profile" data-testid="team-detail-tab-content-pricing-profile">
					<div id="team-pricing-profile" className="scroll-mt-4">
						<TeamPricingProfileSection teamId={teamId} />
					</div>
				</TabsContent>
			</Tabs>

			<TeamFormDialog open={formOpen} onOpenChange={setFormOpen} team={team} onSubmit={handleUpdateTeam} isSubmitting={isUpdating} />
			<TeamDeleteConfirmDialog
				open={pendingDelete}
				onOpenChange={setPendingDelete}
				team={team}
				onConfirm={() => void handleDeleteTeam()}
				isSubmitting={isDeleting}
			/>
			<Dialog open={pendingLeave !== null} onOpenChange={(open) => !open && setPendingLeave(null)}>
				<DialogContent data-testid="team-detail-unsaved-dialog">
					<DialogHeader>
						<DialogTitle>{t("teams.unsavedChanges.title")}</DialogTitle>
						<DialogDescription>{t("teams.unsavedChanges.description")}</DialogDescription>
					</DialogHeader>
					<DialogFooter>
						<Button type="button" variant="outline" size="sm" onClick={() => setPendingLeave(null)} data-testid="team-detail-unsaved-stay">
							{t("teams.unsavedChanges.stay")}
						</Button>
						<Button type="button" variant="destructive" size="sm" onClick={leaveAfterDiscard} data-testid="team-detail-unsaved-discard">
							{t("teams.unsavedChanges.discard")}
						</Button>
					</DialogFooter>
				</DialogContent>
			</Dialog>
		</div>
	);
}