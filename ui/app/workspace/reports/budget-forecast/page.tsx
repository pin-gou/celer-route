import { ReportErrorBoundary } from "@/components/reports/reportErrorBoundary";
import BudgetForecastView from "./views/budgetForecastView";

export default function BudgetForecastPage() {
	return (
		<ReportErrorBoundary testId="budget-forecast-error-boundary">
			<BudgetForecastView />
		</ReportErrorBoundary>
	);
}