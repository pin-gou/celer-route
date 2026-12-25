import { ReportErrorBoundary } from "@/components/reports/reportErrorBoundary";
import CostView from "./views/costView";

export default function CostPage() {
	return (
		<ReportErrorBoundary testId="cost-report-error-boundary">
			<CostView />
		</ReportErrorBoundary>
	);
}