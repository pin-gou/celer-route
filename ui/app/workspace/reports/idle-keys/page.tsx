import { ReportErrorBoundary } from "@/components/reports/reportErrorBoundary";
import IdleKeysView from "./views/idleKeysView";

export default function IdleKeysPage() {
	return (
		<ReportErrorBoundary testId="idle-keys-error-boundary">
			<IdleKeysView />
		</ReportErrorBoundary>
	);
}