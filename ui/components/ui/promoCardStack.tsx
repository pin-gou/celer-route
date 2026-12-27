import { cn } from "@/lib/utils";
import { ChevronDown, ChevronUp, X } from "lucide-react";
import React, { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Card, CardContent, CardHeader } from "./card";

interface PromoCardItem {
	id: string;
	title: string | React.ReactElement;
	description: string | React.ReactElement;
	dismissible?: boolean;
	variant?: "default" | "warning";
}

interface PromoCardStackProps {
	cards: PromoCardItem[];
	className?: string;
	onCardsEmpty?: () => void;
	onDismiss?: (cardId: string) => void;
}

/**
 * Compact, collapsible notice card for the sidebar footer.
 *
 * The old absolute-positioned 190px stack ate a large fixed slice of the
 * navigation column even when empty. This keeps the same behavior (non-
 * dismissible warnings first, dismiss animation/onCardsEmpty/onDismiss) while
 * rendering only the top notice in normal flow and letting the user collapse
 * the body.
 */
export function PromoCardStack({ cards, className = "", onCardsEmpty, onDismiss }: PromoCardStackProps) {
	const { t } = useTranslation("common");
	const [items, setItems] = useState(() => {
		// Sort so non-dismissible cards appear at the top
		return [...cards].sort((a, b) => {
			const aDismissible = a.dismissible !== false;
			const bDismissible = b.dismissible !== false;
			if (aDismissible === bDismissible) return 0;
			return aDismissible ? 1 : -1; // Non-dismissible first
		});
	});
	const [collapsed, setCollapsed] = useState(false);
	const [removingId, setRemovingId] = useState<string | null>(null);
	const [isAnimating, setIsAnimating] = useState(false);
	const prevLenRef = React.useRef(items.length);
	// Track dismissed card IDs to prevent them from reappearing during animation
	const dismissedIdsRef = React.useRef<Set<string>>(new Set());

	useEffect(() => {
		// Skip syncing while animating to prevent interrupting dismiss animation
		if (isAnimating) return;

		// Sort so non-dismissible cards appear at the top, excluding dismissed cards
		const sortedCards = [...cards]
			.filter((card) => !dismissedIdsRef.current.has(card.id))
			.sort((a, b) => {
				const aDismissible = a.dismissible !== false;
				const bDismissible = b.dismissible !== false;
				if (aDismissible === bDismissible) return 0;
				return aDismissible ? 1 : -1; // Non-dismissible first
			});
		setItems(sortedCards);
	}, [cards, isAnimating]);

	// Call once when the stack transitions from non-empty to empty
	useEffect(() => {
		if (prevLenRef.current > 0 && items.length === 0) {
			onCardsEmpty?.();
		}
		prevLenRef.current = items.length;
	}, [items.length, onCardsEmpty]);

	const handleDismiss = (cardId: string) => {
		if (isAnimating) return;
		setIsAnimating(true);
		setRemovingId(cardId);
		// Track this card as dismissed to prevent it from reappearing
		dismissedIdsRef.current.add(cardId);
		onDismiss?.(cardId);

		setTimeout(() => {
			setItems((prev) => prev.filter((it) => it.id !== cardId));
			setRemovingId(null);
			setIsAnimating(false);
		}, 400);
	};

	const MAX_VISIBLE_CARDS = 10;
	const visibleCards = items.slice(0, MAX_VISIBLE_CARDS);
	const topCard = visibleCards[0];

	if (!cards || cards.length === 0 || !topCard) {
		return null;
	}

	const isRemoving = removingId === topCard.id;
	const remainingCount = visibleCards.length - 1;

	return (
		<div className={cn("relative", className)} data-testid="promo-card-stack">
			<Card
				data-testid={`promo-card-${topCard.id}`}
				className={cn(
					"flex w-full flex-col gap-0 rounded-md px-2 py-1.5 transition-all duration-300",
					"shadow-none",
					topCard.variant === "warning" && "border-amber-500/50 bg-amber-50 dark:border-amber-500/70 dark:bg-amber-950/20",
					isRemoving ? "translate-x-[-120%] rotate-[-4deg] opacity-0" : "opacity-100",
				)}
			>
				<CardHeader className="flex-shrink-0 p-0 text-xs font-medium">
					<div className="flex items-start justify-between gap-1">
						<div
							className={cn(
								"min-w-0 flex-1 leading-snug break-words",
								topCard.variant === "warning" ? "text-amber-800 dark:text-amber-400" : "text-muted-foreground",
							)}
						>
							{topCard.title}
							{remainingCount > 0 && (
								<span
									className="text-muted-foreground bg-muted ml-1 shrink-0 rounded-sm px-1 py-0.5 text-[10px] font-normal"
									data-testid="promo-card-more-count"
								>
									+{remainingCount}
								</span>
							)}
						</div>
						<div className="flex shrink-0 items-center gap-0.5">
							<button
								type="button"
								data-testid="promo-card-toggle"
								aria-expanded={!collapsed}
								aria-label={collapsed ? t("action.expand") : t("action.collapse")}
								title={collapsed ? t("action.expand") : t("action.collapse")}
								onClick={() => setCollapsed((value) => !value)}
								className="text-muted-foreground hover:text-foreground flex h-8 w-8 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none md:h-6 md:w-6"
							>
								{collapsed ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronUp className="h-3.5 w-3.5" />}
							</button>
							{topCard.dismissible !== false && (
								<button
									aria-label={t("action.dismiss")}
									title={t("action.dismiss")}
									type="button"
									onClick={() => handleDismiss(topCard.id)}
									disabled={isAnimating}
									className="text-muted-foreground hover:text-foreground flex h-8 w-8 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none disabled:opacity-50 md:h-6 md:w-6"
								>
									<X className="h-3.5 w-3.5" />
								</button>
							)}
						</div>
					</div>
				</CardHeader>
				{!collapsed && (
					<CardContent className="text-muted-foreground mt-1 max-h-28 flex-1 overflow-y-auto p-0 text-xs leading-snug">
						{topCard.description}
					</CardContent>
				)}
			</Card>
		</div>
	);
}