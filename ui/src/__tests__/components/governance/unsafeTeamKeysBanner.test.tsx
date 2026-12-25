// @vitest-environment jsdom
//
// Phase 7 (R2/T2/K3/V3) — the unsafe-team-keys banner must surface loading and
// error states (never silently disappear), support viewing all rows and
// filtering by team, localize the remediation guidance, and deep-link rows
// straight into the edit sheet.
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	queryArgs: [] as Array<Record<string, unknown> | undefined>,
	queryResult: {} as {
		data?: {
			virtual_keys: Array<{
				virtual_key_id: string;
				name: string;
				owner: string;
				team_id: string;
				team_name: string;
				affected_providers: string[];
				created_at: string;
				updated_at: string;
			}>;
			count: number;
			total_count: number;
			limit: number;
			offset: number;
			note?: string;
		};
		isLoading?: boolean;
		isError?: boolean;
		error?: unknown;
		refetch?: ReturnType<typeof vi.fn>;
	},
	urlState: { unsafe_team_id: "", unsafe_show_all: "" } as Record<string, string>,
	setUrlState: vi.fn(),
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	return {
		...actual,
		useQueryStates: () => [mocks.urlState, mocks.setUrlState],
	};
});

vi.mock("@/lib/store", () => ({
	useGetUnsafeTeamVirtualKeysQuery: (args: Record<string, unknown>) => {
		mocks.queryArgs.push(args);
		return mocks.queryResult;
	},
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
		<div data-testid="mock-team-selector" data-value={value}>
			{fallbackOption && <span data-testid="mock-team-selector-fallback">{fallbackOption.label}</span>}
			<button type="button" data-testid="mock-team-selector-pick-team-2" onClick={() => onChange("team-2")}>
				pick
			</button>
		</div>
	),
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({ to, search, children, ...rest }: { to: string; search?: Record<string, string>; children?: ReactNode }) => {
		const query = search ? `?${new URLSearchParams(search).toString()}` : "";
		return (
			<a href={`${to}${query}`} {...rest}>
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

import UnsafeTeamKeysBanner from "@/app/workspace/virtual-keys/views/unsafeTeamKeysBanner";

const row = (id: string, teamId = "team-1", teamName = "Team One") => ({
	virtual_key_id: id,
	name: `Key ${id}`,
	owner: "team",
	team_id: teamId,
	team_name: teamName,
	affected_providers: ["openai"],
	created_at: "2026-01-01T00:00:00Z",
	updated_at: "2026-01-01T00:00:00Z",
});

describe("UnsafeTeamKeysBanner", () => {
	beforeEach(() => {
		mocks.queryArgs = [];
		mocks.setUrlState.mockReset();
		mocks.urlState = { unsafe_team_id: "", unsafe_show_all: "" };
		mocks.queryResult = {
			isLoading: false,
			isError: false,
			data: {
				virtual_keys: [row("vk-1")],
				count: 1,
				total_count: 1,
				limit: 5,
				offset: 0,
				note: "SERVER_ENGLISH_NOTE",
			},
		};
	});

	it("renders a loading placeholder instead of disappearing", () => {
		mocks.queryResult = { isLoading: true, isError: false, data: undefined };
		render(<UnsafeTeamKeysBanner />);

		expect(screen.getByTestId("unsafe-team-keys-banner")).toBeTruthy();
		expect(screen.getByTestId("unsafe-team-keys-banner-loading")).toBeTruthy();
	});

	it("renders an error state with a retry action instead of returning null", () => {
		const refetch = vi.fn();
		mocks.queryResult = { isLoading: false, isError: true, error: new Error("boom"), refetch, data: undefined };
		render(<UnsafeTeamKeysBanner />);

		expect(screen.getByTestId("unsafe-team-keys-banner")).toBeTruthy();
		expect(screen.getByTestId("unsafe-team-keys-banner-error")).toBeTruthy();
		fireEvent.click(screen.getByTestId("unsafe-team-keys-banner-retry"));
		expect(refetch).toHaveBeenCalledTimes(1);
	});

	it("renders the risk rows, total, localized remediation, and direct edit link", () => {
		render(<UnsafeTeamKeysBanner />);

		expect(screen.getByTestId("unsafe-team-keys-row-vk-1")).toBeTruthy();
		expect(screen.getByTestId("unsafe-team-keys-banner").textContent).toContain("page.unsafeTeamKeys.title:1");
		const remediation = screen.getByTestId("unsafe-team-keys-remediation").textContent ?? "";
		expect(remediation).toContain("page.unsafeTeamKeys.remediation");
		expect(remediation).not.toContain("SERVER_ENGLISH_NOTE");

		const href = screen.getByTestId("unsafe-team-keys-link-vk-1").getAttribute("href") ?? "";
		const url = new URL(href, "http://localhost");
		expect(url.pathname).toBe("/workspace/config/api-keys");
		expect(url.searchParams.get("selected_vk")).toBe("vk-1");
		expect(url.searchParams.get("edit")).toBe("1");

		expect(mocks.queryArgs.at(-1)).toMatchObject({ limit: 5, offset: 0 });
	});

	it("supports viewing all rows when the total exceeds the first page", () => {
		mocks.queryResult.data = {
			virtual_keys: Array.from({ length: 5 }, (_, i) => row(`vk-${i + 1}`)),
			count: 5,
			total_count: 8,
			limit: 5,
			offset: 0,
		};
		const { rerender } = render(<UnsafeTeamKeysBanner />);

		const viewAll = screen.getByTestId("unsafe-team-keys-view-all");
		fireEvent.click(viewAll);
		expect(mocks.setUrlState).toHaveBeenCalledWith({ unsafe_show_all: "1" });

		mocks.urlState = { unsafe_team_id: "", unsafe_show_all: "1" };
		rerender(<UnsafeTeamKeysBanner />);
		expect(mocks.queryArgs.at(-1)).toMatchObject({ limit: 100, offset: 0 });
		expect(screen.getByTestId("unsafe-team-keys-collapse")).toBeTruthy();
	});

	it("filters by team via the shared TeamSelector and passes team_id to the query", () => {
		mocks.urlState = { unsafe_team_id: "team-1", unsafe_show_all: "" };
		render(<UnsafeTeamKeysBanner />);

		expect(mocks.queryArgs.at(-1)).toMatchObject({ team_id: "team-1", limit: 5, offset: 0 });
		const selector = screen.getByTestId("mock-team-selector");
		expect(selector.getAttribute("data-value")).toBe("team-1");
		expect(screen.getByTestId("mock-team-selector-fallback").textContent).toBe("Team One");

		fireEvent.click(screen.getByTestId("mock-team-selector-pick-team-2"));
		expect(mocks.setUrlState).toHaveBeenCalledWith({ unsafe_team_id: "team-2", unsafe_show_all: null });
	});
});