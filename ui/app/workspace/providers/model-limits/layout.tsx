import { createFileRoute, redirect } from "@tanstack/react-router";

// Same ModelLimitsView as `/workspace/model-limits`; canonical entry lives
// under Setup & Routing → Model Limits.
export const Route = createFileRoute("/workspace/providers/model-limits")({
	beforeLoad: () => {
		throw redirect({ to: "/workspace/model-limits", replace: true });
	},
});