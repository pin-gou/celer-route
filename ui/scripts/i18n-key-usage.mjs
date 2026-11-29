#!/usr/bin/env node
/**
 * i18n-key-usage.mjs
 *
 * Static gate: every translation key the code ASKS FOR must exist in `en`.
 *
 * Why this exists — `i18n-key-diff.mjs` only compares the key SETS of en and
 * zh-CN. A key that both locales lack is perfectly "aligned", so a component
 * calling `t("providerCooldown.markRateLimit")` while the namespace has no such
 * key passed every check and rendered the raw key on screen. That whole class
 * of bug is invisible to a symmetric diff; it needs a code → locale direction.
 *
 * Deliberately conservative. The namespace of a `t` call is checked only when
 * it is statically certain:
 *
 *   1. `t("ns:key")`                       — explicit prefix wins.
 *   2. `t(key, { ns: "x" })`               — explicit option.
 *   3. a `t` bound in the SAME file by `const { t } = useTranslation("x")`.
 *   4. `t` bound by `useTranslation(["x", ...])` — first element.
 *
 * Anything else (`function Row({ t })`, `opts.t`, a helper receiving `t`) has a
 * namespace only its caller knows. Those are NOT silently dropped:
 *
 *   - if the key exists in at least one namespace, it is reported as "checked
 *     at the call site only" and does not fail the build;
 *   - if the key exists in NO namespace at all, it is a missing key no matter
 *     which namespace the caller supplies, so it fails.
 *
 * That split keeps the false-positive rate at zero (a wrong "missing key" would
 * train everyone to ignore the gate) while still catching every key that is
 * simply not in the resources.
 *
 * Usage:
 *   node ui/scripts/i18n-key-usage.mjs [--ui-dir <dir>] [--json]
 *                                     [--strict] [--write-baseline]
 *
 * Exit codes:
 *   0 — every referenced key exists (or is a known baseline entry)
 *   1 — at least one referenced key is missing
 *   2 — a file could not be parsed, or an invalid baseline was passed
 */

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
// TypeScript is a devDependency of the UI package. Using the real parser avoids
// every "a regex cannot tell a string literal from a comment" trap.
import ts from "typescript";

const SCRIPT_DIR = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_UI_DIR = path.resolve(SCRIPT_DIR, "..");
const BASELINE_FILE = "i18n-key-usage-baseline.json";

const DEFAULT_NS = "common";

/** Directories that never contain translation calls we police. */
const SKIP_DIRS = new Set(["node_modules", "dist", "build", "coverage", "locales", ".turbo", "storybook-static", "out"]);

/**
 * i18next's special namespaces live in the top-level `translation` resource,
 * which `resources.en` exposes as the keys of `common.json`.
 */
const SPECIAL_NAMESPACES = new Set(["translation", "default"]);

// ---------------------------------------------------------------------------
// Locale index
// ---------------------------------------------------------------------------

/** Flatten a locale JSON into dot paths; arrays are treated as leaves. */
export function flattenLocale(obj, prefix = "") {
	const out = [];
	for (const key of Object.keys(obj).sort()) {
		const full = prefix ? `${prefix}.${key}` : key;
		const value = obj[key];
		if (value !== null && typeof value === "object" && !Array.isArray(value)) {
			out.push(...flattenLocale(value, full));
		} else {
			out.push(full);
		}
	}
	return out;
}

/** Strip the i18next plural suffix so `x_one` and `x_other` count as `x`. */
export function baseKey(key) {
	return key.replace(/_(zero|one|two|few|many|other)$/, "");
}

/** `{ namespace: Set<baseKey> }` built from the `en` locale directory. */
export function loadLocaleIndex(localesDir) {
	const enDir = path.join(localesDir, "en");
	if (!fs.existsSync(enDir)) {
		throw new Error(`missing en locale directory: ${enDir}`);
	}
	const index = new Map();
	for (const file of fs.readdirSync(enDir).filter((f) => f.endsWith(".json"))) {
		const ns = file.slice(0, -".json".length);
		const json = JSON.parse(fs.readFileSync(path.join(enDir, file), "utf-8"));
		index.set(ns, new Set(flattenLocale(json).map(baseKey)));
	}
	return index;
}

