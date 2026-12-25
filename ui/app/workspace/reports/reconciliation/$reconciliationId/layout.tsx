import { createFileRoute } from "@tanstack/react-router";
import ReconciliationDetailPage from "./page";

export const Route = createFileRoute("/workspace/reports/reconciliation/$reconciliationId")({
	component: ReconciliationDetailPage,
});