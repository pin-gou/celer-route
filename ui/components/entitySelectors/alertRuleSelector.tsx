// Unified alert-rule selector — the single way to pick an alert rule when
// filtering the event center. Uses server-side search so the picker stays
// usable once there are more rules than a single page.

import {
	EntitySelector,
	ENTITY_SELECTOR_PAGE_SIZE,
	type EntitySelectorCommonProps,
	type EntityLabelResolverProps,
	type EntitySelectorModeProps,
	type EntitySelectorOption,
	useEntitySelectorSearch,
} from "@/components/entitySelectors/entitySelector";
import { useGetAlertRuleQuery, useListAlertRulesQuery } from "@/lib/store";
import { useEffect, useMemo } from "react";

function AlertRuleLabelResolver({ id, onResolved }: EntityLabelResolverProps) {
	const { data } = useGetAlertRuleQuery(id);
	const rule = data?.rule;
	useEffect(() => {
		if (rule) onResolved({ value: id, label: rule.name || id });
	}, [rule, id, onResolved]);
	return null;
}

export type AlertRuleSelectorOption = EntitySelectorOption;

interface AlertRuleSelectorOwnProps extends EntitySelectorCommonProps {
	limit?: number;
}

export type AlertRuleSelectorProps = AlertRuleSelectorOwnProps & EntitySelectorModeProps;

export function AlertRuleSelector({ limit = ENTITY_SELECTOR_PAGE_SIZE, ...props }: AlertRuleSelectorProps) {
	const { open, setOpen, setSearch, debouncedSearch, skip, isDebouncing } = useEntitySelectorSearch();

	const { data, isFetching, isError } = useListAlertRulesQuery({ limit, search: debouncedSearch || undefined }, { skip });

	const options = useMemo(
		() =>
			(data?.rules ?? []).map((rule) => ({
				value: rule.id,
				label: rule.name || rule.id,
				description: rule.scope_name || rule.scope_id || rule.scope_type,
			})),
		[data],
	);

	return (
		<EntitySelector
			{...props}
			LabelResolver={AlertRuleLabelResolver}
			entityLabel="alert rule"
			entityLabelPlural="alert rules"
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