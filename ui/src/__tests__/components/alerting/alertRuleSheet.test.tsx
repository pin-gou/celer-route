// @vitest-environment jsdom
//
// Phase 3 (R1 + T3/K5) — alert rule sheet: canonical backend enums, entity
// selectors for scope/channel, inline validation (no window.alert / silent
// fallback) and webhook subscription hints.
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import type { AlertRule } from "@/lib/store/apis/alertingApi";

const mocks = vi.hoisted(() => ({
	onSubmit: vi.fn(),
	endpoints: {} as Record<string, { id: string; name: string; url: string; events: string[]; disabled: boolean }>,
}));

vi.mock("@/lib/store", () => ({
	useGetWebhookEndpointQuery: (id: string) => ({
		data: id ? mocks.endpoints[id] : undefined,
		isLoading: false,
		isError: false,
		error: undefined,
	}),
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error ?? "")),
}));

vi.mock("@/components/entitySelectors/teamSelector", () => ({
	TeamSelector: ({
		value,
		onChange,
		fallbackOption,
	}: {
		value: string;
		onChange: (value: string) => void;
		fallbackOption?: { value: string; label: string } | null;
	}) => (
		<button
			type="button"
			data-testid="mock-team-selector"
			data-value={value}
			data-fallback={fallbackOption?.value ?? ""}
			onClick={() => onChange("team-1")}
		>
			{value || "none"}
		</button>
	),
}));

vi.mock("@/components/entitySelectors/customerSelector", () => ({
	CustomerSelector: ({ value, onChange }: { value: string; onChange: (value: string) => void }) => (
		<button type="button" data-testid="mock-customer-selector" data-value={value} onClick={() => onChange("customer-1")}>
			{value || "none"}
		</button>
	),
}));

vi.mock("@/components/entitySelectors/virtualKeySelector", () => ({
	VirtualKeySelector: ({ value, onChange }: { value: string; onChange: (value: string) => void }) => (
		<button type="button" data-testid="mock-virtual-key-selector" data-value={value} onClick={() => onChange("vk-1")}>
			{value || "none"}
		</button>
	),
}));

vi.mock("@/components/entitySelectors/userSelector", () => ({
	UserSelector: ({
		value,
		onChange,
		fallbackOption,
	}: {
		value: string;
		onChange: (value: string) => void;
		fallbackOption?: { value: string; label: string } | null;
	}) => (
		<button
			type="button"
			data-testid="mock-user-selector"
			data-value={value}
			data-fallback={fallbackOption?.value ?? ""}
			onClick={() => onChange("user-1")}
		>
			{value || "none"}
		</button>
	),
}));

vi.mock("@/components/entitySelectors/modelConfigSelector", () => ({
	ModelConfigSelector: ({ value, onChange }: { value: string; onChange: (value: string) => void }) => (
		<button type="button" data-testid="mock-model-selector" data-value={value} onClick={() => onChange("mc-1")}>
			{value || "none"}
		</button>
	),
}));

