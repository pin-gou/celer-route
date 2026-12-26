import { MemberModelCatalogList } from "@/components/memberModels/modelCatalogList";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getErrorMessage, useMemberModelsQuery } from "@/lib/store";
import { Link } from "@tanstack/react-router";
import { BookOpen, Boxes, KeyRound, Loader2, RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";

export default function MemberModelsView() {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isFetching, isError, error, refetch } = useMemberModelsQuery();
	const models = data?.models ?? [];
	const teams = data?.teams ?? [];

	return (
		<div className="mx-auto max-w-6xl space-y-6 p-6 md:p-8" data-testid="member-models">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold" data-testid="member-models-title">
						<Boxes className="h-6 w-6" />
						{t("memberModels.title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("memberModels.subtitle")}</p>
				</div>
				<div className="flex flex-wrap items-center gap-2">
					<Button asChild variant="outline" size="sm" data-testid="member-models-keys-link">
						<Link to="/member/keys">
							<KeyRound className="mr-1 h-4 w-4" />
							{t("memberModels.manageKeys")}
						</Link>
					</Button>
					<Button asChild variant="outline" size="sm" data-testid="member-models-setup-link">
						<Link to="/member/setup-guide">
							<BookOpen className="mr-1 h-4 w-4" />
							{t("users.memberPortal.nav.setupGuide")}
						</Link>
					</Button>
					<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="member-models-refresh">
						<RefreshCw className="mr-1 h-4 w-4" />
						{t("memberModels.refresh")}
					</Button>
				</div>
			</header>

			{teamSections(teams, t)}

			<Card>
				<CardHeader>
					<CardTitle className="text-base" data-testid="member-models-list-title">
						{t("memberModels.listTitle", { count: models.length })}
					</CardTitle>
					<CardDescription>{data?.availability_note || t("memberModels.subtitle")}</CardDescription>
				</CardHeader>
				<CardContent>
					{isLoading ? (
						<div className="flex justify-center py-10" data-testid="member-models-loading">
							<Loader2 className="text-muted-foreground h-5 w-5 animate-spin" />
						</div>
					) : isError ? (
						<div className="space-y-2 py-6" data-testid="member-models-error">
							<p className="text-destructive text-sm">{getErrorMessage(error)}</p>
							<Button variant="outline" size="sm" onClick={() => refetch()}>
								{t("memberLogs.retry")}
							</Button>
						</div>
					) : (
						<MemberModelCatalogList models={models} />
					)}
				</CardContent>
			</Card>
			{data?.pricing_note ? (
				<p className="text-muted-foreground text-xs" data-testid="member-models-pricing-note">
					{data.pricing_note}
				</p>
			) : null}
		</div>
	);
}

function teamSections(
	teams: { team_id: string; team_name: string; shared_config_ready: boolean; provider_count: number; model_count: number }[],
	t: (key: string, options?: Record<string, unknown>) => string,
) {
	if (teams.length === 0) {
		return (
			<Card data-testid="member-models-teams-empty">
				<CardContent className="text-muted-foreground py-6 text-sm">{t("memberModels.noTeams")}</CardContent>
			</Card>
		);
	}
	return (
		<div className="grid grid-cols-1 gap-3 md:grid-cols-2 lg:grid-cols-3" data-testid="member-models-teams">
			{teams.map((team) => (
				<Card key={team.team_id} data-testid={`member-models-team-${team.team_id}`}>
					<CardContent className="flex flex-col gap-2 py-4">
						<div className="flex items-center justify-between gap-2">
							<span className="text-sm font-medium">{team.team_name}</span>
							<Badge variant={team.shared_config_ready ? "success" : "warning"}>
								{team.shared_config_ready ? t("memberModels.ready") : t("memberModels.notReady")}
							</Badge>
						</div>
						<div className="text-muted-foreground text-xs">
							{t("memberModels.teamSummary", { providers: team.provider_count, models: team.model_count })}
						</div>
						{!team.shared_config_ready ? <p className="text-muted-foreground text-xs">{t("users.memberSetupGuide.notReadyHint")}</p> : null}
					</CardContent>
				</Card>
			))}
		</div>
	);
}