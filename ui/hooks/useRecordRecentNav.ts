import { useEffect, useMemo } from "react";
import { useNavItems } from "@/hooks/useNavItems";
import { useNavLocalPrefs } from "@/hooks/useNavLocalPrefs";
import { findRecentNavTarget } from "@/lib/navigation/localNavPrefs";

/**
 * Records the current route as a "recently visited" navigation page whenever
 * it maps exactly to a registered, accessible nav item. Detail/allowlisted
 * pages, auth routes and unknown paths resolve to null and are ignored.
 * Only `{ id, path }` is persisted (canonical path, never query/hash).
 */
export function useRecordRecentNav(pathname: string) {
	const { accessibleSections, personalItems = [] } = useNavItems();
	const { recordRecent } = useNavLocalPrefs();

	const target = useMemo(() => {
		const items = [...accessibleSections.flatMap((section) => section.items), ...personalItems];
		return findRecentNavTarget(items, pathname);
	}, [accessibleSections, personalItems, pathname]);

	const targetId = target?.id;
	const targetPath = target?.path;

	useEffect(() => {
		if (!targetId || !targetPath) return;
		recordRecent({ id: targetId, path: targetPath, visitedAt: Date.now() });
	}, [targetId, targetPath, recordRecent]);
}