// @vitest-environment jsdom
//
// Phase 5 — admin key-request decision dialog. Pins the paired grant rule
// (budget_limit + reset_duration must be filled together; either alone is
// rejected inline before the mutation fires) and the mandatory rejection
// reason.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { KeyRequestDecisionDialog } from "@/app/workspace/governance/key-requests/views/keyRequestDecisionDialog";
import type { KeyRequest } from "@/lib/store/apis/keyRequestsApi";
import { approveKeyRequestSchema, rejectKeyRequestSchema } from "@/lib/types/schemas";

// Radix Select calls scrollIntoView when the option list opens; jsdom lacks it.
if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
	Element.prototype.scrollIntoView = () => {};
}

const extendQuotaRequest: KeyRequest = {
	id: "kr-1",
	user_id: "u-1",
	team_id: "t-1",
	team_name: "Platform",
	kind: "extend_quota",
	purpose: "More budget for evals",
	status: "pending",
	created_at: "2026-12-24T00:00:00Z",
	updated_at: "2026-12-24T00:00:00Z",
};

const requestedQuotaRequest: KeyRequest = {
	...extendQuotaRequest,
	id: "kr-2",
	budget_limit: 100,
	reset_duration: "1M",
};

describe("approveKeyRequestSchema — paired grant validation", () => {
	it("accepts both fields empty (status-only approval)", () => {
		expect(approveKeyRequestSchema.safeParse({ budget_limit: "", reset_duration: "" }).success).toBe(true);
	});

	it("rejects a budget_limit without reset_duration", () => {
		const result = approveKeyRequestSchema.safeParse({ budget_limit: "10", reset_duration: "" });
		expect(result.success).toBe(false);
		expect(result.error?.issues[0]?.path).toEqual(["reset_duration"]);
	});

	it("rejects a reset_duration without budget_limit", () => {
		const result = approveKeyRequestSchema.safeParse({ budget_limit: "", reset_duration: "1M" });
		expect(result.success).toBe(false);
		expect(result.error?.issues[0]?.path).toEqual(["budget_limit"]);
	});

	it("rejects a non-positive budget_limit even when paired", () => {
		expect(approveKeyRequestSchema.safeParse({ budget_limit: "0", reset_duration: "1M" }).success).toBe(false);
		expect(approveKeyRequestSchema.safeParse({ budget_limit: "-5", reset_duration: "1M" }).success).toBe(false);
	});

	it("accepts a positive paired grant", () => {
		expect(approveKeyRequestSchema.safeParse({ budget_limit: "25.5", reset_duration: "1M" }).success).toBe(true);
	});
});

describe("rejectKeyRequestSchema", () => {
	it("requires a non-empty decision_note", () => {
		expect(rejectKeyRequestSchema.safeParse({ decision_note: "   " }).success).toBe(false);
		expect(rejectKeyRequestSchema.safeParse({ decision_note: "Not needed" }).success).toBe(true);
	});
});

describe("KeyRequestDecisionDialog", () => {
	it("shows an inline error and does not call onApprove when only budget_limit is filled", async () => {
		const onApprove = vi.fn();
		render(
			<KeyRequestDecisionDialog
				open
				onOpenChange={() => {}}
				mode="approve"
				request={extendQuotaRequest}
				onApprove={onApprove}
				onReject={() => {}}
			/>,
		);
		fireEvent.change(screen.getByTestId("key-request-budget-limit"), { target: { value: "10" } });
		fireEvent.click(screen.getByTestId("key-request-approve-submit"));
		await waitFor(() => {
			const error = screen.getByTestId("key-request-reset-duration-error").textContent ?? "";
			expect(error.length).toBeGreaterThan(0);
		});
		expect(onApprove).not.toHaveBeenCalled();
	});

	it("prefills budget_limit and reset_duration from the request and submits them on direct approval", async () => {
		const onApprove = vi.fn();
		render(
			<KeyRequestDecisionDialog
				open
				onOpenChange={() => {}}
				mode="approve"
				request={requestedQuotaRequest}
				onApprove={onApprove}
				onReject={() => {}}
			/>,
		);
		expect((screen.getByTestId("key-request-budget-limit") as HTMLInputElement).value).toBe("100");
		expect(screen.getByTestId("key-request-prefill-hint")).toBeTruthy();
		expect(screen.queryByTestId("key-request-no-grant-warning")).toBeNull();

		fireEvent.click(screen.getByTestId("key-request-approve-submit"));
		await waitFor(() => {
			expect(onApprove).toHaveBeenCalledTimes(1);
		});
		const payload = onApprove.mock.calls[0][0];
		expect(payload.budget_limit).toBe(100);
		expect(payload.reset_duration).toBe("1M");
	});

	it("warns when a budgeted request is approved with no grant", async () => {
		const onApprove = vi.fn();
		render(
			<KeyRequestDecisionDialog
				open
				onOpenChange={() => {}}
				mode="approve"
				request={requestedQuotaRequest}
				onApprove={onApprove}
				onReject={() => {}}
			/>,
		);
		fireEvent.keyDown(screen.getByTestId("key-request-reset-duration"), { key: "ArrowDown" });
		fireEvent.click(await screen.findByTestId("key-request-reset-duration-none"));
		fireEvent.change(screen.getByTestId("key-request-budget-limit"), { target: { value: "" } });

		await waitFor(() => {
			expect(screen.getByTestId("key-request-no-grant-warning")).toBeTruthy();
		});

		fireEvent.click(screen.getByTestId("key-request-approve-submit"));
		await waitFor(() => {
			expect(onApprove).toHaveBeenCalledTimes(1);
		});
		const payload = onApprove.mock.calls[0][0];
		expect(payload.budget_limit).toBeUndefined();
		expect(payload.reset_duration).toBeUndefined();
	});

	it("shows an inline error and does not call onReject without a decision note", async () => {
		const onReject = vi.fn();
		render(
			<KeyRequestDecisionDialog
				open
				onOpenChange={() => {}}
				mode="reject"
				request={extendQuotaRequest}
				onApprove={() => {}}
				onReject={onReject}
			/>,
		);
		fireEvent.click(screen.getByTestId("key-request-reject-submit"));
		await waitFor(() => {
			const error = screen.getByTestId("key-request-decision-note-error").textContent ?? "";
			expect(error.length).toBeGreaterThan(0);
		});
		expect(onReject).not.toHaveBeenCalled();

		fireEvent.change(screen.getByTestId("key-request-decision-note"), { target: { value: "Not approved for this cycle" } });
		fireEvent.click(screen.getByTestId("key-request-reject-submit"));
		await waitFor(() => {
			expect(onReject).toHaveBeenCalledWith("Not approved for this cycle");
		});
	});
});