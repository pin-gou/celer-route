import type { ErrorPattern } from "@/lib/store/apis/errorPatternsApi";
import type { CooldownPolicyMatchFormSchema, CooldownPolicyRuleFormSchema } from "@/lib/types/schemas";

/**
 * Whether an error shape is already handled by an existing cooldown rule.
 *
 * The "apply" button used to append the shape unconditionally, so clicking a
 * shape that was already covered inserted an exact duplicate match and still
 * reported success. These pure helpers let the browser mark the row as already
 * covered and let the apply path re-check before writing (a list rendered a
 * minute ago may describe a different form state).
 */

/** The predicate fields a match may constrain. */
type MatchLike = CooldownPolicyMatchFormSchema;

/** The subset of an `ErrorPattern` this module needs (keeps it unit-testable). */
export type ErrorPatternLike = Pick<ErrorPattern, "status_code" | "error_type" | "error_code" | "sample_message">;

export type CoverageVerdict = { covered: boolean; matchIndex?: number };

const normalize = (value: string): string => value.trim().toLowerCase();

/**
 * Two message fragments overlap when one contains the other (case-insensitive):
 * a rule matching the shorter text also fires on everything the longer one
 * matches, which is exactly what "already covered" means here.
 */
function messageFragmentsOverlap(a: string, b: string): boolean {
	const left = normalize(a);
	const right = normalize(b);
	if (left === "" || right === "") return false;
	return left.includes(right) || right.includes(left);
}

function listIntersects(left: string[] | undefined, right: string[] | undefined, overlaps: (a: string, b: string) => boolean): boolean {
	if (!left?.length || !right?.length) return false;
	return left.some((l) => right.some((r) => overlaps(l, r)));
}

function hasAnyConstraint(match: MatchLike): boolean {
	return (
		match.status_code !== undefined || Boolean(match.type?.length) || Boolean(match.code?.length) || Boolean(match.message_contains?.length)
	);
}

/**
 * Whether `match` fires on everything `pattern` fires on — i.e. adding the
 * pattern as a new match would be a no-op.
 *
 * A match with FEWER constraints is broader and covers a more specific
 * pattern: a stored `[429]` already swallows every 429 shape, so applying a
 * `429 + code=insufficient_quota` shape on top of it adds nothing. The reverse
 * direction does NOT hold: a `[429, code=x]` match does not cover a bare
 * `[429]` pattern, because the pattern would also catch 429s this rule misses.
 *
 * `type` / `code` are exact-match lists whose values are OR-combined by the
 * backend, and `message_contains` is a substring list that is likewise
 * OR-combined — so a non-empty overlap means "constraints agree" for the
 * single-valued predicates an error pattern produces.
 */
export function matchCoversPattern(match: MatchLike, pattern: ErrorPatternLike): boolean {
	if (!hasAnyConstraint(match)) return false;

	if (match.status_code !== undefined) {
		if (pattern.status_code !== match.status_code) return false;
	}

	const patternTypes = pattern.error_type ? [pattern.error_type] : undefined;
	if (match.type?.length) {
		if (!listIntersects(match.type, patternTypes, (a, b) => normalize(a) === normalize(b))) return false;
	}

	const patternCodes = pattern.error_code ? [pattern.error_code] : undefined;
	if (match.code?.length) {
		if (!listIntersects(match.code, patternCodes, (a, b) => normalize(a) === normalize(b))) return false;
	}

	const patternMessages = pattern.sample_message ? [pattern.sample_message] : undefined;
	if (match.message_contains?.length) {
		if (!listIntersects(match.message_contains, patternMessages, messageFragmentsOverlap)) return false;
	}

	return true;
}

/**
 * Index of the first match that already covers `pattern`, if any.
 *
 * `matchMode: "all"` deliberately returns "not covered": with an AND rule a
 * single match firing proves nothing, and killing the apply button on a
 * conservative guess would be worse than letting a duplicate through (the
 * apply path still warns when the mode is `any`).
 */
export function findCoveringMatch(
	pattern: ErrorPatternLike,
	matches: MatchLike[] | undefined,
	matchMode: "any" | "all" = "any",
): CoverageVerdict {
	if (matchMode === "all") return { covered: false };
	const list = matches ?? [];
	for (let index = 0; index < list.length; index++) {
		if (matchCoversPattern(list[index], pattern)) return { covered: true, matchIndex: index };
	}
	return { covered: false };
}

/** Same as {@link findCoveringMatch}, scoped to one stored rule. */
export function findCoverageInRule(pattern: ErrorPatternLike, rule: CooldownPolicyRuleFormSchema | undefined): CoverageVerdict {
	// A rule stored with `enabled: false` never fires, so its matches cannot
	// cover anything.
	if (!rule || rule.enabled === false) return { covered: false };
	return findCoveringMatch(pattern, rule.match, rule.match_mode ?? "any");
}

/**
 * Whether an error shape should be offered as a cooldown rule at all.
 *
 * Cooldown exists to stop hammering an upstream that is rate-limiting or
 * failing. A 400 `invalid_request_error` is OUR fault: cooling the key down
 * would not fix it and would remove a healthy credential from rotation, so
 * client errors are not candidates. A shape without a status code is matched
 * by message and stays a candidate (the operator may know better).
 */
export function isCooldownCandidate(pattern: Pick<ErrorPatternLike, "status_code">): boolean {
	const status = pattern.status_code;
	if (status === undefined) return true;
	if (status === 429) return true;
	return status >= 500 && status <= 599;
}