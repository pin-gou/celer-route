// Unit coverage for the backend note/error localizers used by the reports and
// reconciliation pages. Keys are returned verbatim because the test translate
// function has no locale resources.
import { describe, expect, it } from "vitest";
import {
	localizeCacheSavingsNote,
	localizeCostNote,
	localizeGatewayDeltaError,
	localizeGatewayDeltaNote,
	localizeReconciliationBatchNote,
	localizeReconciliationBlocked,
	localizeReconciliationCorrectionNote,
	localizeStandardPriceError,
} from "@/lib/utils/reportMessages";

const t = (key: string, options?: Record<string, unknown>) =>
	options && Object.keys(options).length > 0 ? `${key}:${Object.values(options).join("/")}` : key;

describe("reportMessages localizers", () => {
	it("maps gateway-delta and cache notes with interpolated values", () => {
		expect(localizeGatewayDeltaNote("log store not configured; cannot compute gateway delta", t)).toBe("gatewayDelta.noteLogStoreMissing");
		expect(
			localizeGatewayDeltaNote(
				"standard_prices covers 42.5% of actual cost (1/2 models priced); unpriced models contribute actual only, so their delta equals their actual cost",
				t,
			),
		).toBe("gatewayDelta.noteCoverageGap:42.5/1/2");
		expect(localizeCacheSavingsNote("every prompt token in this window came from cache (7 hits), so ...", t)).toBe(
			"cacheSavings.noteAllCached:7",
		);
		expect(localizeCacheSavingsNote("log store not configured; only the process-lifetime tracker is available", t)).toBe(
			"cacheSavings.noteLogStoreMissing",
		);
		expect(localizeGatewayDeltaError('invalid accuracy "auto"; want all', t)).toBe("gatewayDelta.errors.invalidAccuracy");
	});

	it("maps reconciliation notes, blocked reasons, and correction notes", () => {
		expect(
			localizeReconciliationBlocked(
				"provider/gateway cost ratio 10.00 exceeds the 5.0x sanity ceiling; refusing to apply a correction this large",
				t,
			),
		).toBe("reconciliation.blocked.ratioTooHigh:10.00/5.0");
		expect(localizeReconciliationBlocked("batch is already applied; re-applying would compound the correction", t)).toBe(
			"reconciliation.blocked.alreadyApplied",
		);
		expect(
			localizeReconciliationBatchNote(
				"applied calibration: datasheet scaled by 1.020000; historical log costs are re-priced by the cost-recalc job. snapshot={}",
				t,
			),
		).toBe("reconciliation.notes.appliedSnapshot:1.020000");
		expect(
			localizeReconciliationCorrectionNote(
				"calibration only touches the actual-cost side (datasheet); standard_prices — the team ledger — is never modified. applied 2 datasheet row(s). Runtime pricing cache reloaded.",
				t,
			),
		).toBe("reconciliation.correctionNote reconciliation.noteAppliedRows:2 reconciliation.noteCacheReloaded");
	});

	it("maps known standard-price errors without leaking raw technical text", () => {
		expect(localizeStandardPriceError("a standard price version already exists", t)).toBe("standardPrices.errors.duplicateVersion");
		expect(localizeStandardPriceError("effective_from must be RFC3339", t)).toBe("standardPrices.errors.effectiveFromInvalid");
		expect(localizeStandardPriceError("unexpected upstream failure", t)).toBe("standardPrices.errors.requestFailed");
	});

	it("maps the cost report log-store prerequisite note", () => {
		expect(localizeCostNote("log store not configured", t)).toBe("cost.noteLogStoreMissing");
		expect(localizeCostNote("", t)).toBeUndefined();
	});
});