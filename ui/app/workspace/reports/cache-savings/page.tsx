import { ReportErrorBoundary } from "@/components/reports/reportErrorBoundary";
import CacheSavingsView from "./views/cacheSavingsView";

export default function CacheSavingsPage() {
	return (
		<ReportErrorBoundary testId="cache-savings-error-boundary">
			<CacheSavingsView />
		</ReportErrorBoundary>
	);
}