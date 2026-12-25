// Unified model-config selector — used by alert rules bound to the "model"
// scope (scope_id = governance_model_configs.id per Phase 7 convention).

import {
	EntitySelector,
	ENTITY_SELECTOR_PAGE_SIZE,
	type EntitySelectorCommonProps,
	type EntityLabelResolverProps,
	type EntitySelectorModeProps,
	type EntitySelectorOption,
	useEntitySelectorSearch,
} from "@/components/entitySelectors/entitySelector";
import { useGetModelConfigQuery, useGetModelConfigsQuery } from "@/lib/store";
import type { GetModelConfigsParams } from "@/lib/types/governance";
import { useEffect, useMemo } from "react";

function ModelConfigLabelResolver({ id, onResolved }: EntityLabelResolverProps) {
	const { data } = useGetModelConfigQuery(id);
	const config = data?.model_config;
	useEffect(() => {
		if (config) onResolved({ value: id, label: config.model_name || id });
	}, [config, id, onResolved]);
	return null;
}

export type ModelConfigSelectorOption = EntitySelectorOption;
export type ModelConfigSelectorFilters = Omit<GetModelConfigsParams, "limit" | "offset" | "search">;

interface ModelConfigSelectorOwnProps extends EntitySelectorCommonProps {
	limit?: number;
	filters?: ModelConfigSelectorFilters;
}

export type ModelConfigSelectorProps = ModelConfigSelectorOwnProps & EntitySelectorModeProps;

export function ModelConfigSelector({ limit = ENTITY_SELECTOR_PAGE_SIZE, filters, ...props }: ModelConfigSelectorProps) {
	const { open, setOpen, setSearch, debouncedSearch, skip, isDebouncing } = useEntitySelectorSearch();

	const { data, isFetching, isError } = useGetModelConfigsQuery({ ...filters, limit, search: debouncedSearch || undefined }, { skip });

	const options = useMemo(
		() =>
			(data?.model_configs ?? []).map((config) => ({
				value: config.id,
				label: config.model_name || config.id,
				description: [config.provider, config.scope].filter(Boolean).join(" · "),
			})),
		[data],
	);

	return (
		<EntitySelector
			{...props}
			LabelResolver={ModelConfigLabelResolver}
			entityLabel="model config"
			entityLabelPlural="model configs"
			options={options}
			isFetching={isFetching}
			isError={isError}
			open={open}
			onOpenChange={setOpen}
			onSearchChange={setSearch}
			isSearching={isDebouncing || (isFetching && !!debouncedSearch)}
			debouncedSearch={debouncedSearch}
		/>
	);
}