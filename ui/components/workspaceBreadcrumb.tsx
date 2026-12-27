import { AppBreadcrumb, type AppBreadcrumbItem } from "@/components/appBreadcrumb";
import { resolveWorkspaceBreadcrumbs } from "@/lib/navigation/breadcrumb";
import { useLocation } from "@tanstack/react-router";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";

/**
 * Workspace contextual breadcrumb mounted at the top of the workspace content
 * area in `ClientLayout` (including the standalone log-detail shell). Hidden
 * on the home route and unknown paths.
 */
export function WorkspaceBreadcrumb({ className }: { className?: string }) {
	const { t, i18n } = useTranslation("common");
	const language = i18n?.language;
	const pathname = useLocation({ select: (location) => location.pathname });
	const specs = useMemo(() => resolveWorkspaceBreadcrumbs(pathname), [pathname]);

	const isProviderDetail = /^\/workspace\/providers\/[^/]+$/.test(pathname);

	const items = useMemo<AppBreadcrumbItem[]>(
		() =>
			(specs ?? []).map((spec) => ({
				id: spec.id,
				label: t(spec.titleKey),
				to: spec.to,
				linkTestId: isProviderDetail && spec.to === "/workspace/providers" ? "providers2-breadcrumb-list-link" : undefined,
			})),
		[specs, t, language, isProviderDetail],
	);

	if (items.length === 0) return null;

	return (
		<AppBreadcrumb
			items={items}
			testId="workspace-breadcrumb"
			testIdPrefix="workspace-breadcrumb"
			wrapperTestId={isProviderDetail ? "providers2-detail-breadcrumb" : undefined}
			className={className}
		/>
	);
}