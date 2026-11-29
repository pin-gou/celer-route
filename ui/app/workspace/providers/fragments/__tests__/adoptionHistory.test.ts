import { describe, expect, it } from "vitest";
import {
	ADOPTION_HISTORY_KEY,
	ADOPTION_HISTORY_LIMIT,
	adoptionsForProvider,
	appendAdoption,
	clearAdoptionsForProvider,
	readAdoptions,
	recordAdoption,
	writeAdoptions,
	type AdoptionRecord,
} from "../adoptionHistory";

/**
 * The local "recently adopted" log.
 *
 * This is storage-adjacent code, so the tests pin the failure modes that would
 * otherwise crash the capacity tab: corrupt JSON, a non-array payload, records
 * written by an older/foreign version, and a storage implementation that
 * throws.
 */

function memoryStorage(initial?: Record<string, string>) {
	const data: Record<string, string> = { ...(initial ?? {}) };
	return {
		data,
		getItem: (key: string) => data[key] ?? null,
		setItem: (key: string, value: string) => {
			data[key] = value;
		},
	};
}

const record = (overrides: Partial<AdoptionRecord> = {}): AdoptionRecord => ({
	provider: "openai",
	model: "gpt-4o",
	keyName: "k1",
	level: "keyModel",
	from: 240_000,
	to: 145_373,
	at: "2026-01-01T00:00:00Z",
	...overrides,
});

describe("readAdoptions", () => {
	it("returns an empty list when nothing was stored", () => {
		expect(readAdoptions(memoryStorage())).toEqual([]);
	});

	it("treats corrupt JSON as no history instead of throwing", () => {
		expect(readAdoptions(memoryStorage({ [ADOPTION_HISTORY_KEY]: "{not json" }))).toEqual([]);
	});

	it("ignores a payload that is not an array", () => {
		expect(readAdoptions(memoryStorage({ [ADOPTION_HISTORY_KEY]: JSON.stringify({ provider: "openai" }) }))).toEqual([]);
	});

	it("drops records that do not match the shape (older/foreign versions)", () => {
		const storage = memoryStorage({
			[ADOPTION_HISTORY_KEY]: JSON.stringify([
				record(),
				{ provider: "openai", model: "x", keyName: "y", level: "nope", from: 1, to: 2, at: "z" },
				{ ...record(), from: "240000" },
				record({ provider: "anthropic" }),
			]),
		});
		const rows = readAdoptions(storage);
		expect(rows).toHaveLength(2);
		expect(rows.map((row) => row.provider)).toEqual(["openai", "anthropic"]);
	});

	it("never returns more than the limit even if storage holds more", () => {
		const many = Array.from({ length: 12 }, (_, index) => record({ at: `2026-01-0${index + 1}T00:00:00Z` }));
		const rows = readAdoptions(memoryStorage({ [ADOPTION_HISTORY_KEY]: JSON.stringify(many) }));
		expect(rows).toHaveLength(ADOPTION_HISTORY_LIMIT);
	});

	it("survives a storage implementation that throws", () => {
		const throwing = {
			getItem: () => {
				throw new Error("storage disabled");
			},
			setItem: () => {
				throw new Error("storage disabled");
			},
		};
		expect(readAdoptions(throwing)).toEqual([]);
	});
});

describe("appendAdoption / writeAdoptions", () => {
	it("prepends the newest record", () => {
		const rows = appendAdoption([record({ keyName: "old" })], record({ keyName: "new" }));
		expect(rows.map((row) => row.keyName)).toEqual(["new", "old"]);
	});

	it("keeps only the newest five", () => {
		let rows: AdoptionRecord[] = [];
		for (let index = 0; index < 8; index += 1) {
			rows = appendAdoption(rows, record({ keyName: `k${index}` }));
		}
		expect(rows).toHaveLength(ADOPTION_HISTORY_LIMIT);
		expect(rows[0].keyName).toBe("k7");
		expect(rows.at(-1)?.keyName).toBe("k3");
	});

	it("writes back what readAdoptions will read", () => {
		const storage = memoryStorage();
		const written = writeAdoptions([record()], storage);
		expect(JSON.parse(storage.data[ADOPTION_HISTORY_KEY])).toEqual(written);
		expect(readAdoptions(storage)).toEqual(written);
	});
});

describe("recordAdoption", () => {
	it("appends to the existing history and persists it", () => {
		const storage = memoryStorage({ [ADOPTION_HISTORY_KEY]: JSON.stringify([record({ keyName: "k0" })]) });
		const rows = recordAdoption(record({ keyName: "k1" }), storage);
		expect(rows.map((row) => row.keyName)).toEqual(["k1", "k0"]);
		expect(readAdoptions(storage)).toHaveLength(2);
	});

	it("records a request-only adoption without inventing a token change", () => {
		const storage = memoryStorage();
		const rows = recordAdoption(record({ from: null, to: null, requestFrom: 1200, requestTo: 900 }), storage);
		expect(rows[0].from).toBeNull();
		expect(rows[0].to).toBeNull();
		expect(rows[0].requestFrom).toBe(1200);
		expect(rows[0].requestTo).toBe(900);
	});
});

describe("adoptionsForProvider", () => {
	it("filters to one provider, newest first", () => {
		const rows = [record({ provider: "openai" }), record({ provider: "anthropic" }), record({ provider: "openai" })];
		expect(adoptionsForProvider(rows, "openai")).toHaveLength(2);
		expect(adoptionsForProvider(rows, "gemini")).toEqual([]);
	});
});

describe("clearAdoptionsForProvider", () => {
	it("removes only that provider's entries", () => {
		const storage = memoryStorage({
			[ADOPTION_HISTORY_KEY]: JSON.stringify([record({ provider: "openai" }), record({ provider: "anthropic" })]),
		});
		const rows = clearAdoptionsForProvider("openai", storage);
		expect(rows.map((row) => row.provider)).toEqual(["anthropic"]);
		expect(readAdoptions(storage).map((row) => row.provider)).toEqual(["anthropic"]);
	});
});