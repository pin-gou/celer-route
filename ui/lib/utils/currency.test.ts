import { describe, expect, it } from "vitest";
import { USD_DETAIL_DIGITS, USD_SUMMARY_DIGITS, formatUSD, formatUSDDetail, formatUSDRate, formatUSDSummary } from "./currency";

describe("currency formatting (USD)", () => {
	it("uses 2 digits for summary amounts and 4 digits for detail/rate amounts", () => {
		expect(USD_SUMMARY_DIGITS).toBe(2);
		expect(USD_DETAIL_DIGITS).toBe(4);
		expect(formatUSDSummary(12.3)).toBe("$12.30");
		expect(formatUSDDetail(12.3)).toBe("$12.3000");
		expect(formatUSDRate(0.123456)).toBe("$0.1235");
	});

	it("formats negatives with a leading minus sign", () => {
		expect(formatUSDSummary(-8.5)).toBe("-$8.50");
		expect(formatUSDDetail(-0.0001)).toBe("-$0.0001");
	});

	it("returns an em dash for missing or non-finite values", () => {
		expect(formatUSD(undefined)).toBe("—");
		expect(formatUSD(null)).toBe("—");
		expect(formatUSD(Number.NaN)).toBe("—");
		expect(formatUSD(Number.POSITIVE_INFINITY)).toBe("—");
	});

	it("honors an explicit digit override", () => {
		expect(formatUSD(1, 0)).toBe("$1");
		expect(formatUSD(1.5, 3)).toBe("$1.500");
	});
});