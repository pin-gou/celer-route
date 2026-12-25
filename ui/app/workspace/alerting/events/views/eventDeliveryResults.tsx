import { Badge } from "@/components/ui/badge";
import type { AlertEvent } from "@/lib/store/apis/alertingApi";
import { deliveryResultLabel, deliveryResultVariant } from "../../views/alertFormat";
import type { AlertTranslate } from "../../views/alertMessages";

// Renders the real webhook_deliveries summary attached to an alert event.
// When no delivery history exists yet, falls back to the configured channels
// plus the queued/pending delivery_status so the UI never pretends a queued
// notification was actually delivered.
export function EventDeliveryResults({
	event,
	endpointNames,
	t,
	testIdPrefix = "alert-events",
}: {
	event: AlertEvent;
	endpointNames?: Record<string, string>;
	t: AlertTranslate;
	testIdPrefix?: string;
}) {
	const results = event.delivery_results ?? [];
	if (results.length === 0) {
		const channels = event.channels ?? [];
		if (channels.length === 0) {
			return <span className="text-muted-foreground">—</span>;
		}
		return (
			<div className="space-y-1" data-testid={`${testIdPrefix}-delivery-results-${event.id}`}>
				{channels.map((channel, index) => (
					<div key={`${channel.webhook_id ?? index}-${index}`} className="text-muted-foreground">
						{(channel.name || endpointNames?.[channel.webhook_id ?? ""] || channel.webhook_id) ?? "—"} ·{" "}
						{t(`delivery_${event.delivery_status}`)}
					</div>
				))}
			</div>
		);
	}
	return (
		<div className="space-y-1" data-testid={`${testIdPrefix}-delivery-results-${event.id}`}>
			{results.map((result, index) => (
				<div key={`${result.webhook_id ?? index}-${index}`} className="flex flex-col gap-0.5">
					<div className="flex flex-wrap items-center gap-1">
						<span>{result.endpoint_name || endpointNames?.[result.webhook_id] || result.webhook_id}</span>
						<Badge variant={deliveryResultVariant(result.status)} className="px-1.5 py-0">
							{deliveryResultLabel(result.status, t)}
						</Badge>
						{result.attempts > 1 && <span className="text-muted-foreground">×{result.attempts}</span>}
						{result.status_code !== undefined && result.status_code > 0 && (
							<span className="text-muted-foreground">HTTP {result.status_code}</span>
						)}
					</div>
					{result.error && <span className="text-destructive break-words">{result.error}</span>}
				</div>
			))}
		</div>
	);
}