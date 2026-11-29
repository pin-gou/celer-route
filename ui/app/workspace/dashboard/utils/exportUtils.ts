/**
 * Dashboard-specific CSV data converters.
 *
 * Each function takes the dashboard data and returns { headers, rows } ready
 * for `buildCSV()`.
 */

import type {
	DimensionRankingsResponse,
	LatencyHistogramResponse,
	LogsHistogramResponse,
	ModelHistogramResponse,
	ModelRankingsResponse,
	ProviderLatencyHistogramResponse,
	ProviderRankingsResponse,
	ProviderTokenHistogramResponse,
	TokenHistogramResponse,
} from "@/lib/types/logs";
import type { RtkStatsHistogramResponse } from "@/lib/types/plugins";

type CSVData = { headers: string[]; rows: unknown[][] };

export function overviewVolumeToCSV(data: LogsHistogramResponse | null): CSVData {
	const headers = ["Timestamp", "Total Requests", "Success", "Error", "Cancelled"];
	const rows = (data?.buckets ?? []).map((b) => [b.timestamp, b.count, b.success, b.error, b.cancelled ?? 0]);
	return { headers, rows };
}

export function overviewTokensToCSV(data: TokenHistogramResponse | null): CSVData {
	const headers = ["Timestamp", "Prompt Tokens", "Completion Tokens", "Total Tokens", "Cached Read Tokens"];
	const rows = (data?.buckets ?? []).map((b) => [b.timestamp, b.prompt_tokens, b.completion_tokens, b.total_tokens, b.cached_read_tokens]);
	return { headers, rows };
}

export function overviewModelUsageToCSV(data: ModelHistogramResponse | null): CSVData {
	const models = data?.models ?? [];
	const modelHeaders = models.flatMap((m) => [`${m} Total`, `${m} Success`, `${m} Error`, `${m} Cancelled`]);
	const headers = ["Timestamp", ...modelHeaders];
	const rows = (data?.buckets ?? []).map((b) => [
		b.timestamp,
		...models.flatMap((m) => {
			const stats = b.by_model?.[m];
			return [stats?.total ?? 0, stats?.success ?? 0, stats?.error ?? 0, stats?.cancelled ?? 0];
		}),
	]);
	return { headers, rows };
}

export function overviewLatencyToCSV(data: LatencyHistogramResponse | null): CSVData {
	const headers = ["Timestamp", "Avg Latency (ms)", "P90 (ms)", "P95 (ms)", "P99 (ms)", "Total Requests"];
	const rows = (data?.buckets ?? []).map((b) => [
		b.timestamp,
		b.avg_latency,
		b.p90_latency,
		b.p95_latency,
		b.p99_latency,
		b.total_requests,
	]);
	return { headers, rows };
}

export function overviewRtkToCSV(data: RtkStatsHistogramResponse | null): CSVData {
	const headers = [
		"Timestamp",
		"Invocations",
		"Compressed Count",
		"Original Tokens",
		"Compressed Tokens",
		"Tokens Saved",
		"Compression Ratio",
		"Lifetime Invocations",
		"Lifetime Tokens Saved",
		"Lifetime Compression Ratio",
	];
	const rows = (data?.buckets ?? []).map((b) => [
		new Date(b.timestamp * 1000).toISOString(),
		b.invocations,
		b.compressed_count,
		b.original_tokens,
		b.compressed_tokens,
		b.tokens_saved,
		b.compression_ratio,
		data?.lifetime_totals?.invocations ?? 0,
		data?.lifetime_totals?.tokensSaved ?? 0,
		data?.lifetime_totals?.compressionRatio ?? 0,
	]);
	return { headers, rows };
}

export function providerTokensToCSV(data: ProviderTokenHistogramResponse | null): CSVData {
	const providers = data?.providers ?? [];
	const provHeaders = providers.flatMap((p) => [`${p} Prompt`, `${p} Completion`, `${p} Total`]);
	const headers = ["Timestamp", ...provHeaders];
	const rows = (data?.buckets ?? []).map((b) => [
		b.timestamp,
		...providers.flatMap((p) => {
			const stats = b.by_provider?.[p];
			return [stats?.prompt_tokens ?? 0, stats?.completion_tokens ?? 0, stats?.total_tokens ?? 0];
		}),
	]);
	return { headers, rows };
}

