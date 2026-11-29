import { describe, expect, it } from "vitest";
import fs from "node:fs";
import path from "node:path";
import ts from "typescript";
/**
 * The checker is plain JS, so its exports arrive untyped here. Declaring the
 * shapes the tests use keeps `tsc --noEmit` honest without widening anything.
 */
interface Ref {
	key: string;
	namespaces: string[] | null;
	line: number;
}
interface ExtractResult {
	refs: Ref[];
	skipped: Array<{ reason: string; line: number }>;
}
type Checker = {
	extractReferences(source: string, filePath: string): ExtractResult;
	runChecks(opts: { uiDir: string }): {
		unparsed: unknown[];
		missing: Array<{ file: string; ns: string | null; key: string }>;
		stats: { refs: number };
	};
	collectSourceFiles(uiDir: string): string[];
};
import {
	applyBaseline,
	baseKey,
	formatReport,
	isBuildArtefact,
	literalKeys,
	namespaceListArg,
	runChecks,
} from "../../../scripts/i18n-key-usage.mjs";
/**
 * These tests pin the extractor's CONTRACT, because the checker's value is
 * exactly its false-positive rate: a gate that cries wolf gets ignored.
 */

const UI_DIR = path.resolve(__dirname, "../../../");

import * as untypedChecker from "../../../scripts/i18n-key-usage.mjs";

const checker = untypedChecker as unknown as Checker;

/** The keys one snippet references, as `ns:key` (and `?:key` when caller-scoped). */
function keysOf(source: string, filePath = "sample.tsx") {
	const { refs } = checker.extractReferences(source, filePath);
	return refs.map((ref) => `${ref.namespaces === null ? "?" : ref.namespaces.join("|")}:${ref.key}`);
}

function extract(source: string, filePath: string) {
	return checker.extractReferences(source, filePath);
}

describe("literalKeys", () => {
	const parse = (expr: string) => {
		const sf = ts.createSourceFile("x.ts", `const v = ${expr};`, ts.ScriptTarget.Latest, true);
		return (sf.statements[0] as ts.VariableStatement).declarationList.declarations[0].initializer;
	};

	it("resolves string literals", () => {
		expect(literalKeys(parse('"a.b"'))).toEqual(["a.b"]);
	});

	it("resolves both branches of a conditional", () => {
		expect(literalKeys(parse('c ? "a.one" : "a.two"'))).toEqual(["a.one", "a.two"]);
	});

	it("resolves template literals with literal interpolations", () => {
		expect(literalKeys(parse('`a.${c ? "x" : "y"}.z`'))).toEqual(["a.x.z", "a.y.z"]);
	});

	it("resolves concatenation of literals", () => {
		expect(literalKeys(parse('"a." + "b"'))).toEqual(["a.b"]);
	});

	it("returns null for a genuinely dynamic key", () => {
		expect(literalKeys(parse("`a.${id.charCodeAt(0)}`"))).toBeNull();
		expect(literalKeys(parse("someVariable"))).toBeNull();
	});
});

describe("namespaceListArg", () => {
	it("keeps a single namespace as a one-element search path", () => {
		expect(namespaceListArg({ kind: ts.SyntaxKind.StringLiteral, text: "logs" })).toEqual(["logs"]);
	});

	it("maps the special `translation` namespace onto common", () => {
		expect(namespaceListArg({ kind: ts.SyntaxKind.StringLiteral, text: "translation" })).toEqual(["common"]);
	});

	it("defaults to the default namespace when none is given", () => {
		expect(namespaceListArg(undefined)).toEqual(["common"]);
	});
});

