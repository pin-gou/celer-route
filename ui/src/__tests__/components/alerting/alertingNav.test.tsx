// @vitest-environment jsdom
//
// Phase 8 (T1) — alerting navigation is unified into one top-level section
// with alert-rules and event-center sub-items instead of duplicating an entry
// under Observability.
import { renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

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

import { useNavItems } from "@/hooks/useNavItems";

describe("Alerting navigation (Phase 8)", () => {
	it("exposes one alerting section with rules and event center sub-items", () => {
		const { result } = renderHook(() => useNavItems());
		const alertingItems = result.current.items.filter((item) => item.url === "/workspace/alerting");
		expect(alertingItems).toHaveLength(1);
		expect(alertingItems[0].subItems?.map((sub) => sub.url)).toEqual(["/workspace/alerting", "/workspace/alerting/events"]);

		const observability = result.current.items.find((item) => item.url === "/workspace/logs");
		const observabilityUrls = (observability?.subItems ?? []).map((sub) => sub.url);
		expect(observabilityUrls).not.toContain("/workspace/alerting");
	});
});