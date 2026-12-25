// @vitest-environment jsdom
//
// Phase 8 (T4) — event detail: readable attribution, recovery duration,
// real delivery outcomes/failure reasons, and orphan rule handling.
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import type { AlertEvent } from "@/lib/store/apis/alertingApi";

const mocks = vi.hoisted(() => ({
	result: {
		data: undefined as AlertEvent | undefined,
		isLoading: false,
		isError: false,
		error: undefined as unknown,
		refetch: vi.fn(),
	},
}));

vi.mock("@/lib/store", () => ({
	useGetAlertEventQuery: () => mocks.result,
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error ?? "")),
}));

vi.mock("@tanstack/react-router", () => ({
	useParams: () => ({ eventId: "ev-1" }),
	Link: ({
		to,
		params,
		search,
		children,
		...rest
	}: {
		to?: string;
		params?: Record<string, string>;
		search?: Record<string, string>;
		children?: ReactNode;
	}) => {
		const resolved = (to ?? "").replace(/\$\w+/g, (k) => params?.[k.slice(1)] ?? k);
		const query = search ? `?${new URLSearchParams(search).toString()}` : "";
		return (
			<a href={`${resolved}${query}`} {...rest}>
				{children}
			</a>
		);
	},
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string, opts?: Record<string, unknown>) => {
				if (opts && Object.keys(opts).length > 0) return `${key}:${Object.values(opts).join("/")}`;
				return key;
			},
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

import AlertEventDetailView from "@/app/workspace/alerting/events/$eventId/views/alertEventDetailView";

const baseEvent: AlertEvent = {
	id: "ev-1",
	rule_id: "rule-1",
	rule_name: "Team budget",
	scope_type: "team",
	scope_id: "team-1",
	scope_name: "Team Alpha",
	metric: "spend_rate",
	event: "alert.spend_rate",
	metric_value: 12.5,
	threshold: 10,
	message: "Spend rate too high",
	delivery_status: "delivered",
	triggered_at: "2026-01-02T03:00:00Z",
	resolved_at: "2026-01-02T04:30:00Z",
	delivery_results: [
		{
			webhook_id: "run-1",
			endpoint_name: "Ops Hook",
			attempts: 3,
			status: "exhausted",
			status_code: 500,
			error: "receiver responded 500",
		},
	],
};

describe("AlertEventDetailView (Phase 8)", () => {
	beforeEach(() => {
		mocks.result = { data: baseEvent, isLoading: false, isError: false, error: undefined, refetch: vi.fn() };
	});

	it("renders metric units, readable scope, recovery duration, rule link and real delivery failure", () => {
		render(<AlertEventDetailView />);

		expect(screen.getByTestId("alert-event-detail")).toBeTruthy();
		expect(screen.getByTestId("alert-event-detail-value").textContent).toContain("$12.50/h");
		expect(screen.getByTestId("alert-event-detail-scope-name").textContent).toBe("Team Alpha");
		expect(screen.getByTestId("alert-event-detail-duration").textContent).toContain("eventDetail_durationHoursMinutes");
		expect(screen.getByTestId("alert-event-detail-rule-link").getAttribute("href")).toBe("/workspace/alerting/rule-1");
		const delivery = screen.getByTestId("alert-event-detail-delivery");
		expect(delivery.textContent).toContain("delivery_delivered");
		expect(delivery.textContent).toContain("Ops Hook");
		expect(delivery.textContent).toContain("deliveryResult_exhausted");
		expect(delivery.textContent).toContain("receiver responded 500");
		expect(delivery.textContent).toContain("HTTP 500");
		expect(screen.getByTestId("alert-event-detail").textContent).not.toContain("undefined");
		expect(screen.getByTestId("alert-event-detail-message").textContent).toContain("eventMessage_alert_spend_rate");
		expect(screen.getByTestId("alert-event-detail-raw-message").textContent).toBe("Spend rate too high");
		expect(screen.getByText("timezoneNote")).toBeTruthy();
	});

	it("keeps orphan events readable after their rule is deleted", () => {
		mocks.result.data = { ...baseEvent, rule_deleted: true, rule_name: "" };
		render(<AlertEventDetailView />);

		expect(screen.getByTestId("alert-event-detail-orphan").textContent).toBe("ruleDeleted");
		expect(screen.getByTestId("alert-event-detail-orphan-id").textContent).toContain("rule-1");
		expect(screen.queryByTestId("alert-event-detail-rule-link")).toBeNull();
		expect(screen.getByTestId("alert-event-detail-value").textContent).toContain("$12.50/h");
	});

	it("shows an error state instead of an empty page when loading fails", () => {
		mocks.result = { data: undefined, isLoading: false, isError: true, error: new Error("boom"), refetch: vi.fn() };
		render(<AlertEventDetailView />);

		const err = screen.getByTestId("alert-event-detail-error");
		expect(err.textContent).toContain("eventDetail_loadFailed");
		expect(err.textContent).toContain("error_requestFailed");
		expect(err.textContent).not.toContain("boom");
		expect(err.querySelector("p")?.getAttribute("title")).toContain("boom");
		expect(screen.getByTestId("alert-event-detail-retry")).toBeTruthy();
	});
});