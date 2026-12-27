// @vitest-environment jsdom
//
// J3 — team workspace invitation tab: localized effective status + resendable
// hint, status filter query parameter, multi-email batch creation with per-item
// results, partial-failure preservation and retry of failed rows.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	queryParams: [] as Array<{ teamID: string; status?: string }>,
	listData: {
		invitations: [
			{
				id: "inv-expired-resendable",
				team_id: "team-a",
				email: "past@example.com",
				role_in_team: "member",
				status: "expired",
				resendable: true,
				token: "tok-expired",
				expires_at: "2026-12-01T00:00:00Z",
				created_at: "2026-11-24T00:00:00Z",
				email_status: "disabled",
			},
			{
				id: "inv-accepted",
				team_id: "team-a",
				email: "done@example.com",
				role_in_team: "member",
				status: "accepted",
				resendable: false,
				expires_at: "2026-12-10T00:00:00Z",
				created_at: "2026-12-01T00:00:00Z",
			},
		],
		total: 2,
		limit: 50,
		offset: 0,
	},
	batch: vi.fn(),
	single: vi.fn(),
	resend: vi.fn(),
	revoke: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
	toastWarning: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useListMemberTeamInvitationsQuery: (params: { teamID: string; status?: string }) => {
		mocks.queryParams.push(params);
		return {
			data: mocks.listData,
			isLoading: false,
			isFetching: false,
			error: undefined,
			refetch: vi.fn(),
		};
	},
	useCreateMemberTeamInvitationMutation: () => [mocks.single, { isLoading: false }],
	useBatchCreateMemberTeamInvitationsMutation: () => [mocks.batch, { isLoading: false }],
	useResendMemberTeamInvitationMutation: () => [mocks.resend, { isLoading: false }],
	useRevokeMemberTeamInvitationMutation: () => [mocks.revoke, { isLoading: false }],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

vi.mock("@/hooks/useCopyToClipboard", () => ({
	useCopyToClipboard: () => ({ copy: vi.fn() }),
}));

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string, opts?: Record<string, unknown>) => {
			let out = key;
			if (opts) {
				for (const [k, v] of Object.entries(opts)) {
					out = out.split(`{{${k}}}`).join(String(v));
				}
				if (opts.defaultValue) out = String(opts.defaultValue);
			}
			return out;
		},
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

vi.mock("sonner", () => ({
	toast: {
		success: (...args: unknown[]) => mocks.toastSuccess(...args),
		error: (...args: unknown[]) => mocks.toastError(...args),
		warning: (...args: unknown[]) => mocks.toastWarning(...args),
	},
}));

import TeamWorkspaceInvitationsTab from "@/app/member/teams/$teamId/views/teamWorkspaceInvitationsTab";

