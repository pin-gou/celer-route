import { createFileRoute, redirect } from "@tanstack/react-router";

// Same ObservabilityConnectorsView as `/workspace/observability`; canonical
// entry lives under Observability & Alerting → Connectors.
export const Route = createFileRoute("/workspace/logs/connectors")({
	beforeLoad: () => {
		throw redirect({ to: "/workspace/observability", replace: true });
	},
});