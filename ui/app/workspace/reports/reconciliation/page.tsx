import { ReportErrorBoundary } from "@/components/reports/reportErrorBoundary";
import ReconciliationListView from "./views/reconciliationListView";

export default function ReconciliationListPage() {
	return (
		<ReportErrorBoundary testId="reconciliation-error-boundary">
			<ReconciliationListView />
		</ReportErrorBoundary>
	);
}