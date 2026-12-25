// @vitest-environment jsdom
//
// Phase 4 (R2 UI) — webhooks list shows localized event labels and calls out
// endpoints that are subscribed to alert events.
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import type { WebhookEndpoint } from "@/lib/types/webhooks";

const mocks = vi.hoisted(() => ({
	listResult: undefined as unknown,
	queryState: { q: "", event: [] as string[], status: [] as string[], offset: 0 },
}));

vi.mock("@/lib/store", () => ({
	useGetWebhookEndpointsQuery: () => mocks.listResult,
	useUpdateWebhookEndpointMutation: () => [vi.fn(), { isLoading: false }],
	useDeleteWebhookEndpointMutation: () => [vi.fn(), { isLoading: false }],
	useRotateWebhookEndpointSecretMutation: () => [vi.fn(), { isLoading: false }],
	useTestWebhookEndpointMutation: () => [vi.fn()],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error ?? "")),
}));

vi.mock("@/lib/rbac", () => ({
	RbacResource: { Governance: "governance" },
	RbacOperation: { Create: "create", Update: "update", Delete: "delete" },
	useRbac: () => true,
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	return {
		...actual,
		useQueryStates: () => [mocks.queryState, vi.fn()],
	};
});

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
}));

vi.mock("@/app/workspace/webhooks/views/webhookSheet", () => ({
	WebhookSheet: () => null,
}));
vi.mock("@/app/workspace/webhooks/views/webhookDetailsSheet", () => ({
	WebhookDetailsSheet: () => null,
}));
vi.mock("@/app/workspace/webhooks/dialogs/webhookSecretDialog", () => ({
	WebhookSecretDialog: () => null,
}));
vi.mock("@/app/workspace/webhooks/views/webhooksFilterBar", () => ({
	default: () => null,
}));
vi.mock("@/app/workspace/webhooks/views/webhooksEmptyState", () => ({
	WebhooksEmptyState: () => null,
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string, opts?: Record<string, unknown>) => {
				if (opts && Object.keys(opts).length > 0) {
					return `${key}:${Object.values(opts).join("/")}`;
				}
				return key;
			},
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children?: ReactNode }) => children,
	};
});

import WebhooksView from "@/app/workspace/webhooks/views/webhooksView";

const endpoint: WebhookEndpoint = {
	id: "wh-1",
	name: "Alert hook",
	url: "https://hooks.example.com/alert",
	events: ["async_job.completed", "alert.budget_threshold", "alert.spend_rate", "alert.error_rate", "budget.exceeded"],
	include_response: false,
	allow_private_network: false,
	disabled: false,
	consecutive_failures: 0,
	created_at: "2026-01-01T00:00:00Z",
	updated_at: "2026-01-01T00:00:00Z",
};

describe("WebhooksView alert subscriptions (Phase 4)", () => {
	beforeEach(() => {
		mocks.queryState = { q: "", event: [], status: [], offset: 0 };
		mocks.listResult = {
			data: { endpoints: [endpoint], count: 1, total_count: 1, limit: 25, offset: 0 },
			isLoading: false,
			isFetching: false,
			isError: false,
			error: undefined,
			refetch: vi.fn(),
		};
	});

	it("renders localized event labels and an alert-subscription summary", () => {
		render(<WebhooksView />);

		const row = screen.getByTestId("webhook-row-Alert hook");
		expect(row.textContent).toContain("events.async_job_completed.label");
		expect(row.textContent).toContain("events.alert_budget_threshold.label");
		expect(row.textContent).toContain("events.budget_exceeded.label");
		expect(row.textContent).not.toContain("alert.budget_threshold");

		const summary = screen.getByTestId("webhook-alert-subscription-Alert hook");
		expect(summary.textContent).toContain("events.alertSubscriptions:4");
	});
});