// Member-side team selector — mirrors teamSelector.tsx but reads
// GET /api/member/teams, which exposes only the teams the signed-in member
// may still apply to join (id + name). Used by the join_team request sheet
// so members never have to paste a team UUID by hand.

import {
	EntitySelector,
	ENTITY_SELECTOR_PAGE_SIZE,
	type EntitySelectorCommonProps,
	type EntityLabelResolverProps,
	type EntitySelectorModeProps,
	type EntitySelectorOption,
	useEntitySelectorSearch,
} from "@/components/entitySelectors/entitySelector";
import { useMemberJoinableTeamsQuery } from "@/lib/store";
import { useEffect, useMemo } from "react";

function MemberTeamLabelResolver({ id, onResolved }: EntityLabelResolverProps) {
	const { data } = useMemberJoinableTeamsQuery();
	const team = data?.teams.find((entry) => entry.id === id);
	useEffect(() => {
		if (team) onResolved({ value: id, label: team.name || id });
	}, [team, id, onResolved]);
	return null;
}

export type MemberTeamSelectorOption = EntitySelectorOption;

interface MemberTeamSelectorOwnProps extends EntitySelectorCommonProps {
	/** Page size cap applied to the returned options. */
	limit?: number;
}

export type MemberTeamSelectorProps = MemberTeamSelectorOwnProps & EntitySelectorModeProps;

export function MemberTeamSelector({ limit = ENTITY_SELECTOR_PAGE_SIZE, ...props }: MemberTeamSelectorProps) {
	const { open, setOpen, setSearch, debouncedSearch, skip, isDebouncing } = useEntitySelectorSearch();

	const { data: teamsData, isFetching, isError } = useMemberJoinableTeamsQuery(undefined, { skip });

	// Memoized because multi mode hands this to react-select as defaultOptions,
	// which re-syncs on identity change. The member endpoint returns the full
	// joinable list (no server-side search param), so the settled search is
	// applied to that response here.
	const options = useMemo(() => {
		const query = debouncedSearch.trim().toLowerCase();
		const teams = teamsData?.teams ?? [];
		const filtered = query
			? teams.filter((team) => team.name.toLowerCase().includes(query) || team.id.toLowerCase().includes(query))
			: teams;
		return filtered.slice(0, limit).map((team) => ({
			value: team.id,
			label: team.name || team.id,
		}));
	}, [teamsData, debouncedSearch, limit]);

	return (
		<EntitySelector
			{...props}
			LabelResolver={MemberTeamLabelResolver}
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