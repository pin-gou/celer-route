import { getBudgetResetDurationOptions } from "@/lib/constants/governance";
import type { KeyRequestKind, KeyRequestStatus } from "@/lib/store/apis/keyRequestsApi";
import type { MemberTeamMembership } from "@/lib/store/apis/sessionApi";
import type { TFunction } from "i18next";

// Translation keys are relative to the governance-ui namespace — the views
// call t() bound to that namespace.
const STATUS_LABEL_KEYS: Record<KeyRequestStatus, string> = {
	pending: "keyRequests.status_pending",
	approved: "keyRequests.status_approved",
	rejected: "keyRequests.status_rejected",
	cancelled: "keyRequests.status_cancelled",
};

const KIND_LABEL_KEYS: Record<KeyRequestKind, string> = {
	join_team: "keyRequests.kind_join_team",
	extend_quota: "keyRequests.kind_extend_quota",
	add_vk: "keyRequests.kind_add_vk",
};

export type KeyRequestBadgeVariant = "default" | "success" | "destructive" | "outline";

const STATUS_VARIANTS: Record<KeyRequestStatus, KeyRequestBadgeVariant> = {
	pending: "default",
	approved: "success",
	rejected: "destructive",
	cancelled: "outline",
};

export function keyRequestStatusLabelKey(status: string): string {
	return STATUS_LABEL_KEYS[status as KeyRequestStatus] ?? "keyRequests.status_unknown";
}

export function keyRequestKindLabelKey(kind: string): string {
	return KIND_LABEL_KEYS[kind as KeyRequestKind] ?? "keyRequests.kind_unknown";
}

export function keyRequestStatusVariant(status: string): KeyRequestBadgeVariant {
	return STATUS_VARIANTS[status as KeyRequestStatus] ?? "outline";
}

export function formatKeyRequestBudget(value?: number | null): string {
	if (value === undefined || value === null) return "—";
	try {
		return new Intl.NumberFormat(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(value);
	} catch {
		return String(value);
	}
}

export function formatKeyRequestResetDuration(duration: string | null | undefined, t: TFunction): string {
	const trimmed = (duration ?? "").trim();
	if (!trimmed) return "—";
	const option = getBudgetResetDurationOptions(t).find((candidate) => candidate.value === trimmed);
	return option?.label ?? trimmed;
}

export interface ActiveMemberTeam {
	id: string;
	name: string;
}

interface RawMemberTeam {
	id?: string;
	name?: string;
	role?: string;
	status?: string;
	team_id?: string;
	team_name?: string;
	role_in_team?: string;
}

/**
 * Normalizes the `/api/member/me` teams field for the extend_quota / add_vk
 * pickers. The backend currently serializes either the enriched
 * `{id, name, role}` view or the raw team_members row (`team_id`,
 * `role_in_team`, `status`); both are accepted here, and only active
 * memberships are returned because those are the only teams a member may
 * request quota or a key against.
 */
export function normalizeActiveMemberTeams(teams: unknown): ActiveMemberTeam[] {
	if (!Array.isArray(teams)) return [];
	const out: ActiveMemberTeam[] = [];
	const seen = new Set<string>();
	for (const entry of teams) {
		if (!entry || typeof entry !== "object") continue;
		const team = entry as RawMemberTeam & MemberTeamMembership;
		const status = team.status ?? "active";
		if (status !== "active") continue;
		const id = team.team_id || team.id;
		if (!id || seen.has(id)) continue;
		seen.add(id);
		const name = team.team_name || team.name || id;
		out.push({ id, name });
	}
	return out;
}