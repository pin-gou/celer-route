import VirtualKeysTable from "@/app/workspace/virtual-keys/views/virtualKeysTable";
import UnsafeTeamKeysBanner from "@/app/workspace/virtual-keys/views/unsafeTeamKeysBanner";
import type { VirtualKeyCreatePrefill } from "@/app/workspace/virtual-keys/views/virtualKeySheet";
import FullPageLoader from "@/components/fullPageLoader";
import { useDebouncedValue } from "@/hooks/useDebounce";
import { parseAsSafeString } from "@/lib/queryParamsParser";
import { getErrorMessage, useGetVirtualKeysQuery } from "@/lib/store";
import { RbacOperation, RbacResource, useRbac } from "@/lib/rbac";
import { parseAsInteger, parseAsString, useQueryStates } from "nuqs";
import { useCallback, useEffect, useMemo, useRef } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

const POLLING_INTERVAL = 5000;
const PAGE_SIZE = 25;

export default function SecurityVirtualKeysPage() {
	const { t } = useTranslation("governance-ui");
	const hasVirtualKeysAccess = useRbac(RbacResource.VirtualKeys, RbacOperation.View);
	const shownErrorsRef = useRef(new Set<string>());

	const [urlState, setUrlState] = useQueryStates(
		{
			search: parseAsSafeString.withDefault(""),
			offset: parseAsInteger.withDefault(0),
			sort_by: parseAsString.withDefault(""),
			order: parseAsString.withDefault(""),
			selected_vk: parseAsString.withDefault(""),
			// Deep-link straight into the edit sheet (unsafe-team-keys banner /
			// team shared-key repair links). `edit=1` + `selected_vk=<id>` opens the
			// edit sheet instead of the read-only detail sheet and the params are
			// cleared once the sheet closes.
			edit: parseAsString.withDefault(""),
			// Deep-link create prefill (team detail / add_vk guidance). Kept in the
			// URL so the sheet opens with the right owner/scope and the params are
			// cleared once the sheet closes.
			create: parseAsString.withDefault(""),
			owner: parseAsString.withDefault(""),
			user_id: parseAsSafeString.withDefault(""),
			team_id: parseAsSafeString.withDefault(""),
			scope_team_id: parseAsSafeString.withDefault(""),
		},
		{ history: "push" },
	);

	const createPrefill = useMemo<VirtualKeyCreatePrefill | null>(() => {
		if (urlState.create !== "1" && urlState.create !== "true") return null;
		const ownerType =
			urlState.owner === "none" || urlState.owner === "user" || urlState.owner === "team" || urlState.owner === "customer"
				? urlState.owner
				: undefined;
		return {
			ownerType,
			userId: urlState.user_id || undefined,
			teamId: urlState.team_id || undefined,
			scopeTeamId: urlState.scope_team_id || undefined,
		};
	}, [urlState.create, urlState.owner, urlState.user_id, urlState.team_id, urlState.scope_team_id]);

	const clearCreatePrefill = useCallback(() => {
		setUrlState({
			create: null,
			owner: null,
			user_id: null,
			team_id: null,
			scope_team_id: null,
		});
	}, [setUrlState]);

	const editVkId = urlState.edit === "1" || urlState.edit === "true" ? urlState.selected_vk : "";

	const clearEditTarget = useCallback(() => {
		setUrlState({ edit: null, selected_vk: null });
	}, [setUrlState]);

	const debouncedSearch = useDebouncedValue(urlState.search, 300);

	const {
		data: virtualKeysData,
		error: vkError,
		isLoading: vkLoading,
	} = useGetVirtualKeysQuery(
		{
			limit: PAGE_SIZE,
			offset: urlState.offset,
			search: debouncedSearch || undefined,
			sort_by: (urlState.sort_by as "name" | "budget_spent" | "created_at" | "status") || undefined,
			order: (urlState.order as "asc" | "desc") || undefined,
		},
		{
			skip: !hasVirtualKeysAccess,
			pollingInterval: POLLING_INTERVAL,
		},
	);

	const vkTotal = virtualKeysData?.total_count ?? 0;

	// Snap offset back when total shrinks past current page (e.g. delete last item on last page)
	useEffect(() => {
		if (!virtualKeysData || urlState.offset < vkTotal) return;
		setUrlState({
			offset: vkTotal === 0 ? 0 : Math.floor((vkTotal - 1) / PAGE_SIZE) * PAGE_SIZE,
		});
	}, [vkTotal, urlState.offset]);

	const isLoading = vkLoading;

	useEffect(() => {
		if (!vkError) {
			shownErrorsRef.current.clear();
			return;
		}
		const errorKey = `${!!vkError}`;
		if (shownErrorsRef.current.has(errorKey)) return;
		shownErrorsRef.current.add(errorKey);
		toast.error(t("page.failedToLoad", { error: getErrorMessage(vkError) }));
	}, [vkError]);

	if (isLoading) {
		return <FullPageLoader />;
	}

	const handleSearchChange = (value: string) => {
		setUrlState({ search: value || null, offset: 0 });
	};

	const handleOffsetChange = (newOffset: number) => {
		setUrlState({ offset: newOffset });
	};

	const handleSortChange = (newSortBy: string, newOrder: string) => {
		setUrlState({
			sort_by: newSortBy || null,
			order: newOrder || null,
			offset: 0,
		});
	};

	const handleSelectedVkChange = (id: string, options?: { offset?: number }) => {
		const update: Record<string, string | number | null> = {
			selected_vk: id || null,
		};
		if (options?.offset !== undefined) {
			update.offset = options.offset;
		}
		setUrlState(update);
	};

	return (
		<div className="no-padding-parent mx-auto flex h-[calc(100dvh-1rem)] min-h-0 w-full flex-col overflow-hidden p-4">
			<UnsafeTeamKeysBanner />
			<VirtualKeysTable
				virtualKeys={virtualKeysData?.virtual_keys || []}
				totalCount={virtualKeysData?.total_count || 0}
				search={urlState.search}
				debouncedSearch={debouncedSearch}
				onSearchChange={handleSearchChange}
				offset={urlState.offset}
				limit={PAGE_SIZE}
				onOffsetChange={handleOffsetChange}
				sortBy={urlState.sort_by}
				order={urlState.order}
				onSortChange={handleSortChange}
				selectedVkId={urlState.selected_vk}
				onSelectedVkChange={handleSelectedVkChange}
				editVkId={editVkId}
				onEditVkConsumed={clearEditTarget}
				createPrefill={createPrefill}
				onCreatePrefillConsumed={clearCreatePrefill}
			/>
		</div>
	);
}