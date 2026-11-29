import { describe, expect, it } from "vitest";
import { findCoverageInRule, findCoveringMatch, isCooldownCandidate, matchCoversPattern, type ErrorPatternLike } from "../matchCoverage";
import type { CooldownPolicyMatchFormSchema } from "@/lib/types/schemas";

const shape = (overrides: ErrorPatternLike = {}): ErrorPatternLike => ({
	status_code: 429,
	error_type: "rate_limit_error",
	error_code: "EndpointRPMExceeded",
	sample_message: "rpm exhausted for this key",
	...overrides,
});

describe("matchCoversPattern", () => {
	it("treats an exact duplicate as covered", () => {
		const match: CooldownPolicyMatchFormSchema = {
			status_code: 429,
			type: ["rate_limit_error"],
			code: ["EndpointRPMExceeded"],
			message_contains: ["rpm exhausted for this key"],
		};
		expect(matchCoversPattern(match, shape())).toBe(true);
	});

	it("lets a bare [429] match cover a more specific 429 pattern", () => {
		// The stored rule fires on every 429, so the narrower shape is already
		// handled — this is the real-world case that produced duplicates.
		expect(matchCoversPattern({ status_code: 429 }, shape())).toBe(true);
	});

	it("does not let a narrower match cover a broader pattern", () => {
		const match: CooldownPolicyMatchFormSchema = { status_code: 429, code: ["EndpointRPMExceeded"] };
		expect(matchCoversPattern(match, shape({ error_code: undefined, error_type: undefined, sample_message: undefined }))).toBe(false);
	});

	it("requires the status codes to agree", () => {
		expect(matchCoversPattern({ status_code: 503 }, shape({ status_code: 429 }))).toBe(false);
		// A pattern without a status code is matched by message only; a match
		// pinned to a status code does not cover it.
		expect(matchCoversPattern({ status_code: 429 }, shape({ status_code: undefined }))).toBe(false);
	});

	it("treats type / code / message arrays as OR-combined", () => {
		expect(matchCoversPattern({ code: ["something_else", "EndpointRPMExceeded"] }, shape())).toBe(true);
		expect(matchCoversPattern({ type: ["overloaded_error"] }, shape())).toBe(false);
	});

	it("matches message fragments case-insensitively when one contains the other", () => {
		expect(matchCoversPattern({ message_contains: ["RPM EXHAUSTED"] }, shape())).toBe(true);
		expect(matchCoversPattern({ message_contains: ["quota exceeded"] }, shape())).toBe(false);
	});

	it("never covers a pattern with an empty match", () => {
		expect(matchCoversPattern({}, shape())).toBe(false);
	});

	it("covers a message-only pattern with a bare 429 when the shape has no status code but the match is message-scoped", () => {
		const match: CooldownPolicyMatchFormSchema = { message_contains: ["rpm exhausted"] };
		expect(matchCoversPattern(match, shape({ status_code: undefined }))).toBe(true);
	});
});

describe("findCoveringMatch", () => {
	it("reports the first covering index", () => {
		const verdict = findCoveringMatch(shape(), [{ status_code: 503 }, { status_code: 429 }]);
		expect(verdict).toEqual({ covered: true, matchIndex: 1 });
	});

	it("reports not covered when nothing matches", () => {
		expect(findCoveringMatch(shape(), [{ status_code: 500 }])).toEqual({ covered: false });
	});

	it("refuses to judge under match_mode: all", () => {
		// An AND rule fires only when EVERY match fires, so one match matching
		// proves nothing. A conservative "not covered" is the only honest answer.
		expect(findCoveringMatch(shape(), [{ status_code: 429 }], "all")).toEqual({ covered: false });
	});

	it("handles an empty or missing match list", () => {
		expect(findCoveringMatch(shape(), [])).toEqual({ covered: false });
		expect(findCoveringMatch(shape(), undefined)).toEqual({ covered: false });
	});
});

describe("findCoverageInRule", () => {
	it("ignores a disabled rule", () => {
		expect(findCoverageInRule(shape(), { match: [{ status_code: 429 }], match_mode: "any", ttl_seconds: 60, enabled: false })).toEqual({
			covered: false,
		});
	});

	it("uses the rule's own match_mode", () => {
		const rule = { match: [{ status_code: 429 }], match_mode: "all" as const, ttl_seconds: 60 };
		expect(findCoverageInRule(shape(), rule)).toEqual({ covered: false });
	});
});

describe("isCooldownCandidate", () => {
	it("accepts 429 and 5xx", () => {
		expect(isCooldownCandidate({ status_code: 429 })).toBe(true);
		expect(isCooldownCandidate({ status_code: 500 })).toBe(true);
		expect(isCooldownCandidate({ status_code: 599 })).toBe(true);
	});

	it("accepts shapes without a status code (message-matched)", () => {
		expect(isCooldownCandidate({})).toBe(true);
	});

	it("rejects client errors", () => {
		for (const status_code of [400, 401, 403, 404, 409, 422]) {
			expect(isCooldownCandidate({ status_code })).toBe(false);
		}
	});
});