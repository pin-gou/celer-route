// @vitest-environment jsdom
//
// Phase 9 (T1) — Reports navigation submenu and landing cards cover the
// same seven report surfaces.
import { render, renderHook, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string) => key,
	}),
}));

vi.mock("@/lib/rbac", () => ({
	RbacOperation: { View: "view" },
	RbacResource: new Proxy({}, { get: (_target, prop) => String(prop) }),
	useRbac: () => true,
}));

vi.mock("@/lib/store", () => ({
	useGetCoreConfigQuery: () => ({ data: { is_db_connected: true } }),
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({ to, children, ...rest }: { to: string; children?: ReactNode }) => (
		<a href={to} {...rest}>
			{children}
		</a>
	),
}));

import { useNavItems } from "@/hooks/useNavItems";
import ReportsLanding from "@/app/workspace/reports/page";

const expectedUrls = [
	"/workspace/reports/cost",
	"/workspace/reports/cache-savings",
	"/workspace/reports/budget-forecast",
	"/workspace/reports/idle-keys",
	"/workspace/reports/reconciliation",
	"/workspace/reports/standard-prices",
	"/workspace/reports/gateway-delta",
];

const expectedLandingTestIds = [
	"reports-go-cost",
	"reports-go-cache-savings",
	"reports-go-budget-forecast",
	"reports-go-idle-keys",
	"reports-go-reconciliation",
	"reports-go-standard-prices",
	"reports-go-gateway-delta",
];

describe("Reports nav & landing consistency (Phase 9)", () => {
	it("lists every reports page under the sidebar Reports submenu", () => {
		const { result } = renderHook(() => useNavItems());
		const reportsItems = result.current.items.filter((item) => item.url === "/workspace/reports");
		expect(reportsItems.length).toBeGreaterThan(0);
		for (const item of reportsItems) {
			const urls = (item.subItems ?? []).map((sub) => sub.url);
			expect(urls).toEqual(expect.arrayContaining(expectedUrls));
		}
	});

	it("renders a landing card for every reports page", () => {
		render(<ReportsLanding />);
		for (const testId of expectedLandingTestIds) {
			expect(screen.getByTestId(testId)).toBeTruthy();
		}
	});
});