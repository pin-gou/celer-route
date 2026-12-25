import { useVirtualKeyUsage } from "@/app/workspace/virtual-keys/hooks/useVirtualKeyUsage";
import { BudgetOverrideDialog } from "@/components/budgetOverrideDialog";
import { Alert, AlertDescription } from "@/components/ui/alert";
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
import { Button } from "@/components/ui/button";
import { ConfigSyncAlert } from "@/components/ui/configSyncAlert";
import { DateTimePicker } from "@/components/ui/datePickerWithRange";
import { TeamSelector } from "@/components/entitySelectors/teamSelector";
import { UserSelector } from "@/components/entitySelectors/userSelector";
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import MultiBudgetLines from "@/components/ui/multibudgets";
import { MultiSelect } from "@/components/ui/multiSelect";
import NumberAndSelect from "@/components/ui/numberAndSelect";
import { ProviderConfigCard } from "@/components/ui/providerConfigCard";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { DottedSeparator } from "@/components/ui/separator";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import Toggle from "@/components/ui/toggle";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
import { getResetDurationOptions, supportsCalendarAlignment } from "@/lib/constants/governance";
import { ProviderIconType, RenderProviderIcon } from "@/lib/constants/icons";
import { ProviderLabels, ProviderName } from "@/lib/constants/logs";
import {
	getErrorMessage,
	useCreateVirtualKeyMutation,
	useGetAllKeysQuery,
	useGetCustomersQuery,
	useGetMCPClientsQuery,
	useGetProvidersQuery,
	useRemoveVirtualKeyBudgetOverrideMutation,
	useRotateVirtualKeyMutation,
	useSetVirtualKeyBudgetOverrideMutation,
	useUpdateVirtualKeyMutation,
} from "@/lib/store";
import { KnownProvider } from "@/lib/types/config";
import { BudgetOverrideRequest, CreateVirtualKeyRequest, UpdateVirtualKeyRequest, VirtualKey } from "@/lib/types/governance";
import {
	type BudgetComparisonEntry,
	budgetSignature,
	formatCurrency,
	getEffectiveBudgetLimit,
	hasActiveBudgetOverride,
	parseResetPeriod,
	quarterStartOf,
} from "@/lib/utils/governance";
import { localizeSecurityErrorMessage } from "@/lib/utils/securityErrorMessages";
import { RbacOperation, RbacResource, useRbac } from "@/lib/rbac";
import { zodResolver } from "@hookform/resolvers/zod";
import { useNavigate } from "@tanstack/react-router";
import { formatDistanceToNow } from "date-fns";
import { Info, Lock, RotateCcw, Trash2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { z } from "zod";

import { getDateLocale } from "@/lib/utils/date";

export interface VirtualKeyCreatePrefill {
	ownerType?: "none" | "user" | "team" | "customer";
	userId?: string;
	teamId?: string;
	scopeTeamId?: string;
}

interface VirtualKeySheetProps {
	virtualKey?: VirtualKey | null;
	prefill?: VirtualKeyCreatePrefill | null;
	onSave: () => void;
	onCancel: () => void;
}

// Provider configuration schema
const providerConfigSchema = (t: (key: string) => string) =>
	z.object({
		id: z.number().optional(),
		provider: z.string().min(1, t("virtualKeySheet.providerRequired")),
		weight: z.number().min(0, t("virtualKeySheet.weightMin")).max(1, t("virtualKeySheet.weightMax")).optional(),
		allowed_models: z.array(z.string()).optional(),
		blacklisted_models: z.array(z.string()).optional(),
		key_ids: z.array(z.string()).optional(), // Keys associated with this provider config
		// Provider-level budget
		budgets: z
			.array(
				z.object({
					id: z.string().optional(),
					max_limit: z.number().nonnegative().optional(),
					reset_duration: z.string().optional(),
					// Zod strips unknown keys, so the fiscal quarter has to be declared
					// here or it is erased from form state on every parse.
					reset_config: z.object({ quarter_start_month: z.number().int().min(1).max(12).optional() }).optional(),
				}),
			)
			.optional(),
		// Provider-level rate limits
		rate_limit: z
			.object({
				token_max_limit: z.number().int().nonnegative().optional(),
				token_reset_duration: z.string().optional(),
				request_max_limit: z.number().int().nonnegative().optional(),
				request_reset_duration: z.string().optional(),
			})
			.optional(),
	});

const mcpConfigSchema = (t: (key: string) => string) =>
	z.object({
		id: z.number().optional(),
		mcp_client_name: z.string().min(1, t("virtualKeySheet.mcpClientNameRequired")),
		tools_to_execute: z.array(z.string()).optional(),
	});

// Main form schema
const formSchema = (t: (key: string) => string) =>
	z
		.object({
			name: z.string().min(1, t("virtualKeySheet.nameRequired")),
			description: z.string().optional(),
			providerConfigs: z.array(providerConfigSchema(t)).optional(),
			mcpConfigs: z.array(mcpConfigSchema(t)).optional(),
			isActive: z.boolean(),
			expiresAt: z.string().nullable().optional(), // ISO 8601 datetime-local string, or null to clear
			// Ownership — one dimension at a time (mirrors the backend's
			// mutually exclusive user/team/customer constraints).
			ownerType: z.enum(["none", "user", "team", "customer"]),
			ownerUserId: z.string().optional(),
			ownerTeamId: z.string().optional(),
			ownerCustomerId: z.string().optional(),
			// Independent governance relation: the team whose budgets, rate
			// limits and model policies apply to this key.
			scopeTeamId: z.string().optional(),
			// Budget
			budgetCalendarAligned: z.boolean(),
			budgets: z
				.array(
					z.object({
						id: z.string().optional(),
						max_limit: z.number().nonnegative().optional(),
						reset_duration: z.string(),
						reset_config: z.object({ quarter_start_month: z.number().int().min(1).max(12).optional() }).optional(),
					}),
				)
				.optional(),
			// Token limits
			tokenMaxLimit: z.number().int().nonnegative().optional(),
			tokenResetDuration: z.string().optional(),
			// Request limits
			requestMaxLimit: z.number().int().nonnegative().optional(),
			requestResetDuration: z.string().optional(),
		})
		.superRefine((data, ctx) => {
			const owners = [data.ownerUserId, data.ownerTeamId, data.ownerCustomerId].filter((id) => !!id);
			if (owners.length > 1) {
				ctx.addIssue({ code: "custom", path: ["ownerType"], message: t("virtualKeySheet.ownerExclusive") });
			}
			const requiredId =
				data.ownerType === "user"
					? data.ownerUserId
					: data.ownerType === "team"
						? data.ownerTeamId
						: data.ownerType === "customer"
							? data.ownerCustomerId
							: "ok";
			if (!requiredId) {
				ctx.addIssue({ code: "custom", path: ["ownerType"], message: t("virtualKeySheet.ownerRequired") });
			}
			// Team-owned / team-scoped keys must not allow the global wildcard key
			// pool. Mirror the backend guard here so the form reports an inline error
			// instead of waiting for a 400 on save.
			if (data.ownerType === "team" || !!data.scopeTeamId) {
				const invalidConfig = (data.providerConfigs || []).find((config) => {
					const keyIds = config.key_ids || [];
					return keyIds.length === 0 || keyIds.includes("*");
				});
				if (invalidConfig) {
					ctx.addIssue({ code: "custom", path: ["providerConfigs"], message: t("virtualKeySheet.teamKeysRequired") });
				}
			}
		});

type FormData = z.infer<ReturnType<typeof formSchema>>;

/**
 * Why the save dialog is asking about existing usage.
 *
 * The two cases need different copy: "over-limit" means the recorded spend already
 * meets or exceeds the new cap, while "quarter-shift" only means the reset boundary
 * moved under a live budget - which fires at any usage above zero, so labelling it
 * as over-limit would misdescribe a budget that is nowhere near its cap.
 */
type BudgetUsageWarning = {
	kind: "over-limit" | "quarter-shift";
	message: string;
};

const pad2 = (n: number) => n.toString().padStart(2, "0");

const toDatetimeLocal = (d: Date) =>
	`${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}T${pad2(d.getHours())}:${pad2(d.getMinutes())}`;

const presetFromNow = (offsetMs: number) => toDatetimeLocal(new Date(Date.now() + offsetMs));

const EXPIRY_PRESETS = [
	{ key: "preset30min", ms: 30 * 60_000 },
	{ key: "preset1hour", ms: 60 * 60_000 },
	{ key: "preset24hours", ms: 24 * 60 * 60_000 },
	{ key: "preset7days", ms: 7 * 24 * 60 * 60_000 },
] as const;

interface ExpiryFieldProps {
	value: string | null | undefined;
	onChange: (v: string | null) => void;
}

function ExpiryPickerField({ value, onChange }: ExpiryFieldProps) {
	// Preset timestamps are computed from Date.now() at click time, so the picked
	// preset can't be derived back from the value; track it for highlighting.
	const [selectedPreset, setSelectedPreset] = useState<string | null>(null);
	const { t, i18n } = useTranslation("governance-ui");
	const dateLocale = getDateLocale(i18n.language);

	return (
		<FormItem>
			<FormLabel>{t("virtualKeySheet.expiry")}</FormLabel>
			<p className="text-muted-foreground text-xs">
				{value
					? t("virtualKeySheet.expiresRelative", {
							relative: formatDistanceToNow(new Date(value), { addSuffix: true, locale: dateLocale }),
						})
					: t("virtualKeySheet.neverExpires")}
			</p>
			<div className="flex flex-wrap gap-1.5">
				<Button
					type="button"
					variant={!value ? "default" : "outline"}
					size="sm"
					onClick={() => {
						setSelectedPreset(null);
						onChange(null);
					}}
				>
					{t("virtualKeySheet.never")}
				</Button>
				{EXPIRY_PRESETS.map(({ key, ms }) => (
					<Button
						key={key}
						type="button"
						variant={value && selectedPreset === key ? "default" : "outline"}
						size="sm"
						onClick={() => {
							setSelectedPreset(key);
							onChange(presetFromNow(ms));
						}}
					>
						{t(`virtualKeySheet.${key}`)}
					</Button>
				))}
				<DateTimePicker
					buttonClassName="h-8 text-sm px-3"
					buttonVariant={value && !selectedPreset ? "default" : "outline"}
					dateTime={value ? new Date(value) : undefined}
					disabledBefore={new Date()}
					onDateTimeUpdate={(dt) => {
						setSelectedPreset(null);
						onChange(toDatetimeLocal(dt));
					}}
				/>
			</div>
			<FormMessage />
		</FormItem>
	);
}

export default function VirtualKeySheet({ virtualKey, prefill, onSave, onCancel }: VirtualKeySheetProps) {
	const [isOpen, setIsOpen] = useState(true);
	const navigate = useNavigate();
	const isEditing = !!virtualKey;
	const { t } = useTranslation("governance-ui");

	const hasCreateAccess = useRbac(RbacResource.VirtualKeys, RbacOperation.Create);
	const hasUpdateAccess = useRbac(RbacResource.VirtualKeys, RbacOperation.Update);
	const canSubmit = isEditing ? hasUpdateAccess : hasCreateAccess;

	// Detect AP-managed status via the managing profile's virtual_key_ids, not just by the presence
	// of assignees — directly-attached users don't imply an access-profile relation.
	const { isManagedByProfile: isManagedByProfileHook } = useVirtualKeyUsage(virtualKey);
	const isManagedByProfile = isEditing && isManagedByProfileHook;

	const handleClose = () => {
		setIsOpen(false);
		setTimeout(() => {
			onCancel();
		}, 150); // Slightly longer than the 100ms animation duration
	};

	// RTK Query hooks
	const { data: providersData, error: providersError } = useGetProvidersQuery();
	const { data: keysData, error: keysError } = useGetAllKeysQuery();
	const { data: mcpClientsResponse, error: mcpClientsError } = useGetMCPClientsQuery();
	const { data: customersData } = useGetCustomersQuery({ limit: 100 });
	const [createVirtualKey, { isLoading: isCreating }] = useCreateVirtualKeyMutation();
	const [updateVirtualKey, { isLoading: isUpdating }] = useUpdateVirtualKeyMutation();
	const [rotateVirtualKey, { isLoading: isRotating }] = useRotateVirtualKeyMutation();
	const [setBudgetOverride] = useSetVirtualKeyBudgetOverrideMutation();
	const [removeBudgetOverride] = useRemoveVirtualKeyBudgetOverrideMutation();
	const mcpClientsData = mcpClientsResponse?.clients || [];
	const isLoading = isCreating || isUpdating || isRotating;
	const persistedOverrideBudgets = [
		...(virtualKey?.budgets ?? []).map((budget) => ({
			budget,
			label: t("budgetWarning.scope"),
		})),
		...(virtualKey?.provider_configs ?? []).flatMap((config) =>
			(config.budgets ?? []).map((budget) => ({
				budget,
				label: ProviderLabels[config.provider as ProviderName] ?? config.provider,
			})),
		),
	];
	const saveBudgetOverride = async (budgetId: string, data: BudgetOverrideRequest) => {
		if (!virtualKey) throw new Error("Virtual key is required");
		await setBudgetOverride({ vkId: virtualKey.id, budgetId, data }).unwrap();
	};
	const clearBudgetOverride = async (budgetId: string) => {
		if (!virtualKey) throw new Error("Virtual key is required");
		await removeBudgetOverride({ vkId: virtualKey.id, budgetId }).unwrap();
	};

	const availableKeys = keysData || [];
	const availableProviders = providersData || [];

	const prefillOwnerType: "none" | "user" | "team" | "customer" | undefined = virtualKey
		? undefined
		: (prefill?.ownerType ?? (prefill?.teamId ? "team" : prefill?.userId ? "user" : "none"));
	const initialOwnerType: "none" | "user" | "team" | "customer" = virtualKey?.user_id
		? "user"
		: virtualKey?.team_id
			? "team"
			: virtualKey?.customer_id
				? "customer"
				: (prefillOwnerType ?? "none");
	const initialOwnerUserId = virtualKey?.user_id || (!virtualKey && prefillOwnerType === "user" ? prefill?.userId || "" : "");
	const initialOwnerTeamId = virtualKey?.team_id || (!virtualKey && prefillOwnerType === "team" ? prefill?.teamId || "" : "");
	const initialOwnerCustomerId = virtualKey?.customer_id || "";
	const prefillScopeTeamId = prefill?.scopeTeamId || (prefillOwnerType !== "team" ? prefill?.teamId || "" : "");
	const initialScopeTeamId = virtualKey?.scope_team_id || (!virtualKey ? prefillScopeTeamId : "");

	// Form setup
	const form = useForm<z.input<ReturnType<typeof formSchema>>, unknown, FormData>({
		resolver: zodResolver(formSchema(t)),
		defaultValues: {
			name: virtualKey?.name || "",
			description: virtualKey?.description || "",
			ownerType: initialOwnerType,
			ownerUserId: initialOwnerUserId,
			ownerTeamId: initialOwnerTeamId,
			ownerCustomerId: initialOwnerCustomerId,
			scopeTeamId: initialScopeTeamId,
			providerConfigs:
				virtualKey?.provider_configs?.map((config) => ({
					id: config.id,
					provider: config.provider,
					weight: config.weight ?? undefined,
					allowed_models: config.allowed_models || [],
					blacklisted_models: config.blacklisted_models || [],
					key_ids: config.allow_all_keys ? ["*"] : config.keys?.map((key) => key.key_id) || [],
					budgets: config.budgets?.map((b) => ({
						id: b.id,
						max_limit: b.max_limit,
						reset_duration: b.reset_duration,
						reset_config: b.reset_config,
					})),
					rate_limit: config.rate_limit
						? {
								token_max_limit: config.rate_limit.token_max_limit ?? undefined,
								token_reset_duration: config.rate_limit.token_reset_duration,
								request_max_limit: config.rate_limit.request_max_limit ?? undefined,
								request_reset_duration: config.rate_limit.request_reset_duration,
							}
						: undefined,
				})) || [],
			mcpConfigs:
				virtualKey?.mcp_configs?.map((config) => ({
					id: config.id,
					mcp_client_name: config.mcp_client?.name || "",
					tools_to_execute: config.tools_to_execute || [],
				})) || [],
			isActive: virtualKey?.is_active ?? true,
			expiresAt: virtualKey?.expires_at
				? (() => {
						const d = new Date(virtualKey.expires_at);
						return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
					})()
				: null,
			budgets:
				virtualKey?.budgets && virtualKey.budgets.length > 0
					? virtualKey.budgets.map((b) => ({
							id: b.id,
							max_limit: b.max_limit,
							reset_duration: b.reset_duration ?? "1M",
							reset_config: b.reset_config,
						}))
					: [],
			budgetCalendarAligned: virtualKey?.calendar_aligned ?? false,
			tokenMaxLimit: virtualKey?.rate_limit?.token_max_limit ?? undefined,
			tokenResetDuration: virtualKey?.rate_limit?.token_reset_duration || "1h",
			requestMaxLimit: virtualKey?.rate_limit?.request_max_limit ?? undefined,
			requestResetDuration: virtualKey?.rate_limit?.request_reset_duration || "1h",
		},
	});

	// Handle keys loading error
	useEffect(() => {
		if (keysError) {
			toast.error(t("toast.failedToLoadKeys", { error: getErrorMessage(keysError) }));
		}
	}, [keysError]);

	// Handle providers loading error
	useEffect(() => {
		if (providersError) {
			toast.error(t("toast.failedToLoadProviders", { error: getErrorMessage(providersError) }));
		}
	}, [providersError]);

	// Handle mcp clients loading error
	useEffect(() => {
		if (mcpClientsError) {
			toast.error(t("toast.failedToLoadMcpClients", { error: getErrorMessage(mcpClientsError) }));
		}
	}, [mcpClientsError]);

	// The VK-user association is fetched separately from the VK itself, so it can't be part of
	// defaultValues. Seed it once when it arrives, and only if the user hasn't already touched the
	// assignment (their in-progress edit must win over a late-arriving response).

	// Provider configuration state
	const [selectedProvider, setSelectedProvider] = useState<string>("");

	// MCP client configuration state
	const [selectedMCPClient, setSelectedMCPClient] = useState<string>("");

	// Get current provider configs from form
	const providerConfigs = form.watch("providerConfigs") || [];

	// Get current MCP configs from form
	const mcpConfigs = form.watch("mcpConfigs") || [];

	// Watch budget/rate-limit fields for conditional rendering of reset buttons
	const watchedBudgets = form.watch("budgets");
	const watchedTokenMaxLimit = form.watch("tokenMaxLimit");
	const watchedRequestMaxLimit = form.watch("requestMaxLimit");
	const watchedTokenResetDuration = form.watch("tokenResetDuration");
	const watchedRequestResetDuration = form.watch("requestResetDuration");
	const watchedBudgetCalendarAligned = form.watch("budgetCalendarAligned");
	const watchedOwnerType = form.watch("ownerType") ?? "none";
	const watchedOwnerUserId = form.watch("ownerUserId") ?? "";
	const watchedOwnerTeamId = form.watch("ownerTeamId") ?? "";
	const watchedOwnerCustomerId = form.watch("ownerCustomerId") ?? "";
	const watchedScopeTeamId = form.watch("scopeTeamId") ?? "";

	// Switching ownership dimension clears the other two so the mutual
	// exclusivity rule can never be tripped by a value picked earlier.
	const handleOwnerTypeChange = (next: "none" | "user" | "team" | "customer") => {
		form.setValue("ownerType", next, { shouldDirty: true });
		if (next !== "user") form.setValue("ownerUserId", "", { shouldDirty: true });
		if (next !== "team") form.setValue("ownerTeamId", "", { shouldDirty: true });
		if (next !== "customer") form.setValue("ownerCustomerId", "", { shouldDirty: true });
		form.clearErrors("ownerType");
	};

	// Customer selection is deliberately a plain list + native Select — the
	// task only needs a minimal picker here, not a new entity selector.
	const customerOptions = (() => {
		const list = (customersData?.customers ?? []).map((customer) => ({ value: customer.id, label: customer.name }));
		if (virtualKey?.customer && !list.some((option) => option.value === virtualKey.customer?.id)) {
			list.unshift({ value: virtualKey.customer.id, label: virtualKey.customer.name });
		}
		return list;
	})();

	// Pre-selected ids render as UUIDs unless a label is handed in; the
	// selectors' own resolvers then fetch anything still missing.
	const ownerTeamFallbackId = virtualKey?.team_id || (!virtualKey ? initialOwnerTeamId : "");
	const ownerTeamFallback = virtualKey?.team
		? { value: virtualKey.team.id, label: virtualKey.team.name }
		: ownerTeamFallbackId
			? { value: ownerTeamFallbackId, label: ownerTeamFallbackId }
			: null;
	const ownerUserFallbackId = virtualKey?.user_id || (!virtualKey ? initialOwnerUserId : "");
	const ownerUserFallback = ownerUserFallbackId ? { value: ownerUserFallbackId, label: ownerUserFallbackId } : null;
	const scopeTeamFallbackId = virtualKey?.scope_team_id || (!virtualKey ? initialScopeTeamId : "");
	const scopeTeamFallback = virtualKey?.scope_team
		? { value: virtualKey.scope_team.id, label: virtualKey.scope_team.name }
		: scopeTeamFallbackId && scopeTeamFallbackId === ownerTeamFallbackId && virtualKey?.team
			? { value: virtualKey.team.id, label: virtualKey.team.name }
			: scopeTeamFallbackId
				? { value: scopeTeamFallbackId, label: scopeTeamFallbackId }
				: null;

	// Team-owned or team-scoped keys must list explicit provider keys; the
	// backend rejects allow_all_keys for them. Drive the default and hint from
	// the same condition.
	const teamContext = watchedOwnerType === "team" || !!watchedScopeTeamId;

	// Calendar alignment is VK-wide and applies to both budgets and rate limits: show the
	// toggle when any configured budget or rate-limit uses a calendar-alignable duration.
	const hasAnyAlignableBudget =
		watchedBudgets &&
		watchedBudgets.length > 0 &&
		watchedBudgets.some((b) => b.max_limit !== undefined && b.max_limit !== null && supportsCalendarAlignment(b.reset_duration || "1M"));
	const hasAnyAlignableRateLimit =
		(watchedTokenMaxLimit !== undefined && watchedTokenMaxLimit !== null && supportsCalendarAlignment(watchedTokenResetDuration || "1h")) ||
		(watchedRequestMaxLimit !== undefined &&
			watchedRequestMaxLimit !== null &&
			supportsCalendarAlignment(watchedRequestResetDuration || "1h"));
	const showCalendarAlignToggle = hasAnyAlignableBudget || hasAnyAlignableRateLimit;

	// Handle adding a new provider configuration
	const handleAddProvider = (provider: string) => {
		const existingConfig = providerConfigs.find((config) => config.provider === provider);
		if (existingConfig) {
			toast.error(t("toast.providerAlreadyConfigured"));
			return;
		}

		const newConfig = {
			provider: provider,
			weight: undefined as number | undefined, // undefined = excluded from weighted routing until user sets a weight
			allowed_models: ["*"],
			blacklisted_models: [],
			// Team-owned/team-scoped keys cannot allow the global wildcard pool.
			key_ids: teamContext ? [] : ["*"],
		};

		form.setValue("providerConfigs", [...providerConfigs, newConfig], {
			shouldDirty: true,
		});
	};

	// Handle removing a provider configuration
	const handleRemoveProvider = (index: number) => {
		const updatedConfigs = providerConfigs.filter((_, i) => i !== index);
		form.setValue("providerConfigs", updatedConfigs, { shouldDirty: true });
	};

	// Handle adding a new MCP client configuration
	const handleAddMCPClient = (mcpClientName: string) => {
		const existingConfig = mcpConfigs.find((config) => config.mcp_client_name === mcpClientName);
		if (existingConfig) {
			toast.error(t("toast.mcpAlreadyConfigured"));
			return;
		}

		const newConfig = {
			mcp_client_name: mcpClientName,
			tools_to_execute: ["*"],
		};

		form.setValue("mcpConfigs", [...mcpConfigs, newConfig], {
			shouldDirty: true,
		});
	};

	// Handle removing an MCP client configuration
	const handleRemoveMCPClient = (index: number) => {
		const updatedConfigs = mcpConfigs.filter((_, i) => i !== index);
		form.setValue("mcpConfigs", updatedConfigs, { shouldDirty: true });
	};

	// Handle updating MCP client configuration
	const handleUpdateMCPConfig = (index: number, field: keyof (typeof mcpConfigs)[0], value: any) => {
		const updatedConfigs = [...mcpConfigs];
		updatedConfigs[index] = { ...updatedConfigs[index], [field]: value };
		form.setValue("mcpConfigs", updatedConfigs, { shouldDirty: true });
	};

	const [showCalendarAlignWarning, setShowCalendarAlignWarning] = useState(false);
	const [showRotateWarning, setShowRotateWarning] = useState(false);
	const [showBudgetResetPrompt, setShowBudgetResetPrompt] = useState(false);
	const [pendingBudgetResetData, setPendingBudgetResetData] = useState<FormData | null>(null);
	const [pendingBudgetUsageWarning, setPendingBudgetUsageWarning] = useState<BudgetUsageWarning | null>(null);

	const handleCalendarAlignedChange = (checked: boolean) => {
		if (checked && isEditing) {
			// Show warning when enabling on an existing VK
			setShowCalendarAlignWarning(true);
		} else {
			form.setValue("budgetCalendarAligned", checked, { shouldDirty: true });
		}
	};

	const clearVirtualKeyBudget = () => {
		form.setValue("budgets", [], { shouldDirty: true });
		form.setValue("budgetCalendarAligned", false, { shouldDirty: true });
	};

	const clearVirtualKeyRateLimits = () => {
		form.setValue("tokenMaxLimit", undefined, { shouldDirty: true });
		form.setValue("tokenResetDuration", "1h", { shouldDirty: true });
		form.setValue("requestMaxLimit", undefined, { shouldDirty: true });
		form.setValue("requestResetDuration", "1h", { shouldDirty: true });
	};

	const normalizeProviderConfigs = (configs: typeof providerConfigs, existingConfigs?: VirtualKey["provider_configs"]): any[] => {
		return configs.map((config) => ({
			...config,
			budgets: config.budgets?.filter((b): b is { id?: string; max_limit: number; reset_duration: string } => b.max_limit !== undefined),
			weight: config.weight ?? null,
			rate_limit: (() => {
				const hasTokenMaxLimit = config.rate_limit?.token_max_limit !== undefined;
				const hasRequestMaxLimit = config.rate_limit?.request_max_limit !== undefined;
				if (hasTokenMaxLimit || hasRequestMaxLimit) {
					return {
						token_max_limit: config.rate_limit?.token_max_limit ?? null,
						token_reset_duration: hasTokenMaxLimit ? config.rate_limit?.token_reset_duration || "1h" : null,
						request_max_limit: config.rate_limit?.request_max_limit ?? null,
						request_reset_duration: hasRequestMaxLimit ? config.rate_limit?.request_reset_duration || "1h" : null,
					};
				}

				const existingConfig = existingConfigs?.find((item) => (config.id ? item.id === config.id : item.provider === config.provider));
				if (existingConfig?.rate_limit) {
					return {};
				}

				return undefined;
			})(),
		}));
	};

	const parseResetDurationMs = (duration?: string) => {
		if (!duration) return null;
		const match = duration.match(/^(\d+(?:\.\d+)?)(ms|s|m|h|d|w|M|Q|Y)$/);
		if (!match) return null;
		const amount = Number(match[1]);
		const unit = match[2];
		const multipliers: Record<string, number> = {
			ms: 1,
			s: 1000,
			m: 60 * 1000,
			h: 60 * 60 * 1000,
			d: 24 * 60 * 60 * 1000,
			w: 7 * 24 * 60 * 60 * 1000,
			M: 30 * 24 * 60 * 60 * 1000,
			Q: 90 * 24 * 60 * 60 * 1000,
			Y: 365 * 24 * 60 * 60 * 1000,
		};
		return amount * multipliers[unit];
	};

	const formatBudgetAmount = (value: number) =>
		new Intl.NumberFormat("en-US", {
			style: "currency",
			currency: "USD",
			maximumFractionDigits: 2,
		}).format(value);

	const findBudgetUsageWarning = (
		currentBudgets: BudgetComparisonEntry[] | undefined,
		existingBudgets: BudgetComparisonEntry[] | undefined,
		scopeLabel: string,
	) => {
		const current = (currentBudgets || [])
			.filter(
				(
					budget,
				): budget is BudgetComparisonEntry & {
					max_limit: number;
					reset_duration: string;
				} => {
					return budget.max_limit !== undefined && !!budget.reset_duration;
				},
			)
			.sort((left, right) => (parseResetDurationMs(left.reset_duration) ?? 0) - (parseResetDurationMs(right.reset_duration) ?? 0));
		const existingByID = new Map((existingBudgets || []).filter((budget) => budget.id).map((budget) => [budget.id, budget]));
		const existingByDuration = new Map((existingBudgets || []).map((budget) => [budget.reset_duration, budget]));
		const reconciled: BudgetComparisonEntry[] = [];

		for (const budget of current) {
			const existing = budget.id ? existingByID.get(budget.id) : existingByDuration.get(budget.reset_duration);
			if (existing) {
				const configChanged = existing.max_limit !== budget.max_limit || existing.reset_duration !== budget.reset_duration;
				const usage = existing.current_usage ?? 0;
				if (configChanged && usage >= budget.max_limit) {
					return {
						kind: "over-limit" as const,
						message: t("budgetWarning.overLimit", {
							scope: scopeLabel,
							duration: budget.reset_duration,
							usage: formatBudgetAmount(usage),
							limit: formatBudgetAmount(budget.max_limit),
						}),
					};
				}
				// Moving the fiscal quarter moves the reset boundary under a live budget.
				// Spend is deliberately carried into the new quarter rather than forgiven,
				// so surface it before saving instead of letting the number reappear
				// unexplained against a window the operator did not think they had started.
				if (budget.reset_duration.endsWith("Q") && quarterStartOf(existing) !== quarterStartOf(budget) && usage > 0) {
					return {
						kind: "quarter-shift" as const,
						message: t("budgetWarning.quarterShift", {
							scope: scopeLabel,
							usage: formatBudgetAmount(usage),
						}),
					};
				}
				reconciled.push({ ...budget, current_usage: usage });
				continue;
			}

			const targetDuration = parseResetDurationMs(budget.reset_duration);
			const closestShorter = reconciled.reduce<BudgetComparisonEntry | null>((closest, candidate) => {
				const candidateDuration = parseResetDurationMs(candidate.reset_duration);
				const closestDuration = parseResetDurationMs(closest?.reset_duration);
				if (targetDuration === null || candidateDuration === null || candidateDuration >= targetDuration) {
					return closest;
				}
				if (closest === null || closestDuration === null || candidateDuration > closestDuration) {
					return candidate;
				}
				return closest;
			}, null);
			const inheritedUsage = closestShorter?.current_usage ?? 0;
			if (inheritedUsage >= budget.max_limit) {
				return {
					kind: "over-limit" as const,
					message: t("budgetWarning.overLimitInherited", {
						scope: scopeLabel,
						duration: budget.reset_duration,
						usage: formatBudgetAmount(inheritedUsage),
						sourceDuration: closestShorter?.reset_duration ?? "",
						limit: formatBudgetAmount(budget.max_limit),
					}),
				};
			}
			reconciled.push({ ...budget, current_usage: inheritedUsage });
		}

		return null;
	};

	const getBudgetUsageWarning = (data: FormData) => {
		if (!isEditing || !virtualKey || isManagedByProfile) {
			return null;
		}

		const vkWarning = findBudgetUsageWarning(data.budgets, virtualKey.budgets, t("budgetWarning.scope"));
		if (vkWarning) {
			return vkWarning;
		}

		const existingProviderConfigs = new Map<string, NonNullable<VirtualKey["provider_configs"]>[number]>();
		(virtualKey.provider_configs || []).forEach((config) => {
			existingProviderConfigs.set(String(config.id ?? config.provider), config);
		});
		for (const config of data.providerConfigs || []) {
			const existingConfig = existingProviderConfigs.get(String(config.id ?? config.provider));
			const providerLabel = ProviderLabels[config.provider as ProviderName] ?? config.provider;
			const warning = findBudgetUsageWarning(
				config.budgets,
				existingConfig?.budgets,
				t("budgetWarning.providerScope", { provider: providerLabel }),
			);
			if (warning) {
				return warning;
			}
		}

		return null;
	};

	const hasBudgetResetRelevantChanges = (data: FormData) => {
		if (!isEditing || !virtualKey || isManagedByProfile) {
			return false;
		}

		const currentBudgets = (data.budgets || []).filter(
			(budget): budget is { id?: string; max_limit: number; reset_duration: string } => budget.max_limit !== undefined,
		);
		const existingBudgets = virtualKey.budgets || [];
		const hasBudgetFields =
			currentBudgets.length > 0 ||
			existingBudgets.length > 0 ||
			(data.providerConfigs || []).some((config) => (config.budgets || []).some((budget) => budget.max_limit !== undefined)) ||
			(virtualKey.provider_configs || []).some((config) => (config.budgets || []).length > 0);

		if (budgetSignature(currentBudgets) !== budgetSignature(existingBudgets)) {
			return true;
		}

		if (hasBudgetFields && data.budgetCalendarAligned !== (virtualKey.calendar_aligned ?? false)) {
			return true;
		}

		const existingProviderConfigs = new Map<string, NonNullable<VirtualKey["provider_configs"]>[number]>();
		(virtualKey.provider_configs || []).forEach((config) => {
			existingProviderConfigs.set(String(config.id ?? config.provider), config);
		});

		const currentProviderConfigs = new Map<string, NonNullable<FormData["providerConfigs"]>[number]>();
		(data.providerConfigs || []).forEach((config) => {
			currentProviderConfigs.set(String(config.id ?? config.provider), config);
		});

		const providerConfigKeys = new Set([...existingProviderConfigs.keys(), ...currentProviderConfigs.keys()]);
		for (const key of providerConfigKeys) {
			const currentSignature = budgetSignature(currentProviderConfigs.get(key)?.budgets);
			const existingSignature = budgetSignature(existingProviderConfigs.get(key)?.budgets);
			if (currentSignature !== existingSignature) {
				return true;
			}
		}

		return false;
	};

	const handleRotateVirtualKey = async () => {
		if (!virtualKey) return;
		if (!hasUpdateAccess) {
			toast.error(t("virtualKeySheet.noPermission"));
			return;
		}
		try {
			await rotateVirtualKey(virtualKey.id).unwrap();
			toast.success(t("toast.rotateSingle"));
			setShowRotateWarning(false);
			onSave();
		} catch (error) {
			toast.error(localizeSecurityErrorMessage(getErrorMessage(error), t));
		}
	};

	const submitVirtualKeyForm = async (data: FormData, resetBudgetUsage = false) => {
		if (!canSubmit) {
			toast.error(t("virtualKeySheet.noPermission"));
			return;
		}
		try {
			// Managed VKs only allow name + description updates; all other fields are owned by the access profile.
			if (isManagedByProfile && virtualKey) {
				await updateVirtualKey({
					vkId: virtualKey.id,
					data: {
						name: data.name,
						description: data.description,
					},
				}).unwrap();
				toast.success(t("toast.vkUpdatedSimple"));
				onSave();
				return;
			}

			// Normalize provider configs to ensure weights are numbers and handle budget/rate limits
			const normalizedProviderConfigs = data.providerConfigs
				? normalizeProviderConfigs(data.providerConfigs, virtualKey?.provider_configs)
				: [];

			// Ownership is presence-aware on the wire: on update, send the
			// selected dimension (null clears the other two) only when the user
			// actually touched that block, so untouched keys are left alone.
			const ownershipDirty = !!(
				form.formState.dirtyFields.ownerType ||
				form.formState.dirtyFields.ownerUserId ||
				form.formState.dirtyFields.ownerTeamId ||
				form.formState.dirtyFields.ownerCustomerId
			);
			const scopeDirty = !!form.formState.dirtyFields.scopeTeamId;

			const createOwnership: Pick<CreateVirtualKeyRequest, "user_id" | "team_id" | "customer_id"> =
				data.ownerType === "user" && data.ownerUserId
					? { user_id: data.ownerUserId, team_id: undefined, customer_id: undefined }
					: data.ownerType === "team" && data.ownerTeamId
						? { user_id: undefined, team_id: data.ownerTeamId, customer_id: undefined }
						: data.ownerType === "customer" && data.ownerCustomerId
							? { user_id: undefined, team_id: undefined, customer_id: data.ownerCustomerId }
							: { user_id: undefined, team_id: undefined, customer_id: undefined };

			const updateOwnership: Pick<UpdateVirtualKeyRequest, "user_id" | "team_id" | "customer_id"> =
				data.ownerType === "user"
					? { user_id: data.ownerUserId || null, team_id: null, customer_id: null }
					: data.ownerType === "team"
						? { user_id: null, team_id: data.ownerTeamId || null, customer_id: null }
						: data.ownerType === "customer"
							? { user_id: null, team_id: null, customer_id: data.ownerCustomerId || null }
							: { user_id: null, team_id: null, customer_id: null };

			if (isEditing && virtualKey) {
				// Update existing virtual key
				// Only include expires_at when the user actually changed the expiry field
				// (a timestamp sets it, "" clears it). Pre-filled defaultValues are not dirty,
				// so an unchanged expired key won't resend its old expired timestamp and
				// cause the backend to reject the edit.
				const expiryChanged = !!form.formState.dirtyFields.expiresAt;
				const expiryPayload = expiryChanged
					? data.expiresAt
						? { expires_at: new Date(data.expiresAt).toISOString() }
						: virtualKey?.expires_at
							? { expires_at: "" }
							: {}
					: {};

				const updateData: UpdateVirtualKeyRequest = {
					name: data.name,
					description: data.description,
					provider_configs: normalizedProviderConfigs,
					mcp_configs: data.mcpConfigs,
					is_active: data.isActive,
					calendar_aligned: data.budgetCalendarAligned,
					reset_budget_usage: resetBudgetUsage,
					...(ownershipDirty ? updateOwnership : {}),
					...(scopeDirty ? { scope_team_id: data.scopeTeamId || null } : {}),
					...expiryPayload,
				};

				// Add budgets if enabled
				const validBudgets = (data.budgets || []).filter(
					(b): b is { id?: string; max_limit: number; reset_duration: string; reset_config?: { quarter_start_month?: number } } =>
						b.max_limit !== undefined,
				);
				const hadBudget = virtualKey.budgets && virtualKey.budgets.length > 0;
				if (validBudgets.length > 0) {
					updateData.budgets = validBudgets;
				} else if (hadBudget) {
					updateData.budgets = [];
				}

				// Add rate limit if enabled
				const hadRateLimit = !!virtualKey.rate_limit;
				const hasTokenMaxLimit = data.tokenMaxLimit !== undefined;
				const hasRequestMaxLimit = data.requestMaxLimit !== undefined;
				const hasRateLimit = hasTokenMaxLimit || hasRequestMaxLimit;
				if (hasRateLimit) {
					updateData.rate_limit = {
						token_max_limit: data.tokenMaxLimit ?? null,
						token_reset_duration: hasTokenMaxLimit ? data.tokenResetDuration || "1h" : null,
						request_max_limit: data.requestMaxLimit ?? null,
						request_reset_duration: hasRequestMaxLimit ? data.requestResetDuration || "1h" : null,
					};
				} else if (hadRateLimit) {
					updateData.rate_limit = {};
				}

				await updateVirtualKey({
					vkId: virtualKey.id,
					data: updateData,
				}).unwrap();
				toast.success(t("toast.vkUpdated"));
			} else {
				// Create new virtual key
				const createData: CreateVirtualKeyRequest = {
					name: data.name,
					description: data.description || undefined,
					provider_configs: normalizedProviderConfigs,
					mcp_configs: data.mcpConfigs,
					is_active: data.isActive,
					...createOwnership,
					...(data.scopeTeamId ? { scope_team_id: data.scopeTeamId } : {}),
					// VK-level setting that governs both budget and rate-limit calendar alignment.
					calendar_aligned: data.budgetCalendarAligned,
					// Optional expiry: send as UTC ISO string, or omit for no expiry
					...(data.expiresAt ? { expires_at: new Date(data.expiresAt).toISOString() } : {}),
				};

				// Add budgets if enabled
				const validBudgets = (data.budgets || []).filter(
					(b): b is { id?: string; max_limit: number; reset_duration: string; reset_config?: { quarter_start_month?: number } } =>
						b.max_limit !== undefined,
				);
				if (validBudgets.length > 0) {
					createData.budgets = validBudgets;
				}

				// Add rate limit if enabled
				const hasTokenMaxLimit = data.tokenMaxLimit !== undefined;
				const hasRequestMaxLimit = data.requestMaxLimit !== undefined;
				if (hasTokenMaxLimit || hasRequestMaxLimit) {
					createData.rate_limit = {
						token_max_limit: data.tokenMaxLimit,
						token_reset_duration: hasTokenMaxLimit ? data.tokenResetDuration || "1h" : undefined,
						request_max_limit: data.requestMaxLimit,
						request_reset_duration: hasRequestMaxLimit ? data.requestResetDuration || "1h" : undefined,
					};
				}

				const created = await createVirtualKey(createData).unwrap();
				toast.success(t("toast.vkCreated"));
			}

			onSave();
		} catch (error: any) {
			const localized = localizeSecurityErrorMessage(getErrorMessage(error), t);
			if (error?.status === 409) {
				form.setError("name", { message: localized });
				return;
			}
			toast.error(localized);
		}
	};

	// Handle form submission
	const onSubmit = async (data: FormData) => {
		if (hasBudgetResetRelevantChanges(data)) {
			setPendingBudgetResetData(data);
			setPendingBudgetUsageWarning(getBudgetUsageWarning(data));
			setShowBudgetResetPrompt(true);
			return;
		}

		await submitVirtualKeyForm(data, false);
	};

	const handleBudgetResetChoice = async (resetBudgetUsage: boolean) => {
		if (!pendingBudgetResetData) return;
		const data = pendingBudgetResetData;
		setPendingBudgetResetData(null);
		setPendingBudgetUsageWarning(null);
		setShowBudgetResetPrompt(false);
		await submitVirtualKeyForm(data, resetBudgetUsage);
	};

	return (
		<Sheet open={isOpen} onOpenChange={(open) => !open && handleClose()}>
			<SheetContent
				className="flex w-full flex-col gap-4 overflow-x-hidden p-0 pt-4"
				data-testid="vk-sheet-content"
				onInteractOutside={(e) => e.preventDefault()}
				onEscapeKeyDown={() => handleClose()}
			>
				<SheetHeader className="flex flex-col items-start px-0 py-4" headerClassName="mb-0 sticky -top-4 bg-card z-10 px-8">
					<SheetTitle className="flex items-center gap-2">{isEditing ? virtualKey?.name : t("virtualKeySheet.createTitle")}</SheetTitle>
					<SheetDescription>{isEditing ? t("virtualKeySheet.editDescription") : t("virtualKeySheet.createDescription")}</SheetDescription>
				</SheetHeader>

				<Form {...form}>
					<form onSubmit={form.handleSubmit(onSubmit)} className="flex h-full flex-col gap-6">
						<div className="grow space-y-4 px-8">
							{isManagedByProfile && (
								<>
									<Alert variant="info">
										<Lock className="h-4 w-4" />
										<AlertDescription>{t("virtualKeySheet.managedByProfile")}</AlertDescription>
									</Alert>
								</>
							)}

							{/* Basic Information */}
							<div className="space-y-4">
								<FormField
									control={form.control}
									name="name"
									render={({ field }) => (
										<FormItem>
											<FormLabel>{t("virtualKeySheet.nameLabel")}</FormLabel>
											<FormControl>
												<Input placeholder={t("virtualKeySheet.namePlaceholder")} data-testid="vk-name-input" {...field} />
											</FormControl>
											<FormMessage />
										</FormItem>
									)}
								/>

								<FormField
									control={form.control}
									name="description"
									render={({ field }) => (
										<FormItem>
											<FormLabel>{t("common:common.description")}</FormLabel>
											<FormControl>
												<Textarea
													placeholder={t("virtualKeySheet.descriptionPlaceholder")}
													data-testid="vk-description-input"
													{...field}
													rows={3}
												/>
											</FormControl>
											<FormMessage />
										</FormItem>
									)}
								/>
							</div>
							<fieldset
								disabled={isManagedByProfile}
								aria-disabled={isManagedByProfile}
								inert={isManagedByProfile ? true : undefined}
								className={isManagedByProfile ? "pointer-events-none space-y-4 opacity-50" : "space-y-4"}
							>
								{/* Ownership + governance scope */}
								<div className="space-y-4" data-testid="vk-owner-section">
									<div className="space-y-2">
										<Label className="text-sm font-medium">{t("virtualKeySheet.ownerTitle")}</Label>
										<Select value={watchedOwnerType} onValueChange={(value) => handleOwnerTypeChange(value as typeof watchedOwnerType)}>
											<SelectTrigger className="w-full" data-testid="vk-owner-type">
												<SelectValue placeholder={t("virtualKeySheet.ownerNone")} />
											</SelectTrigger>
											<SelectContent>
												<SelectItem value="none">{t("virtualKeySheet.ownerNone")}</SelectItem>
												<SelectItem value="user">{t("virtualKeySheet.ownerUser")}</SelectItem>
												<SelectItem value="team">{t("virtualKeySheet.ownerTeam")}</SelectItem>
												<SelectItem value="customer">{t("virtualKeySheet.ownerCustomer")}</SelectItem>
											</SelectContent>
										</Select>
										<p className="text-muted-foreground text-xs">{t("virtualKeySheet.ownerHint")}</p>

										{watchedOwnerType === "user" && (
											<div className="space-y-1" data-testid="vk-owner-user">
												<UserSelector
													value={watchedOwnerUserId}
													onChange={(value) => {
														form.setValue("ownerUserId", value, { shouldDirty: true });
														form.clearErrors("ownerType");
													}}
													placeholder={t("virtualKeySheet.ownerUserPlaceholder")}
													fallbackOption={ownerUserFallback}
												/>
											</div>
										)}

										{watchedOwnerType === "team" && (
											<div className="space-y-1" data-testid="vk-owner-team">
												<TeamSelector
													value={watchedOwnerTeamId}
													onChange={(value) => {
														form.setValue("ownerTeamId", value, { shouldDirty: true });
														form.clearErrors("ownerType");
													}}
													placeholder={t("virtualKeySheet.ownerTeamPlaceholder")}
													fallbackOption={ownerTeamFallback}
												/>
											</div>
										)}

										{watchedOwnerType === "customer" && (
											<div className="space-y-1" data-testid="vk-owner-customer">
												<Select
													value={watchedOwnerCustomerId}
													onValueChange={(value) => {
														form.setValue("ownerCustomerId", value, { shouldDirty: true });
														form.clearErrors("ownerType");
													}}
												>
													<SelectTrigger className="w-full">
														<SelectValue placeholder={t("virtualKeySheet.ownerCustomerPlaceholder")} />
													</SelectTrigger>
													<SelectContent>
														{customerOptions.map((customer) => (
															<SelectItem key={customer.value} value={customer.value}>
																{customer.label}
															</SelectItem>
														))}
													</SelectContent>
												</Select>
											</div>
										)}
										{form.formState.errors.ownerType && (
											<p className="text-destructive text-sm">{form.formState.errors.ownerType.message}</p>
										)}
									</div>

									<div className="space-y-2">
										<Label className="text-sm font-medium">{t("virtualKeySheet.scopeTeamTitle")}</Label>
										<div data-testid="vk-scope-team">
											<TeamSelector
												value={watchedScopeTeamId}
												onChange={(value) => form.setValue("scopeTeamId", value, { shouldDirty: true })}
												placeholder={t("virtualKeySheet.scopeTeamPlaceholder")}
												fallbackOption={scopeTeamFallback}
											/>
										</div>
										<p className="text-muted-foreground text-xs">{t("virtualKeySheet.scopeTeamHint")}</p>
									</div>
								</div>

								<DottedSeparator />
								<div className="space-y-4">
									<FormField
										control={form.control}
										name="isActive"
										render={({ field }) => (
											<FormItem>
												<Toggle
													label={t("virtualKeySheet.isActiveLabel")}
													val={field.value}
													setVal={field.onChange}
													data-testid="vk-is-active-toggle"
												/>
											</FormItem>
										)}
									/>
									<FormField
										control={form.control}
										name="expiresAt"
										render={({ field }) => <ExpiryPickerField value={field.value} onChange={field.onChange} />}
									/>
								</div>
								{/* Provider Configurations */}
								<div className="space-y-2">
									<div className="flex items-center gap-2">
										<Label className="text-sm font-medium">{t("virtualKeyDetails.providerConfigurations")}</Label>
										<TooltipProvider>
											<Tooltip>
												<TooltipTrigger asChild>
													<span>
														<Info className="text-muted-foreground h-3 w-3" />
													</span>
												</TooltipTrigger>
												<TooltipContent>
													<p>{t("virtualKeySheet.providerConfigTooltip")}</p>
												</TooltipContent>
											</Tooltip>
										</TooltipProvider>
									</div>

									{teamContext && (
										<Alert variant="info" data-testid="vk-team-keys-hint">
											<Info className="h-4 w-4" />
											<AlertDescription>{t("virtualKeySheet.teamKeysHint")}</AlertDescription>
										</Alert>
									)}

									{/* Add Provider Dropdown */}
									<div className="flex gap-2">
										<Select
											value={selectedProvider}
											onValueChange={(provider) => {
												if (provider === "__manage_providers__") {
													navigate({ to: "/workspace/providers" });
													setSelectedProvider("");
													return;
												}
												handleAddProvider(provider);
												setSelectedProvider(""); // Reset to placeholder state
											}}
										>
											<SelectTrigger className="flex-1" data-testid="vk-provider-select">
												<SelectValue placeholder={t("virtualKeySheet.selectProviderPlaceholder")} />
											</SelectTrigger>
											<SelectContent>
												{(() => {
													// Filter out already configured providers
													const unconfiguredProviders = availableProviders.filter(
														(provider) => !providerConfigs.some((config) => config.provider === provider.name),
													);

													if (unconfiguredProviders.length === 0) {
														return (
															<SelectItem
																value="__manage_providers__"
																className="text-muted-foreground hover:text-foreground"
																data-testid="vk-provider-config-link"
															>
																<span>
																	{t("virtualKeySheet.noProvidersLeft")}{" "}
																	<span className="text-primary font-medium underline">{t("virtualKeySheet.clickToAdd")}</span>
																</span>
															</SelectItem>
														);
													}

													// Separate base providers and custom providers
													const baseProviders = unconfiguredProviders.filter((provider) => !provider.custom_provider_config);
													const customProviders = unconfiguredProviders.filter((provider) => provider.custom_provider_config);

													return (
														<>
															{/* Base providers first */}
															{baseProviders
																.filter((p) => p.name)
																.map((provider, index) => (
																	<SelectItem key={`base-${index}`} value={provider.name}>
																		<RenderProviderIcon provider={provider.name as KnownProvider} size="sm" className="h-4 w-4" />
																		{ProviderLabels[provider.name as ProviderName]}
																	</SelectItem>
																))}

															{/* Custom providers second */}
															{customProviders
																.filter((p) => p.name)
																.map((provider, index) => (
																	<SelectItem key={`custom-${index}`} value={provider.name}>
																		<RenderProviderIcon
																			provider={provider.custom_provider_config?.base_provider_type || (provider.name as KnownProvider)}
																			size="sm"
																			className="h-4 w-4"
																		/>
																		{provider.name}
																	</SelectItem>
																))}
														</>
													);
												})()}
											</SelectContent>
										</Select>
									</div>

									{/* Provider Configurations Table */}
									{providerConfigs.length > 0 && (
										<div className="space-y-2.5">
											{providerConfigs.map((config, index) => {
												const providerConfig = availableProviders.find((provider) => provider.name === config.provider);
												const providerLabel = providerConfig?.custom_provider_config
													? providerConfig.name
													: ProviderLabels[config.provider as ProviderName] || config.provider;
												const iconProvider = (providerConfig?.custom_provider_config?.base_provider_type ||
													config.provider) as ProviderIconType;
												const providerKeys = availableKeys.filter((key) => key.provider === config.provider);
												return (
													<ProviderConfigCard
														key={config.provider}
														index={index}
														testIdPrefix="vk"
														providerLabel={providerLabel}
														iconProvider={iconProvider}
														providerKeys={providerKeys}
														onRemove={() => handleRemoveProvider(index)}
														value={{
															providerName: config.provider,
															allowedModels: config.allowed_models || [],
															blacklistedModels: config.blacklisted_models || [],
															weight: config.weight,
															keyIds: config.key_ids || [],
															budgets: config.budgets || [],
															rateLimit: config.rate_limit ?? null,
														}}
														onChange={(next) => {
															const updated = [...providerConfigs];
															updated[index] = {
																...config,
																allowed_models: next.allowedModels,
																blacklisted_models: next.blacklistedModels,
																weight: next.weight ?? undefined,
																key_ids: next.keyIds,
																budgets: next.budgets.map((l) => ({
																	id: l.id,
																	max_limit: l.max_limit,
																	reset_duration: l.reset_duration,
																	reset_config: l.reset_config,
																})),
																rate_limit: next.rateLimit ?? undefined,
															};
															form.setValue("providerConfigs", updated, {
																shouldDirty: true,
															});
														}}
													/>
												);
											})}
										</div>
									)}
									{/* Display validation errors for provider configurations */}
									{form.formState.errors.providerConfigs && (
										<div className="text-destructive text-sm" data-testid="vk-provider-configs-error">
											{form.formState.errors.providerConfigs.message}
										</div>
									)}
								</div>
								{/* MCP Client Configurations */}
								{((mcpClientsData && mcpClientsData.length > 0) || (mcpConfigs && mcpConfigs.length > 0)) && (
									<div className="mt-6 space-y-2">
										<div className="flex items-center gap-2">
											<Label className="text-sm font-medium">{t("virtualKeyDetails.mcpClientConfigurations")}</Label>
											<TooltipProvider>
												<Tooltip>
													<TooltipTrigger asChild>
														<span>
															<Info className="text-muted-foreground h-3 w-3" />
														</span>
													</TooltipTrigger>
													<TooltipContent>
														<p>{t("virtualKeySheet.mcpConfigTooltip")}</p>
													</TooltipContent>
												</Tooltip>
											</TooltipProvider>
										</div>

										{/* MCP servers available on all virtual keys by default, excluding explicitly overridden ones */}
										{(() => {
											const defaultMCPClients = mcpClientsData.filter(
												(client) =>
													client.config.allow_on_all_virtual_keys &&
													!mcpConfigs.some((config) => config.mcp_client_name === client.config.name),
											);
											return defaultMCPClients.length > 0 ? (
												<div className="text-muted-foreground rounded-md border p-3 text-xs">
													<div className="flex items-start gap-1.5">
														<Info className="mt-0.5 h-3 w-3 shrink-0" />
														<span>
															{t("virtualKeySheet.defaultMCPClients", { names: defaultMCPClients.map((c) => c.config.name).join(", ") })}
														</span>
													</div>
												</div>
											) : null;
										})()}

										{/* Add MCP Client Dropdown */}
										{mcpClientsData && mcpClientsData.length > 0 && (
											<div className="flex gap-2">
												<Select
													value={selectedMCPClient}
													onValueChange={(mcpClientId) => {
														handleAddMCPClient(mcpClientId);
														setSelectedMCPClient(""); // Reset to placeholder state
													}}
												>
													<SelectTrigger className="flex-1">
														<SelectValue placeholder={t("virtualKeySheet.selectMCPPlaceholder")} />
													</SelectTrigger>
													<SelectContent>
														{mcpClientsData.filter((client) => !mcpConfigs.some((config) => config.mcp_client_name === client.config.name))
															.length > 0 ? (
															mcpClientsData
																.filter(
																	(client) =>
																		client.config.name && !mcpConfigs.some((config) => config.mcp_client_name === client.config.name),
																)
																.map((client, index) => {
																	const client_tools = client.tools || [];
																	const totalTools = client.config.tools_to_execute?.includes("*")
																		? client_tools.length
																		: client_tools.filter((tool) => client.config.tools_to_execute?.includes(tool.name)).length;
																	return (
																		<SelectItem key={index} value={client.config.name}>
																			<div className="flex items-center gap-2">
																				{client.config.name}
																				<span className="text-muted-foreground text-xs">
																					{t("virtualKeySheet.enabledTool", { count: totalTools })}
																				</span>
																			</div>
																		</SelectItem>
																	);
																})
														) : (
															<div className="text-muted-foreground px-2 py-1.5 text-sm">{t("virtualKeySheet.allMCPConfigured")}</div>
														)}
													</SelectContent>
												</Select>
											</div>
										)}

										{/* MCP Configurations Table */}
										{mcpConfigs.length > 0 && (
											<div className="rounded-md border">
												<Table>
													<TableHeader>
														<TableRow>
															<TableHead>{t("virtualKeyDetails.mcpClient")}</TableHead>
															<TableHead>{t("virtualKeyDetails.allowedTools")}</TableHead>
															<TableHead className="w-[50px]"></TableHead>
														</TableRow>
													</TableHeader>
													<TableBody>
														{mcpConfigs.map((config, index) => {
															const mcpClient = mcpClientsData?.find((client) => client.config.name === config.mcp_client_name);

															// Handle new wildcard semantics for client-level filtering
															const clientToolsToExecute = mcpClient?.config?.tools_to_execute;
															let availableTools: any[] = [];

															if (!clientToolsToExecute || clientToolsToExecute.length === 0) {
																// nil/undefined or empty array - no tools available from client config
																availableTools = [];
															} else if (clientToolsToExecute.includes("*")) {
																// Wildcard - all tools available
																availableTools = mcpClient?.tools || [];
															} else {
																// Specific tools listed
																availableTools = (mcpClient?.tools || []).filter((tool) => clientToolsToExecute.includes(tool.name)) || [];
															}

															const enabledToolsByConfig =
																(mcpClient?.tools || []).filter((tool) => config.tools_to_execute?.includes(tool.name)) || [];
															const selectedTools = config.tools_to_execute || [];

															return (
																<TableRow key={`${config.mcp_client_name}-${index}`}>
																	<TableCell className="w-[150px]">{config.mcp_client_name}</TableCell>
																	<TableCell>
																		<MultiSelect
																			options={[
																				{
																					label: t("virtualKeySheet.allowAllTools"),
																					value: "*",
																					description: t("virtualKeySheet.allowAllToolsDesc"),
																				},
																				...[...availableTools, ...enabledToolsByConfig]
																					.filter((tool, index, arr) => arr.findIndex((t) => t.name === tool.name) === index)
																					.map((tool) => ({
																						label: tool.name,
																						value: tool.name,
																						description: tool.description,
																					})),
																			]}
																			defaultValue={selectedTools}
																			onValueChange={(tools: string[]) => {
																				const hadStar = selectedTools.includes("*");
																				const hasStar = tools.includes("*");
																				if (!hadStar && hasStar) {
																					// Just selected "Allow All Tools" — set to ["*"] only
																					handleUpdateMCPConfig(index, "tools_to_execute", ["*"]);
																				} else if (hadStar && hasStar && tools.length > 1) {
																					// Had "*", still has "*", but user also selected a specific tool — drop "*"
																					handleUpdateMCPConfig(
																						index,
																						"tools_to_execute",
																						tools.filter((t) => t !== "*"),
																					);
																				} else {
																					handleUpdateMCPConfig(index, "tools_to_execute", tools);
																				}
																			}}
																			placeholder={
																				selectedTools.length === 0
																					? t("virtualKeySheet.noToolsSelected")
																					: selectedTools.includes("*")
																						? t("virtualKeySheet.allToolsAllowed")
																						: t("virtualKeySheet.selectTools")
																			}
																			variant="inverted"
																			className="hover:bg-accent w-full bg-white dark:bg-zinc-800"
																			commandClassName="w-full max-w-96"
																			modalPopover={true}
																			animation={0}
																		/>
																	</TableCell>
																	<TableCell>
																		<Button
																			type="button"
																			variant="ghost"
																			size="sm"
																			onClick={() => handleRemoveMCPClient(index)}
																			data-testid={`vk-delete-mcp-${index}`}
																		>
																			<Trash2 className="h-4 w-4" />
																		</Button>
																	</TableCell>
																</TableRow>
															);
														})}
													</TableBody>
												</Table>
											</div>
										)}
									</div>
								)}
								<DottedSeparator className="mt-6 mb-5" />
								{/* Budget Configuration */}
								<div className="space-y-4">
									<MultiBudgetLines
										data-testid="vk-budget-lines"
										label={t("multiBudget.budgetConfiguration")}
										lines={form.watch("budgets") ?? []}
										onChange={(lines) => {
											form.setValue("budgets", lines, { shouldDirty: true });
										}}
										onReset={clearVirtualKeyBudget}
										showReset={isEditing && !!(virtualKey?.budgets?.length || (watchedBudgets && watchedBudgets.length > 0))}
									/>

									{isEditing && !isManagedByProfile && persistedOverrideBudgets.length > 0 ? (
										<div className="space-y-3 rounded-sm border p-4" data-testid="vk-budget-overrides-section">
											<div>
												<h4 className="text-sm font-medium">{t("virtualKeySheet.budgetOverrides")}</h4>
												<p className="text-muted-foreground text-xs">{t("virtualKeySheet.budgetOverrideDesc")}</p>
											</div>
											<div className="divide-y">
												{persistedOverrideBudgets.map(({ budget, label }) => (
													<div key={budget.id} className="flex items-center justify-between gap-4 py-3 first:pt-0 last:pb-0">
														<div className="min-w-0">
															<p className="truncate text-sm font-medium">
																{label} · {t("virtualKeySheet.resetsEvery", { period: parseResetPeriod(budget.reset_duration, t) })}
															</p>
															<p className="text-muted-foreground text-xs">
																{t("period.base", { amount: formatCurrency(budget.max_limit) })}
																{hasActiveBudgetOverride(budget)
																	? " · " + t("virtualKeySheet.effective", { amount: formatCurrency(getEffectiveBudgetLimit(budget)) })
																	: ""}
															</p>
														</div>
														<BudgetOverrideDialog
															budget={budget}
															onSave={(data) => saveBudgetOverride(budget.id, data)}
															onRemove={() => clearBudgetOverride(budget.id)}
															disabled={!hasUpdateAccess}
															calendarAligned={virtualKey.calendar_aligned}
														/>
													</div>
												))}
											</div>
										</div>
									) : null}

									{/* Rate Limiting Configuration */}
									<div className="space-y-4">
										<div className="flex items-center justify-between gap-2">
											<Label className="text-sm font-medium">{t("virtualKeySheet.rateLimitConfiguration")}</Label>
											{isEditing && (virtualKey?.rate_limit || watchedTokenMaxLimit || watchedRequestMaxLimit) && (
												<Button
													type="button"
													variant="ghost"
													size="sm"
													onClick={clearVirtualKeyRateLimits}
													data-testid="vk-rate-limit-reset-button"
												>
													<RotateCcw className="h-4 w-4" />
													{t("multiBudget.reset")}
												</Button>
											)}
										</div>

										<FormField
											control={form.control}
											name="tokenMaxLimit"
											render={({ field }) => (
												<FormItem>
													<NumberAndSelect
														id="tokenMaxLimit"
														labelClassName="font-normal"
														label={t("virtualKeySheet.maximumTokens")}
														value={field.value}
														selectValue={form.watch("tokenResetDuration") || "1h"}
														onChangeNumber={(value) => {
															field.onChange(value);
														}}
														onChangeSelect={(value) =>
															form.setValue("tokenResetDuration", value, {
																shouldDirty: true,
															})
														}
														options={getResetDurationOptions(t)}
													/>
													<FormMessage />
												</FormItem>
											)}
										/>

										<FormField
											control={form.control}
											name="requestMaxLimit"
											render={({ field }) => (
												<FormItem>
													<NumberAndSelect
														id="requestMaxLimit"
														labelClassName="font-normal"
														label={t("virtualKeySheet.maximumRequests")}
														value={field.value}
														selectValue={form.watch("requestResetDuration") || "1h"}
														onChangeNumber={(value) => {
															field.onChange(value);
														}}
														onChangeSelect={(value) =>
															form.setValue("requestResetDuration", value, {
																shouldDirty: true,
															})
														}
														options={getResetDurationOptions(t)}
													/>
													<FormMessage />
												</FormItem>
											)}
										/>
									</div>
									{/* Calendar alignment — VK-wide setting that applies to both budgets and rate limits */}
									{showCalendarAlignToggle && (
										<div className="flex items-center justify-between gap-4 rounded-md border px-3 py-2">
											<div className="space-y-0.5">
												<Label htmlFor="vk-budget-calendar-aligned-toggle" className="text-sm font-normal">
													{t("virtualKeySheet.alignToCalendar")}
												</Label>
												<p id="vk-budget-calendar-aligned-description" className="text-muted-foreground text-xs">
													{t("virtualKeySheet.calendarAlignDesc")}
												</p>
											</div>
											<Switch
												id="vk-budget-calendar-aligned-toggle"
												aria-describedby="vk-budget-calendar-aligned-description"
												checked={watchedBudgetCalendarAligned}
												onCheckedChange={handleCalendarAlignedChange}
												data-testid="vk-budget-calendar-aligned-toggle"
											/>
										</div>
									)}

									{/* Warning dialog shown when enabling calendar alignment on an existing VK */}
									<AlertDialog open={showCalendarAlignWarning} onOpenChange={setShowCalendarAlignWarning}>
										<AlertDialogContent>
											<AlertDialogHeader>
												<AlertDialogTitle>{t("virtualKeySheet.calendarAlignWarningTitle")}</AlertDialogTitle>
												<AlertDialogDescription>{t("virtualKeySheet.calendarAlignWarningDesc")}</AlertDialogDescription>
											</AlertDialogHeader>
											<AlertDialogFooter>
												<AlertDialogCancel data-testid="vk-calendar-align-cancel-btn">{t("common:action.cancel")}</AlertDialogCancel>
												<AlertDialogAction
													data-testid="vk-calendar-align-enable-btn"
													onClick={() => {
														form.setValue("budgetCalendarAligned", true, {
															shouldDirty: true,
														});
														setShowCalendarAlignWarning(false);
													}}
												>
													{t("virtualKeySheet.enableCalendarAlignment")}
												</AlertDialogAction>
											</AlertDialogFooter>
										</AlertDialogContent>
									</AlertDialog>
								</div>
							</fieldset>
						</div>
						<AlertDialog open={showRotateWarning} onOpenChange={setShowRotateWarning}>
							<AlertDialogContent>
								<AlertDialogHeader>
									<AlertDialogTitle>{t("virtualKeySheet.rotateTitle")}</AlertDialogTitle>
									<AlertDialogDescription>{t("virtualKeySheet.rotateDesc", { name: virtualKey?.name })}</AlertDialogDescription>
								</AlertDialogHeader>
								<AlertDialogFooter>
									<AlertDialogCancel data-testid="vk-rotate-cancel-btn">{t("common:action.cancel")}</AlertDialogCancel>
									<AlertDialogAction onClick={handleRotateVirtualKey} disabled={isRotating} data-testid="vk-rotate-confirm-btn">
										{isRotating ? t("virtualKeySheet.rotating") : t("virtualKeySheet.rotateKey")}
									</AlertDialogAction>
								</AlertDialogFooter>
							</AlertDialogContent>
						</AlertDialog>
						<AlertDialog open={showBudgetResetPrompt} onOpenChange={setShowBudgetResetPrompt}>
							<AlertDialogContent data-testid="vk-budget-reset-dialog">
								<AlertDialogHeader>
									<AlertDialogTitle>
										{pendingBudgetUsageWarning?.kind === "over-limit"
											? t("virtualKeySheet.budgetResetOverLimitTitle")
											: pendingBudgetUsageWarning?.kind === "quarter-shift"
												? t("virtualKeySheet.budgetResetQuarterShiftTitle")
												: t("virtualKeySheet.budgetResetTitle")}
									</AlertDialogTitle>
									<AlertDialogDescription>
										{pendingBudgetUsageWarning
											? `${pendingBudgetUsageWarning.message} ${t("virtualKeySheet.budgetResetWarningSuffix")}`
											: t("virtualKeySheet.budgetResetDesc")}
									</AlertDialogDescription>
								</AlertDialogHeader>
								<AlertDialogFooter>
									<AlertDialogCancel onClick={() => handleBudgetResetChoice(false)} data-testid="vk-budget-reset-preserve-btn">
										{pendingBudgetUsageWarning ? t("virtualKeySheet.preserveAnyway") : t("virtualKeySheet.preserveUsage")}
									</AlertDialogCancel>
									<AlertDialogAction onClick={() => handleBudgetResetChoice(true)} data-testid="vk-budget-reset-confirm-btn">
										{t("virtualKeySheet.resetUsage")}
									</AlertDialogAction>
								</AlertDialogFooter>
							</AlertDialogContent>
						</AlertDialog>
						{isEditing && virtualKey?.config_hash && (
							<div className="px-8">
								<ConfigSyncAlert className="mt-2" />
							</div>
						)}
						{/* Form Footer */}
						<div className="border-border bg-card sticky bottom-0 z-10 border-t px-8 py-4">
							<div className="flex items-center justify-between gap-2">
								{isEditing ? (
									<Button
										type="button"
										variant="outline"
										onClick={() => setShowRotateWarning(true)}
										disabled={!hasUpdateAccess || isRotating}
										data-testid="vk-rotate-btn"
									>
										<RotateCcw className="h-4 w-4" />
										{isRotating ? t("virtualKeySheet.rotating") : t("virtualKeySheet.rotateKey")}
									</Button>
								) : (
									<span />
								)}
								<div className="flex justify-end gap-2">
									<Button type="button" variant="outline" onClick={handleClose} data-testid="vk-cancel-btn">
										{t("common:action.cancel")}
									</Button>
									<TooltipProvider>
										<Tooltip>
											<TooltipTrigger asChild>
												<span className="inline-block">
													<Button type="submit" disabled={isLoading || !form.formState.isDirty || !canSubmit} data-testid="vk-save-btn">
														{isLoading ? t("common:state.saving") : isEditing ? t("common:action.save") : t("common:action.create")}
													</Button>
												</span>
											</TooltipTrigger>
											{(isLoading || !form.formState.isDirty || !canSubmit) && (
												<TooltipContent>
													<p>
														{!canSubmit
															? t("virtualKeySheet.noPermission")
															: isLoading
																? t("common:state.saving")
																: !form.formState.isDirty
																	? t("virtualKeySheet.noChanges")
																	: ""}
													</p>
												</TooltipContent>
											)}
										</Tooltip>
									</TooltipProvider>
								</div>
							</div>
						</div>
					</form>
				</Form>
			</SheetContent>
		</Sheet>
	);
}