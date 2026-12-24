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
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import {
	getErrorMessage,
	useDeleteTeamModelPolicyMutation,
	useGetProvidersQuery,
	useGetVirtualKeysQuery,
	useListTeamModelPoliciesQuery,
	useUpsertTeamModelPolicyMutation,
} from "@/lib/store";
import type { TeamModelPolicy, UpsertTeamModelPolicyRequest } from "@/lib/store/apis/teamModelPoliciesApi";
import { Plus, Save, ShieldCheck, Trash2 } from "lucide-react";
import { Fragment, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

interface TeamModelPoliciesSectionProps {
	teamID: string;
}

// TeamModelPoliciesSection — the per-team model ACL editor (Phase 6 /
// D6). One row per provider; the table is the editing surface for both
// the existing rows (allowed_models + blacklisted_models edit inline) and
// the "add rule" flow (pick a provider not already in the table).
//
// D6 兜底 (plan.md §7 / model-acl.md §D6):
//   the resolver composes effective_allowed = VK.AllowedModels ∩
//   TeamPolicies.AllowedModels. The backend treats an empty
//   allowed_models list as deny-by-default (same as VK provider config),
//   so a rule with only blacklisted_models populated will silently
//   *forbid every model of that provider* — the opposite of what the
//   admin almost certainly meant. The submit handler detects this shape
//   and either:
//     1) prepends ["*"] to allowed_models with a one-line toast, OR
//     2) lets the admin confirm via the persistent hint banner.
//
// We picked option (1) because plan.md §7 picked it (no admin flow
// disruption); the banner is the "you can change your mind" affordance.
export default function TeamModelPoliciesSection({ teamID }: TeamModelPoliciesSectionProps) {
	const { t } = useTranslation("governance-ui");

	const { data: policies = [], isLoading, error, refetch } = useListTeamModelPoliciesQuery(teamID);
	const { data: providersData } = useGetProvidersQuery();
	const { data: teamKeysData } = useGetVirtualKeysQuery({ team_id: teamID, limit: 100 });
	const [upsertPolicy] = useUpsertTeamModelPolicyMutation();
	const [deletePolicy] = useDeleteTeamModelPolicyMutation();

	const [editing, setEditing] = useState<Record<string, { allowed: string; blacklisted: string }>>({});
	const [rowErrors, setRowErrors] = useState<Record<string, string>>({});
	const [newProvider, setNewProvider] = useState<string>("");
	const [customProvider, setCustomProvider] = useState<string>("");
	const [pendingDelete, setPendingDelete] = useState<TeamModelPolicy | null>(null);

	// Provider candidates are derived from the live data sources instead of a
	// hardcoded whitelist: every configured/custom provider from the provider
	// API plus every provider on the team's shared template keys. Anything else
	// stays reachable through the free-text custom provider input.
	const providerSources = useMemo(() => {
		const names = new Set<string>();
		for (const provider of providersData ?? []) {
			const name = provider.name?.trim().toLowerCase();
			if (name) names.add(name);
		}
		for (const vk of teamKeysData?.virtual_keys ?? []) {
			if (vk.team_id !== teamID || vk.user_id) continue;
			for (const pc of vk.provider_configs ?? []) {
				const name = pc.provider?.trim().toLowerCase();
				if (name) names.add(name);
			}
		}
		return Array.from(names).sort((a, b) => a.localeCompare(b));
	}, [providersData, teamKeysData, teamID]);

	const orderedProviders = useMemo(() => {
		const configured = new Set(policies.map((p) => p.provider.trim().toLowerCase()));
		const candidates = providerSources.filter((p) => !configured.has(p));
		return { configured: policies.map((p) => p.provider), candidates };
	}, [policies, providerSources]);

	const chosenProvider = (customProvider.trim() || newProvider).trim().toLowerCase();

	const getRowState = (p: TeamModelPolicy) => {
		const inEdit = editing[p.id];
		return {
			allowed: inEdit?.allowed ?? (p.allowed_models ?? []).join(","),
			blacklisted: inEdit?.blacklisted ?? (p.blacklisted_models ?? []).join(","),
		};
	};

	const onSave = async (p: TeamModelPolicy) => {
		const state = getRowState(p);
		const body = parseCsv(state.allowed, state.blacklisted);
		const result = await submit(teamID, p.provider, body);
		if (!result.ok) {
			setRowErrors((e) => ({ ...e, [p.id]: result.error ?? "" }));
			return;
		}
		setRowErrors((e) => {
			const next = { ...e };
			delete next[p.id];
			return next;
		});
		setEditing((e) => {
			const next = { ...e };
			delete next[p.id];
			return next;
		});
	};

	const onDelete = async (p: TeamModelPolicy) => {
		try {
			await deletePolicy({ teamID, provider: p.provider }).unwrap();
			toast.success(t("teams.teamPolicies.deleteSuccess", { provider: p.provider }));
			setPendingDelete(null);
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const onCreate = async () => {
		if (!chosenProvider) return;
		const body: UpsertTeamModelPolicyRequest = { allowed_models: ["*"], blacklisted_models: [] };
		const result = await submit(teamID, chosenProvider, body, { silent: false });
		if (result.ok) {
			setNewProvider("");
			setCustomProvider("");
		}
	};

	const submit = async (
		team: string,
		provider: string,
		body: UpsertTeamModelPolicyRequest,
		opts: { silent?: boolean } = {},
	): Promise<{ ok: boolean; error?: string }> => {
		const safeBody = d6Guard(body, opts.silent !== false ? toast : null, t("teams.teamPolicies.d6AutoFillWarning"));
		try {
			await upsertPolicy({ teamID: team, provider, body: safeBody }).unwrap();
			if (!opts.silent) {
				toast.success(t("teams.teamPolicies.saveSuccess", { provider }));
			}
			refetch();
			return { ok: true };
		} catch (e) {
			const message = getErrorMessage(e);
			toast.error(message);
			return { ok: false, error: message };
		}
	};

	return (
		<section data-testid="team-model-policies">
			<header className="mb-2 flex items-center gap-2">
				<ShieldCheck className="h-4 w-4" />
				<h2 className="text-lg font-semibold">{t("teams.teamPolicies.title")}</h2>
				<span className="text-muted-foreground text-sm">({policies.length})</span>
			</header>
			<Alert className="mb-3" data-testid="team-model-policies-hint">
				<AlertDescription className="text-xs">{t("teams.teamPolicies.d6Hint")}</AlertDescription>
			</Alert>
			<Card>
				<CardHeader className="pb-2">
					<CardTitle className="text-sm">{t("teams.teamPolicies.subtitle")}</CardTitle>
					<CardDescription>{t("teams.teamPolicies.subtitleDesc")}</CardDescription>
				</CardHeader>
				<CardContent>
					{error ? (
						<p className="text-destructive text-sm">{getErrorMessage(error)}</p>
					) : isLoading ? (
						<p className="text-muted-foreground text-sm">{t("common:state.loading")}</p>
					) : policies.length === 0 ? (
						<p className="text-muted-foreground text-sm" data-testid="team-model-policies-empty">
							{t("teams.teamPolicies.empty")}
						</p>
					) : (
						<Table>
							<TableHeader>
								<TableRow>
									<TableHead className="w-32">{t("teams.teamPolicies.colProvider")}</TableHead>
									<TableHead>{t("teams.teamPolicies.colAllowed")}</TableHead>
									<TableHead>{t("teams.teamPolicies.colBlacklisted")}</TableHead>
									<TableHead className="w-32 text-right">{t("teams.col_actions")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{policies.map((p) => {
									const state = getRowState(p);
									const dirty = editing[p.id] !== undefined;
									const rowError = rowErrors[p.id];
									return (
										<Fragment key={p.id}>
											<TableRow data-testid={`team-policy-row-${p.provider}`}>
												<TableCell className="font-mono text-xs">{p.provider}</TableCell>
												<TableCell>
													<textarea
														className="border-input bg-background min-h-[60px] w-full rounded-sm border px-2 py-1 font-mono text-xs"
														value={state.allowed}
														placeholder={t("teams.teamPolicies.allowedPlaceholder")}
														onChange={(e) =>
															setEditing((s) => ({
																...s,
																[p.id]: { ...state, allowed: e.target.value },
															}))
														}
														data-testid={`team-policy-allowed-${p.provider}`}
													/>
												</TableCell>
												<TableCell>
													<textarea
														className="border-input bg-background min-h-[60px] w-full rounded-sm border px-2 py-1 font-mono text-xs"
														value={state.blacklisted}
														placeholder={t("teams.teamPolicies.blacklistedPlaceholder")}
														onChange={(e) =>
															setEditing((s) => ({
																...s,
																[p.id]: { ...state, blacklisted: e.target.value },
															}))
														}
														data-testid={`team-policy-blacklisted-${p.provider}`}
													/>
												</TableCell>
												<TableCell className="text-right">
													<div className="flex items-center justify-end gap-1">
														<Button
															variant="ghost"
															size="icon"
															disabled={!dirty}
															onClick={() => onSave(p)}
															data-testid={`team-policy-save-${p.provider}`}
														>
															<Save className="h-4 w-4" />
														</Button>
														<Button
															variant="ghost"
															size="icon"
															onClick={() => setPendingDelete(p)}
															data-testid={`team-policy-delete-${p.provider}`}
														>
															<Trash2 className="h-4 w-4" />
														</Button>
													</div>
												</TableCell>
											</TableRow>
											{rowError ? (
												<TableRow data-testid={`team-policy-error-row-${p.provider}`}>
													<TableCell colSpan={4} className="text-destructive pt-0 text-xs">
														<p data-testid={`team-policy-error-${p.provider}`}>{rowError}</p>
													</TableCell>
												</TableRow>
											) : null}
										</Fragment>
									);
								})}
							</TableBody>
						</Table>
					)}

					<div className="mt-4 flex flex-wrap items-end gap-2" data-testid="team-policy-add">
						<div className="min-w-[160px] flex-1">
							<Select value={newProvider} onValueChange={setNewProvider}>
								<SelectTrigger data-testid="team-policy-add-provider">
									<SelectValue placeholder={t("teams.teamPolicies.addPlaceholder")} />
								</SelectTrigger>
								<SelectContent>
									{orderedProviders.candidates.map((p) => (
										<SelectItem key={p} value={p}>
											<Badge variant="outline">{p}</Badge>
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
						<div className="min-w-[160px] flex-1">
							<Input
								value={customProvider}
								onChange={(e) => setCustomProvider(e.target.value)}
								placeholder={t("teams.teamPolicies.customProviderPlaceholder")}
								aria-label={t("teams.teamPolicies.customProviderPlaceholder")}
								data-testid="team-policy-add-provider-custom"
							/>
						</div>
						<Button onClick={onCreate} disabled={!chosenProvider} data-testid="team-policy-add-submit">
							<Plus className="mr-1 h-4 w-4" /> {t("teams.teamPolicies.addRule")}
						</Button>
					</div>
				</CardContent>
			</Card>

			<AlertDialog open={!!pendingDelete} onOpenChange={(open) => !open && setPendingDelete(null)}>
				<AlertDialogContent data-testid="team-policy-delete-confirm-dialog">
					<AlertDialogHeader>
						<AlertDialogTitle>{t("teams.teamPolicies.deleteConfirmTitle", { provider: pendingDelete?.provider ?? "" })}</AlertDialogTitle>
						<AlertDialogDescription>
							{t("teams.teamPolicies.deleteConfirmDesc", { provider: pendingDelete?.provider ?? "" })}
						</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel>{t("teams.cancel")}</AlertDialogCancel>
						<AlertDialogAction onClick={() => pendingDelete && onDelete(pendingDelete)} data-testid="team-policy-delete-confirm">
							{t("teams.teamPolicies.confirmDelete")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</section>
	);
}

// parseCsv — convert the comma-separated textarea contents into the
// normalized JSON-array shape the backend stores. Empty strings and
// whitespace-only entries are dropped so admins can leave the box blank
// rather than typing `[]`. Duplicates are removed (case-insensitive) so
// the stored shape stays canonical.
//
// Exported for vitest at ui/src/__tests__/components/governance/teamModelPoliciesSection.test.tsx
export function parseCsv(allowed: string, blacklisted: string): UpsertTeamModelPolicyRequest {
	const split = (s: string) =>
		s
			.split(/[\n,]/)
			.map((x) => x.trim())
			.filter(Boolean);
	const uniq = (xs: string[]) => {
		const seen = new Set<string>();
		const out: string[] = [];
		for (const x of xs) {
			const k = x.toLowerCase();
			if (!seen.has(k)) {
				seen.add(k);
				out.push(x);
			}
		}
		return out;
	};
	return {
		allowed_models: uniq(split(allowed)),
		blacklisted_models: uniq(split(blacklisted)),
	};
}

// d6Guard — implements the Batch C §7 UI-兜底 contract. If the admin
// submits a rule with non-empty blacklisted_models but empty
// allowed_models, the resolver (effective_allowed = VK.AllowedModels ∩
// TeamPolicies.AllowedModels) would deny every model of that provider.
// We auto-fill allowed_models: ["*"] so the intent ("blacklist a few
// specific models") survives. The toast tells the admin so it's not
// silent — callers pass the already-localized warning message so the
// warning never leaks the raw i18n key.
//
// Exported for vitest at ui/src/__tests__/components/governance/teamModelPoliciesSection.test.tsx
export function d6Guard(
	body: UpsertTeamModelPolicyRequest,
	toaster: { warning: (message: string) => void } | null,
	warningMessage: string,
): UpsertTeamModelPolicyRequest {
	if (body.blacklisted_models.length > 0 && body.allowed_models.length === 0) {
		if (toaster) {
			toaster.warning(warningMessage);
		}
		return { allowed_models: ["*"], blacklisted_models: body.blacklisted_models };
	}
	return body;
}