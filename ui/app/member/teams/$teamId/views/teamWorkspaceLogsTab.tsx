import { MemberLogsPanel } from "@/components/memberLogs/memberLogsPanel";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import type { MemberTeamWorkspaceHealth } from "@/lib/store/apis/memberTeamWorkspaceApi";
import { Activity, AlertTriangle, Clock, Coins, Hash } from "lucide-react";
import { useTranslation } from "react-i18next";

interface Props {
	teamID: string;
	health?: MemberTeamWorkspaceHealth;
}

export default function TeamWorkspaceLogsTab({ teamID, health }: Props) {
	const { t } = useTranslation("governance-ui");
	const available = Boolean(health?.available);
	const daily = health?.daily ?? [];
	const maxDaily = Math.max(1, ...daily.map((d) => d.request_count));
	const errorRate = health?.error_rate ?? 0;
	const successRate = health?.success_rate ?? 0;

	return (
		<div className="space-y-4" data-testid={`member-team-logs-tab-${teamID}`}>
			<Card data-testid="member-team-health-card">
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<Activity className="h-4 w-4" />
						{t("memberTeamWorkspace.health.title")}
					</CardTitle>
					<CardDescription>
						{available
							? t("memberTeamWorkspace.health.description", { days: health?.window_days ?? 7 })
							: t("memberTeamWorkspace.health.unavailable")}
					</CardDescription>
				</CardHeader>
				{available ? (
					<CardContent className="space-y-4">
						<div className="grid grid-cols-2 gap-3 md:grid-cols-5">
							<div className="bg-muted/50 rounded-md p-3" data-testid="member-team-health-requests">
								<div className="text-muted-foreground flex items-center gap-1 text-xs">
									<Hash className="h-3 w-3" />
									{t("memberTeamWorkspace.health.requests")}
								</div>
								<div className="mt-1 text-xl font-semibold">{health?.total_requests ?? 0}</div>
							</div>
							<div className="bg-muted/50 rounded-md p-3" data-testid="member-team-health-success-rate">
								<div className="text-muted-foreground text-xs">{t("memberTeamWorkspace.health.successRate")}</div>
								<div className="mt-1 text-xl font-semibold">{successRate.toFixed(1)}%</div>
							</div>
							<div className="bg-muted/50 rounded-md p-3" data-testid="member-team-health-error-rate">
								<div className="text-muted-foreground flex items-center gap-1 text-xs">
									<AlertTriangle className="h-3 w-3" />
									{t("memberTeamWorkspace.health.errorRate")}
								</div>
								<div className="mt-1 text-xl font-semibold">{errorRate.toFixed(1)}%</div>
							</div>
							<div className="bg-muted/50 rounded-md p-3" data-testid="member-team-health-latency">
								<div className="text-muted-foreground flex items-center gap-1 text-xs">
									<Clock className="h-3 w-3" />
									{t("memberTeamWorkspace.health.avgLatency")}
								</div>
								<div className="mt-1 text-xl font-semibold">{(health?.average_latency_ms ?? 0).toFixed(0)} ms</div>
							</div>
							<div className="bg-muted/50 rounded-md p-3" data-testid="member-team-health-cost">
								<div className="text-muted-foreground flex items-center gap-1 text-xs">
									<Coins className="h-3 w-3" />
									{t("memberTeamWorkspace.health.actualCost")}
								</div>
								<div className="mt-1 text-xl font-semibold">${(health?.total_cost ?? 0).toFixed(4)}</div>
								<div className="text-muted-foreground text-[10px]">
									{health?.total_tokens ?? 0} {t("memberTeamWorkspace.health.tokensShort")}
								</div>
							</div>
						</div>
						{daily.length > 0 ? (
							<div className="space-y-1" data-testid="member-team-health-daily">
								<p className="text-muted-foreground text-xs">{t("memberTeamWorkspace.health.dailyTrend")}</p>
								<div className="flex items-end gap-1">
									{daily.map((day) => (
										<div key={day.date} className="flex flex-1 flex-col items-center gap-1" title={`${day.date}: ${day.request_count}`}>
											<div className="bg-muted flex h-16 w-full items-end overflow-hidden rounded-sm">
												<div className="bg-primary w-full" style={{ height: `${Math.max(2, (day.request_count / maxDaily) * 100)}%` }} />
											</div>
											<span className="text-muted-foreground text-[9px]">{day.date.slice(5)}</span>
										</div>
									))}
								</div>
							</div>
						) : null}
					</CardContent>
				) : null}
			</Card>
			<MemberLogsPanel teamID={teamID} />
		</div>
	);
}