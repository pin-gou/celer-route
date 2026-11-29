import { COOLDOWN_WINDOW_OPTIONS, DEFAULT_COOLDOWN_WINDOW, type CooldownWindowKey } from "@/components/providerCooldown/cooldownWindow";
import { parseAsStringLiteral, useQueryState } from "nuqs";
import { useCallback } from "react";

/**
 * The observation window shared by the 容量闸门 and 冷却策略 tabs.
 *
 * The window used to be a `useState` inside the tab, so it reset on every tab
 * switch and could never be shared by two tabs. It is now URL state
 * (`?tab=cooldown&window=24h`), which makes it:
 *   - stable across tab switches and reloads,
 *   - linkable (a screenshot/support link keeps its window),
 *   - one value for both tabs: switching tabs while comparing "last 1 hour"
 *     errors against "last 1 hour" budgets no longer silently changes the
 *     window.
 *
 * The parameter is named `window` next to `tab`. NOTE for implementers: inside
 * these components `window` is a prop/variable name, so never reach for the
 * global `window` without writing `globalThis.window`.
 */
const WINDOW_PARSER = parseAsStringLiteral(COOLDOWN_WINDOW_OPTIONS.map((option) => option.key)).withDefault(DEFAULT_COOLDOWN_WINDOW);

export function useCooldownWindow(): [CooldownWindowKey, (key: CooldownWindowKey) => void] {
	const [windowKey, setWindowKey] = useQueryState("window", WINDOW_PARSER);
	const setWindow = useCallback(
		(key: CooldownWindowKey) => {
			void setWindowKey(key);
		},
		[setWindowKey],
	);
	return [windowKey, setWindow];
}