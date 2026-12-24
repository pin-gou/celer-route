import { ThemeProvider } from "@/components/themeProvider";
import { I18nProvider } from "@/lib/i18n/I18nProvider";
import { useBranding } from "@/lib/hooks/useBranding";
import { ReduxProvider } from "@/lib/store/provider";
import { createFileRoute } from "@tanstack/react-router";
import { useTheme } from "next-themes";
import { NuqsAdapter } from "nuqs/adapters/tanstack-router";
import { useTranslation } from "react-i18next";
import InviteAcceptPage from "./page";

// Public, standalone shell for invitation acceptance. Mirrors /login's provider
// stack (I18n / Theme / Redux / Nuqs) so the invitee never loads ClientLayout,
// admin navigation, or any authenticated bootstrap call.
function RouteComponent() {
	const { token } = Route.useParams();
	return (
		<I18nProvider>
			<ThemeProvider attribute="class" defaultTheme="system" enableSystem>
				<ReduxProvider>
					<NuqsAdapter>
						<div className="bg-background min-h-screen">
							<InviteAcceptPage token={token} />
						</div>
					</NuqsAdapter>
				</ReduxProvider>
			</ThemeProvider>
		</I18nProvider>
	);
}

function PendingCard() {
	const { resolvedTheme } = useTheme();
	const { t } = useTranslation("governance-ui");
	const { logoSrc, logoAlt } = useBranding(resolvedTheme === "dark");
	return (
		<div className="flex min-h-screen items-center justify-center p-4">
			<div className="w-full max-w-md">
				<div className="border-border bg-card w-full space-y-6 rounded-sm border p-8">
					<div className="flex items-center justify-center">
						<img src={logoSrc} alt={logoAlt} width={160} height={26} className="max-h-[40px] w-auto max-w-[220px] object-contain" />
					</div>
					<div className="text-muted-foreground py-6 text-center text-sm">{t("inviteAccept.loading")}</div>
				</div>
			</div>
		</div>
	);
}

function PendingComponent() {
	return (
		<I18nProvider>
			<ThemeProvider attribute="class" defaultTheme="system" enableSystem>
				<ReduxProvider>
					<PendingCard />
				</ReduxProvider>
			</ThemeProvider>
		</I18nProvider>
	);
}

export const Route = createFileRoute("/invite/$token")({
	pendingComponent: PendingComponent,
	pendingMs: 0,
	component: RouteComponent,
});