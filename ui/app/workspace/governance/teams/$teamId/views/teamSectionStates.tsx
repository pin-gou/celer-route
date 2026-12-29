import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { RefreshCw } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

// Shared loading / error / empty primitives for the team-detail tabs and the
// members sub-route so every section speaks the same visual language.

export function TeamSectionSkeleton({ rows = 3, testId }: { rows?: number; testId?: string }) {
	const { t } = useTranslation("governance-ui");
	return (
		<div className="space-y-2" data-testid={testId}>
			<span className="sr-only">{t("teams.loading")}</span>
			{Array.from({ length: rows }, (_, index) => (
				<Skeleton key={index} className={index === 0 ? "h-5 w-1/3" : "h-8 w-full"} />
			))}
		</div>
	);
}

interface TeamSectionErrorStateProps {
	testId?: string;
	message: string;
	onRetry?: () => void;
	retryTestId?: string;
}

export function TeamSectionErrorState({ testId, message, onRetry, retryTestId }: TeamSectionErrorStateProps) {
	const { t } = useTranslation("governance-ui");
	return (
		<div
			role="alert"
			className="border-border flex flex-wrap items-center justify-between gap-3 rounded-sm border border-dashed p-4"
			data-testid={testId}
		>
			<p className="text-muted-foreground min-w-0 text-sm">{message}</p>
			{onRetry ? (
				<Button type="button" variant="outline" size="sm" onClick={onRetry} data-testid={retryTestId}>
					<RefreshCw className="h-3.5 w-3.5" />
					{t("common:action.retry")}
				</Button>
			) : null}
		</div>
	);
}

interface TeamSectionEmptyStateProps {
	testId?: string;
	title: string;
	description?: string;
	action?: ReactNode;
}

export function TeamSectionEmptyState({ testId, title, description, action }: TeamSectionEmptyStateProps) {
	return (
		<div className="border-border bg-muted/40 space-y-3 rounded-sm border border-dashed p-4" data-testid={testId}>
			<div className="space-y-1">
				<p className="text-sm font-medium">{title}</p>
				{description ? <p className="text-muted-foreground text-sm">{description}</p> : null}
			</div>
			{action ? <div className="flex flex-wrap items-center gap-2">{action}</div> : null}
		</div>
	);
}

interface TeamErrorPageProps {
	testId?: string;
	title: string;
	description: string;
	children?: ReactNode;
}

// Full-page team load failure / not-found card, matched to the member portal
// team workspace error page (`mx-auto max-w-2xl p-8` + Card + actions).
export function TeamErrorPage({ testId, title, description, children }: TeamErrorPageProps) {
	return (
		<div className="mx-auto max-w-2xl p-8" data-testid={testId}>
			<Card>
				<CardHeader>
					<h2 className="text-lg font-semibold">{title}</h2>
					<CardDescription role="alert">{description}</CardDescription>
				</CardHeader>
				<CardContent className="flex flex-wrap gap-2">{children}</CardContent>
			</Card>
		</div>
	);
}