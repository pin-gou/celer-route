import { Badge } from "@/components/ui/badge";
import { useTranslation } from "react-i18next";

function variantFor(status: string): "default" | "secondary" | "success" | "warning" | "destructive" | "outline" {
	switch (status) {
		case "sent":
			return "success";
		case "queued":
			return "warning";
		case "failed":
			return "destructive";
		case "disabled":
		case "not_configured":
		case "not_sent":
			return "outline";
		default:
			return "secondary";
	}
}

function labelKeyFor(status: string): string {
	switch (status) {
		case "sent":
			return "emailDelivery.status_sent";
		case "queued":
			return "emailDelivery.status_queued";
		case "failed":
			return "emailDelivery.status_failed";
		case "disabled":
			return "emailDelivery.status_disabled";
		case "not_configured":
			return "emailDelivery.status_not_configured";
		case "not_sent":
			return "emailDelivery.status_not_sent";
		default:
			return "emailDelivery.status_unknown";
	}
}

function hintKeyFor(status: string): string {
	switch (status) {
		case "sent":
			return "emailDelivery.hint_sent";
		case "queued":
			return "emailDelivery.hint_queued";
		case "failed":
			return "emailDelivery.hint_failed";
		case "disabled":
			return "emailDelivery.hint_disabled";
		default:
			return "emailDelivery.hint_copy_fallback";
	}
}

export function emailDeliveryLabel(status: string | undefined | null, t: (key: string) => string): string {
	if (!status) return "—";
	return t(labelKeyFor(status));
}

export default function EmailDeliveryStatusView({
	status,
	lastError,
	testID,
	showHint = true,
}: {
	status?: string | null;
	lastError?: string | null;
	testID?: string;
	showHint?: boolean;
}) {
	const { t } = useTranslation("governance-ui");
	if (!status) return null;
	const resolved = status;
	return (
		<div className="space-y-1" data-testid={testID}>
			<div className="flex flex-wrap items-center gap-1.5">
				<Badge variant={variantFor(resolved)} data-testid={testID ? `${testID}-badge` : undefined}>
					{t(labelKeyFor(resolved))}
				</Badge>
				{resolved === "failed" && lastError ? (
					<span className="text-destructive text-xs break-words" data-testid={testID ? `${testID}-error` : undefined}>
						{lastError}
					</span>
				) : null}
			</div>
			{showHint ? (
				<p className="text-muted-foreground text-xs" data-testid={testID ? `${testID}-hint` : undefined}>
					{t(hintKeyFor(resolved))}
				</p>
			) : null}
		</div>
	);
}