describe("TeamWorkspaceInvitationsTab (J3)", () => {
	beforeEach(() => {
		mocks.queryParams = [];
		mocks.batch.mockReset();
		mocks.single.mockReset();
		mocks.resend.mockReset();
		mocks.revoke.mockReset();
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
		mocks.toastWarning.mockReset();
	});

	it("renders localized effective status badges and resendable expired actions", () => {
		render(<TeamWorkspaceInvitationsTab teamID="team-a" myRole="owner" />);
		expect(screen.getByTestId("member-team-invitation-status-inv-expired-resendable").textContent).toBe("expired");
		expect(screen.getByTestId("member-team-invitation-resendable-hint-inv-expired-resendable")).toBeTruthy();
		expect(screen.getByTestId("member-team-invitation-resend-inv-expired-resendable")).toBeTruthy();
		expect(screen.getByTestId("member-team-invitation-status-inv-accepted").textContent).toBe("accepted");
		expect(screen.queryByTestId("member-team-invitation-resend-inv-accepted")).toBeNull();
		expect(mocks.queryParams[0]).toEqual({ teamID: "team-a", status: undefined });
	});

	it("submits multiple emails in one batch and preserves successes while retrying a failed item", async () => {
		mocks.batch
			.mockReturnValueOnce({
				unwrap: () =>
					Promise.resolve({
						results: [
							{ ok: true, email: "a@example.com", role: "member", token: "tok-a", link: "/invite/tok-a", email_status: "disabled" },
							{ ok: false, email: "b@example.com", role: "member", code: "already_member", status_code: 409, reason: "Already a member" },
						],
						total: 2,
						succeeded: 1,
						failed: 1,
					}),
			})
			.mockReturnValueOnce({
				unwrap: () =>
					Promise.resolve({
						results: [
							{ ok: true, email: "b@example.com", role: "member", token: "tok-b", link: "/invite/tok-b", email_status: "disabled" },
						],
						total: 1,
						succeeded: 1,
						failed: 0,
					}),
			});

		render(<TeamWorkspaceInvitationsTab teamID="team-a" myRole="owner" />);
		fireEvent.click(screen.getByTestId("member-team-invitations-create"));
		const input = screen.getByTestId("member-team-invitation-email-input");
		fireEvent.change(input, { target: { value: "a@example.com\nb@example.com" } });
		fireEvent.click(screen.getByTestId("member-team-invitation-submit"));

		await waitFor(() => {
			expect(mocks.batch).toHaveBeenCalledWith({
				teamID: "team-a",
				body: {
					invitees: [
						{ email: "a@example.com", role: "member" },
						{ email: "b@example.com", role: "member" },
					],
				},
			});
		});
		await waitFor(() => {
			expect(screen.getByTestId("member-team-invitations-batch-results")).toBeTruthy();
		});
		expect(mocks.toastWarning).toHaveBeenCalled();
		expect(screen.getByTestId("member-team-invitation-batch-result-state-0").textContent).toBe(
			"memberTeamWorkspace.invitations.batchItemSucceeded",
		);
		expect(screen.getByTestId("member-team-invitation-batch-result-state-1").textContent).toBe(
			"memberTeamWorkspace.invitations.batchItemFailed",
		);
		expect(screen.getByTestId("member-team-invitation-batch-result-reason-1").textContent).toBe("Already a member");

		// Retry only the failed item; the successful row must remain untouched.
		fireEvent.click(screen.getByTestId("member-team-invitation-batch-result-retry-1"));
		await waitFor(() => {
			expect(mocks.batch).toHaveBeenCalledTimes(2);
		});
		expect(mocks.batch.mock.calls[1][0]).toEqual({
			teamID: "team-a",
			body: { invitees: [{ email: "b@example.com", role: "member" }] },
		});
		await waitFor(() => {
			expect(screen.getByTestId("member-team-invitation-batch-result-state-1").textContent).toBe(
				"memberTeamWorkspace.invitations.batchItemSucceeded",
			);
		});
		expect(screen.getByTestId("member-team-invitation-batch-result-state-0").textContent).toBe(
			"memberTeamWorkspace.invitations.batchItemSucceeded",
		);
	});

	it("validates empty input and the batch limit before calling the API", async () => {
		render(<TeamWorkspaceInvitationsTab teamID="team-a" myRole="owner" />);
		fireEvent.click(screen.getByTestId("member-team-invitations-create"));
		fireEvent.click(screen.getByTestId("member-team-invitation-submit"));
		await waitFor(() => {
			expect(mocks.toastError).toHaveBeenCalledWith("memberTeamWorkspace.invitations.emailRequired");
		});
		expect(mocks.batch).not.toHaveBeenCalled();

		const tooMany = Array.from({ length: 51 }, (_, i) => `user${i}@example.com`).join("\n");
		fireEvent.change(screen.getByTestId("member-team-invitation-email-input"), { target: { value: tooMany } });
		fireEvent.click(screen.getByTestId("member-team-invitation-submit"));
		await waitFor(() => {
			expect(mocks.toastError).toHaveBeenCalledWith("memberTeamWorkspace.invitations.tooMany");
		});
		expect(mocks.batch).not.toHaveBeenCalled();
	});
});