import { useOnboardingChecklist } from "@/hooks/useOnboardingChecklist";
import { Navigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import FreeTierRecommendationCard from "../components/freeTierRecommendationCard";
import ProviderTopologyCard from "../components/providerTopologyCard";
import QuickStartCard from "../components/quickStartCard";
import SystemHealthCard from "../components/systemHealthCard";

/**
 * Home is the "is everything wired up?" surface: health, providers, getting
 * started. Usage analytics (tokens, cost, latency, rankings) live on the
 * Dashboard — the two used to overlap, and the endpoint snippet used to appear
 * in three places (here, onboarding, agent setup), which made it unclear which
 * screen was the canonical one.
 */
export default function HomePage() {
	const { t } = useTranslation("common");
	const { isFirstTimeSetup, checklistReady } = useOnboardingChecklist({});

	// First-run gate: send users without an admin to the onboarding wizard.
	if (checklistReady && isFirstTimeSetup) {
		return <Navigate to="/workspace/onboarding" replace />;
	}

	return (
		<div className="mx-auto w-full max-w-7xl space-y-4">
			<header className="space-y-1">
				<h1 className="text-2xl font-semibold tracking-tight">{t("home.pageTitle")}</h1>
			</header>

			<SystemHealthCard />
			<FreeTierRecommendationCard />
			<ProviderTopologyCard />
			<QuickStartCard />
		</div>
	);
}