// ---------------------------------------------------------------------------
// Source discovery
// ---------------------------------------------------------------------------

/**
 * A build artefact, not hand-written source.
 *
 * Bundles copied into the repo (`ui/out/assets/layout-<hash>.js`) start with an
 * import statement like real source, so content sniffing alone does not catch
 * them. Two independent signals, either decisive:
 *   - a content-hash suffix in the file name;
 *   - minified shape: a very long first line and very few lines.
 * Checking a stale bundle reports ITS keys against today's locales — pure noise.
 */
export function isBuildArtefact(file) {
	if (/-[A-Za-z0-9_-]{8,}\.(js|mjs)$/.test(path.basename(file))) return true;
	try {
		const text = fs.readFileSync(file, "utf-8");
		const firstLine = text.slice(0, Math.max(0, text.indexOf("\n")));
		return firstLine.length > 500 && text.split("\n").length < 50;
	} catch {
		return false;
	}
}

export function collectSourceFiles(uiDir) {
	const files = [];
	const walk = (dir) => {
		for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
			const full = path.join(dir, entry.name);
			if (entry.isDirectory()) {
				if (!SKIP_DIRS.has(entry.name) && !entry.name.startsWith(".")) walk(full);
			} else if (/\.(ts|tsx|js|jsx|mjs)$/.test(entry.name)) {
				if (isBuildArtefact(full)) continue;
				files.push(full);
			}
		}
	};
	walk(uiDir);
	return files.sort();
}

/**
 * Test files are parsed (so a broken key in a test is visible) but never count
 * as "referenced": a test asserting on a mocked `t` can pass arbitrary strings,
 * which would keep dead keys alive forever.
 */
export function isTestFile(file) {
	return /\.(test|spec)\.[tj]sx?$/.test(file) || file.includes(`${path.sep}__tests__${path.sep}`);
}

// ---------------------------------------------------------------------------
// Literal resolution
// ---------------------------------------------------------------------------

/**
 * The set of literal strings an expression can evaluate to, or null when it is
 * genuinely dynamic.
 *
 * Handles the shapes this codebase actually uses:
 *   t("a.b")                              → ["a.b"]
 *   t(cond ? "a" : "b")                   → ["a", "b"]
 *   t(`a.${cond ? "x" : "y"}`)            → ["a.x", "a.y"]
 *   t(LABEL_KEY[scope])                   → the object literal's values
 *   t("a" + ".b")                         → ["a.b"]
 */
export function literalKeys(node, seen = new Set()) {
	if (!node) return null;
	switch (node.kind) {
		case ts.SyntaxKind.StringLiteral:
		case ts.SyntaxKind.NoSubstitutionTemplateLiteral:
			return [node.text];
		case ts.SyntaxKind.ParenthesizedExpression:
			return literalKeys(node.expression, seen);
		case ts.SyntaxKind.AsExpression:
		case ts.SyntaxKind.SatisfiesExpression:
			return literalKeys(node.expression, seen);
		case ts.SyntaxKind.ConditionalExpression: {
			const whenTrue = literalKeys(node.whenTrue, seen);
			const whenFalse = literalKeys(node.whenFalse, seen);
			if (whenTrue === null || whenFalse === null) return null;
			return [...new Set([...whenTrue, ...whenFalse])];
		}
		case ts.SyntaxKind.BinaryExpression: {
			if (node.operatorToken.kind !== ts.SyntaxKind.PlusToken) return null;
			const left = literalKeys(node.left, seen);
			const right = literalKeys(node.right, seen);
			if (left === null || right === null) return null;
			return left.flatMap((l) => right.map((r) => l + r));
		}
		case ts.SyntaxKind.TemplateExpression: {
			let prefixes = [node.head.text];
			for (const span of node.templateSpans) {
				const inner = literalKeys(span.expression, seen);
				if (inner === null) return null;
				prefixes = prefixes.flatMap((prefix) => inner.map((value) => `${prefix}${value}${span.literal.text}`));
			}
			return prefixes;
		}
		case ts.SyntaxKind.ElementAccessExpression:
			return objectLiteralValuesFor(node.expression, seen);
		case ts.SyntaxKind.PropertyAccessExpression:
			return null;
		default:
			return null;
	}
}

