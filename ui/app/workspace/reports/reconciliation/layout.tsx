import { Outlet, createFileRoute, useChildMatches } from "@tanstack/react-router";
import ReconciliationListPage from "./page";

// /workspace/reports/reconciliation is the index list; child routes such
// as /$reconciliationId render through the Outlet. Mirrors the
// budget-forecast / team detail layout pattern.
function RouteComponent() {
	const childMatches = useChildMatches();
	if (childMatches.length === 0) return <ReconciliationListPage />;
	return <Outlet />;
}

export const Route = createFileRoute("/workspace/reports/reconciliation")({
	component: RouteComponent,
});