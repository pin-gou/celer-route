import { ReportErrorBoundary } from "@/components/reports/reportErrorBoundary";
import StandardPricesTable from "./views/standardPricesTable";

export default function StandardPricesPage() {
	return (
		<ReportErrorBoundary testId="standard-prices-error-boundary">
			<StandardPricesTable />
		</ReportErrorBoundary>
	);
}