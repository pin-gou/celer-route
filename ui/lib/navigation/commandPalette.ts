/**
 * Cross-surface hook for the global command palette.
 *
 * The sidebar's shortcut affordance lives in a different component than the
 * palette itself, so the two talk over a DOM event instead of sharing state.
 */
export const COMMAND_PALETTE_OPEN_EVENT = "celer-route:command-palette-open";

/** Ask the global command palette to open. */
export const openCommandPalette = () => {
	if (typeof window === "undefined") return;
	window.dispatchEvent(new CustomEvent(COMMAND_PALETTE_OPEN_EVENT));
};

export interface CommandPaletteShortcut {
	/** Primary modifier glyph/label shown in keycaps. */
	modifier: "⌘" | "Ctrl";
	key: "K";
	/** Combined accessible/visual label: "⌘K" on macOS, "Ctrl K" elsewhere. */
	label: string;
	isMac: boolean;
}

interface NavigatorLike {
	platform?: string;
	userAgent?: string;
	userAgentData?: { platform?: string };
}

/**
 * Detect the platform-appropriate palette shortcut label.
 * macOS/iOS gets ⌘K; Windows/Linux (and any unknown/SSR environment) gets the
 * safe Ctrl K default. Accepts an explicit navigator-like object for tests.
 */
export function detectCommandPaletteShortcut(nav?: NavigatorLike | null): CommandPaletteShortcut {
	let source: NavigatorLike | null = nav ?? null;
	if (!source && typeof navigator !== "undefined") {
		const maybeNavigator = navigator as Navigator & { userAgentData?: { platform?: string } };
		source = {
			platform: maybeNavigator.platform,
			userAgent: maybeNavigator.userAgent,
			userAgentData: maybeNavigator.userAgentData,
		};
	}
	const platform = `${source?.userAgentData?.platform ?? ""} ${source?.platform ?? ""} ${source?.userAgent ?? ""}`;
	const isMac = /(macintosh|macintel|macos|mac os|\bmac\b|iphone|ipad|ipod)/i.test(platform);
	return isMac ? { modifier: "⌘", key: "K", label: "⌘K", isMac: true } : { modifier: "Ctrl", key: "K", label: "Ctrl K", isMac: false };
}