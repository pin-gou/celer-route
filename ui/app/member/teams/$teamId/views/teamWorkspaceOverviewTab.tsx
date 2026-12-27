import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { MemberTeamWorkspaceOverview } from "@/lib/store/apis/memberTeamWorkspaceApi";
import { Building2, ClipboardList, Clock, Coins, Gauge, KeyRound, Mail, ShieldCheck, UserCheck, Users } from "lucide-react";
import { useTranslation } from "react-i18next";

interface Props {
	overview: MemberTeamWorkspaceOverview;
	onNavigateTab?: (tab: string) => void;
}

export default function TeamWorkspaceOverviewTab({ overview, onNavigateTab }: Props) {
	const { t } = useTranslation("governance-ui");
	const profile = overview.team_pricing_profile;
	const pipeline = overview.onboarding_pipeline ?? {
		active_members: overview.member_count,
		pending_invitations: overview.invited_count,
		expiring_soon_invitations: 0,
		expiring_window_hours: 48,
		expired_invitations: 0,
		pending_join_requests: 0,
	};

	return (
		<div className="space-y-4" data-testid="member-team-overview">
			<div className="grid grid-cols-1 gap-4 md:grid-cols-2">
				<Card>
					<CardHeader>
						<CardTitle className="flex items-center gap-2 text-base">
							<Building2 className="h-4 w-4" />
							{t("memberTeamWorkspace.overview.teamSummary")}
						</CardTitle>
					</CardHeader>
					<CardContent className="space-y-2 text-sm">
						<div className="flex justify-between gap-3">
							<span className="text-muted-foreground">{t("memberTeamWorkspace.overview.name")}</span>
							<span className="font-medium" data-testid="member-team-overview-name">
								{overview.name}
							</span>
						</div>
						<div className="flex justify-between gap-3">
							<span className="text-muted-foreground">{t("memberTeamWorkspace.overview.description")}</span>
							<span className="max-w-[60%] text-right" data-testid="member-team-overview-description">
								{overview.description || t("memberTeamWorkspace.overview.noDescription")}
							</span>
						</div>
						<div className="flex justify-between gap-3">
							<span className="text-muted-foreground">{t("memberTeamWorkspace.overview.activeMembers")}</span>
							<span className="font-medium" data-testid="member-team-overview-member-count">
								{overview.member_count}
							</span>
						</div>
						<div className="flex justify-between gap-3">
							<span className="text-muted-foreground">{t("memberTeamWorkspace.overview.invitedMembers")}</span>
							<span className="font-medium" data-testid="member-team-overview-invited-count">
								{overview.invited_count}
							</span>
						</div>
						<div className="flex justify-between gap-3">
							<span className="text-muted-foreground">{t("memberTeamWorkspace.overview.myRole")}</span>
							<Badge variant="outline">{t(`teams.role_${overview.my_role}`, { defaultValue: overview.my_role })}</Badge>
						</div>
					</CardContent>
				</Card>

				<Card>
					<CardHeader>
						<CardTitle className="flex items-center gap-2 text-base">
							<Coins className="h-4 w-4" />
							{t("memberTeamWorkspace.overview.teamBudget")}
						</CardTitle>
						<CardDescription>{t("memberTeamWorkspace.overview.teamBudgetReadOnly")}</CardDescription>
					</CardHeader>
					<CardContent className="space-y-3 text-sm" data-testid="member-team-overview-budgets">
						{overview.budgets.length === 0 ? (
							<p className="text-muted-foreground">{t("memberTeamWorkspace.overview.noBudgets")}</p>
						) : (
							overview.budgets.map((budget) => {
								const effectiveMax = budget.effective_max > 0 ? budget.effective_max : budget.max_limit;
								const pct = effectiveMax > 0 ? Math.min(100, Math.max(0, (budget.current_usage / effectiveMax) * 100)) : 0;
								return (
									<div key={budget.id} className="space-y-1" data-testid={`member-team-overview-budget-${budget.id}`}>
										<div className="flex justify-between gap-2">
											<span className="font-medium">
												${budget.current_usage.toFixed(2)} / ${effectiveMax.toFixed(2)}
											</span>
											<span className="text-muted-foreground text-xs">{budget.reset_duration}</span>
										</div>
										<div className="bg-muted h-2 w-full overflow-hidden rounded-full">
											<div className="bg-primary h-full" style={{ width: `${pct}%` }} />
										</div>
									</div>
								);
							})
						)}
						{overview.rate_limit ? (
							<div className="border-border border-t pt-2" data-testid="member-team-overview-rate-limit">
								<div className="text-muted-foreground mb-1 flex items-center gap-1 text-xs font-medium">
									<Gauge className="h-3 w-3" />
									{t("memberTeamWorkspace.overview.rateLimit")}
								</div>
								<div className="text-xs">
									{overview.rate_limit.request_max_limit
										? t("memberTeamWorkspace.overview.rateLimitRequests", {
												limit: overview.rate_limit.request_max_limit,
												window: overview.rate_limit.request_reset_duration ?? "—",
											})
										: null}
									{overview.rate_limit.request_max_limit && overview.rate_limit.token_max_limit ? " · " : null}
									{overview.rate_limit.token_max_limit
										? t("memberTeamWorkspace.overview.rateLimitTokens", {
												limit: overview.rate_limit.token_max_limit,
												window: overview.rate_limit.token_reset_duration ?? "—",
											})
										: null}
								</div>
							</div>
						) : null}
					</CardContent>
				</Card>
			</div>

			<Card data-testid="member-team-overview-onboarding-pipeline">
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<ClipboardList className="h-4 w-4" />
						{t("memberTeamWorkspace.overview.pipeline.title")}
					</CardTitle>
					<CardDescription>
						{t("memberTeamWorkspace.overview.pipeline.description", {
							hours: pipeline.expiring_window_hours ?? 48,
						})}
					</CardDescription>
				</CardHeader>
				<CardContent className="space-y-4">
					<div className="grid grid-cols-2 gap-3 md:grid-cols-5">
						<div className="bg-muted/30 rounded-sm border p-3">
							<div className="text-muted-foreground flex items-center gap-1 text-xs">
								<UserCheck className="h-3 w-3" />
								{t("memberTeamWorkspace.overview.pipeline.activeMembers")}
							</div>
							<div className="mt-1 text-xl font-semibold" data-testid="member-team-overview-pipeline-active-members">
								{pipeline.active_members}
							</div>
						</div>
						<div className="bg-muted/30 rounded-sm border p-3">
							<div className="text-muted-foreground flex items-center gap-1 text-xs">
								<Mail className="h-3 w-3" />
								{t("memberTeamWorkspace.overview.pipeline.pendingInvitations")}
							</div>
							<div className="mt-1 text-xl font-semibold" data-testid="member-team-overview-pipeline-pending-invitations">
								{pipeline.pending_invitations}
							</div>
						</div>
						<div className="bg-muted/30 rounded-sm border p-3">
							<div className="text-muted-foreground flex items-center gap-1 text-xs">
								<Clock className="h-3 w-3" />
								{t("memberTeamWorkspace.overview.pipeline.expiringSoon")}
							</div>
							<div className="mt-1 text-xl font-semibold" data-testid="member-team-overview-pipeline-expiring-invitations">
								{pipeline.expiring_soon_invitations}
							</div>
						</div>
						<div className="bg-muted/30 rounded-sm border p-3">
							<div className="text-muted-foreground flex items-center gap-1 text-xs">
								<Mail className="h-3 w-3" />
								{t("memberTeamWorkspace.overview.pipeline.expiredInvitations")}
							</div>
							<div className="mt-1 text-xl font-semibold" data-testid="member-team-overview-pipeline-expired-invitations">
								{pipeline.expired_invitations}
							</div>
						</div>
						<div className="bg-muted/30 rounded-sm border p-3">
							<div className="text-muted-foreground flex items-center gap-1 text-xs">
								<ClipboardList className="h-3 w-3" />
								{t("memberTeamWorkspace.overview.pipeline.pendingJoinRequests")}
							</div>
							<div className="mt-1 text-xl font-semibold" data-testid="member-team-overview-pipeline-pending-join-requests">
								{pipeline.pending_join_requests}
							</div>
						</div>
					</div>
					{onNavigateTab ? (
						<div className="flex flex-wrap gap-2">
							<Button
								variant="outline"
								size="sm"
								onClick={() => onNavigateTab("invitations")}
								data-testid="member-team-overview-open-invitations"
							>
								<Mail className="mr-1 h-4 w-4" />
								{t("memberTeamWorkspace.overview.pipeline.openInvitations")}
							</Button>
							<Button
								variant="outline"
								size="sm"
								onClick={() => onNavigateTab("requests")}
								data-testid="member-team-overview-open-requests"
							>
								<ClipboardList className="mr-1 h-4 w-4" />
								{t("memberTeamWorkspace.overview.pipeline.openRequests")}
							</Button>
						</div>
					) : null}
					<p className="text-muted-foreground text-xs" data-testid="member-team-overview-pipeline-note">
						{t("memberTeamWorkspace.overview.pipeline.note")}
					</p>
				</CardContent>
			</Card>

			<div className="grid grid-cols-1 gap-4 md:grid-cols-2">
				<Card>
					<CardHeader>
						<CardTitle className="flex items-center gap-2 text-base">
							<ShieldCheck className="h-4 w-4" />
							{t("memberTeamWorkspace.overview.modelPolicies")}
						</CardTitle>
						<CardDescription>{t("memberTeamWorkspace.overview.modelPoliciesReadOnly")}</CardDescription>
					</CardHeader>
					<CardContent className="space-y-2 text-sm" data-testid="member-team-overview-model-policies">
						<div className="flex justify-between">
							<span className="text-muted-foreground">{t("memberTeamWorkspace.overview.policyCount")}</span>
							<span className="font-medium">{overview.model_policy_summary.policy_count}</span>
						</div>
						<div className="flex justify-between">
							<span className="text-muted-foreground">{t("memberTeamWorkspace.overview.restrictedProviders")}</span>
							<span className="font-medium">{overview.model_policy_summary.restricted_provider_count}</span>
						</div>
						{overview.model_policies.length > 0 ? (
							<ul className="space-y-1 pt-1">
								{overview.model_policies.map((policy) => (
									<li key={policy.id} className="flex flex-wrap items-center justify-between gap-2 text-xs">
										<span className="font-mono">{policy.provider}</span>
										<span className="text-muted-foreground">
											{t("memberTeamWorkspace.overview.allowedShort", {
												models: policy.allowed_models.length ? policy.allowed_models.join(", ") : "∅",
											})}
											{policy.blacklisted_models.length
												? ` · ${t("memberTeamWorkspace.overview.blacklistedShort", {
														models: policy.blacklisted_models.join(", "),
													})}`
												: ""}
										</span>
									</li>
								))}
							</ul>
						) : null}
					</CardContent>
				</Card>

				<Card>
					<CardHeader>
						<CardTitle className="flex items-center gap-2 text-base">
							<Coins className="h-4 w-4" />
							{t("memberTeamWorkspace.overview.pricingProfile")}
						</CardTitle>
						<CardDescription>{t("memberTeamWorkspace.overview.pricingProfileReadOnly")}</CardDescription>
					</CardHeader>
					<CardContent className="space-y-2 text-sm" data-testid="member-team-overview-pricing-profile">
						<div className="flex justify-between">
							<span className="text-muted-foreground">{t("memberTeamWorkspace.overview.pricingMode")}</span>
							<Badge variant="outline">{profile.mode}</Badge>
						</div>
						<div className="flex justify-between">
							<span className="text-muted-foreground">{t("memberTeamWorkspace.overview.marginMultiplier")}</span>
							<span className="font-medium">×{profile.margin_multiplier}</span>
						</div>
						<div className="flex justify-between">
							<span className="text-muted-foreground">{t("memberTeamWorkspace.overview.profileSource")}</span>
							<span className="text-xs">
								{profile.configured
									? t("memberTeamWorkspace.overview.profileConfigured")
									: t("memberTeamWorkspace.overview.profileDefault")}
							</span>
						</div>
					</CardContent>
				</Card>
			</div>

			<Card>
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<KeyRound className="h-4 w-4" />
						{t("memberTeamWorkspace.overview.sharedTemplateKeys")}
					</CardTitle>
					<CardDescription>{t("memberTeamWorkspace.overview.sharedTemplateKeysDesc")}</CardDescription>
				</CardHeader>
				<CardContent data-testid="member-team-overview-shared-keys">
					{overview.shared_template_virtual_keys.length === 0 ? (
						<p className="text-muted-foreground text-sm">{t("memberTeamWorkspace.overview.noSharedKeys")}</p>
					) : (
						<Table>
							<TableHeader>
								<TableRow>
									<TableHead>{t("memberTeamWorkspace.overview.keyName")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.overview.keyId")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.overview.keyStatus")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.overview.keyExpires")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{overview.shared_template_virtual_keys.map((vk) => (
									<TableRow key={vk.id}>
										<TableCell className="font-medium">{vk.name || "—"}</TableCell>
										<TableCell className="font-mono text-xs">{vk.id}</TableCell>
										<TableCell>
											<Badge variant={vk.status === "active" ? "success" : "secondary"}>{vk.status}</Badge>
										</TableCell>
										<TableCell className="text-xs">
											{vk.expires_at ? new Date(vk.expires_at).toLocaleString() : t("memberTeamWorkspace.overview.never")}
										</TableCell>
									</TableRow>
								))}
							</TableBody>
						</Table>
					)}
				</CardContent>
			</Card>

			<Card data-testid="member-team-overview-expiring-keys">
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<KeyRound className="h-4 w-4" />
						{t("memberTeamWorkspace.overview.expiringKeys")}
					</CardTitle>
					<CardDescription>
						{t("memberTeamWorkspace.overview.expiringKeysDesc", { days: overview.expiring_virtual_keys_window_days ?? 7 })}
					</CardDescription>
				</CardHeader>
				<CardContent>
					{(overview.expiring_virtual_keys ?? []).length === 0 ? (
						<p className="text-muted-foreground text-sm" data-testid="member-team-overview-expiring-keys-empty">
							{t("memberTeamWorkspace.overview.noExpiringKeys")}
						</p>
					) : (
						<Table>
							<TableHeader>
								<TableRow>
									<TableHead>{t("memberTeamWorkspace.overview.keyName")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.overview.keyId")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.overview.keyOwner")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.overview.keyStatus")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.overview.keyExpires")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{(overview.expiring_virtual_keys ?? []).map((vk) => (
									<TableRow key={vk.id} data-testid={`member-team-overview-expiring-key-${vk.id}`}>
										<TableCell className="font-medium">{vk.name || "—"}</TableCell>
										<TableCell className="font-mono text-xs">{vk.id}</TableCell>
										<TableCell className="text-xs">
											{t(`memberTeamWorkspace.overview.keyOwnerType_${vk.owner_type}`, { defaultValue: vk.owner_type })}
										</TableCell>
										<TableCell>
											<Badge variant={vk.status === "expired" ? "destructive" : vk.status === "active" ? "success" : "secondary"}>
												{t(`memberTeamWorkspace.overview.keyExpiryStatus_${vk.status}`, { defaultValue: vk.status })}
											</Badge>
										</TableCell>
										<TableCell className="text-xs">{new Date(vk.expires_at).toLocaleString()}</TableCell>
									</TableRow>
								))}
							</TableBody>
						</Table>
					)}
					<p className="text-muted-foreground mt-3 text-xs" data-testid="member-team-overview-expiring-keys-note">
						{t("memberTeamWorkspace.overview.expiringKeysBoundary")}
					</p>
				</CardContent>
			</Card>

			<div className="text-muted-foreground flex items-center gap-1.5 text-xs" data-testid="member-team-overview-boundary">
				<Users className="h-3 w-3" />
				{t("memberTeamWorkspace.overview.boundaryNote")}
			</div>
		</div>
	);
}