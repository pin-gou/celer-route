import type { AdoptionLayer } from "@/app/workspace/providers/fragments/learnedLimitAdoption";

/**
 * A local record of "I adopted a learned limit into the gate".
 *
 * Why localStorage and not the backend: adopting an estimate only PREFILLS the
 * form (the operator still has to save), and the gateway keeps no history of
 * config edits. Persisting this client-side is the smallest honest way to close
 * the loop "learned → adopted → what changed", without inventing server-side
 * state or claiming a before/after comparison the windowed data cannot
 * support.
 *
 * Scope: per browser, per origin. The entry stores the provider so one list can
 * serve every provider page, and it is bounded to the most recent
 * {@link ADOPTION_HISTORY_LIMIT} entries so it never grows without bound.
 */
export const ADOPTION_HISTORY_KEY = "celer-route.cooldown.adoptions";

/** How many entries are kept. Older ones are dropped on write. */
export const ADOPTION_HISTORY_LIMIT = 5;

export interface AdoptionRecord {
	/** Provider the gate belongs to (ModelProvider name). */
	provider: string;
	/** Model the estimate described ("" when the estimate was not model-scoped). */
	model: string;
	/** Credential the estimate described ("" for a provider-level write). */
	keyName: string;
	/** Which layer of `capacity` the estimate was written to. */
	level: AdoptionLayer;
	/**
	 * Token limit before / after. `null` on both when the estimate carried no
	 * token number (a request-only estimate), 0 meaning "no limit".
	 */
	from: number | null;
	to: number | null;
	/**
	 * Request limit before / after. Absent entirely when the adoption did not
	 * touch the request budget — the two dimensions are stored separately so a
	 * token-only adoption never implies a request change.
	 */
	requestFrom?: number;
	requestTo?: number;
	/** ISO timestamp of the adoption. */
	at: string;
}

/** The subset of `Storage` this module needs (lets tests pass a stub). */
type StorageLike = Pick<Storage, "getItem" | "setItem">;

function resolveStorage(storage?: StorageLike): StorageLike | null {
	if (storage) return storage;
	try {
		return globalThis.localStorage ?? null;
	} catch {
		// Accessing localStorage throws in some hardened/SSR environments; the
		// history is a convenience, never a correctness requirement.
		return null;
	}
}

function isFiniteOrNull(value: unknown): boolean {
	return value === null || (typeof value === "number" && Number.isFinite(value));
}

function isAdoptionRecord(value: unknown): value is AdoptionRecord {
	if (typeof value !== "object" || value === null) return false;
	const record = value as Partial<AdoptionRecord>;
	return (
		typeof record.provider === "string" &&
		typeof record.model === "string" &&
		typeof record.keyName === "string" &&
		(record.level === "provider" || record.level === "key" || record.level === "keyModel") &&
		isFiniteOrNull(record.from) &&
		isFiniteOrNull(record.to) &&
		(record.requestFrom === undefined || (typeof record.requestFrom === "number" && Number.isFinite(record.requestFrom))) &&
		(record.requestTo === undefined || (typeof record.requestTo === "number" && Number.isFinite(record.requestTo))) &&
		typeof record.at === "string"
	);
}

/**
 * Reads the whole history, newest first.
 *
 * Corrupt or foreign JSON is treated as "no history" rather than thrown: a
 * broken localStorage entry must never take the capacity tab down.
 */
export function readAdoptions(storage?: StorageLike): AdoptionRecord[] {
	const store = resolveStorage(storage);
	if (!store) return [];
	try {
		const raw = store.getItem(ADOPTION_HISTORY_KEY);
		if (!raw) return [];
		const parsed: unknown = JSON.parse(raw);
		if (!Array.isArray(parsed)) return [];
		return parsed.filter(isAdoptionRecord).slice(0, ADOPTION_HISTORY_LIMIT);
	} catch {
		return [];
	}
}

/** The entries that belong to one provider, newest first. */
export function adoptionsForProvider(records: AdoptionRecord[], provider: string): AdoptionRecord[] {
	return records.filter((record) => record.provider === provider).slice(0, ADOPTION_HISTORY_LIMIT);
}

/**
 * Prepends `record` and keeps the newest {@link ADOPTION_HISTORY_LIMIT}.
 *
 * Prepending (rather than appending) keeps the read path trivial — the first
 * entry is always the most recent adoption.
 */
export function appendAdoption(records: AdoptionRecord[], record: AdoptionRecord): AdoptionRecord[] {
	return [record, ...records].slice(0, ADOPTION_HISTORY_LIMIT);
}

/** Writes the history back. Returns the list that was stored. */
export function writeAdoptions(records: AdoptionRecord[], storage?: StorageLike): AdoptionRecord[] {
	const store = resolveStorage(storage);
	const bounded = records.slice(0, ADOPTION_HISTORY_LIMIT);
	if (!store) return bounded;
	try {
		store.setItem(ADOPTION_HISTORY_KEY, JSON.stringify(bounded));
	} catch {
		// Quota exceeded / storage disabled: keep the in-memory list so the
		// current session still shows the entry.
	}
	return bounded;
}

/**
 * Records one adoption and returns the new history (newest first).
 *
 * The list is global (bounded to five) rather than per provider: an operator
 * tuning one provider at a time sees exactly the five most recent adoptions,
 * which is the intent of "what did I just change". The provider is part of the
 * record, so each provider page filters to its own.
 */
export function recordAdoption(record: AdoptionRecord, storage?: StorageLike): AdoptionRecord[] {
	return writeAdoptions(appendAdoption(readAdoptions(storage), record), storage);
}

/** Drops every entry for one provider, leaving other providers' history. */
export function clearAdoptionsForProvider(provider: string, storage?: StorageLike): AdoptionRecord[] {
	return writeAdoptions(
		readAdoptions(storage).filter((record) => record.provider !== provider),
		storage,
	);
}

/**
 * Dispatched on `window` after an adoption is recorded, so the history panel
 * (which lives in the tab, not in the form) re-reads storage without the two
 * components having to share React state.
 */
export const ADOPTION_RECORDED_EVENT = "celer-route:cooldown-adoption-recorded";

/** Announces a recorded adoption to the history panel. */
export function notifyAdoptionRecorded(): void {
	if (typeof globalThis.window === "undefined") return;
	globalThis.window.dispatchEvent(new Event(ADOPTION_RECORDED_EVENT));
}