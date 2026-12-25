import { cn } from "@/lib/utils";
import { Link } from "@tanstack/react-router";
import { BellRing, History } from "lucide-react";
import { useTranslation } from "react-i18next";

// Shared top navigation between the alert-rules list and the global event
// center. Keeping it in one component guarantees both routes stay reachable
// from each other without duplicating labels or test ids.
export function AlertingTabs({ active }: { active: "rules" | "events" }) {
	const { t } = useTranslation("alerting");

	const tabs = [
		{ key: "rules" as const, to: "/workspace/alerting" as const, icon: BellRing, label: t("tab_rules"), testId: "alerting-tab-rules" },
		{
			key: "events" as const,
			to: "/workspace/alerting/events" as const,
			icon: History,
			label: t("tab_events"),
			testId: "alerting-tab-events",
		},
	];

	return (
		<nav className="flex items-center gap-1" data-testid="alerting-tabs">
			{tabs.map((tab) => {
				const Icon = tab.icon;
				const isActive = tab.key === active;
				return (
					<Link
						key={tab.key}
						to={tab.to}
						data-testid={tab.testId}
						aria-current={isActive ? "page" : undefined}
						className={cn(
							"inline-flex items-center gap-1.5 rounded-sm px-3 py-1.5 text-sm transition-colors",
							isActive ? "bg-muted text-foreground font-medium" : "text-muted-foreground hover:text-foreground",
						)}
					>
						<Icon className="h-3.5 w-3.5" />
						{tab.label}
					</Link>
				);
			})}
		</nav>
	);
}