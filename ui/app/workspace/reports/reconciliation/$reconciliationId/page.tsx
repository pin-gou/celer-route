import { ReportErrorBoundary } from "@/components/reports/reportErrorBoundary";
import ReconciliationDetailView from "./views/reconciliationDetailView";

export default function ReconciliationDetailPage() {
	return (
		<ReportErrorBoundary testId="reconciliation-detail-error-boundary">
			<ReconciliationDetailView />
		</ReportErrorBoundary>
	);
}