vi.mock("@/components/entitySelectors/webhookEndpointSelector", () => ({
	WebhookEndpointSelector: ({ value, onChange }: { value: string; onChange: (value: string) => void }) => (
		<button type="button" data-testid="mock-webhook-selector" data-value={value} onClick={() => onChange("wh-1")}>
			{value || "none"}
		</button>
	),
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
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

import { AlertRuleSheet } from "@/app/workspace/alerting/views/alertRuleSheet";

// Radix Select calls scrollIntoView when the option list opens; jsdom lacks it.
if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
	Element.prototype.scrollIntoView = () => {};
}

async function selectOption(testId: string, optionText: string) {
	const trigger = screen.getByTestId(testId);
	fireEvent.keyDown(trigger, { key: "ArrowDown" });
	const option = await waitFor(() => {
		const match = screen.getAllByRole("option").find((el) => (el.textContent ?? "").includes(optionText));
		if (!match) throw new Error(`option ${optionText} not found`);
		return match;
	});
	fireEvent.click(option);
}

async function openOptions(testId: string) {
	const trigger = screen.getByTestId(testId);
	fireEvent.keyDown(trigger, { key: "ArrowDown" });
	await waitFor(() => expect(screen.getAllByRole("option").length).toBeGreaterThan(0));
	return screen.getAllByRole("option").map((el) => el.textContent ?? "");
}

describe("AlertRuleSheet (Phase 3)", () => {
	beforeEach(() => {
		mocks.onSubmit.mockReset();
		mocks.onSubmit.mockResolvedValue(undefined);
		mocks.endpoints = {
			"wh-1": {
				id: "wh-1",
				name: "Ops webhook",
				url: "https://ops.example.com/hook",
				events: ["alert.budget_threshold", "alert.spend_rate", "alert.error_rate"],
				disabled: false,
			},
		};
	});

	it("submits canonical metric/comparison/status/channel/scope values", async () => {
		render(<AlertRuleSheet open onOpenChange={vi.fn()} rule={null} onSubmit={mocks.onSubmit} isSubmitting={false} />);

		expect(screen.queryByRole("combobox", { name: /slack|smtp/i })).toBeNull();

		fireEvent.change(screen.getByTestId("alerting-name"), { target: { value: "Budget threshold" } });
		await selectOption("alerting-scope-type", "scope_team");
		fireEvent.click(screen.getByTestId("mock-team-selector"));
		await selectOption("alerting-metric", "metric_budget_usage_amount");
		fireEvent.change(screen.getByTestId("alerting-threshold"), { target: { value: "500" } });
		await selectOption("alerting-comparison", "comparison_lte");
		fireEvent.change(screen.getByTestId("alerting-cooldown"), { target: { value: "30" } });
		await selectOption("alerting-status", "status_disabled");
		fireEvent.click(screen.getByTestId("mock-webhook-selector"));

		fireEvent.click(screen.getByTestId("alerting-submit"));

		await waitFor(() => expect(mocks.onSubmit).toHaveBeenCalledTimes(1));
		expect(mocks.onSubmit).toHaveBeenCalledWith({
			name: "Budget threshold",
			scope_type: "team",
			scope_id: "team-1",
			metric: "budget_usage_amount",
			threshold: 500,
			comparison: "lte",
			cooldown_minutes: 30,
			status: "disabled",
			channels: [{ type: "webhook", webhook_id: "wh-1" }],
		});
		const payload = mocks.onSubmit.mock.calls[0][0];
		expect(payload.channels[0]).not.toHaveProperty("target");
	});

	it("only offers canonical metric, comparison and status options", async () => {
		render(<AlertRuleSheet open onOpenChange={vi.fn()} rule={null} onSubmit={mocks.onSubmit} isSubmitting={false} />);

		const metrics = await openOptions("alerting-metric");
		expect(metrics).toEqual(["metric_budget_usage_percent", "metric_budget_usage_amount", "metric_spend_rate", "metric_error_rate"]);
		fireEvent.keyDown(screen.getByTestId("alerting-metric"), { key: "Escape" });

		const comparisons = await openOptions("alerting-comparison");
		expect(comparisons).toEqual(["comparison_gte", "comparison_lte"]);
		fireEvent.keyDown(screen.getByTestId("alerting-comparison"), { key: "Escape" });

		const statuses = await openOptions("alerting-status");
		expect(statuses).toEqual(["status_enabled", "status_disabled"]);
		fireEvent.keyDown(screen.getByTestId("alerting-status"), { key: "Escape" });
	});

	it("shows inline errors for missing/invalid fields and never calls window.alert", async () => {
		const alertSpy = vi.spyOn(window, "alert").mockImplementation(() => {});
		render(<AlertRuleSheet open onOpenChange={vi.fn()} rule={null} onSubmit={mocks.onSubmit} isSubmitting={false} />);

		fireEvent.change(screen.getByTestId("alerting-threshold"), { target: { value: "not-a-number" } });
		fireEvent.change(screen.getByTestId("alerting-cooldown"), { target: { value: "not-a-number" } });
		fireEvent.click(screen.getByTestId("alerting-submit"));

		expect(await screen.findByTestId("alerting-name-error")).toBeTruthy();
		expect(await screen.findByTestId("alerting-threshold-error")).toBeTruthy();
		expect(await screen.findByTestId("alerting-cooldown-error")).toBeTruthy();
		expect(await screen.findByTestId("alerting-channel-0-error")).toBeTruthy();
		expect(mocks.onSubmit).not.toHaveBeenCalled();
		expect(alertSpy).not.toHaveBeenCalled();

		// A valid name + numbers still needs a scope entity for non-global scopes.
		fireEvent.change(screen.getByTestId("alerting-name"), { target: { value: "Scoped rule" } });
		fireEvent.change(screen.getByTestId("alerting-threshold"), { target: { value: "80" } });
		fireEvent.change(screen.getByTestId("alerting-cooldown"), { target: { value: "15" } });
		fireEvent.click(screen.getByTestId("mock-webhook-selector"));
		await selectOption("alerting-scope-type", "scope_team");
		fireEvent.click(screen.getByTestId("alerting-submit"));
		expect(await screen.findByTestId("alerting-scope-id-error")).toBeTruthy();
		expect(mocks.onSubmit).not.toHaveBeenCalled();
		alertSpy.mockRestore();
	});

	it("uses entity selectors for scope and webhook channel, and prefills editing rows", () => {
		const rule: AlertRule = {
			id: "rule-1",
			name: "Existing rule",
			scope_type: "team",
			scope_id: "team-9",
			metric: "budget_usage_percent",
			threshold: 90,
			comparison: "gte",
			cooldown_minutes: 60,
			status: "enabled",
			channels: [{ type: "webhook", webhook_id: "wh-existing" }],
			created_at: "2026-01-01T00:00:00Z",
			updated_at: "2026-01-01T00:00:00Z",
		};
		render(<AlertRuleSheet open onOpenChange={vi.fn()} rule={rule} onSubmit={mocks.onSubmit} isSubmitting={false} />);

		const scopeWrapper = screen.getByTestId("alerting-scope-id");
		expect(within(scopeWrapper).getByTestId("mock-team-selector").getAttribute("data-fallback")).toBe("team-9");
		expect(within(scopeWrapper).queryByPlaceholderText("UUID")).toBeNull();
		expect(screen.getByTestId("mock-webhook-selector").getAttribute("data-value")).toBe("wh-existing");
	});

	it("supports user/model scopes through entity selectors and spend_rate/error_rate metrics", async () => {
		render(<AlertRuleSheet open onOpenChange={vi.fn()} rule={null} onSubmit={mocks.onSubmit} isSubmitting={false} />);
		fireEvent.change(screen.getByTestId("alerting-name"), { target: { value: "User spend rate" } });
		await selectOption("alerting-scope-type", "scope_user");
		fireEvent.click(screen.getByTestId("mock-user-selector"));
		await selectOption("alerting-metric", "metric_spend_rate");
		fireEvent.change(screen.getByTestId("alerting-threshold"), { target: { value: "5" } });
		fireEvent.change(screen.getByTestId("alerting-cooldown"), { target: { value: "10" } });
		fireEvent.click(screen.getByTestId("mock-webhook-selector"));
		fireEvent.click(screen.getByTestId("alerting-submit"));
		await waitFor(() => expect(mocks.onSubmit).toHaveBeenCalledTimes(1));
		expect(mocks.onSubmit).toHaveBeenCalledWith(
			expect.objectContaining({
				scope_type: "user",
				scope_id: "user-1",
				metric: "spend_rate",
			}),
		);

		mocks.onSubmit.mockReset();
		mocks.onSubmit.mockResolvedValue(undefined);
		await selectOption("alerting-scope-type", "scope_model");
		fireEvent.click(screen.getByTestId("mock-model-selector"));
		fireEvent.click(screen.getByTestId("alerting-submit"));
		await waitFor(() => expect(mocks.onSubmit).toHaveBeenCalledTimes(1));
		expect(mocks.onSubmit).toHaveBeenCalledWith(
			expect.objectContaining({
				scope_type: "model",
				scope_id: "mc-1",
			}),
		);
	});

	it("warns when the selected webhook endpoint is not subscribed or disabled", async () => {
		mocks.endpoints["wh-1"] = {
			id: "wh-1",
			name: "Ops webhook",
			url: "https://ops.example.com/hook",
			events: ["async_job.completed"],
			disabled: false,
		};
		const { unmount } = render(<AlertRuleSheet open onOpenChange={vi.fn()} rule={null} onSubmit={mocks.onSubmit} isSubmitting={false} />);
		fireEvent.click(screen.getByTestId("mock-webhook-selector"));
		expect(await screen.findByTestId("alerting-channel-0-hint")).toBeTruthy();
		expect(screen.getByTestId("alerting-channel-0-hint").textContent).toContain("channelHintNotSubscribed");
		unmount();

		mocks.endpoints["wh-1"] = {
			id: "wh-1",
			name: "Disabled webhook",
			url: "https://ops.example.com/hook",
			events: ["alert.budget_threshold"],
			disabled: true,
		};
		render(<AlertRuleSheet open onOpenChange={vi.fn()} rule={null} onSubmit={mocks.onSubmit} isSubmitting={false} />);
		fireEvent.click(screen.getByTestId("mock-webhook-selector"));
		expect(await screen.findByTestId("alerting-channel-0-hint")).toBeTruthy();
		expect(screen.getByTestId("alerting-channel-0-hint").textContent).toContain("channelHintDisabled");
	});
});