/**
 * `SCOPE_LABEL_KEY[scope]` → the string values of the object literal that
 * `SCOPE_LABEL_KEY` was initialised with. Best effort: null when the object is
 * not a simple `{ key: "literal" }` map.
 */
function objectLiteralValuesFor(exprNode, seen) {
	if (!ts.isIdentifier(exprNode)) return null;
	const name = exprNode.text;
	if (seen.has(name)) return null;
	seen.add(name);

	let found = null;
	const visit = (node) => {
		if (found !== null) return;
		if (ts.isVariableDeclaration(node) && ts.isIdentifier(node.name) && node.name.text === name) {
			let init = node.initializer;
			while (init && (ts.isAsExpression(init) || ts.isParenthesizedExpression(init) || ts.isSatisfiesExpression(init))) {
				init = init.expression;
			}
			if (init && ts.isObjectLiteralExpression(init)) {
				const values = [];
				for (const prop of init.properties) {
					if (!ts.isPropertyAssignment(prop)) continue;
					const literal = literalKeys(prop.initializer, new Set(seen));
					if (literal === null) return;
					values.push(...literal);
				}
				found = values;
			}
		}
		ts.forEachChild(node, visit);
	};
	visit(currentFile);
	return found;
}

/** The file whose object literals `objectLiteralValuesFor` may consult. */
let currentFile = null;

// ---------------------------------------------------------------------------
// Extraction
// ---------------------------------------------------------------------------

/** Does a binding pattern declare `name`? Covers `{ t }` and `{ t: alias }`. */
function patternBinds(pattern, name) {
	if (!ts.isObjectBindingPattern(pattern) && !ts.isArrayBindingPattern(pattern)) return false;
	return pattern.elements.some((el) => {
		if (!ts.isBindingElement(el)) return false;
		const local = el.propertyName ?? el.name;
		return ts.isIdentifier(local) && local.text === name;
	});
}

/**
 * Where does the `t` in `t("key")` come from?
 *
 *   { kind: "ns", ns }        — a `useTranslation` binding in this file
 *   { kind: "caller" }        — a parameter / prop / options bag: only the call
 *                               site knows the namespace
 */
export function resolveTranslationBinding(callee, node, sourceFile, hookNames) {
	const name = ts.isIdentifier(callee) ? callee.text : null;

	// `i18n.t(...)` on the singleton is the default namespace.
	if (ts.isPropertyAccessExpression(callee) && ts.isIdentifier(callee.expression) && callee.expression.text === "i18n") {
		return { kind: "ns", namespaces: [DEFAULT_NS] };
	}
	// `obj.t(...)` — an options bag or an injected translate function.
	if (!name) return { kind: "caller" };

	for (let scope = enclosingFunction(node); scope; scope = enclosingFunction(scope)) {
		const hit = bindingIn(scope, name, sourceFile, hookNames);
		if (hit) return hit;
	}
	const top = bindingIn(sourceFile, name, sourceFile, hookNames);
	return top ?? { kind: "caller" };
}

/** The innermost function ancestor, or the file for module scope. */
function enclosingFunction(node) {
	let cur = node.parent;
	while (cur && !ts.isSourceFile(cur)) {
		if (ts.isFunctionLike(cur)) return cur;
		cur = cur.parent;
	}
	return ts.isSourceFile(cur) ? null : null;
}

