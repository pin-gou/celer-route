import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import {
	getErrorMessage,
	useDeleteMemberTeamModelPolicyMutation,
	useListMemberTeamModelPoliciesQuery,
	useUpsertMemberTeamModelPolicyMutation,
} from "@/lib/store";
import type { TeamModelPolicy } from "@/lib/store/apis/teamModelPoliciesApi";
import { Loader2, Pencil, Plus, RefreshCw, Save, Trash2 } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

interface Props {
	teamID: string;
}

function parseModelList(raw: string): string[] {
	return raw
		.split(",")
		.map((v) => v.trim())
		.filter((v) => v.length > 0);
}

export default function TeamWorkspacePoliciesTab({ teamID }: Props) {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isFetching, error, refetch } = useListMemberTeamModelPoliciesQuery(teamID);
	const [upsertPolicy, { isLoading: isSaving }] = useUpsertMemberTeamModelPolicyMutation();
	const [deletePolicy] = useDeleteMemberTeamModelPolicyMutation();

	const [provider, setProvider] = useState("");
	const [allowed, setAllowed] = useState("");
	const [blacklisted, setBlacklisted] = useState("");
	const [editing, setEditing] = useState<string | null>(null);

	const policies = data ?? [];

	const resetForm = () => {
		setProvider("");
		setAllowed("");
		setBlacklisted("");
		setEditing(null);
	};

	const onEdit = (policy: TeamModelPolicy) => {
		setProvider(policy.provider);
		setAllowed(policy.allowed_models.join(", "));
		setBlacklisted(policy.blacklisted_models.join(", "));
		setEditing(policy.provider);
	};

	const onSave = async () => {
		const normalized = provider.trim().toLowerCase();
		if (!normalized) {
			toast.error(t("memberTeamWorkspace.policies.providerRequired"));
			return;
		}
		try {
			await upsertPolicy({
				teamID,
				provider: normalized,
				body: {
					allowed_models: parseModelList(allowed),
					blacklisted_models: parseModelList(blacklisted),
				},
			}).unwrap();
			toast.success(t("memberTeamWorkspace.policies.saved", { provider: normalized }));
			resetForm();
			refetch();
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const onDelete = async (policyProvider: string) => {
		try {
			await deletePolicy({ teamID, provider: policyProvider }).unwrap();
			toast.success(t("memberTeamWorkspace.policies.deleted", { provider: policyProvider }));
			if (editing === policyProvider) resetForm();
			refetch();
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	return (
		<div className="space-y-4" data-testid="member-team-policies">
			<Card>
				<CardHeader>
					<CardTitle className="text-base">{t("memberTeamWorkspace.policies.formTitle")}</CardTitle>
					<CardDescription>{t("memberTeamWorkspace.policies.formDesc")}</CardDescription>
				</CardHeader>
				<CardContent className="space-y-3">
					<div className="grid grid-cols-1 gap-3 md:grid-cols-3">
						<div className="space-y-1">
							<Label htmlFor="member-team-policy-provider">{t("memberTeamWorkspace.policies.provider")}</Label>
							<Input
								id="member-team-policy-provider"
								value={provider}
								onChange={(e) => setProvider(e.target.value)}
								placeholder="openai"
								disabled={!!editing}
								data-testid="member-team-policy-provider-input"
							/>
						</div>
						<div className="space-y-1">
							<Label htmlFor="member-team-policy-allowed">{t("memberTeamWorkspace.policies.allowedModels")}</Label>
							<Input
								id="member-team-policy-allowed"
								value={allowed}
								onChange={(e) => setAllowed(e.target.value)}
								placeholder="gpt-4o, gpt-4o-mini"
								data-testid="member-team-policy-allowed-input"
							/>
						</div>
						<div className="space-y-1">
							<Label htmlFor="member-team-policy-blacklisted">{t("memberTeamWorkspace.policies.blacklistedModels")}</Label>
							<Input
								id="member-team-policy-blacklisted"
								value={blacklisted}
								onChange={(e) => setBlacklisted(e.target.value)}
								placeholder="o1-preview"
								data-testid="member-team-policy-blacklisted-input"
							/>
						</div>
					</div>
					<p className="text-muted-foreground text-xs">{t("memberTeamWorkspace.policies.formHint")}</p>
					<div className="flex gap-2">
						<Button onClick={() => void onSave()} isLoading={isSaving} data-testid="member-team-policy-save">
							{editing ? <Save className="mr-1 h-4 w-4" /> : <Plus className="mr-1 h-4 w-4" />}
							{t("memberTeamWorkspace.policies.save")}
						</Button>
						{editing ? (
							<Button variant="outline" onClick={resetForm} data-testid="member-team-policy-cancel-edit">
								{t("memberTeamWorkspace.cancel")}
							</Button>
						) : null}
					</div>
				</CardContent>
			</Card>

			<Card>
				<CardHeader className="flex flex-row items-start justify-between gap-3">
					<div>
						<CardTitle className="text-base">{t("memberTeamWorkspace.policies.title")}</CardTitle>
						<CardDescription>{t("memberTeamWorkspace.policies.description")}</CardDescription>
					</div>
					<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="member-team-policies-refresh">
						<RefreshCw className="mr-1 h-4 w-4" />
						{t("memberTeamWorkspace.refresh")}
					</Button>
				</CardHeader>
				<CardContent>
					{isLoading ? (
						<div className="text-muted-foreground flex justify-center py-8" data-testid="member-team-policies-loading">
							<Loader2 className="h-5 w-5 animate-spin" />
						</div>
					) : error ? (
						<div className="text-destructive py-4 text-sm" data-testid="member-team-policies-error">
							{getErrorMessage(error)}
						</div>
					) : policies.length === 0 ? (
						<div className="text-muted-foreground py-8 text-center text-sm" data-testid="member-team-policies-empty">
							{t("memberTeamWorkspace.policies.empty")}
						</div>
					) : (
						<Table data-testid="member-team-policies-table">
							<TableHeader>
								<TableRow>
									<TableHead>{t("memberTeamWorkspace.policies.provider")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.policies.allowedModels")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.policies.blacklistedModels")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.policies.colActions")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{policies.map((policy) => (
									<TableRow key={policy.id} data-testid={`member-team-policy-row-${policy.provider}`}>
										<TableCell className="font-mono text-xs font-medium">{policy.provider}</TableCell>
										<TableCell className="text-xs">
											{policy.allowed_models.length ? (
												<div className="flex flex-wrap gap-1">
													{policy.allowed_models.map((model) => (
														<Badge key={model} variant="outline" className="font-mono">
															{model}
														</Badge>
													))}
												</div>
											) : (
												<span className="text-muted-foreground">{t("memberTeamWorkspace.policies.none")}</span>
											)}
										</TableCell>
										<TableCell className="text-xs">
											{policy.blacklisted_models.length ? (
												<div className="flex flex-wrap gap-1">
													{policy.blacklisted_models.map((model) => (
														<Badge key={model} variant="destructive" className="font-mono">
															{model}
														</Badge>
													))}
												</div>
											) : (
												<span className="text-muted-foreground">{t("memberTeamWorkspace.policies.none")}</span>
											)}
										</TableCell>
										<TableCell>
											<div className="flex items-center gap-1">
												<Button
													variant="ghost"
													size="sm"
													onClick={() => onEdit(policy)}
													data-testid={`member-team-policy-edit-${policy.provider}`}
												>
													<Pencil className="mr-1 h-3.5 w-3.5" />
													{t("memberTeamWorkspace.policies.edit")}
												</Button>
												<Button
													variant="ghost"
													size="sm"
													className="text-destructive hover:text-destructive"
													onClick={() => void onDelete(policy.provider)}
													data-testid={`member-team-policy-delete-${policy.provider}`}
												>
													<Trash2 className="mr-1 h-3.5 w-3.5" />
													{t("memberTeamWorkspace.policies.delete")}
												</Button>
											</div>
										</TableCell>
									</TableRow>
								))}
							</TableBody>
						</Table>
					)}
				</CardContent>
			</Card>
		</div>
	);
}