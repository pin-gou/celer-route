import { createFileRoute, redirect } from "@tanstack/react-router";

// `/workspace/config/pricing-config` renders the same ModelSettingsView as
// `/workspace/custom-pricing`. Keep the old link reachable and redirect to the
// canonical entry (Custom Pricing).
export const Route = createFileRoute("/workspace/config/pricing-config")({
	beforeLoad: () => {
		throw redirect({ to: "/workspace/custom-pricing", replace: true });
	},
});