import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdownMenu";
import { useLocale } from "@/lib/i18n/useLocale";
import { LOCALE_LABELS } from "@/lib/i18n/config";
import { cn } from "@/lib/utils";
import { Languages } from "lucide-react";
import { useTranslation } from "react-i18next";

export function LanguageSwitcher({
	className = "",
	menuSide,
	menuAlign = "end",
}: {
	className?: string;
	menuSide?: "top" | "right" | "bottom" | "left";
	menuAlign?: "start" | "center" | "end";
}) {
	const { locale, setLocale, availableLocales } = useLocale();
	const { t } = useTranslation("common");
	const label = t("language.switchLanguage");

	return (
		<DropdownMenu>
			<DropdownMenuTrigger asChild>
				<button
					type="button"
					className={cn(
						"text-muted-foreground hover:text-primary flex h-8 min-w-8 cursor-pointer items-center justify-center gap-1.5 rounded-sm p-0.5 text-xs focus-visible:ring-2 focus-visible:outline-none",
						className,
					)}
					data-testid="language-switcher-trigger"
					aria-label={label}
					title={label}
				>
					<Languages className="h-4 w-4" />
					<span className="hidden group-data-[collapsible=icon]:hidden">{locale}</span>
				</button>
			</DropdownMenuTrigger>
			<DropdownMenuContent side={menuSide} align={menuAlign} className="min-w-[120px]">
				{availableLocales.map((l) => (
					<DropdownMenuItem
						key={l}
						data-testid={`language-switcher-option-${l}`}
						onSelect={() => setLocale(l)}
						className={l === locale ? "bg-accent font-medium" : ""}
					>
						{LOCALE_LABELS[l]}
					</DropdownMenuItem>
				))}
			</DropdownMenuContent>
		</DropdownMenu>
	);
}