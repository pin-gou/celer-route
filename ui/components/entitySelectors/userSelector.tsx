// Unified async user selector — the single way to pick a member account
// across governance surfaces (virtual key ownership).
//
// Mirrors virtualKeySelector.tsx: the wrapper owns the endpoint, the label
// resolver and the debounce; the shared EntitySelector owns the three
// selection modes and the label cache.
//
// Note: this is the OSS entity selector. It is unrelated to
// lib/registries/userPicker.tsx, which is the enterprise-only runtime
// registry used to swap a picker into enterprise surfaces.

import {
	EntitySelector,
	ENTITY_SELECTOR_PAGE_SIZE,
	type EntitySelectorCommonProps,
	type EntityLabelResolverProps,
	type EntitySelectorModeProps,
	type EntitySelectorOption,
	useEntitySelectorSearch,
} from "@/components/entitySelectors/entitySelector";
import { useGetUserQuery, useListUsersQuery } from "@/lib/store";
import type { AdminListUsersParams } from "@/lib/store/apis/usersApi";
import { useEffect, useMemo } from "react";

function UserLabelResolver({ id, onResolved }: EntityLabelResolverProps) {
	const { data } = useGetUserQuery(id);
	const user = data?.user;
	useEffect(() => {
		if (user) onResolved({ value: id, label: user.display_name || user.email || id });
	}, [user, id, onResolved]);
	return null;
}

export type UserSelectorOption = EntitySelectorOption;

/** Server-side filters beyond search/limit, e.g. narrowing to a role. */
export type UserSelectorFilters = Omit<AdminListUsersParams, "limit" | "offset" | "search">;

interface UserSelectorOwnProps extends EntitySelectorCommonProps {
	/** Page size for each search request. */
	limit?: number;
	/** Extra server-side filters merged into every request. */
	filters?: UserSelectorFilters;
}

export type UserSelectorProps = UserSelectorOwnProps & EntitySelectorModeProps;

export function UserSelector({ limit = ENTITY_SELECTOR_PAGE_SIZE, filters, ...props }: UserSelectorProps) {
	const { open, setOpen, setSearch, debouncedSearch, skip, isDebouncing } = useEntitySelectorSearch();

	// Disabled users cannot own a virtual key, so the default scope is
	// "active". Callers may override through `filters` if a surface ever needs
	// a different slice.
	const {
		data: usersData,
		isFetching,
		isError,
	} = useListUsersQuery({ status: "active", ...filters, limit, search: debouncedSearch || undefined }, { skip });

	// Memoized because multi mode hands this to react-select as defaultOptions,
	// which re-syncs on identity change. Filtering client-side as well keeps the
	// guarantee even when a caller overrides `status`.
	const options = useMemo(
		() =>
			(usersData?.users ?? [])
				.filter((user) => user.status === "active")
				.map((user) => ({
					value: user.id,
					label: user.display_name || user.email || user.id,
					description: user.email,
				})),
		[usersData],
	);

	return (
		<EntitySelector
			{...props}
			LabelResolver={UserLabelResolver}
			entityLabel="user"
			entityLabelPlural="users"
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