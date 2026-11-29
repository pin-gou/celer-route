import { describe, expect, it } from "vitest";
import { applyAdoption, effectiveLimitsFor, planAdoption, scaleLimitToWindow } from "../learnedLimitAdoption";
import type { LearnedLimitEntry } from "@/lib/types/plugins";
import type { CooldownCapacityConfig } from "@/lib/types/config";

const learned = (overrides: Partial<LearnedLimitEntry> = {}): LearnedLimitEntry => ({
	provider: "sensenova",
	model: "deepseek-flash",
	scope: "key_model",
	keyName: "shq",
	sampleCount: 50,
	keyCount: 1,
	estimatedTokenLimit: 165754,
	windowSeconds: 60,
	lowerBound: null,
	upperBound: 1374037,
	confidence: "high",
	requestSampleCount: 0,
	estimatedRequestLimit: null,
	requestLowerBound: null,
	requestUpperBound: null,
	requestConfidence: "insufficient",
	limiterDimension: "tpm",
	firstSeen: "2026-11-28T00:00:00Z",
	lastSeen: "2026-11-29T00:00:00Z",
	...overrides,
});

const capacity = (overrides: Partial<CooldownCapacityConfig> = {}): CooldownCapacityConfig => ({
	enabled: true,
	scope: "key",
	window_seconds: 40,
	headroom: 0.9,
	token_limit: 0,
	request_limit: 0,
	...overrides,
});

describe("scaleLimitToWindow", () => {
	it("converts a per-window limit into another window", () => {
		// 165,754 tokens per 60s is 110,503 per 40s.
		expect(scaleLimitToWindow(165754, 60, 40)).toBe(110503);
	});

	it("is a no-op for a zero window", () => {
		expect(scaleLimitToWindow(100, 0, 40)).toBe(100);
	});
});

describe("effectiveLimitsFor", () => {
	it("follows the key × model → key → provider chain", () => {
		const config = capacity({
			token_limit: 100,
			key_limits: {
				shq: { token_limit: 240000, models: { "deepseek-flash": { token_limit: 216000 } } },
				olive: { token_limit: 300000 },
			},
		});
		expect(effectiveLimitsFor(config, "shq", "deepseek-flash").token).toBe(216000);
		expect(effectiveLimitsFor(config, "shq", "other-model").token).toBe(240000);
		expect(effectiveLimitsFor(config, "olive", "deepseek-flash").token).toBe(300000);
		expect(effectiveLimitsFor(config, "unknown", "deepseek-flash").token).toBe(100);
		expect(effectiveLimitsFor(config, null, null).token).toBe(100);
	});
});

describe("planAdoption", () => {
	it("defaults a key-scoped estimate to the key × model layer", () => {
		const plan = planAdoption(learned(), capacity({ key_limits: { shq: { token_limit: 240000 } } }), 40);
		expect(plan?.layer).toBe("keyModel");
		expect(plan?.currentTokenLimit).toBe(240000);
		expect(plan?.removesModelOverride).toBe(false);
	});

	it("targets the credential layer when the operator chooses all models", () => {
		const plan = planAdoption(learned(), capacity(), 40, "allModels");
		expect(plan?.layer).toBe("key");
		expect(plan?.keyName).toBe("shq");
	});

	it("converts the estimate into the gate's window", () => {
		const plan = planAdoption(learned(), capacity(), 40);
		expect(plan?.windowDiffers).toBe(true);
		expect(plan?.rawTokenLimit).toBe(165754);
		expect(plan?.nextTokenLimit).toBe(110503);
	});

	it("keeps the raw number when the windows agree", () => {
		const plan = planAdoption(learned(), capacity({ window_seconds: 60 }), 60);
		expect(plan?.windowDiffers).toBe(false);
		expect(plan?.nextTokenLimit).toBe(165754);
	});

	it("writes an aggregate estimate at the provider layer", () => {
		const plan = planAdoption(learned({ scope: "provider_model", keyName: null }), capacity({ scope: "provider_model" }), 60);
		expect(plan?.layer).toBe("provider");
		expect(plan?.keyName).toBeUndefined();
	});

	it("returns null when there is no point estimate at all", () => {
		expect(planAdoption(learned({ estimatedTokenLimit: null, estimatedRequestLimit: null }), capacity(), 40)).toBeNull();
	});
});

describe("applyAdoption", () => {
	it("writes a key × model estimate without touching siblings", () => {
		const plan = planAdoption(
			learned(),
			capacity({ key_limits: { shq: { token_limit: 240000, models: { other: { token_limit: 5 } } } } }),
			60,
		);
		const next = applyAdoption(capacity({ key_limits: { shq: { token_limit: 240000, models: { other: { token_limit: 5 } } } } }), plan!);
		expect(next.key_limits?.shq.models?.["deepseek-flash"]).toEqual({ token_limit: 165754 });
		expect(next.key_limits?.shq.models?.other).toEqual({ token_limit: 5 });
		expect(next.key_limits?.shq.token_limit).toBe(240000);
	});

	it("drops the shadowing per-model override when widening to the whole credential", () => {
		const config = capacity({ key_limits: { shq: { models: { "deepseek-flash": { token_limit: 1 } } } } });
		const plan = planAdoption(learned(), config, 60, "allModels");
		expect(plan?.removesModelOverride).toBe(true);
		const next = applyAdoption(config, plan!);
		expect(next.key_limits?.shq.token_limit).toBe(165754);
		expect(next.key_limits?.shq.models).toBeUndefined();
	});

	it("writes a request estimate without clearing a token limit", () => {
		const config = capacity();
		const plan = planAdoption(learned({ estimatedTokenLimit: null, estimatedRequestLimit: 3 }), config, 60);
		const next = applyAdoption(config, plan!);
		expect(next.key_limits?.shq.models?.["deepseek-flash"]).toEqual({ request_limit: 3 });
		expect(next.key_limits?.shq.models?.["deepseek-flash"]?.token_limit).toBeUndefined();
	});
});