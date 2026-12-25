// Unified async customer selector — the single way to pick a customer across
// governance surfaces (alert rule scope, ownership).
//
// Mirrors teamSelector.tsx: the wrapper owns the endpoint, the label resolver
// and the debounce; the shared EntitySelector owns the selection mode and the
// label cache.

import {
	EntitySelector,
	ENTITY_SELECTOR_PAGE_SIZE,
	type EntitySelectorCommonProps,
	type EntityLabelResolverProps,
	type EntitySelectorModeProps,
	type EntitySelectorOption,
	useEntitySelectorSearch,
} from "@/components/entitySelectors/entitySelector";
import { useGetCustomerQuery, useGetCustomersQuery } from "@/lib/store";
import type { GetCustomersParams } from "@/lib/types/governance";
import { useEffect, useMemo } from "react";

function CustomerLabelResolver({ id, onResolved }: EntityLabelResolverProps) {
	const { data } = useGetCustomerQuery(id);
	const customer = data?.customer;
	useEffect(() => {
		if (customer) onResolved({ value: id, label: customer.name || id });
	}, [customer, id, onResolved]);
	return null;
}

export type CustomerSelectorOption = EntitySelectorOption;

/** Server-side filters beyond search/limit. */
export type CustomerSelectorFilters = Omit<GetCustomersParams, "limit" | "offset" | "search">;

interface CustomerSelectorOwnProps extends EntitySelectorCommonProps {
	/** Page size for each search request. */
	limit?: number;
	/** Extra server-side filters merged into every request. */
	filters?: CustomerSelectorFilters;
}

export type CustomerSelectorProps = CustomerSelectorOwnProps & EntitySelectorModeProps;

export function CustomerSelector({ limit = ENTITY_SELECTOR_PAGE_SIZE, filters, ...props }: CustomerSelectorProps) {
	const { open, setOpen, setSearch, debouncedSearch, skip, isDebouncing } = useEntitySelectorSearch();

	const {
		data: customersData,
		isFetching,
		isError,
	} = useGetCustomersQuery({ ...filters, limit, search: debouncedSearch || undefined }, { skip });

	// Memoized because multi mode hands this to react-select as defaultOptions,
	// which re-syncs on identity change. Description carries the id so duplicate
	// names stay distinguishable.
	const options = useMemo(
		() =>
			(customersData?.customers ?? []).map((customer) => ({
				value: customer.id,
				label: customer.name || customer.id,
				description: customer.id,
			})),
		[customersData],
	);

	return (
		<EntitySelector
			{...props}
			LabelResolver={CustomerLabelResolver}
			entityLabel="customer"
			entityLabelPlural="customers"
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