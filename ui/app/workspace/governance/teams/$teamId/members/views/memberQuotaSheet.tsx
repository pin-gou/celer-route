import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { getBudgetResetDurationOptions } from "@/lib/constants/governance";
import {
	getErrorMessage,
	useCreateModelConfigMutation,
	useDeleteModelConfigMutation,
	useGetModelConfigsQuery,
	useGetUserQuery,
	useUpdateModelConfigMutation,
} from "@/lib/store";
import type { TeamMember } from "@/lib/store/apis/teamsApi";
import { Info } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

// MemberQuotaSheet configures one member's LLM-inference quota. The quota is a
// user-scoped wildcard model config (scope=user, scope_id=<user>, model_name="*",
// no provider), which is the only user-level enforcement the governance store
// implements. The inference-only caveat is rendered in the footer because MCP
// tool calls carry no model and are therefore not metered by this quota.
export default function MemberQuotaSheet({
	member,
	open,
	onOpenChange,
}: {
	member: TeamMember;
	open: boolean;
	onOpenChange: (open: boolean) => void;
}) {
	const { t } = useTranslation("governance-ui");
	const durationOptions = useMemo(() => getBudgetResetDurationOptions(t), [t]);

	// Fetch lazily: nothing is requested until the sheet opens, and the
	// scope/scope_id filters keep the response to this member's configs.
	const { data, isLoading } = useGetModelConfigsQuery({ scope: "user", scope_id: member.user_id }, { skip: !open });
	const { data: userData, isLoading: isUserLoading } = useGetUserQuery(member.user_id, { skip: !open });
	const activeMemberships = useMemo(() => (userData?.memberships ?? []).filter((membership) => membership.status === "active"), [userData]);
	const config = useMemo(() => {
		const configs = data?.model_configs ?? [];
		return configs.find((mc) => mc.model_name === "*" && !mc.provider) ?? configs[0];
	}, [data]);
	const budget = config?.budgets?.[0];

	const [limit, setLimit] = useState("");
	const [duration, setDuration] = useState("1M");

	// Hydrate from the saved config each time the sheet opens, and once the
	// fetch lands. Keyed on the saved values so a background refetch does not
	// clobber what the admin is typing.
	useEffect(() => {
		if (!open) return;
		setLimit(budget ? String(budget.max_limit) : "");
		setDuration(budget?.reset_duration ?? "1M");
	}, [open, config?.id, budget?.max_limit, budget?.reset_duration]);

	const [createModelConfig, { isLoading: isCreating }] = useCreateModelConfigMutation();
	const [updateModelConfig, { isLoading: isUpdating }] = useUpdateModelConfigMutation();
	const [deleteModelConfig, { isLoading: isDeleting }] = useDeleteModelConfigMutation();
	const isSaving = isCreating || isUpdating;

	const onSave = async () => {
		const parsed = Number(limit);
		if (!Number.isFinite(parsed) || parsed <= 0) {
			toast.error(t("teams.memberQuota.limitInvalid"));
			return;
		}
		const budgets = [{ max_limit: parsed, reset_duration: duration }];
		try {
			if (config) {
				await updateModelConfig({ id: config.id, data: { budgets } }).unwrap();
			} else {
				await createModelConfig({
					model_name: "*",
					scope: "user",
					scope_id: member.user_id,
					budgets,
				}).unwrap();
			}
			toast.success(t("teams.memberQuota.saveSuccess"));
			onOpenChange(false);
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const onClear = async () => {
		if (!config) return;
		try {
			await deleteModelConfig(config.id).unwrap();
			toast.success(t("teams.memberQuota.deleteSuccess"));
			onOpenChange(false);
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent className="w-full sm:max-w-md" data-testid="member-quota-sheet">
				<SheetHeader>
					<SheetTitle>{t("teams.memberQuota.title")}</SheetTitle>
					<SheetDescription>{member.email ?? member.user_id}</SheetDescription>
				</SheetHeader>
				<div className="space-y-4 px-4 pb-4">
					{isLoading ? (
						<div className="space-y-3" data-testid="member-quota-loading" aria-busy="true">
							<span className="sr-only">{t("teams.loading")}</span>
							<Skeleton className="h-16 w-full" />
							<Skeleton className="h-24 w-full" />
							<Skeleton className="h-9 w-full" />
							<Skeleton className="h-9 w-full" />
						</div>
					) : (
						<>
							<p
								className="border-border bg-muted/40 text-muted-foreground flex items-start gap-2 rounded-sm border border-dashed p-3 text-sm"
								data-testid="member-quota-scope-note"
							>
								<Info className="mt-0.5 h-4 w-4 shrink-0" />
								<span>{t("teams.memberQuota.crossTeamScope")}</span>
							</p>
							<div className="space-y-2" data-testid="member-quota-teams">
								<p className="text-sm font-medium">{t("teams.memberQuota.joinedTeamsLabel")}</p>
								{isUserLoading ? (
									<div className="space-y-2" data-testid="member-quota-teams-loading">
										<Skeleton className="h-7 w-full" />
										<Skeleton className="h-7 w-full" />
									</div>
								) : activeMemberships.length === 0 ? (
									<p className="text-muted-foreground text-sm" data-testid="member-quota-teams-empty">
										{t("teams.memberQuota.noActiveTeams")}
									</p>
								) : (
									<ul className="divide-border divide-y rounded-sm border">
										{activeMemberships.map((membership) => (
											<li
												key={membership.team_id}
												className="flex items-center justify-between gap-2 px-3 py-1.5 text-sm"
												data-testid={`member-quota-team-${membership.team_id}`}
											>
												<span className="truncate font-medium">{membership.team_name || membership.team_id}</span>
												<span className="text-muted-foreground shrink-0">
													{t(`teams.role_${membership.role_in_team}`, { defaultValue: membership.role_in_team })}
												</span>
											</li>
										))}
									</ul>
								)}
							</div>
							<div className="space-y-2">
								<Label htmlFor="member-quota-limit">{t("teams.memberQuota.limitLabel")}</Label>
								<Input
									id="member-quota-limit"
									type="number"
									min={0}
									step="0.01"
									value={limit}
									onChange={(e) => setLimit(e.target.value)}
									data-testid="member-quota-limit"
								/>
							</div>
							<div className="space-y-2">
								<Label htmlFor="member-quota-duration">{t("teams.memberQuota.durationLabel")}</Label>
								<Select value={duration} onValueChange={setDuration}>
									<SelectTrigger id="member-quota-duration" className="w-full" data-testid="member-quota-duration">
										<SelectValue />
									</SelectTrigger>
									<SelectContent>
										{durationOptions
											.filter((option) => option.value)
											.map((option) => (
												<SelectItem key={option.value} value={option.value}>
													{option.label}
												</SelectItem>
											))}
									</SelectContent>
								</Select>
							</div>
							<p className="text-muted-foreground flex items-start gap-2 text-sm" data-testid="member-quota-note">
								<Info className="mt-0.5 h-4 w-4 shrink-0" />
								<span>{t("teams.memberQuota.inferenceOnly")}</span>
							</p>
						</>
					)}
				</div>
				<SheetFooter className="px-4">
					<Button type="button" variant="ghost" onClick={() => onOpenChange(false)} data-testid="member-quota-cancel">
						{t("teams.memberQuota.cancel")}
					</Button>
					{config && (
						<Button type="button" variant="outline" onClick={onClear} isLoading={isDeleting} data-testid="member-quota-clear">
							{t("teams.memberQuota.clear")}
						</Button>
					)}
					<Button type="button" onClick={onSave} isLoading={isSaving} data-testid="member-quota-save">
						{t("teams.memberQuota.save")}
					</Button>
				</SheetFooter>
			</SheetContent>
		</Sheet>
	);
}