/** A binding of `name` declared directly in `scope` (nested functions skipped). */
function bindingIn(scope, name, sourceFile, hookNames) {
	let result = null;
	const root = ts.isSourceFile(scope) ? scope : (scope.body ?? scope);

	const visit = (node) => {
		if (result) return;
		if (node !== root && ts.isFunctionLike(node)) return; // nested locals belong to them

		if (ts.isParameter(node) && (patternBinds(node.name, name) || (ts.isIdentifier(node.name) && node.name.text === name))) {
			result = { kind: "caller" };
			return;
		}
		if (ts.isVariableDeclaration(node) && node.initializer) {
			const binds = ts.isIdentifier(node.name) ? node.name.text === name : patternBinds(node.name, name);
			if (binds) {
				const list = namespacesOfHookInitializer(node.initializer, hookNames);
				result = list === undefined ? { kind: "caller" } : { kind: "ns", namespaces: list };
				return;
			}
		}
		ts.forEachChild(node, visit);
	};
	visit(root);
	return result;
}

/** `useTranslation("x")` / `useTranslation(["x", …])` → the namespace list. */
function namespacesOfHookInitializer(init, hookNames) {
	if (!ts.isCallExpression(init)) return undefined;
	if (!ts.isIdentifier(init.expression) || !hookNames.has(init.expression.text)) return undefined;
	return namespaceListArg(init.arguments[0]);
}

/**
 * The namespace SEARCH PATH an argument declares. `useTranslation(["a", "b"])`
 * makes i18next look in `a` then `b`, so a key present in either one resolves —
 * checking only the first would report bugs that do not exist.
 */
export function namespaceListArg(node) {
	if (!node) return [DEFAULT_NS];
	if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) return [canonicalNs(node.text)];
	if (ts.isArrayLiteralExpression(node)) {
		const list = node.elements
			.filter((el) => ts.isStringLiteral(el) || ts.isNoSubstitutionTemplateLiteral(el))
			.map((el) => canonicalNs(el.text));
		return list.length > 0 ? list : [DEFAULT_NS];
	}
	if (ts.isObjectLiteralExpression(node)) {
		for (const prop of node.properties) {
			if (ts.isPropertyAssignment(prop) && ts.isIdentifier(prop.name) && prop.name.text === "ns") {
				return namespaceListArg(prop.initializer);
			}
		}
	}
	const single = namespaceArg(node);
	return single ? [canonicalNs(single)] : [DEFAULT_NS];
}

/** `useTranslation("x")`, `["x", …]`, or `t(key, { ns: "x" })`. */
export function namespaceArg(node) {
	if (!node) return undefined;
	if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) return node.text;
	if (ts.isArrayLiteralExpression(node)) {
		const first = node.elements[0];
		if (first && (ts.isStringLiteral(first) || ts.isNoSubstitutionTemplateLiteral(first))) return first.text;
	}
	if (ts.isObjectLiteralExpression(node)) {
		for (const prop of node.properties) {
			if (ts.isPropertyAssignment(prop) && ts.isIdentifier(prop.name) && prop.name.text === "ns") {
				const literal = literalKeys(prop.initializer);
				if (literal && literal.length === 1) return literal[0];
			}
		}
	}
	return undefined;
}

function canonicalNs(ns) {
	if (!ns) return ns;
	return SPECIAL_NAMESPACES.has(ns) ? DEFAULT_NS : ns;
}

/**
 * Collect `{ key, ns | null, line }` for every translation call in a file.
 *
 * `ns: null` means "the callee takes `t` from its caller" — the key is still
 * reported, but resolved against every namespace instead of one.
 */
