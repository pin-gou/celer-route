import { createFileRoute, redirect } from "@tanstack/react-router";

// Same RoutingRulesView as `/workspace/routing-rules`; canonical entry lives
// under Setup & Routing → Routing Rules.
export const Route = createFileRoute("/workspace/providers/routing-rules")({
	beforeLoad: () => {
		throw redirect({ to: "/workspace/routing-rules", replace: true });
	},
});