export function providerLatencyToCSV(data: ProviderLatencyHistogramResponse | null): CSVData {
	const providers = data?.providers ?? [];
	const provHeaders = providers.flatMap((p) => [`${p} Avg (ms)`, `${p} P90 (ms)`, `${p} P95 (ms)`, `${p} P99 (ms)`]);
	const headers = ["Timestamp", ...provHeaders];
	const rows = (data?.buckets ?? []).map((b) => [
		b.timestamp,
		...providers.flatMap((p) => {
			const stats = b.by_provider?.[p];
			return [stats?.avg_latency ?? 0, stats?.p90_latency ?? 0, stats?.p95_latency ?? 0, stats?.p99_latency ?? 0];
		}),
	]);
	return { headers, rows };
}

export function modelRankingsToCSV(data: ModelRankingsResponse | null): CSVData {
	const headers = [
		"Model",
		"Canonical Model",
		"Provider",
		"Total Requests",
		"Success Count",
		"Success Rate (%)",
		"Total Tokens",
		"Total Cost ($)",
		"Avg Latency (ms)",
		"Throughput (tok/s)",
		"Requests Trend (%)",
		"Tokens Trend (%)",
		"Cost Trend (%)",
		"Latency Trend (%)",
		"Throughput Trend (%)",
	];
	const rows = (data?.rankings ?? []).map((r) => [
		r.model,
		r.canonical_model_name ?? "",
		r.provider,
		r.total_requests,
		r.success_count,
		r.success_rate,
		r.total_tokens,
		r.total_cost,
		r.avg_latency,
		r.throughput,
		r.trend.has_previous_period ? r.trend.requests_trend : "N/A",
		r.trend.has_previous_period ? r.trend.tokens_trend : "N/A",
		r.trend.has_previous_period ? r.trend.cost_trend : "N/A",
		r.trend.has_previous_period ? r.trend.latency_trend : "N/A",
		r.trend.has_previous_period ? r.trend.throughput_trend : "N/A",
	]);
	return { headers, rows };
}

export function providerRankingsToCSV(data: ProviderRankingsResponse | null): CSVData {
	const headers = [
		"Provider",
		"Total Requests",
		"Success Count",
		"Success Rate (%)",
		"Total Tokens",
		"Total Cost ($)",
		"Avg Latency (ms)",
		"Throughput (tok/s)",
		"Requests Trend (%)",
		"Tokens Trend (%)",
		"Cost Trend (%)",
		"Latency Trend (%)",
		"Throughput Trend (%)",
	];
	const rows = (data?.rankings ?? []).map((r) => [
		r.provider,
		r.total_requests,
		r.success_count,
		r.success_rate,
		r.total_tokens,
		r.total_cost,
		r.avg_latency,
		r.throughput,
		r.trend.has_previous_period ? r.trend.requests_trend : "N/A",
		r.trend.has_previous_period ? r.trend.tokens_trend : "N/A",
		r.trend.has_previous_period ? r.trend.cost_trend : "N/A",
		r.trend.has_previous_period ? r.trend.latency_trend : "N/A",
		r.trend.has_previous_period ? r.trend.throughput_trend : "N/A",
	]);
	return { headers, rows };
}

export function dimensionRankingsToCSV(data: DimensionRankingsResponse | null, dimensionLabel: string): CSVData {
	const headers = [
		`${dimensionLabel} ID`,
		`${dimensionLabel} Name`,
		"Total Requests",
		"Total Tokens",
		"Total Cost ($)",
		"Requests Trend (%)",
		"Tokens Trend (%)",
		"Cost Trend (%)",
	];
	const rows = (data?.rankings ?? []).map((r) => [
		r.id,
		r.name ?? "",
		r.total_requests,
		r.total_tokens,
		r.total_cost,
		r.trend.has_previous_period ? r.trend.requests_trend : "N/A",
		r.trend.has_previous_period ? r.trend.tokens_trend : "N/A",
		r.trend.has_previous_period ? r.trend.cost_trend : "N/A",
	]);
	return { headers, rows };
}

