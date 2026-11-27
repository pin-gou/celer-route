import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { useGetUnsafeTeamVirtualKeysQuery } from "@/lib/store";
import { Link } from "@tanstack/react-router";
import { AlertTriangle, ArrowRight } from "lucide-react";
import { useTranslation } from "react-i18next";

// UnsafeTeamKeysBanner — read-only audit for team-governed keys that still carry
// allow_all_keys=true (created before P3b forbidden it on write). Such a key may
// silently fall back to the gateway's global provider key pool and cross team
// boundaries, so the remediation stays an explicit per-key edit: each row links
// into the vk sheet, where the operator names the provider keys explicitly.
export default function UnsafeTeamKeysBanner() {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading } = useGetUnsafeTeamVirtualKeysQuery({ limit: 5 });

	const rows = data?.virtual_keys ?? [];
	if (isLoading || rows.length === 0) return null;

	const total = data?.total_count ?? rows.length;

	return (
		<Card className="mb-4 border-amber-500/40 bg-amber-500/5" data-testid="unsafe-team-keys-banner">
			<CardHeader className="pb-2">
				<CardTitle className="flex items-center gap-2 text-base">
					<AlertTriangle className="h-4 w-4 text-amber-500" />
					{t("page.unsafeTeamKeys.title", { count: total })}
				</CardTitle>
				<CardDescription>{t("page.unsafeTeamKeys.description")}</CardDescription>
			</CardHeader>
			<CardContent className="space-y-2">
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
								<Link to="/workspace/config/api-keys" search={{ selected_vk: vk.virtual_key_id }}>
									{t("page.unsafeTeamKeys.open")}
									<ArrowRight className="ml-1 h-3 w-3" />
								</Link>
							</Button>
						</div>
					</div>
				))}
				{total > rows.length && (
					<p className="text-muted-foreground text-xs">{t("page.unsafeTeamKeys.more", { count: total - rows.length })}</p>
				)}
			</CardContent>
		</Card>
	);
}