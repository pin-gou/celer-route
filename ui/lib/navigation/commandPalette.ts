/**
 * Cross-surface hook for the global command palette.
 *
 * The sidebar's "⌘K" affordance lives in a different component than the
 * palette itself, so the two talk over a DOM event instead of sharing state.
 */
export const COMMAND_PALETTE_OPEN_EVENT = "celer-route:command-palette-open";

/** Ask the global command palette to open. */
export const openCommandPalette = () => {
	if (typeof window === "undefined") return;
	window.dispatchEvent(new CustomEvent(COMMAND_PALETTE_OPEN_EVENT));
};