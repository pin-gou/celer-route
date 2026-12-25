// Unified async webhook endpoint selector — the single way to pick a webhook
// destination for alert rule channels. Alert channels only support the
// existing signed webhook endpoint protocol (no free-form URL input).
//
// Lists enabled endpoints by default; the label resolver still resolves an
// already-selected id (including a disabled endpoint on an old rule) so the
// sheet can surface a disabled hint instead of a raw UUID.

import {
	EntitySelector,
	ENTITY_SELECTOR_PAGE_SIZE,
	type EntitySelectorCommonProps,
	type EntityLabelResolverProps,
	type EntitySelectorModeProps,
	type EntitySelectorOption,
	useEntitySelectorSearch,
} from "@/components/entitySelectors/entitySelector";
import { useGetWebhookEndpointQuery, useGetWebhookEndpointsQuery } from "@/lib/store";
import type { GetWebhookEndpointsParams } from "@/lib/types/webhooks";
import { useEffect, useMemo } from "react";

function WebhookEndpointLabelResolver({ id, onResolved }: EntityLabelResolverProps) {
	const { data } = useGetWebhookEndpointQuery(id);
	useEffect(() => {
		if (data) onResolved({ value: id, label: data.name || id });
	}, [data, id, onResolved]);
	return null;
}

export type WebhookEndpointSelectorOption = EntitySelectorOption;

/** Server-side filters beyond search/limit. */
export type WebhookEndpointSelectorFilters = Omit<GetWebhookEndpointsParams, "limit" | "offset" | "search">;

interface WebhookEndpointSelectorOwnProps extends EntitySelectorCommonProps {
	limit?: number;
	filters?: WebhookEndpointSelectorFilters;
}

export type WebhookEndpointSelectorProps = WebhookEndpointSelectorOwnProps & EntitySelectorModeProps;

export function WebhookEndpointSelector({ limit = ENTITY_SELECTOR_PAGE_SIZE, filters, ...props }: WebhookEndpointSelectorProps) {
	const { open, setOpen, setSearch, debouncedSearch, skip, isDebouncing } = useEntitySelectorSearch();

	// Enabled only by default — disabled endpoints cannot receive deliveries.
	const { data, isFetching, isError } = useGetWebhookEndpointsQuery(
		{ disabled: false, ...filters, limit, search: debouncedSearch || undefined },
		{ skip },
	);

	const options = useMemo(
		() =>
			(data?.endpoints ?? []).map((endpoint) => ({
				value: endpoint.id,
				label: endpoint.name || endpoint.id,
				description: endpoint.url,
			})),
		[data],
	);

	return (
		<EntitySelector
			{...props}
			LabelResolver={WebhookEndpointLabelResolver}
			entityLabel="webhook endpoint"
			entityLabelPlural="webhook endpoints"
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