export function extractReferences(fileText, filePath) {
	const isTsx = filePath.endsWith(".tsx") || filePath.endsWith(".jsx");
	const sourceFile = ts.createSourceFile(filePath, fileText, ts.ScriptTarget.Latest, true, isTsx ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
	currentFile = sourceFile;

	// `useTranslation` may be imported under another name, so match the import.
	const hookNames = new Set(["useTranslation"]);
	for (const statement of sourceFile.statements) {
		if (!ts.isImportDeclaration(statement) || !statement.importClause) continue;
		const bindings = statement.importClause.namedBindings;
		if (!bindings || !ts.isNamedImports(bindings)) continue;
		for (const spec of bindings.elements) {
			if ((spec.propertyName ?? spec.name).text === "useTranslation") hookNames.add(spec.name.text);
		}
	}

	const refs = [];
	const skipped = [];
	const lineOf = (node) => sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile)).line + 1;

	const visit = (node) => {
		if (ts.isCallExpression(node) && node.arguments.length > 0) {
			const callee = node.expression;
			const isTranslationCall =
				(ts.isIdentifier(callee) && callee.text === "t") || (ts.isPropertyAccessExpression(callee) && callee.name.text === "t");

			if (isTranslationCall) {
				const [first] = node.arguments;

				// `t("plugins:rtk.title")` — an explicit prefix wins. A second
				// string argument is i18next's inline fallback, which degrades
				// gracefully, so that form is not the reported bug class.
				if ((ts.isStringLiteral(first) || ts.isNoSubstitutionTemplateLiteral(first)) && first.text.includes(":")) {
					if (!(node.arguments.length > 1 && ts.isStringLiteral(node.arguments[1]))) {
						const text = first.text;
						const cut = text.lastIndexOf(":");
						refs.push({ key: text.slice(cut + 1), namespaces: [canonicalNs(text.slice(0, cut))], line: lineOf(node) });
					}
					ts.forEachChild(node, visit);
					return;
				}

				const explicit = namespaceArg(node.arguments[1]);
				const binding = resolveTranslationBinding(callee, node, sourceFile, hookNames);
				const namespaces = explicit !== undefined ? [canonicalNs(explicit)] : binding.kind === "ns" ? binding.namespaces : null;

				const literal = literalKeys(first);
				if (literal === null) {
					skipped.push({ reason: `dynamic key: ${first.getText(sourceFile).slice(0, 60)}`, line: lineOf(node) });
				} else {
					for (const key of literal) refs.push({ key, namespaces, line: lineOf(node) });
				}
			}
		}
		ts.forEachChild(node, visit);
	};

	visit(sourceFile);
	return { refs, skipped, sourceFile };
}

// ---------------------------------------------------------------------------
// Checks
// ---------------------------------------------------------------------------

/** Does any namespace contain this key? */
function existsAnywhere(index, key) {
	const base = baseKey(key);
	for (const keys of index.values()) if (keys.has(base)) return true;
	return false;
}

/**
 * Run all checks.
 *
 * `missing`      — keys that cannot resolve (a real defect)
 * `unresolved`   — keys whose namespace needs the caller; informational
 * `dead`         — locale keys nothing references (warning, `--strict` fails)
 * `unparsed`     — files the extractor could not read (coverage gap)
 */
export function runChecks({ uiDir = DEFAULT_UI_DIR } = {}) {
	const index = loadLocaleIndex(path.join(uiDir, "locales"));
	const files = collectSourceFiles(uiDir);

	const missing = [];
	const unresolvedKeys = [];
	const skipped = [];
	const unparsed = [];
	const referenced = new Set();
	let refCount = 0;

	for (const file of files) {
		let result;
		try {
			result = extractReferences(fs.readFileSync(file, "utf-8"), file);
		} catch (error) {
			unparsed.push({ file, error: error instanceof Error ? error.message : String(error) });
			continue;
		}
		const diagnostics = result.sourceFile.parseDiagnostics ?? [];
		if (diagnostics.length > 0) {
			unparsed.push({ file, error: `${diagnostics.length} parse diagnos${diagnostics.length === 1 ? "is" : "es"}` });
		}
		if (isTestFile(file)) continue;

		for (const ref of result.refs) {
			refCount += 1;
			const base = baseKey(ref.key);

			// The namespace is the caller's: the key must still exist in SOME
			// namespace, because no caller can conjure one that is nowhere.
			if (ref.namespaces === null) {
				unresolvedKeys.push({ ...ref, file });
				if (!existsAnywhere(index, ref.key)) {
					missing.push({ ...ref, file, ns: null, reason: "key exists in no namespace" });
				}
				continue;
			}

			// A list is a search path (`useTranslation(["onboarding", "common"])`):
			// the first namespace that has the key wins, exactly like i18next.
			const known = ref.namespaces.filter((ns) => index.has(ns));
			if (known.length === 0) {
				missing.push({ ...ref, file, ns: ref.namespaces[0], reason: `unknown namespace "${ref.namespaces[0]}"` });
				continue;
			}
			const hit = known.find((ns) => index.get(ns).has(base));
			if (hit) {
				referenced.add(`${hit}:${base}`);
				continue;
			}
			for (const ns of known) referenced.add(`${ns}:${base}`);
			missing.push({
				...ref,
				file,
				ns: known[0],
				reason: known.length > 1 ? `not in ${known.join(" / ")}` : `not in locales/en/${known[0]}.json`,
			});
		}
		for (const skip of result.skipped) skipped.push({ ...skip, file });
	}

	const dead = [];
	for (const [ns, keys] of index) {
		for (const key of keys) if (!referenced.has(`${ns}:${key}`)) dead.push({ ns, key });
	}

	return {
		ok: missing.length === 0 && unparsed.length === 0,
		missing,
		unresolved: unresolvedKeys,
		dead: dead.sort((a, b) => `${a.ns}:${a.key}`.localeCompare(`${b.ns}:${b.key}`)),
		skipped,
		unparsed,
		stats: {
			files: files.length,
			refs: refCount,
			namespaces: index.size,
			unresolved: unresolvedKeys.length,
			deadKeys: dead.length,
		},
	};
}

