import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { MemberModelEntry } from "@/lib/store/apis/sessionApi";
import { useTranslation } from "react-i18next";

interface Props {
	models: MemberModelEntry[];
	testIdPrefix?: string;
}

function formatPerMillion(value?: string): string {
	if (!value) return "—";
	const parsed = Number(value);
	if (!Number.isFinite(parsed)) return value;
	return `$${(parsed * 1_000_000).toFixed(4)} / 1M`;
}

export function MemberModelCatalogList({ models, testIdPrefix = "member-models" }: Props) {
	const { t } = useTranslation("governance-ui");

	if (models.length === 0) {
		return (
			<p className="text-muted-foreground py-6 text-center text-sm" data-testid={`${testIdPrefix}-empty`}>
				{t("memberModels.empty")}
			</p>
		);
	}

	return (
		<Table data-testid={`${testIdPrefix}-table`}>
			<TableHeader>
				<TableRow>
					<TableHead>{t("memberModels.columns.model")}</TableHead>
					<TableHead>{t("memberModels.columns.context")}</TableHead>
					<TableHead>{t("memberModels.columns.capabilities")}</TableHead>
					<TableHead>{t("memberModels.columns.pricing")}</TableHead>
					<TableHead>{t("memberModels.columns.teams")}</TableHead>
				</TableRow>
			</TableHeader>
			<TableBody>
				{models.map((model) => {
					const caps = model.capabilities;
					// Explicit nested keys keep static i18n usage checks happy.
					const modality = caps?.input_modalities?.length
						? `${caps.input_modalities.join("+")} → ${(caps.output_modalities ?? ["text"]).join("+")}`
						: caps?.modality;
					return (
						<TableRow key={model.id} data-testid={`${testIdPrefix}-row-${model.id}`}>
							<TableCell className="text-xs">
								<div className="flex flex-wrap items-center gap-1.5">
									<span className="font-mono font-medium" data-testid={`${testIdPrefix}-id-${model.id}`}>
										{model.id}
									</span>
									{model.is_deprecated ? <Badge variant="warning">{t("memberModels.deprecated")}</Badge> : null}
								</div>
								<div className="text-muted-foreground mt-0.5">{model.provider_display_name || model.provider}</div>
							</TableCell>
							<TableCell className="text-xs whitespace-nowrap">
								{model.context_length ? (
									<div>{t("memberModels.contextLength", { count: model.context_length })}</div>
								) : (
									<span className="text-muted-foreground">—</span>
								)}
								{model.max_output_tokens ? (
									<div className="text-muted-foreground">{t("memberModels.maxOutput", { count: model.max_output_tokens })}</div>
								) : null}
							</TableCell>
							<TableCell className="text-xs">
								<div className="flex flex-wrap gap-1">
									{caps?.tools ? <Badge variant="outline">{t("memberModels.capabilities.tools")}</Badge> : null}
									{caps?.vision ? <Badge variant="outline">{t("memberModels.capabilities.vision")}</Badge> : null}
									{caps?.tool_choice ? <Badge variant="outline">{t("memberModels.capabilities.toolChoice")}</Badge> : null}
									{modality ? <Badge variant="secondary">{modality}</Badge> : null}
								</div>
								{caps?.supported_parameters?.length ? (
									<div className="text-muted-foreground mt-1 line-clamp-2" title={caps.supported_parameters.join(", ")}>
										{caps.supported_parameters.join(", ")}
									</div>
								) : null}
							</TableCell>
							<TableCell className="text-xs whitespace-nowrap">
								{model.pricing ? (
									<>
										<div title={model.pricing.input_per_token}>
											{t("memberModels.pricing.input")}: {formatPerMillion(model.pricing.input_per_token)}
										</div>
										<div title={model.pricing.output_per_token}>
											{t("memberModels.pricing.output")}: {formatPerMillion(model.pricing.output_per_token)}
										</div>
										<div className="text-muted-foreground">{t("memberModels.pricing.basis", { basis: model.pricing.basis })}</div>
									</>
								) : (
									<span className="text-muted-foreground">{t("memberModels.pricing.unavailable")}</span>
								)}
							</TableCell>
							<TableCell className="text-xs">
								<div className="flex flex-wrap gap-1">
									{(model.teams ?? []).map((team) => (
										<Badge key={team.team_id} variant="secondary">
											{team.team_name || team.team_id}
										</Badge>
									))}
								</div>
							</TableCell>
						</TableRow>
					);
				})}
			</TableBody>
		</Table>
	);
}