import { describe, expect, it } from "vitest";
import {
	keyRequestKindLabelKey,
	keyRequestStatusLabelKey,
	keyRequestStatusVariant,
	normalizeActiveMemberTeams,
} from "@/lib/utils/keyRequestDisplay";

describe("key request status mapping", () => {
	it.each([
		["pending", "keyRequests.status_pending", "default"],
		["approved", "keyRequests.status_approved", "success"],
		["rejected", "keyRequests.status_rejected", "destructive"],
		["cancelled", "keyRequests.status_cancelled", "outline"],
	])("maps %s to its label key and badge variant", (status, labelKey, variant) => {
		expect(keyRequestStatusLabelKey(status)).toBe(labelKey);
		expect(keyRequestStatusVariant(status)).toBe(variant);
	});

	it("falls back to the unknown status key for unrecognized values", () => {
		expect(keyRequestStatusLabelKey("mystery")).toBe("keyRequests.status_unknown");
		expect(keyRequestStatusVariant("mystery")).toBe("outline");
	});
});

describe("key request kind mapping", () => {
	it.each([
		["join_team", "keyRequests.kind_join_team"],
		["extend_quota", "keyRequests.kind_extend_quota"],
		["add_vk", "keyRequests.kind_add_vk"],
	])("maps %s to its label key", (kind, labelKey) => {
		expect(keyRequestKindLabelKey(kind)).toBe(labelKey);
	});

	it("falls back to the unknown kind key", () => {
		expect(keyRequestKindLabelKey("unknown")).toBe("keyRequests.kind_unknown");
	});
});

describe("normalizeActiveMemberTeams", () => {
	it("accepts the enriched {id, name, role} shape", () => {
		expect(normalizeActiveMemberTeams([{ id: "t-1", name: "Platform", role: "member" }])).toEqual([{ id: "t-1", name: "Platform" }]);
	});

	it("accepts the raw membership shape and keeps only active rows", () => {
		const teams = normalizeActiveMemberTeams([
			{ id: "m-1", team_id: "t-1", role_in_team: "member", status: "active" },
			{ id: "m-2", team_id: "t-2", role_in_team: "member", status: "invited" },
			{ id: "m-3", team_id: "t-3", role_in_team: "member", status: "removed" },
			{ id: "m-4", team_id: "t-4", team_name: "Ops", status: "active" },
		]);
		expect(teams).toEqual([
			{ id: "t-1", name: "t-1" },
			{ id: "t-4", name: "Ops" },
		]);
	});

	it("returns an empty array for missing or malformed data", () => {
		expect(normalizeActiveMemberTeams(null)).toEqual([]);
		expect(normalizeActiveMemberTeams("nope")).toEqual([]);
	});
});