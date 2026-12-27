import {
	Breadcrumb,
	BreadcrumbEllipsis,
	BreadcrumbItem,
	BreadcrumbLink,
	BreadcrumbList,
	BreadcrumbPage,
	BreadcrumbSeparator,
} from "@/components/ui/breadcrumb";
import { cn } from "@/lib/utils";
import { Link } from "@tanstack/react-router";
import { Fragment } from "react";

export interface AppBreadcrumbItem {
	/** Stable, locale-independent crumb identity. */
	id: string;
	/** Already-translated label. */
	label: string;
	/** Clean navigation target; omitted for section labels and the current page. */
	to?: string;
	/** Optional explicit test id for a link (legacy E2E compatibility). */
	linkTestId?: string;
}

interface AppBreadcrumbProps {
	items: AppBreadcrumbItem[];
	/** data-testid for the nav landmark. */
	testId: string;
	/** Prefix for generated item test ids (`<prefix>-item-<id>`, `-link-<id>`, `-current`). */
	testIdPrefix: string;
	/** Optional wrapper test id (legacy provider detail breadcrumb). */
	wrapperTestId?: string;
	className?: string;
}

/**
 * Shared contextual breadcrumb rendered at the top of workspace and member
 * content areas.
 *
 * - Exactly one `<nav aria-label="Breadcrumb">` landmark per rendered trail.
 * - Non-current crumbs link to clean parent paths (no query/hash); the last
 *   crumb is a non-clickable `aria-current="page"` label.
 * - Narrow viewports keep the first + last crumb and collapse middle segments
 *   behind an ellipsis; every crumb truncates so long labels never overflow.
 */
export function AppBreadcrumb({ items, testId, testIdPrefix, wrapperTestId, className }: AppBreadcrumbProps) {
	if (items.length === 0) return null;

	const compactMiddle = items.length > 3;
	const lastIndex = items.length - 1;

	const renderCrumb = (item: AppBreadcrumbItem, index: number, extraClassName?: string) => {
		const isLast = index === lastIndex;
		if (isLast) {
			return (
				<BreadcrumbItem key={item.id} className={cn("min-w-0", extraClassName)} data-crumb-id={item.id}>
					<BreadcrumbPage
						data-testid={`${testIdPrefix}-current`}
						data-crumb-id={item.id}
						className="block max-w-[180px] truncate text-sm font-medium sm:max-w-[320px]"
						title={item.label}
					>
						{item.label}
					</BreadcrumbPage>
				</BreadcrumbItem>
			);
		}
		if (!item.to) {
			return (
				<BreadcrumbItem key={item.id} className={cn("min-w-0", extraClassName)} data-crumb-id={item.id}>
					<span
						data-testid={`${testIdPrefix}-item-${item.id}`}
						data-crumb-id={item.id}
						className="text-muted-foreground block max-w-[150px] truncate text-sm sm:max-w-[240px]"
						title={item.label}
					>
						{item.label}
					</span>
				</BreadcrumbItem>
			);
		}
		return (
			<BreadcrumbItem key={item.id} className={cn("min-w-0", extraClassName)} data-crumb-id={item.id}>
				<BreadcrumbLink asChild className="min-w-0">
					<Link
						to={item.to}
						data-testid={item.linkTestId ?? `${testIdPrefix}-link-${item.id}`}
						data-crumb-id={item.id}
						className="focus-visible:ring-ring block max-w-[150px] truncate rounded-sm text-sm transition-colors focus-visible:ring-2 focus-visible:outline-none sm:max-w-[240px]"
						title={item.label}
					>
						{item.label}
					</Link>
				</BreadcrumbLink>
			</BreadcrumbItem>
		);
	};

	const separator = (key: string, className?: string) => (
		<BreadcrumbSeparator key={key} className={cn("shrink-0", className)} data-testid={`${testIdPrefix}-separator`} />
	);

	return (
		<div data-testid={wrapperTestId} className="min-w-0">
			<nav aria-label="Breadcrumb" data-testid={testId} className={cn("min-w-0 max-w-full overflow-hidden", className)}>
				<BreadcrumbList className="min-w-0 flex-nowrap items-center gap-1.5 overflow-hidden text-sm sm:gap-2">
					{items.map((item, index) => {
						const isLast = index === lastIndex;
						const isMiddle = compactMiddle && index > 0 && !isLast;

						if (index === 0) {
							return renderCrumb(item, index);
						}

						// Mobile-only ellipsis replaces the middle crumbs when the trail is long.
						if (compactMiddle && index === 1) {
							return (
								<Fragment key={`${item.id}-compact`}>
									{separator("sep-ellipsis-mobile", "sm:hidden")}
									<BreadcrumbItem className="sm:hidden" data-testid={`${testIdPrefix}-ellipsis`}>
										<BreadcrumbEllipsis className="size-6" />
									</BreadcrumbItem>
									{separator(`sep-${item.id}`, "hidden sm:inline-flex")}
									{renderCrumb(item, index, "hidden sm:inline-flex")}
								</Fragment>
							);
						}

						return (
							<Fragment key={item.id}>
								{separator(`sep-${item.id}`, isMiddle ? "hidden sm:inline-flex" : undefined)}
								{renderCrumb(item, index, isMiddle ? "hidden sm:inline-flex" : undefined)}
							</Fragment>
						);
					})}
				</BreadcrumbList>
			</nav>
		</div>
	);
}