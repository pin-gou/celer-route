import type { ModelProvider } from "@/lib/types/config";
import { formatRelativeDistanceToNow, getDateLocale } from "@/lib/utils/date";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import {
	ADOPTION_RECORDED_EVENT,
	adoptionsForProvider,
	clearAdoptionsForProvider,
	readAdoptions,
	type AdoptionRecord,
} from "@/app/workspace/providers/fragments/adoptionHistory";

function formatInt(value: number): string {
	return value.toLocaleString("en-US");
}

/**
 * "Recently adopted" — the smallest honest closing of the learn→adopt loop.
 *
 * Adopting a learned estimate only PREFILLS the gate form, and the gateway
 * keeps no record of that action. This panel therefore records the adoptions
 * THIS browser performed (localStorage, see adoptionHistory.ts) so an operator
 * coming back a day later can see who/what/when they changed.
 *
 * What it deliberately does NOT claim: a before/after comparison. The usage
 * data is windowed and the plugin keeps no event history, so "adoption X made
 * errors drop from A to B" cannot be computed from anything the gateway
 * reports. Showing a delta would be fabrication, so only the change itself is
 * shown.
 *
 * Rendered above the capacity editor rather than in the shared observation
 * header: it describes this tab's configuration history, not live state.
 */
export function AdoptionHistory({ provider }: { provider: ModelProvider }) {
	const { t, i18n } = useTranslation("providers");
	const providerName = String(provider.name);
	const [records, setRecords] = useState<AdoptionRecord[]>([]);

	// localStorage is read after mount (never during render) so the panel works
	// in SSR/tests without a storage global.
	const refresh = useCallback(() => {
		setRecords(adoptionsForProvider(readAdoptions(), providerName));
	}, [providerName]);

	useEffect(() => {
		refresh();
	}, [refresh]);

	// Other surfaces (the form's adopt button) announce a new record through
	// this event rather than sharing state, so the two components stay
	// independent.
	useEffect(() => {
		if (typeof globalThis.window === "undefined") return;
		const handler = () => refresh();
		globalThis.window.addEventListener(ADOPTION_RECORDED_EVENT, handler);
		return () => globalThis.window.removeEventListener(ADOPTION_RECORDED_EVENT, handler);
	}, [refresh]);

	if (records.length === 0) return null;

	const onClear = () => {
		clearAdoptionsForProvider(providerName);
		refresh();
	};

	const locale = getDateLocale(i18n.language);

	return (
		<div data-testid="providers2-adoption-history" className="rounded-lg border px-4 py-3">
			<div className="mb-2 flex flex-wrap items-center justify-between gap-2">
				<div>
					<h3 className="text-sm font-medium">{t("stability.adoptions.title")}</h3>
					<p className="text-muted-foreground text-xs">{t("stability.adoptions.subtitle")}</p>
				</div>
				<button
					type="button"
					onClick={onClear}
					data-testid="providers2-adoption-history-clear"
					className="text-muted-foreground hover:text-foreground text-xs underline underline-offset-2"
				>
					{t("stability.adoptions.clear")}
				</button>
			</div>
			<ul className="space-y-1">
				{records.map((record, index) => {
					const rowId = `${record.at}-${index}`;
					const relative = formatRelativeDistanceToNow(record.at, locale);
					return (
						<li
							key={rowId}
							data-testid={`providers2-adoption-row-${rowId}`}
							className="bg-muted/30 flex flex-wrap items-center justify-between gap-2 rounded border px-2 py-1.5 text-xs"
						>
							<span className="flex min-w-0 flex-wrap items-center gap-1.5">
								<span className="text-muted-foreground">{t(`stability.adoptions.level.${record.level}`)}</span>
								<span className="font-mono break-all">
									{t(`stability.adoptions.target.${record.level}`, {
										key: record.keyName,
										model: record.model,
									})}
								</span>
							</span>
							<span className="flex shrink-0 items-center gap-2">
								<span className="font-mono">{describeChange(record, t)}</span>
								{relative && <span className="text-muted-foreground">{relative}</span>}
							</span>
						</li>
					);
				})}
			</ul>
		</div>
	);
}

/**
 * "240,000 → 110,503" for whichever budget the adoption touched.
 *
 * A token-only adoption must not imply a request change, so each dimension is
 * rendered only when the record carries it. "no limit" replaces the 0 sentinel
 * so the diff never reads "0 → 110,503" (which looks like a limit was added
 * where in fact none existed).
 */
function describeChange(record: AdoptionRecord, t: (key: string, options?: Record<string, unknown>) => string): string {
	const parts: string[] = [];
	const fmt = (value: number | null) => (value === null || value === 0 ? t("stability.adoptions.noLimit") : formatInt(value));
	if (record.to !== null) {
		parts.push(`${t("stability.adoptions.tokens")} ${fmt(record.from)} → ${fmt(record.to)}`);
	}
	if (record.requestTo !== undefined) {
		parts.push(`${t("stability.adoptions.requests")} ${fmt(record.requestFrom ?? 0)} → ${fmt(record.requestTo)}`);
	}
	return parts.join(" · ");
}