// ---------------------------------------------------------------------------
// Baseline (known debt)
// ---------------------------------------------------------------------------

/**
 * A key that is genuinely missing today but predates this gate. The baseline
 * keeps the check usable immediately: new violations fail, existing ones are
 * listed with a file:line so they can be burned down.
 */
export function baselineEntry(file, entry, uiDir) {
	return `${path.relative(uiDir, file)}|${entry.ns ?? (entry.namespaces ? entry.namespaces.join("|") : "?")}|${entry.key}`;
}

export function loadBaseline(uiDir) {
	const file = path.join(SCRIPTS_UI_DIR(uiDir), BASELINE_FILE);
	if (!fs.existsSync(file)) return new Set();
	const json = JSON.parse(fs.readFileSync(file, "utf-8"));
	return new Set(json.entries ?? []);
}

function SCRIPTS_UI_DIR(uiDir) {
	return path.join(uiDir, "scripts");
}

export function applyBaseline(result, baseline, uiDir) {
	const fresh = result.missing.filter((m) => !baseline.has(baselineEntry(m.file, m, uiDir)));
	const known = result.missing.filter((m) => baseline.has(baselineEntry(m.file, m, uiDir)));
	return { ...result, ok: fresh.length === 0 && result.unparsed.length === 0, fresh, known };
}

// ---------------------------------------------------------------------------
// Report
// ---------------------------------------------------------------------------

export function formatReport(result, { strict = false, uiDir = DEFAULT_UI_DIR, baselineCount = 0 } = {}) {
	const rel = (file) => path.relative(uiDir, file);
	const lines = [];

	if (result.unparsed.length > 0) {
		lines.push(`FAIL: ${result.unparsed.length} file(s) could not be parsed — their references are UNCHECKED:`);
		for (const u of result.unparsed) lines.push(`  - ${rel(u.file)}: ${u.error}`);
	}

	if (result.fresh.length > 0) {
		lines.push(`FAIL: ${result.fresh.length} referenced key(s) do not exist:`);
		for (const m of result.fresh) lines.push(`  - ${rel(m.file)}:${m.line}  ${m.ns ?? "?"}:${m.key}  (${m.reason})`);
	}

	if (result.known.length > 0) {
		lines.push(`NOTE: ${result.known.length} referenced key(s) are missing but listed in ${BASELINE_FILE} (known debt).`);
	}

	if (result.dead.length > 0) {
		lines.push(`${strict ? "FAIL" : "WARN"}: ${result.dead.length} key(s) exist but are referenced nowhere:`);
		for (const d of result.dead.slice(0, strict ? result.dead.length : 20)) lines.push(`  - ${d.ns}:${d.key}`);
		if (!strict && result.dead.length > 20) lines.push(`  … and ${result.dead.length - 20} more (run with --strict to list all)`);
	}

	if (result.ok && !(strict && result.dead.length > 0)) {
		lines.push(
			`OK: ${result.stats.refs} key reference(s) across ${result.stats.files} file(s) all resolve` +
				` (${result.stats.namespaces} namespaces, ${result.stats.unresolved} resolved at call site` +
				`, ${baselineCount} known debt, ${result.dead.length} unreferenced)`,
		);
	}

	if (result.unresolved.length > 0) {
		lines.push(
			`NOTE: ${result.unresolved.length} call(s) take \`t\` from their caller (props / helper parameter);` +
				" each key was checked against every namespace, not one." +
				' Covered keys are listed in the --json output ("unresolved") if you need to audit them.',
		);
	}
	if (result.skipped.length > 0) {
		lines.push(`NOTE: ${result.skipped.length} call(s) use a key that cannot be resolved statically (not checked):`);
		for (const s of result.skipped) lines.push(`  - ${rel(s.file)}:${s.line}  ${s.reason}`);
	}

	return lines.join("\n");
}

