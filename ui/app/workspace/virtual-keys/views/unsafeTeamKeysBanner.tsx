import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { TeamSelector } from "@/components/entitySelectors/teamSelector";
import { useGetUnsafeTeamVirtualKeysQuery } from "@/lib/store";
import { Link } from "@tanstack/react-router";
import { AlertTriangle, ArrowRight, Loader2, RefreshCw, X } from "lucide-react";
import { parseAsString, useQueryStates } from "nuqs";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";

const DEFAULT_LIMIT = 5;
const EXPANDED_LIMIT = 100;

// UnsafeTeamKeysBanner — read-only audit for team-governed keys that still carry
// allow_all_keys=true (created before P3b forbidden it on write). Such a key may
// silently fall back to the gateway's global provider key pool and cross team
// boundaries, so the remediation stays an explicit per-key edit: each row links
// straight into the edit sheet, where the operator names the provider keys
// explicitly. Loading and error states stay visible instead of pretending the
// risk is gone.
export default function UnsafeTeamKeysBanner() {
	const { t } = useTranslation("governance-ui");
	const [urlState, setUrlState] = useQueryStates(
		{
			unsafe_team_id: parseAsString.withDefault(""),
			unsafe_show_all: parseAsString.withDefault(""),
		},
		{ history: "replace" },
	);

	const teamId = urlState.unsafe_team_id;
	const showAll = urlState.unsafe_show_all === "1";

	const { data, isLoading, isError, refetch } = useGetUnsafeTeamVirtualKeysQuery({
		limit: showAll ? EXPANDED_LIMIT : DEFAULT_LIMIT,
		offset: 0,
		team_id: teamId || undefined,
	});

	const rows = data?.virtual_keys ?? [];
	const total = data?.total_count ?? rows.length;

	const teamFallback = useMemo(() => {
		if (!teamId) return null;
		const row = rows.find((vk) => vk.team_id === teamId);
		if (!row) return null;
		return { value: teamId, label: row.team_name || teamId };
	}, [rows, teamId]);

	if (!isLoading && !isError && rows.length === 0 && !teamId) return null;

	const handleTeamChange = (value: string) => {
		setUrlState({ unsafe_team_id: value || null, unsafe_show_all: null });
	};

	const toggleShowAll = () => {
		setUrlState({ unsafe_show_all: showAll ? null : "1" });
	};

	return (
		<Card className="mb-4 border-amber-500/40 bg-amber-500/5" data-testid="unsafe-team-keys-banner">
			<CardHeader className="pb-2">
				<CardTitle className="flex items-center gap-2 text-base">
					{isLoading ? (
						<>
							<Loader2 className="h-4 w-4 animate-spin" />
							{t("page.unsafeTeamKeys.loading")}
						</>
					) : isError ? (
						<>
							<AlertTriangle className="h-4 w-4 text-amber-500" />
							{t("page.unsafeTeamKeys.loadFailed")}
						</>
					) : (
						<>
							<AlertTriangle className="h-4 w-4 text-amber-500" />
							{t("page.unsafeTeamKeys.title", { count: total })}
						</>
					)}
				</CardTitle>
				{!isLoading && !isError && <CardDescription>{t("page.unsafeTeamKeys.description")}</CardDescription>}
			</CardHeader>
			<CardContent className="space-y-2">
				{isLoading && (
					<div className="text-muted-foreground flex items-center gap-2 text-sm" data-testid="unsafe-team-keys-banner-loading">
						<Loader2 className="h-4 w-4 animate-spin" />
						{t("page.unsafeTeamKeys.loading")}
					</div>
				)}

				{isError && (
					<div
						className="bg-background/60 flex flex-wrap items-center justify-between gap-2 rounded-sm border border-amber-500/40 px-3 py-2"
						data-testid="unsafe-team-keys-banner-error"
					>
						<span className="text-sm">{t("page.unsafeTeamKeys.loadFailed")}</span>
						<Button type="button" variant="outline" size="sm" onClick={() => void refetch()} data-testid="unsafe-team-keys-banner-retry">
							<RefreshCw className="mr-1 h-3 w-3" />
							{t("page.unsafeTeamKeys.retry")}
						</Button>
					</div>
				)}

				{!isLoading && !isError && (
					<>
						<div className="flex flex-wrap items-center gap-2" data-testid="unsafe-team-keys-team-filter">
							<div className="min-w-[220px] flex-1">
								<TeamSelector
									value={teamId}
									onChange={handleTeamChange}
									placeholder={t("page.unsafeTeamKeys.teamFilterPlaceholder")}
									fallbackOption={teamFallback}
								/>
							</div>
							{teamId && (
								<Button
									type="button"
									variant="ghost"
									size="sm"
									onClick={() => handleTeamChange("")}
									data-testid="unsafe-team-keys-clear-team-filter"
								>
									<X className="mr-1 h-3 w-3" />
									{t("page.unsafeTeamKeys.clearTeamFilter")}
								</Button>
							)}
						</div>

						{rows.length === 0 ? (
							<p className="text-muted-foreground text-sm" data-testid="unsafe-team-keys-no-results">
								{t("page.unsafeTeamKeys.noResults")}
							</p>
						) : (
							<>
								{rows.map((vk) => (
									<div
										key={vk.virtual_key_id}
										className="bg-background/60 flex flex-wrap items-center justify-between gap-2 rounded-sm border px-3 py-2"
										data-testid={`unsafe-team-keys-row-${vk.virtual_key_id}`}
									>
										<div className="min-w-0">
											<p className="truncate text-sm font-medium">{vk.name || vk.virtual_key_id}</p>
											<p className="text-muted-foreground truncate text-xs">
												{vk.team_name ? `${vk.team_name} · ` : ""}
												{vk.virtual_key_id}
											</p>
										</div>
										<div className="flex flex-wrap items-center gap-1">
											{vk.affected_providers.map((provider) => (
												<Badge key={provider} variant="outline">
													{provider}
												</Badge>
											))}
											<Button asChild variant="outline" size="sm" data-testid={`unsafe-team-keys-link-${vk.virtual_key_id}`}>
												<Link to="/workspace/config/api-keys" search={{ selected_vk: vk.virtual_key_id, edit: "1" }}>
													{t("page.unsafeTeamKeys.open")}
													<ArrowRight className="ml-1 h-3 w-3" />
												</Link>
											</Button>
										</div>
									</div>
								))}

								<p className="text-muted-foreground text-xs" data-testid="unsafe-team-keys-remediation">
									{t("page.unsafeTeamKeys.remediation")}
								</p>

								{total > rows.length && (
									<div className="flex flex-wrap items-center justify-between gap-2">
										<p className="text-muted-foreground text-xs">{t("page.unsafeTeamKeys.more", { count: total - rows.length })}</p>
										{!showAll ? (
											<Button type="button" variant="outline" size="sm" onClick={toggleShowAll} data-testid="unsafe-team-keys-view-all">
												{t("page.unsafeTeamKeys.viewAll")}
											</Button>
										) : null}
									</div>
								)}

								{showAll && total > DEFAULT_LIMIT && (
									<div className="flex justify-end">
										<Button type="button" variant="ghost" size="sm" onClick={toggleShowAll} data-testid="unsafe-team-keys-collapse">
											{t("page.unsafeTeamKeys.collapse")}
										</Button>
									</div>
								)}
							</>
						)}
					</>
				)}
			</CardContent>
		</Card>
	);
}