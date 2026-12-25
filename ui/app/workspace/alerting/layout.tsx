import { Outlet, createFileRoute, useChildMatches } from "@tanstack/react-router";
import AlertingPage from "./page";

// /workspace/alerting is the alert-rules landing. When a child route
// ($ruleId detail or events center) is matched, render the Outlet so the
// child paints itself instead of being shadowed by the rules table.
function RouteComponent() {
	const childMatches = useChildMatches();
	if (childMatches.length === 0) return <AlertingPage />;
	return <Outlet />;
}

export const Route = createFileRoute("/workspace/alerting")({
	component: RouteComponent,
});