function writeBaseline(result, uiDir) {
	const file = path.join(SCRIPTS_UI_DIR(uiDir), BASELINE_FILE);
	const entries = [...new Set(result.missing.map((m) => baselineEntry(m.file, m, uiDir)))].sort();
	const body = {
		$comment:
			"Translation keys the code references but the en locale lacks TODAY. Generated by i18n-key-usage.mjs --write-baseline; each entry is a bug to burn down. Remove an entry once the key is added (or the call is deleted) — the checker fails on entries that are no longer needed only after they are removed.",
		entries,
	};
	fs.writeFileSync(file, `${JSON.stringify(body, null, "\t")}\n`);
	return { file, count: entries.length };
}

// ---------------------------------------------------------------------------
// CLI
// ---------------------------------------------------------------------------

function main(argv) {
	const args = { uiDir: DEFAULT_UI_DIR, json: false, strict: false, writeBaseline: false };
	for (let i = 0; i < argv.length; i++) {
		const arg = argv[i];
		if (arg === "--ui-dir") args.uiDir = path.resolve(process.cwd(), argv[++i] ?? "");
		else if (arg === "--json") args.json = true;
		else if (arg === "--strict") args.strict = true;
		else if (arg === "--write-baseline") args.writeBaseline = true;
		else if (arg === "--help" || arg === "-h") {
			console.log(
				"i18n-key-usage: assert every translation key the code references exists in locales/en.\n\n" +
					"Usage:\n  node ui/scripts/i18n-key-usage.mjs [--ui-dir <dir>] [--json] [--strict] [--write-baseline]\n\n" +
					"Exit codes:\n  0 — every referenced key exists\n  1 — a referenced key is missing\n  2 — a file could not be parsed",
			);
			process.exit(0);
		}
	}

	if (!fs.existsSync(args.uiDir)) {
		console.error(`ui dir not found: ${args.uiDir}`);
		process.exit(2);
	}

	const raw = runChecks({ uiDir: args.uiDir });

	if (args.writeBaseline) {
		const { file, count } = writeBaseline(raw, args.uiDir);
		console.log(`wrote ${count} baseline entr${count === 1 ? "y" : "ies"} to ${path.relative(process.cwd(), file)}`);
		process.exit(0);
	}

	const baseline = loadBaseline(args.uiDir);
	const result = applyBaseline(raw, baseline, args.uiDir);
	void result.known;

	if (args.json) {
		// One write so a piped consumer never sees a truncated document.
		process.stdout.write(`${JSON.stringify({ ...result, file: undefined }, null, 2)}\n`);
	} else {
		console.log(formatReport(result, { ...args, baselineCount: baseline.size }));
	}

	if (result.unparsed.length > 0) process.exit(2);
	if (!result.ok) process.exit(1);
	if (args.strict && result.dead.length > 0) process.exit(1);
	process.exit(0);
}

if (process.argv[1] && path.resolve(process.argv[1]) === path.resolve(fileURLToPath(import.meta.url))) {
	main(process.argv.slice(2));
}