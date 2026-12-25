import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { AlertTriangle, RefreshCw } from "lucide-react";
import { Component, type ErrorInfo, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

interface InnerProps {
	children: ReactNode;
	resetKey?: string;
	testId: string;
	title: string;
	description: string;
	retryLabel: string;
}

interface InnerState {
	hasError: boolean;
	error: Error | null;
}

class ReportErrorBoundaryInner extends Component<InnerProps, InnerState> {
	state: InnerState = { hasError: false, error: null };

	static getDerivedStateFromError(error: Error): InnerState {
		return { hasError: true, error };
	}

	componentDidCatch(error: Error, info: ErrorInfo) {
		console.error("Report view render failed", error, info);
	}

	componentDidUpdate(prevProps: InnerProps) {
		if (this.state.hasError && prevProps.resetKey !== this.props.resetKey) {
			this.setState({ hasError: false, error: null });
		}
	}

	private retry = () => {
		this.setState({ hasError: false, error: null });
	};

	render() {
		if (!this.state.hasError) {
			return this.props.children;
		}
		return (
			<div className="mx-auto max-w-5xl p-8" data-testid={this.props.testId}>
				<Card>
					<CardHeader>
						<CardTitle className="flex items-center gap-2">
							<AlertTriangle className="text-destructive h-5 w-5" />
							{this.props.title}
						</CardTitle>
						<CardDescription title={this.state.error?.message}>{this.props.description}</CardDescription>
					</CardHeader>
					<CardContent>
						<Button type="button" variant="outline" size="sm" onClick={this.retry} data-testid={`${this.props.testId}-retry`}>
							<RefreshCw className="mr-1.5 h-3.5 w-3.5" />
							{this.props.retryLabel}
						</Button>
					</CardContent>
				</Card>
			</div>
		);
	}
}

/**
 * Local error boundary for report views. A render-time crash in one report
 * card/view degrades to a readable retry card instead of blanking the whole
 * workspace. The raw error stays in the title for debugging.
 */
export function ReportErrorBoundary({
	children,
	resetKey,
	testId = "report-error-boundary",
}: {
	children: ReactNode;
	resetKey?: string;
	testId?: string;
}) {
	const { t } = useTranslation("reports");
	return (
		<ReportErrorBoundaryInner
			resetKey={resetKey}
			testId={testId}
			title={t("errorBoundaryTitle")}
			description={t("errorBoundaryDesc")}
			retryLabel={t("retry")}
		>
			{children}
		</ReportErrorBoundaryInner>
	);
}