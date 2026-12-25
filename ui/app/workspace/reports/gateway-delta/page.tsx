import { ReportErrorBoundary } from "@/components/reports/reportErrorBoundary";
import GatewayDeltaView from "./views/gatewayDeltaView";

export default function GatewayDeltaPage() {
	return (
		<ReportErrorBoundary testId="gateway-delta-error-boundary">
			<GatewayDeltaView />
		</ReportErrorBoundary>
	);
}