import { Outlet, createFileRoute, useChildMatches } from "@tanstack/react-router";
import AlertEventsPage from "./page";

// /workspace/alerting/events is the event center index. When a child route
// ($eventId detail) is matched, render the Outlet so the detail paints itself.
function RouteComponent() {
	const childMatches = useChildMatches();
	if (childMatches.length === 0) return <AlertEventsPage />;
	return <Outlet />;
}

export const Route = createFileRoute("/workspace/alerting/events")({
	component: RouteComponent,
});