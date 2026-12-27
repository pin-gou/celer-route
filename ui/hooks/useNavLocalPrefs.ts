import { useCallback, useEffect, useRef, useState } from "react";
import {
	emitNavPrefs,
	getNavPrefsStorage,
	isPinnedNavId,
	loadNavLocalPrefs,
	NAV_PREFS_STORAGE_KEY,
	recordRecentNavEntry,
	saveNavLocalPrefs,
	subscribeNavPrefs,
	togglePinnedNavId,
	type NavLocalPrefs,
} from "@/lib/navigation/localNavPrefs";

/**
 * React binding for the local-only navigation preferences store.
 *
 * Multiple mounted surfaces (sidebar + command palette) share the same
 * in-page emitter so pin/unpin and recent visits sync immediately, and a
 * `storage` listener keeps tabs in sync best-effort. Unavailable/corrupt
 * storage still renders an empty, usable preference state.
 */
export function useNavLocalPrefs() {
	const [prefs, setPrefs] = useState<NavLocalPrefs>(() => loadNavLocalPrefs());
	const prefsRef = useRef(prefs);
	prefsRef.current = prefs;

	const applyPrefs = useCallback((next: NavLocalPrefs) => {
		prefsRef.current = next;
		setPrefs(next);
	}, []);

	useEffect(() => {
		const unsubscribe = subscribeNavPrefs((next) => {
			prefsRef.current = next;
			setPrefs(next);
		});
		return unsubscribe;
	}, []);

	useEffect(() => {
		if (typeof window === "undefined") return;
		const onStorage = (event: StorageEvent) => {
			if (event.key !== null && event.key !== NAV_PREFS_STORAGE_KEY) return;
			applyPrefs(loadNavLocalPrefs(getNavPrefsStorage()));
		};
		window.addEventListener("storage", onStorage);
		return () => window.removeEventListener("storage", onStorage);
	}, [applyPrefs]);

	const commit = useCallback(
		(next: NavLocalPrefs) => {
			const storage = getNavPrefsStorage();
			saveNavLocalPrefs(next, storage);
			applyPrefs(next);
			emitNavPrefs(next);
		},
		[applyPrefs],
	);

	const togglePinned = useCallback(
		(id: string) => {
			commit(togglePinnedNavId(prefsRef.current, id));
		},
		[commit],
	);

	const recordRecent = useCallback(
		(input: { id: string; path: string; visitedAt?: number }) => {
			commit(recordRecentNavEntry(prefsRef.current, input));
		},
		[commit],
	);

	const isPinned = useCallback((id: string) => isPinnedNavId(prefs, id), [prefs]);

	return {
		prefs,
		pinnedIds: prefs.pinned,
		recent: prefs.recent,
		isPinned,
		togglePinned,
		recordRecent,
	};
}