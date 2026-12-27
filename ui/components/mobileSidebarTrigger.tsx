import { Button } from "@/components/ui/button";
import { useSidebar } from "@/components/ui/sidebar";
import { useIsMobile } from "@/hooks/use-mobile";
import { Menu } from "lucide-react";
import { useTranslation } from "react-i18next";

// Mobile-only hamburger trigger — sits at the top of the workspace content on
// phones so the user can open the Sheet-mode sidebar (which is hidden by
// design on narrow viewports, see ui/components/ui/sidebar.tsx). Uses
// useSidebar() so it shares state with the sidebar's Sheet drawer.
export function MobileSidebarTrigger() {
	const isMobile = useIsMobile();
	const { toggleSidebar } = useSidebar();
	const { t } = useTranslation("common");
	if (!isMobile) return null;
	return (
		<Button
			type="button"
			variant="ghost"
			size="icon"
			className="text-muted-foreground hover:text-foreground hover:bg-sidebar-accent -ml-1 h-10 w-10"
			onClick={toggleSidebar}
			data-testid="mobile-sidebar-trigger"
			aria-label={t("sidebar.openNavigationMenu")}
			title={t("sidebar.openNavigationMenu")}
		>
			<Menu className="size-5" />
		</Button>
	);
}