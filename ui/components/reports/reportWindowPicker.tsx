import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { parseAsSafeString } from "@/lib/queryParamsParser";
import { parseAsStringLiteral, useQueryStates } from "nuqs";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

export type ReportWindowPreset = "30d" | "month" | "custom";

const WINDOW_PRESETS = ["30d", "month", "custom"] as const;

export interface ReportWindowState {
	preset: ReportWindowPreset;
	startDate: string;
	endDate: string;
	/** Resolved window bounds in UTC ISO form, or undefined to use the backend default (trailing 30 days). */
	startTime?: string;
	endTime?: string;
	setPreset: (preset: ReportWindowPreset) => void;
	setStartDate: (value: string) => void;
	setEndDate: (value: string) => void;
}

function monthStartUTC(now: Date): string {
	return new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 1)).toISOString();
}

function utcDateInput(now: Date): string {
	return now.toISOString().slice(0, 10);
}

function startDateToISO(value: string): string | undefined {
	const trimmed = value.trim();
	if (!trimmed) return undefined;
	return trimmed.length === 10 ? `${trimmed}T00:00:00Z` : trimmed;
}

function endDateToISO(value: string): string | undefined {
	const trimmed = value.trim();
	if (!trimmed) return undefined;
	return trimmed.length === 10 ? `${trimmed}T23:59:59Z` : trimmed;
}

/**
 * Shared report time-window state backed by nuqs query params. Presets:
 *  - 30d   (default): no explicit bounds; the backend uses a trailing 30 days.
 *  - month: current UTC calendar month (1st 00:00 UTC → now).
 *  - custom: explicit start_time/end_time date inputs interpreted as UTC days.
 */
export function useReportWindow(): ReportWindowState {
	const [params, setParams] = useQueryStates({
		window: parseAsStringLiteral(WINDOW_PRESETS).withDefault("30d"),
		start_time: parseAsSafeString.withDefault(""),
		end_time: parseAsSafeString.withDefault(""),
	});

	const preset = params.window;
	const [now, setNow] = useState(() => new Date());
	useEffect(() => {
		setNow(new Date());
	}, [preset]);

	const { startTime, endTime } = useMemo(() => {
		if (preset === "30d") {
			return { startTime: undefined, endTime: undefined };
		}
		if (preset === "month") {
			return { startTime: monthStartUTC(now), endTime: now.toISOString() };
		}
		return {
			startTime: startDateToISO(params.start_time),
			endTime: endDateToISO(params.end_time),
		};
	}, [preset, params.start_time, params.end_time, now]);

	const setPreset = (next: ReportWindowPreset) => {
		if (next === "custom") {
			const current = new Date();
			const defaultEnd = utcDateInput(current);
			const defaultStart = utcDateInput(new Date(current.getTime() - 29 * 24 * 3600 * 1000));
			void setParams({
				window: next,
				start_time: params.start_time || defaultStart,
				end_time: params.end_time || defaultEnd,
			});
			return;
		}
		void setParams({ window: next, start_time: null, end_time: null });
	};

	const setStartDate = (value: string) => {
		void setParams({ start_time: value || null });
	};

	const setEndDate = (value: string) => {
		void setParams({ end_time: value || null });
	};

	return {
		preset,
		startDate: preset === "custom" ? params.start_time : "",
		endDate: preset === "custom" ? params.end_time : "",
		startTime,
		endTime,
		setPreset,
		setStartDate,
		setEndDate,
	};
}

export function ReportWindowPicker({ state }: { state: ReportWindowState }) {
	const { t } = useTranslation("reports");
	const invalidRange = Boolean(state.preset === "custom" && state.startDate && state.endDate && state.startDate > state.endDate);

	return (
		<div className="flex flex-col gap-2" data-testid="report-window-picker">
			<div className="flex flex-wrap items-center gap-2">
				<span className="text-muted-foreground text-xs">{t("window.label")}</span>
				<Button
					type="button"
					size="sm"
					variant={state.preset === "30d" ? "default" : "outline"}
					onClick={() => state.setPreset("30d")}
					data-testid="report-window-preset-30d"
				>
					{t("window.preset30d")}
				</Button>
				<Button
					type="button"
					size="sm"
					variant={state.preset === "month" ? "default" : "outline"}
					onClick={() => state.setPreset("month")}
					data-testid="report-window-preset-month"
				>
					{t("window.presetMonth")}
				</Button>
				<Button
					type="button"
					size="sm"
					variant={state.preset === "custom" ? "default" : "outline"}
					onClick={() => state.setPreset("custom")}
					data-testid="report-window-preset-custom"
				>
					{t("window.presetCustom")}
				</Button>
				{state.preset === "custom" && (
					<div className="flex flex-wrap items-center gap-2">
						<Input
							type="date"
							value={state.startDate}
							onChange={(e) => state.setStartDate(e.target.value)}
							aria-label={t("window.startDate")}
							className="h-8 w-36"
							data-testid="report-window-start"
						/>
						<span className="text-muted-foreground text-xs">–</span>
						<Input
							type="date"
							value={state.endDate}
							onChange={(e) => state.setEndDate(e.target.value)}
							aria-label={t("window.endDate")}
							className="h-8 w-36"
							data-testid="report-window-end"
						/>
					</div>
				)}
			</div>
			{invalidRange && (
				<p className="text-destructive text-xs" data-testid="report-window-error">
					{t("window.invalidRange")}
				</p>
			)}
			<p className="text-muted-foreground text-xs" data-testid="report-window-timezone-note">
				{t("window.timezoneNote")}
			</p>
		</div>
	);
}