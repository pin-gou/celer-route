export function formatReconciliationAmount(value: number | null | undefined, currency = "USD"): string {
	if (value === null || value === undefined || Number.isNaN(value)) return "—";
	const code = currency || "USD";
	try {
		return new Intl.NumberFormat("en-US", {
			style: "currency",
			currency: code,
			maximumFractionDigits: 4,
		}).format(value);
	} catch {
		return `${value.toFixed(4)} ${code}`;
	}
}

const utcDateFormatter = new Intl.DateTimeFormat("en-US", {
	year: "numeric",
	month: "short",
	day: "2-digit",
	hour: "2-digit",
	minute: "2-digit",
	timeZone: "UTC",
	timeZoneName: "short",
});

export function formatUtcDateTime(value: string | null | undefined): string {
	if (!value) return "—";
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return value;
	return utcDateFormatter.format(date);
}

export function formatDeltaPercent(value: number | null | undefined): string {
	if (value === null || value === undefined || Number.isNaN(value)) return "—";
	const sign = value > 0 ? "+" : "";
	return `${sign}${value.toFixed(2)}%`;
}

export function formatPerToken(value: number | null | undefined): string {
	if (value === null || value === undefined || Number.isNaN(value)) return "—";
	if (value === 0) return "0";
	return value.toPrecision(6);
}

export function formatInteger(value: number | null | undefined): string {
	if (value === null || value === undefined || Number.isNaN(value)) return "—";
	return new Intl.NumberFormat("en-US").format(value);
}