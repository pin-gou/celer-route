// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	lastParams: undefined as undefined | Record<string, unknown>,
	teamQuery: null as string | null,
	setTeamParam: vi.fn(),
	rows: [
		{
			id: "audit-1",
			actor_type: "member",
			actor_id: "u-owner",
			actor_email: "owner@example.com",
			action: "invitation.create",
			target_type: "invitation",
			target_id: "inv-1",
			team_id: "team-a",
			summary: "created invitation",
			before_json: null,
			after_json: '{"role_in_team":"member"}',
			request_id: "req-1",
			ip: "127.0.0.1",
			created_at: "2026-12-26T00:00:00Z",
		},
	],
}));

vi.mock("@/lib/store", () => ({
	useListAuditLogsQuery: (params: Record<string, unknown>) => {
		mocks.lastParams = params;
		return {
			data: { audit_logs: mocks.rows, total: 1, limit: 50, offset: 0 },
			isLoading: false,
			isFetching: false,
			isError: false,
			error: undefined,
			refetch: vi.fn(),
		};
	},
	useGetAuditLogQuery: () => ({ data: { audit_log: mocks.rows[0] }, isFetching: false }),
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	const React = await import("react");
	return {
		...actual,
		useQueryState: () => {
			const [value, setValue] = React.useState<string | null>(mocks.teamQuery);
			return [
				value,
				(next: string | null) => {
					mocks.setTeamParam(next);
					mocks.teamQuery = next;
					setValue(next);
				},
			];
		},
	};
});

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string, opts?: Record<string, unknown>) => (opts ? key.replace(/\{\{(\w+)\}\}/g, (_m, k) => String(opts[k] ?? "")) : key),
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

import AuditLogsView from "@/app/workspace/audit/views/auditLogsView";

describe("AuditLogsView", () => {
	it("renders audit rows with snake_case fields and applies filters", () => {
		mocks.teamQuery = null;
		render(<AuditLogsView />);
		expect(screen.getByTestId("audit-logs-view")).toBeTruthy();
		expect(screen.getByTestId("audit-log-row-audit-1").textContent).toContain("invitation.create");
		expect(screen.getByTestId("audit-log-row-audit-1").textContent).toContain("owner@example.com");

		fireEvent.change(screen.getByTestId("audit-logs-filter-action"), { target: { value: "invitation.*" } });
		fireEvent.change(screen.getByTestId("audit-logs-filter-team-id"), { target: { value: "team-a" } });
		fireEvent.click(screen.getByTestId("audit-logs-apply-filters"));
		expect(mocks.lastParams).toMatchObject({ action: "invitation.*", team_id: "team-a", limit: 50, offset: 0 });
	});

	it("prefilters by the team_id query param from a team-scoped link", () => {
		mocks.teamQuery = "team-9";
		render(<AuditLogsView />);
		expect((screen.getByTestId("audit-logs-filter-team-id") as HTMLInputElement).value).toBe("team-9");
		expect(mocks.lastParams).toMatchObject({ team_id: "team-9", limit: 50, offset: 0 });
	});
});