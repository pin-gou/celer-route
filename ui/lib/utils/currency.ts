// Shared USD money formatting for reports, member usage and the price book.
//
// Backend cost numbers are USD-only (decision D11-A), so the UI must not
// pretend FX conversion is in play. Precision follows the ledger role:
//   - summary / billed totals → 2 decimals (USD_SUMMARY_DIGITS)
//   - unit prices / reconciliation detail → 4 decimals (USD_DETAIL_DIGITS)
export const USD_SUMMARY_DIGITS = 2;
export const USD_DETAIL_DIGITS = 4;

export function formatUSD(value: number | null | undefined, fractionDigits = USD_SUMMARY_DIGITS): string {
	if (value === null || value === undefined || !Number.isFinite(value)) return "—";
	const sign = value < 0 ? "-" : "";
	return `${sign}$${Math.abs(value).toFixed(fractionDigits)}`;
}

export function formatUSDSummary(value: number | null | undefined): string {
	return formatUSD(value, USD_SUMMARY_DIGITS);
}

export function formatUSDDetail(value: number | null | undefined): string {
	return formatUSD(value, USD_DETAIL_DIGITS);
}

export function formatUSDRate(value: number | null | undefined): string {
	return formatUSD(value, USD_DETAIL_DIGITS);
}