describe("extractReferences — namespace resolution", () => {
	it("binds t to the namespace of the enclosing useTranslation", () => {
		expect(keysOf(`function A(){ const { t } = useTranslation("login"); return t("a.b"); }`)).toEqual(["login:a.b"]);
	});

	it("keeps two components in one file apart", () => {
		expect(
			keysOf(`
				function A(){ const { t } = useTranslation("one"); return t("x"); }
				function B(){ const { t } = useTranslation("two"); return t("y"); }
			`),
		).toEqual(["one:x", "two:y"]);
	});

	it("treats an explicit ns: prefix as the namespace", () => {
		expect(keysOf(`function A(t){ return t("common:cancel"); }`)).toEqual(["common:cancel"]);
	});

	it("splits at the last colon so a key may contain one", () => {
		expect(keysOf(`function A(t){ return t("plugins:rtk.admin:title"); }`)).toEqual(["plugins:rtk.admin:title"]);
	});

	it("honours an inline ns option", () => {
		expect(keysOf(`function A(t){ return t("x.y", { ns: "mcp" }); }`)).toEqual(["mcp:x.y"]);
	});

	it("reads a namespace search path from an array argument", () => {
		expect(keysOf(`function A(){ const { t } = useTranslation(["onboarding", "common"]); return t("codeTabs.curl"); }`)).toEqual([
			"onboarding|common:codeTabs.curl",
		]);
	});

	it("marks a t that comes from the caller instead of guessing a namespace", () => {
		expect(keysOf(`function Row({ t }){ return t("x.y"); }`)).toEqual(["?:x.y"]);
	});

	it("does not inherit the enclosing hook for a nested component's own t prop", () => {
		// `Row` receives `t` as a prop, so its namespace is Row's caller's — NOT
		// the component that happens to render it in the same file.
		expect(
			keysOf(`
				function Row({ t }){ return t("x.y"); }
				function A(){ const { t } = useTranslation("plugins"); return <Row t={t} />; }
			`),
		).toEqual(["?:x.y"]);
	});

	it("follows i18next's inline default so a missing key with a default is not flagged", () => {
		expect(keysOf(`function A(t){ return t("plugins:x.y", "Fallback"); }`)).toEqual([]);
	});

	it("records keys it cannot resolve statically instead of dropping them", () => {
		const { skipped } = extract("function A(){ const { t } = useTranslation('x'); return t(`k.${dyn}`); }", "a.tsx");
		expect(skipped.length).toBe(1);
		expect(skipped[0].reason).toContain("dynamic key");
	});
});

describe("runChecks on this repo", () => {
	const result = runChecks({ uiDir: UI_DIR });

	it("parses every source file", () => {
		expect(result.unparsed).toEqual([]);
	});

	it("finds references at scale", () => {
		expect(result.stats.refs).toBeGreaterThan(3000);
	});

	it("still sees the provider-cooldown page's keys under the plugins namespace", () => {
		const wrong = result.missing.filter((m) => m.file.endsWith("providercooldownFragment.tsx") && m.ns !== null && m.ns !== "plugins");
		expect(wrong).toEqual([]);
	});

	it("keeps the known-debt baseline loadable", () => {
		const baseline = applyBaseline(result, new Set(), UI_DIR);
		expect(baseline.fresh.length).toBe(result.missing.length);
	});
});

describe("isBuildArtefact", () => {
	it("treats a hashed bundle as build output", () => {
		expect(isBuildArtefact("/tmp/layout-B4Xcprfx.js")).toBe(true);
	});

	it("keeps ordinary source", () => {
		expect(isBuildArtefact(path.join(UI_DIR, "app/workspace/plugins/fragments/providercooldownFragment.tsx"))).toBe(false);
	});
});

describe("baseKey", () => {
	it("collapses plural variants", () => {
		expect(baseKey("x_one")).toBe("x");
		expect(baseKey("x_other")).toBe("x");
		expect(baseKey("x_plural")).toBe("x_plural");
	});
});

describe("formatReport", () => {
	it("reports nothing alarming when everything resolves", () => {
		const report = formatReport(
			{
				ok: true,
				fresh: [],
				known: [],
				dead: [],
				unresolved: [],
				skipped: [],
				unparsed: [],
				stats: { files: 1, refs: 1, namespaces: 1, unresolved: 0, deadKeys: 0 },
			},
			{ uiDir: UI_DIR, baselineCount: 0 },
		);
		expect(report).toMatch(/^OK:/);
	});
});

describe("source discovery", () => {
	it("does not treat the locale JSON as code", () => {
		const files = checker.collectSourceFiles(UI_DIR);
		expect(files.some((f) => f.includes("/locales/"))).toBe(false);
		expect(fs.existsSync(path.join(UI_DIR, "locales/en/common.json"))).toBe(true);
	});
});