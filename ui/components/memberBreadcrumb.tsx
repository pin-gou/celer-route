import { AppBreadcrumb, type AppBreadcrumbItem } from "@/components/appBreadcrumb";
import { resolveMemberBreadcrumbs } from "@/lib/navigation/memberNav";
import { useLocation } from "@tanstack/react-router";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";

/**
 * Member portal breadcrumb (Home > section > page). Shares the workspace
 * breadcrumb component so both surfaces keep identical semantics and responsive
 * truncation. Hidden on `/member/home` and unknown routes.
 */
export function MemberBreadcrumb({ className }: { className?: string }) {
	const { t, i18n } = useTranslation("governance-ui");
	const language = i18n?.language;
	const pathname = useLocation({ select: (location) => location.pathname });
	const specs = useMemo(() => resolveMemberBreadcrumbs(pathname), [pathname]);
	const items = useMemo<AppBreadcrumbItem[]>(
		() => (specs ?? []).map((spec) => ({ id: spec.id, label: t(spec.titleKey), to: spec.to })),
		[specs, t, language],
	);

	if (items.length === 0) return null;
	return <AppBreadcrumb items={items} testId="member-breadcrumb" testIdPrefix="member-breadcrumb" className={className} />;
}