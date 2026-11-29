// Unified async team selector — the single way to pick a team across
// governance surfaces (virtual key ownership, scope, filters).
//
// Mirrors virtualKeySelector.tsx: the wrapper owns the endpoint, the label
// resolver and the debounce; the shared EntitySelector owns the three
// selection modes and the label cache.

import {
	EntitySelector,
	ENTITY_SELECTOR_PAGE_SIZE,
	type EntitySelectorCommonProps,
	type EntityLabelResolverProps,
	type EntitySelectorModeProps,
	type EntitySelectorOption,
	useEntitySelectorSearch,
} from "@/components/entitySelectors/entitySelector";
import { useGetTeamQuery, useGetTeamsQuery } from "@/lib/store";
import type { GetTeamsParams } from "@/lib/types/governance";
import { useEffect, useMemo } from "react";

function TeamLabelResolver({ id, onResolved }: EntityLabelResolverProps) {
	const { data } = useGetTeamQuery(id);
	const team = data?.team;
	useEffect(() => {
		if (team) onResolved({ value: id, label: team.name || id });
	}, [team, id, onResolved]);
	return null;
}

export type TeamSelectorOption = EntitySelectorOption;

/** Server-side filters beyond search/limit, e.g. scoping to a customer. */
export type TeamSelectorFilters = Omit<GetTeamsParams, "limit" | "offset" | "search">;

interface TeamSelectorOwnProps extends EntitySelectorCommonProps {
	/** Page size for each search request. */
	limit?: number;
	/** Extra server-side filters merged into every request. */
	filters?: TeamSelectorFilters;
}

export type TeamSelectorProps = TeamSelectorOwnProps & EntitySelectorModeProps;

export function TeamSelector({ limit = ENTITY_SELECTOR_PAGE_SIZE, filters, ...props }: TeamSelectorProps) {
	const { open, setOpen, setSearch, debouncedSearch, skip, isDebouncing } = useEntitySelectorSearch();

	const { data: teamsData, isFetching, isError } = useGetTeamsQuery({ ...filters, limit, search: debouncedSearch || undefined }, { skip });

	// Memoized because multi mode hands this to react-select as defaultOptions,
	// which re-syncs on identity change. The description carries the id so two
	// teams with the same display name stay distinguishable.
	const options = useMemo(
		() =>
			(teamsData?.teams ?? []).map((team) => ({
				value: team.id,
				label: team.name || team.id,
				description: team.id,
			})),
		[teamsData],
	);

	return (
		<EntitySelector
			{...props}
			LabelResolver={TeamLabelResolver}
			entityLabel="team"
			entityLabelPlural="teams"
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