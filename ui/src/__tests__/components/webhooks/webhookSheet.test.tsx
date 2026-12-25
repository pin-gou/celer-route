// @vitest-environment jsdom
//
// Phase 4 (R2 UI) — webhook endpoint sheet can select and submit all alert
// event subscriptions while keeping the legacy async job events, and the zod
// schema accepts the expanded enum while rejecting unknown event names.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	create: vi.fn(),
	update: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useCreateWebhookEndpointMutation: () => [mocks.create, { isLoading: false }],
	useUpdateWebhookEndpointMutation: () => [mocks.update, { isLoading: false }],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error ?? "")),
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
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

import { WebhookSheet } from "@/app/workspace/webhooks/views/webhookSheet";
import { webhookEndpointFormSchema } from "@/lib/types/schemas";

const ALERT_EVENTS = ["alert.budget_threshold", "alert.spend_rate", "alert.error_rate", "budget.exceeded"] as const;
const LEGACY_EVENTS = ["async_job.completed", "async_job.failed"] as const;

describe("WebhookSheet alert subscriptions (Phase 4)", () => {
	beforeEach(() => {
		mocks.create.mockReset();
		mocks.update.mockReset();
		mocks.create.mockReturnValue({
			unwrap: () => Promise.resolve({ endpoint: { name: "Alert hook" }, secret: "shh" }),
		});
	});

	it("offers legacy and alert event checkboxes and submits the four alert events", async () => {
		render(<WebhookSheet open endpoint={null} onClose={vi.fn()} onSecret={vi.fn()} />);

		for (const event of [...LEGACY_EVENTS, ...ALERT_EVENTS]) {
			expect(screen.getByTestId(`webhook-event-${event}-checkbox`)).toBeTruthy();
		}

		fireEvent.change(screen.getByTestId("webhook-name-input"), { target: { value: "Alert hook" } });
		fireEvent.change(screen.getByTestId("webhook-url-input"), { target: { value: "https://hooks.example.com/alert" } });
		for (const event of ALERT_EVENTS) {
			fireEvent.click(screen.getByTestId(`webhook-event-${event}-checkbox`));
		}
		fireEvent.click(screen.getByTestId("webhook-save-btn"));

		await waitFor(() => expect(mocks.create).toHaveBeenCalledTimes(1));
		const request = mocks.create.mock.calls[0][0] as { events: string[] };
		expect(request.events).toEqual(expect.arrayContaining([...ALERT_EVENTS]));
		expect(request.events).toEqual(expect.arrayContaining([...LEGACY_EVENTS]));
	});

	it("validates the expanded event enum in the shared zod schema", () => {
		const base = {
			name: "Alert hook",
			url: "https://hooks.example.com/alert",
			events: [...LEGACY_EVENTS, ...ALERT_EVENTS],
			include_response: false,
			allow_private_network: false,
		};
		expect(webhookEndpointFormSchema.safeParse(base).success).toBe(true);

		const invalid = webhookEndpointFormSchema.safeParse({ ...base, events: ["alert.unknown_event"] });
		expect(invalid.success).toBe(false);
		if (!invalid.success) {
			expect(invalid.error.issues[0]?.path).toEqual(["events", 0]);
		}

		const empty = webhookEndpointFormSchema.safeParse({ ...base, events: [] });
		expect(empty.success).toBe(false);
	});
});