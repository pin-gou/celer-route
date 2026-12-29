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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import {
	getErrorMessage,
	useDeleteTeamModelPolicyMutation,
	useGetModelsQuery,
	useGetProvidersQuery,
	useGetVirtualKeysQuery,
	useListTeamModelPoliciesQuery,
	useUpsertTeamModelPolicyMutation,
} from "@/lib/store";
import type { TeamModelPolicy, UpsertTeamModelPolicyRequest } from "@/lib/store/apis/teamModelPoliciesApi";
import { Info, Loader2, Plus, Save, ShieldCheck, Trash2, X } from "lucide-react";
import { Fragment, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { TeamSectionEmptyState, TeamSectionErrorState, TeamSectionSkeleton } from "./teamSectionStates";

interface TeamModelPoliciesSectionProps {
	teamID: string;
	/** Mirrors "there are unsaved row/create edits" to the detail page tab guard. */
	onDirtyChange?: (dirty: boolean) => void;
}

interface PolicyRowDraft {
	allowed: string[];
	blacklisted: string[];
	allowedDraft: string;
	blacklistedDraft: string;
}

function splitTokens(input: string): string[] {
	return input
		.split(/[\n,]/)
		.map((value) => value.trim())
		.filter(Boolean);
}

function uniqCaseInsensitive(values: string[]): string[] {
	const seen = new Set<string>();
	const out: string[] = [];
	for (const value of values) {
		const key = value.toLowerCase();
		if (!seen.has(key)) {
			seen.add(key);
			out.push(value);
		}
	}
	return out;
}

function parseTokens(input: string): string[] {
	return uniqCaseInsensitive(splitTokens(input));
}

// "*" means "all models", so it supersedes any narrower entries. Adding a
// specific model after "*" replaces the wildcard instead of leaving a
// redundant "* + model" pair in the stored array.
function mergeModels(existing: string[], incoming: string[]): string[] {
	let out = [...existing];
	for (const raw of incoming) {
		const token = raw.trim();
		if (!token) continue;
		if (token === "*") {
			out = ["*"];
			continue;
		}
		if (out.length === 1 && out[0] === "*") out = [];
		if (!out.some((value) => value.toLowerCase() === token.toLowerCase())) {
			out.push(token);
		}
	}
	return out;
}

function sameModels(a: string[], b: string[]): boolean {
	if (a.length !== b.length) return false;
	return a.every((value, index) => value.toLowerCase() === (b[index] ?? "").toLowerCase());
}

function suggestionsForProvider(modelsByProvider: Map<string, string[]>, provider: string): string[] {
	const key = provider.trim().toLowerCase();
	if (!key) return [];
	return modelsByProvider.get(key) ?? [];
}

interface ModelChipInputProps {
	id: string;
	testId: string;
	label: string;
	description: string;
	placeholder: string;
	value: string[];
	draft: string;
	onValueChange: (next: string[]) => void;
	onDraftChange: (next: string) => void;
	suggestions?: string[];
	showDescription?: boolean;
}

function ModelChipInput({
	id,
	testId,
	label,
	description,
	placeholder,
	value,
	draft,
	onValueChange,
	onDraftChange,
	suggestions = [],
	showDescription = true,
}: ModelChipInputProps) {
	const { t } = useTranslation("governance-ui");
	const [focused, setFocused] = useState(false);
	const descriptionId = `${id}-desc`;

	const filteredSuggestions = useMemo(() => {
		const query = draft.trim().toLowerCase();
		return suggestions
			.filter((model) => !value.some((entry) => entry.toLowerCase() === model.toLowerCase()))
			.filter((model) => (query ? model.toLowerCase().includes(query) : true))
			.slice(0, 8);
	}, [draft, suggestions, value]);

	const commitDraft = () => {
		const tokens = parseTokens(draft);
		if (tokens.length === 0) {
			if (draft !== "") onDraftChange("");
			return;
		}
		onValueChange(mergeModels(value, tokens));
		onDraftChange("");
	};

	const removeToken = (token: string) => {
		onValueChange(value.filter((entry) => entry !== token));
	};

	return (
		<div className="space-y-1">
			<label htmlFor={id} className="sr-only">
				{label}
			</label>
			<span id={descriptionId} className={showDescription ? "text-muted-foreground block text-sm" : "sr-only"}>
				{description}
			</span>
			<div
				className="border-input bg-background focus-within:ring-ring/50 flex min-h-9 w-full flex-wrap items-center gap-1 rounded-sm border px-1.5 py-1 focus-within:ring-[3px]"
				data-testid={`${testId}-chips`}
			>
				{value.map((token) => (
					<Badge
						key={token}
						variant={token === "*" ? "default" : "secondary"}
						className="gap-1 pr-1 font-mono text-[11px]"
						title={token === "*" ? t("teams.teamPolicies.allModelsOption") : token}
						data-testid={`${testId}-chip-${token}`}
					>
						{token}
						<button
							type="button"
							onClick={() => removeToken(token)}
							aria-label={t("teams.teamPolicies.removeModelAria", { model: token })}
							title={t("teams.teamPolicies.removeModelAria", { model: token })}
							data-testid={`${testId}-remove-${token}`}
							className="hover:bg-background/30 inline-flex size-4 cursor-pointer items-center justify-center rounded-full"
						>
							<X className="h-3 w-3" />
						</button>
					</Badge>
				))}
				<input
					id={id}
					value={draft}
					placeholder={value.length === 0 ? placeholder : t("teams.teamPolicies.addAnotherPlaceholder")}
					aria-describedby={descriptionId}
					data-testid={testId}
					onChange={(e) => onDraftChange(e.target.value)}
					onFocus={() => setFocused(true)}
					onBlur={() => {
						setFocused(false);
						commitDraft();
					}}
					onKeyDown={(e) => {
						if (e.key === "Enter" || e.key === ",") {
							e.preventDefault();
							commitDraft();
						} else if (e.key === "Backspace" && draft === "" && value.length > 0) {
							e.preventDefault();
							onValueChange(value.slice(0, -1));
						}
					}}
					onPaste={(e) => {
						const text = e.clipboardData?.getData("text") ?? "";
						if (/[\n,]/.test(text)) {
							e.preventDefault();
							const combined = draft ? `${draft},${text}` : text;
							onValueChange(mergeModels(value, parseTokens(combined)));
							onDraftChange("");
						}
					}}
					className="placeholder:text-muted-foreground min-w-[80px] flex-1 bg-transparent px-1 py-0.5 font-mono text-xs outline-none"
				/>
			</div>
			{focused && filteredSuggestions.length > 0 && (
				<div
					className="border-border bg-background mt-1 max-h-48 w-full overflow-y-auto rounded-sm border p-1"
					data-testid={`${testId}-suggestions`}
				>
					{filteredSuggestions.map((model) => (
						<button
							key={model}
							type="button"
							onMouseDown={(e) => e.preventDefault()}
							onClick={() => {
								onValueChange(mergeModels(value, [model]));
								onDraftChange("");
							}}
							className="hover:bg-muted block w-full cursor-pointer rounded-sm px-2 py-1 text-left font-mono text-xs"
							data-testid={`${testId}-suggestion-${model}`}
						>
							{model}
						</button>
					))}
				</div>
			)}
		</div>
	);
}

// TeamModelPoliciesSection — the per-team model policy editor (Phase 6 /
// D6). One row per provider; the table is the editing surface for both
// existing rows (allowed_models + blacklisted_models edit inline) and the
// "add rule" flow (pick a provider not already in the table).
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
//     2) lets the admin confirm via the helper text.
//
// We picked option (1) because plan.md §7 picked it (no admin flow
// disruption); the helper text is the "you can change your mind" affordance.
export default function TeamModelPoliciesSection({ teamID, onDirtyChange }: TeamModelPoliciesSectionProps) {
	const { t } = useTranslation("governance-ui");

	const { data: policies = [], isLoading, error, refetch } = useListTeamModelPoliciesQuery(teamID);
	const { data: providersData } = useGetProvidersQuery();
	const { data: teamKeysData } = useGetVirtualKeysQuery({ team_id: teamID, limit: 100 });
	const { data: modelsData } = useGetModelsQuery({ unfiltered: true });
	const [upsertPolicy] = useUpsertTeamModelPolicyMutation();
	const [deletePolicy] = useDeleteTeamModelPolicyMutation();

	const [editing, setEditing] = useState<Record<string, PolicyRowDraft>>({});
	const [rowErrors, setRowErrors] = useState<Record<string, string>>({});
	const [savingRow, setSavingRow] = useState<string | null>(null);
	const [creating, setCreating] = useState(false);
	const [newProvider, setNewProvider] = useState<string>("");
	const [customProvider, setCustomProvider] = useState<string>("");
	const [newAllowed, setNewAllowed] = useState<string[]>(["*"]);
	const [newBlacklisted, setNewBlacklisted] = useState<string[]>([]);
	const [newAllowedDraft, setNewAllowedDraft] = useState("");
	const [newBlacklistedDraft, setNewBlacklistedDraft] = useState("");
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

	const modelsByProvider = useMemo(() => {
		const map = new Map<string, string[]>();
		for (const model of modelsData?.models ?? []) {
			const provider = model.provider?.trim().toLowerCase();
			const name = model.name?.trim();
			if (!provider || !name) continue;
			const list = map.get(provider) ?? [];
			list.push(name);
			map.set(provider, list);
		}
		for (const [provider, list] of map.entries()) {
			map.set(
				provider,
				uniqCaseInsensitive(list).sort((a, b) => a.localeCompare(b)),
			);
		}
		return map;
	}, [modelsData]);

	const orderedProviders = useMemo(() => {
		const configured = new Set(policies.map((p) => p.provider.trim().toLowerCase()));
		const candidates = providerSources.filter((p) => !configured.has(p));
		return { configured: policies.map((p) => p.provider), candidates };
	}, [policies, providerSources]);

	const chosenProvider = (customProvider.trim() || newProvider).trim().toLowerCase();

	const getRowDraft = (p: TeamModelPolicy): PolicyRowDraft => {
		return (
			editing[p.id] ?? {
				allowed: p.allowed_models ?? [],
				blacklisted: p.blacklisted_models ?? [],
				allowedDraft: "",
				blacklistedDraft: "",
			}
		);
	};

	const setRowDraft = (p: TeamModelPolicy, patch: Partial<PolicyRowDraft>) => {
		setEditing((prev) => {
			const base =
				prev[p.id] ??
				({
					allowed: p.allowed_models ?? [],
					blacklisted: p.blacklisted_models ?? [],
					allowedDraft: "",
					blacklistedDraft: "",
				} satisfies PolicyRowDraft);
			return { ...prev, [p.id]: { ...base, ...patch } };
		});
	};

	const effectiveRowModels = (draft: PolicyRowDraft) => ({
		allowed: mergeModels(draft.allowed, parseTokens(draft.allowedDraft)),
		blacklisted: mergeModels(draft.blacklisted, parseTokens(draft.blacklistedDraft)),
	});

	const isRowDirty = (p: TeamModelPolicy, draft: PolicyRowDraft) => {
		const effective = effectiveRowModels(draft);
		return !sameModels(effective.allowed, p.allowed_models ?? []) || !sameModels(effective.blacklisted, p.blacklisted_models ?? []);
	};

	const effectiveNewModels = useMemo(
		() => ({
			allowed: mergeModels(newAllowed, parseTokens(newAllowedDraft)),
			blacklisted: mergeModels(newBlacklisted, parseTokens(newBlacklistedDraft)),
		}),
		[newAllowed, newAllowedDraft, newBlacklisted, newBlacklistedDraft],
	);

	const hasDirtyRow = policies.some((p) => isRowDirty(p, getRowDraft(p)));
	const createFormDirty =
		newProvider !== "" ||
		customProvider.trim() !== "" ||
		!sameModels(effectiveNewModels.allowed, ["*"]) ||
		effectiveNewModels.blacklisted.length > 0;
	const anyDirty = hasDirtyRow || createFormDirty;

	useEffect(() => {
		onDirtyChange?.(anyDirty);
	}, [anyDirty, onDirtyChange]);

	const submit = async (team: string, provider: string, body: UpsertTeamModelPolicyRequest): Promise<{ ok: boolean; error?: string }> => {
		const safeBody = d6Guard(body, toast, t("teams.teamPolicies.d6AutoFillWarning"));
		try {
			await upsertPolicy({ teamID: team, provider, body: safeBody }).unwrap();
			toast.success(t("teams.teamPolicies.saveSuccess", { provider }));
			refetch();
			return { ok: true };
		} catch (e) {
			const message = getErrorMessage(e);
			toast.error(message);
			return { ok: false, error: message };
		}
	};

	const onSave = async (p: TeamModelPolicy) => {
		const draft = getRowDraft(p);
		const effective = effectiveRowModels(draft);
		const body: UpsertTeamModelPolicyRequest = {
			allowed_models: effective.allowed,
			blacklisted_models: effective.blacklisted,
		};
		setSavingRow(p.id);
		const result = await submit(teamID, p.provider, body);
		setSavingRow(null);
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

	const onCancel = (p: TeamModelPolicy) => {
		setEditing((e) => {
			const next = { ...e };
			delete next[p.id];
			return next;
		});
		setRowErrors((e) => {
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

	const focusAddProvider = () => {
		if (typeof document === "undefined") return;
		const trigger = document.getElementById("team-policy-add-provider");
		trigger?.scrollIntoView?.({ block: "nearest" });
		(trigger as HTMLElement | null)?.focus?.();
	};

	const onCreate = async () => {
		if (!chosenProvider || creating) return;
		const body: UpsertTeamModelPolicyRequest = {
			allowed_models: effectiveNewModels.allowed,
			blacklisted_models: effectiveNewModels.blacklisted,
		};
		setCreating(true);
		const result = await submit(teamID, chosenProvider, body);
		setCreating(false);
		if (result.ok) {
			setNewProvider("");
			setCustomProvider("");
			setNewAllowed(["*"]);
			setNewBlacklisted([]);
			setNewAllowedDraft("");
			setNewBlacklistedDraft("");
		}
	};

	return (
		<section data-testid="team-model-policies" className="space-y-4">
			<header className="flex flex-wrap items-center gap-2">
				<ShieldCheck className="h-4 w-4" />
				<h2 className="text-lg font-semibold">{t("teams.teamPolicies.title")}</h2>
				<span className="text-muted-foreground text-sm">({policies.length})</span>
			</header>
			<div
				className="border-border bg-muted/40 text-muted-foreground flex items-start gap-2 rounded-sm border px-3 py-2 text-sm"
				data-testid="team-model-policies-hint"
				role="note"
			>
				<Info className="mt-0.5 h-4 w-4 shrink-0" />
				<p>{t("teams.teamPolicies.d6Hint")}</p>
			</div>
			<Card>
				<CardHeader className="pb-2">
					<div className="min-w-0 space-y-1">
						<h3 className="text-sm leading-none font-semibold">{t("teams.teamPolicies.subtitle")}</h3>
						<CardDescription>{t("teams.teamPolicies.subtitleDesc")}</CardDescription>
					</div>
				</CardHeader>
				<CardContent>
					{error ? (
						<TeamSectionErrorState
							testId="team-model-policies-error"
							message={getErrorMessage(error)}
							onRetry={() => void refetch?.()}
							retryTestId="team-model-policies-retry"
						/>
					) : isLoading ? (
						<TeamSectionSkeleton rows={3} testId="team-model-policies-loading" />
					) : policies.length === 0 ? (
						<TeamSectionEmptyState
							testId="team-model-policies-empty"
							title={t("teams.teamPolicies.empty")}
							action={
								<Button type="button" variant="outline" size="sm" onClick={focusAddProvider} data-testid="team-model-policies-empty-add">
									<Plus className="h-3.5 w-3.5" />
									{t("teams.teamPolicies.addRule")}
								</Button>
							}
						/>
					) : (
						<>
							<p className="text-muted-foreground mb-2 text-xs md:hidden">{t("teams.tableScrollHint")}</p>
							<Table>
								<TableCaption className="sr-only">{t("teams.teamPolicies.title")}</TableCaption>
								<TableHeader>
									<TableRow>
										<TableHead className="w-32">{t("teams.teamPolicies.colProvider")}</TableHead>
										<TableHead className="min-w-[220px]">
											<span className="block">{t("teams.teamPolicies.colAllowed")}</span>
											<span className="text-muted-foreground block text-xs font-normal">{t("teams.teamPolicies.allowedDesc")}</span>
										</TableHead>
										<TableHead className="min-w-[220px]">
											<span className="block">{t("teams.teamPolicies.colBlacklisted")}</span>
											<span className="text-muted-foreground block text-xs font-normal">{t("teams.teamPolicies.blacklistedDesc")}</span>
										</TableHead>
										<TableHead className="w-40 text-right">{t("teams.col_actions")}</TableHead>
									</TableRow>
								</TableHeader>
								<TableBody>
									{policies.map((p) => {
										const draft = getRowDraft(p);
										const dirty = isRowDirty(p, draft);
										const rowError = rowErrors[p.id];
										const rowSuggestions = suggestionsForProvider(modelsByProvider, p.provider);
										return (
											<Fragment key={p.id}>
												<TableRow data-testid={`team-policy-row-${p.provider}`} data-dirty={dirty ? "true" : "false"}>
													<TableCell className="align-top font-mono text-xs">{p.provider}</TableCell>
													<TableCell className="align-top">
														<ModelChipInput
															id={`team-policy-allowed-input-${p.id}`}
															testId={`team-policy-allowed-${p.provider}`}
															label={t("teams.teamPolicies.allowedLabel")}
															description={t("teams.teamPolicies.allowedDesc")}
															placeholder={t("teams.teamPolicies.allowedPlaceholder")}
															value={draft.allowed}
															draft={draft.allowedDraft}
															onValueChange={(next) => setRowDraft(p, { allowed: next })}
															onDraftChange={(next) => setRowDraft(p, { allowedDraft: next })}
															suggestions={rowSuggestions}
															showDescription={false}
														/>
													</TableCell>
													<TableCell className="align-top">
														<ModelChipInput
															id={`team-policy-blacklisted-input-${p.id}`}
															testId={`team-policy-blacklisted-${p.provider}`}
															label={t("teams.teamPolicies.blacklistedLabel")}
															description={t("teams.teamPolicies.blacklistedDesc")}
															placeholder={t("teams.teamPolicies.blacklistedPlaceholder")}
															value={draft.blacklisted}
															draft={draft.blacklistedDraft}
															onValueChange={(next) => setRowDraft(p, { blacklisted: next })}
															onDraftChange={(next) => setRowDraft(p, { blacklistedDraft: next })}
															suggestions={rowSuggestions}
															showDescription={false}
														/>
													</TableCell>
													<TableCell className="text-right align-top">
														<div className="flex items-center justify-end gap-1">
															{dirty ? (
																<span
																	className="text-muted-foreground hidden text-xs sm:inline"
																	data-testid={`team-policy-dirty-${p.provider}`}
																>
																	{t("teams.teamPolicies.unsavedChanges")}
																</span>
															) : null}
															<Button
																variant="ghost"
																size="icon"
																disabled={!dirty || savingRow === p.id}
																onClick={() => void onSave(p)}
																aria-label={t("teams.teamPolicies.saveAria", { provider: p.provider })}
																title={t("teams.teamPolicies.saveAria", { provider: p.provider })}
																data-testid={`team-policy-save-${p.provider}`}
															>
																{savingRow === p.id ? <Loader2 className="h-4 w-4 animate-spin" /> : <Save className="h-4 w-4" />}
															</Button>
															<Button
																variant="ghost"
																size="icon"
																disabled={!editing[p.id]}
																onClick={() => onCancel(p)}
																aria-label={t("teams.teamPolicies.cancelAria", { provider: p.provider })}
																title={t("teams.teamPolicies.cancelAria", { provider: p.provider })}
																data-testid={`team-policy-cancel-${p.provider}`}
															>
																<X className="h-4 w-4" />
															</Button>
															<Button
																variant="ghost"
																size="icon"
																onClick={() => setPendingDelete(p)}
																aria-label={t("teams.teamPolicies.deleteAria", { provider: p.provider })}
																title={t("teams.teamPolicies.deleteAria", { provider: p.provider })}
																data-testid={`team-policy-delete-${p.provider}`}
															>
																<Trash2 className="h-4 w-4" />
															</Button>
														</div>
													</TableCell>
												</TableRow>
												{rowError ? (
													<TableRow data-testid={`team-policy-error-row-${p.provider}`}>
														<TableCell colSpan={4} className="text-destructive pt-0 text-sm">
															<p role="alert" data-testid={`team-policy-error-${p.provider}`}>
																{rowError}
															</p>
														</TableCell>
													</TableRow>
												) : null}
											</Fragment>
										);
									})}
								</TableBody>
							</Table>
						</>
					)}

					<div className="border-border mt-4 space-y-3 rounded-sm border border-dashed p-4" data-testid="team-policy-add">
						<h3 className="text-sm font-medium">{t("teams.teamPolicies.addSectionTitle")}</h3>
						<div className="flex flex-wrap items-end gap-2">
							<div className="min-w-[160px] flex-1">
								<Select value={newProvider} onValueChange={setNewProvider}>
									<SelectTrigger
										id="team-policy-add-provider"
										aria-label={t("teams.teamPolicies.providerLabel")}
										data-testid="team-policy-add-provider"
									>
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
						</div>
						<div className="grid gap-3 md:grid-cols-2">
							<ModelChipInput
								id="team-policy-add-allowed"
								testId="team-policy-add-allowed"
								label={t("teams.teamPolicies.allowedLabel")}
								description={t("teams.teamPolicies.allowedDesc")}
								placeholder={t("teams.teamPolicies.allowedPlaceholder")}
								value={newAllowed}
								draft={newAllowedDraft}
								onValueChange={setNewAllowed}
								onDraftChange={setNewAllowedDraft}
								suggestions={suggestionsForProvider(modelsByProvider, chosenProvider)}
							/>
							<ModelChipInput
								id="team-policy-add-blacklisted"
								testId="team-policy-add-blacklisted"
								label={t("teams.teamPolicies.blacklistedLabel")}
								description={t("teams.teamPolicies.blacklistedDesc")}
								placeholder={t("teams.teamPolicies.blacklistedPlaceholder")}
								value={newBlacklisted}
								draft={newBlacklistedDraft}
								onValueChange={setNewBlacklisted}
								onDraftChange={setNewBlacklistedDraft}
								suggestions={suggestionsForProvider(modelsByProvider, chosenProvider)}
							/>
						</div>
						<div className="flex justify-end">
							<Button onClick={() => void onCreate()} disabled={!chosenProvider || creating} data-testid="team-policy-add-submit">
								{creating ? <Loader2 className="h-4 w-4 animate-spin" /> : <Plus className="h-4 w-4" />}
								{t("teams.teamPolicies.addRule")}
							</Button>
						</div>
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
						<AlertDialogAction onClick={() => pendingDelete && void onDelete(pendingDelete)} data-testid="team-policy-delete-confirm">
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
	return {
		allowed_models: parseTokens(allowed),
		blacklisted_models: parseTokens(blacklisted),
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