export interface DashboardData {
	// Overview
	histogramData: LogsHistogramResponse | null;
	tokenData: TokenHistogramResponse | null;
	modelData: ModelHistogramResponse | null;
	latencyData: LatencyHistogramResponse | null;
	rtkHistogramData: RtkStatsHistogramResponse | null;
	// Provider Usage
	providerRankingsData: ProviderRankingsResponse | null;
	providerTokenData: ProviderTokenHistogramResponse | null;
	providerLatencyData: ProviderLatencyHistogramResponse | null;
	// Rankings
	rankingsData: ModelRankingsResponse | null;
	virtualKeyRankingsData: DimensionRankingsResponse | null;
	appRankingsData: DimensionRankingsResponse | null;
	teamRankingsData: DimensionRankingsResponse | null;
	memberRankingsData: DimensionRankingsResponse | null;
}

export type DashboardTab =
	| "overview"
	| "provider-usage"
	| "rankings"
	| "virtual-key-rankings"
	| "app-rankings"
	| "team-rankings"
	| "member-rankings";

export type ExportTab = DashboardTab | "all";

/**
 * Every exportable tab, in the order sections appear in a full export.
 * Single source of truth for the tab labels shown in the export menu and as
 * PDF section headings, and for the DOM ids the PDF capture reads.
 */
export const DASHBOARD_EXPORT_TABS: { value: DashboardTab; label: string; sectionId: string }[] = [
	{ value: "overview", label: "Overview", sectionId: "dashboard-section-overview" },
	{ value: "provider-usage", label: "Provider Usage", sectionId: "dashboard-section-provider-usage" },
	{ value: "rankings", label: "Model Rankings", sectionId: "dashboard-section-rankings" },
	{ value: "virtual-key-rankings", label: "Virtual Key Rankings", sectionId: "dashboard-section-virtual-key-rankings" },
	{ value: "app-rankings", label: "App Rankings", sectionId: "dashboard-section-app-rankings" },
	{ value: "team-rankings", label: "Team Rankings", sectionId: "dashboard-section-team-rankings" },
	{ value: "member-rankings", label: "Member Rankings", sectionId: "dashboard-section-member-rankings" },
];

export const getExportTabLabel = (tab: DashboardTab): string => DASHBOARD_EXPORT_TABS.find((t) => t.value === tab)?.label ?? "Current Tab";

/** Return all CSV sections for the selected scope. Each entry becomes its own sheet / file section. */
export function getCSVSections(data: DashboardData, tab: ExportTab): { name: string; csv: CSVData }[] {
	const sections: { name: string; csv: CSVData }[] = [];

	if (tab === "all" || tab === "overview") {
		sections.push(
			{ name: "overview-volume", csv: overviewVolumeToCSV(data.histogramData) },
			{ name: "overview-tokens", csv: overviewTokensToCSV(data.tokenData) },
			{ name: "overview-model-usage", csv: overviewModelUsageToCSV(data.modelData) },
			{ name: "overview-latency", csv: overviewLatencyToCSV(data.latencyData) },
			{ name: "overview-rtk", csv: overviewRtkToCSV(data.rtkHistogramData) },
		);
	}

	if (tab === "all" || tab === "provider-usage") {
		sections.push(
			{ name: "provider-rankings", csv: providerRankingsToCSV(data.providerRankingsData) },
			{ name: "provider-tokens", csv: providerTokensToCSV(data.providerTokenData) },
			{ name: "provider-latency", csv: providerLatencyToCSV(data.providerLatencyData) },
		);
	}

	if (tab === "all" || tab === "rankings") {
		sections.push({ name: "model-rankings", csv: modelRankingsToCSV(data.rankingsData) });
	}

	if (tab === "all" || tab === "virtual-key-rankings") {
		sections.push({ name: "virtual-key-rankings", csv: dimensionRankingsToCSV(data.virtualKeyRankingsData, "Virtual Key") });
	}

	if (tab === "all" || tab === "app-rankings") {
		sections.push({ name: "app-rankings", csv: dimensionRankingsToCSV(data.appRankingsData, "App") });
	}

	if (tab === "all" || tab === "team-rankings") {
		sections.push({ name: "team-rankings", csv: dimensionRankingsToCSV(data.teamRankingsData, "Team") });
	}

	if (tab === "all" || tab === "member-rankings") {
		sections.push({ name: "member-rankings", csv: dimensionRankingsToCSV(data.memberRankingsData, "Member") });
	}

	return sections;
}