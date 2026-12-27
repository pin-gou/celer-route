import { Moon, Sun } from "lucide-react";
import { useTheme } from "next-themes";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdownMenu";
import { cn } from "@/lib/utils";

export function ThemeToggle({
	className = "",
	menuSide,
	menuAlign = "end",
}: {
	className?: string;
	menuSide?: "top" | "right" | "bottom" | "left";
	menuAlign?: "start" | "center" | "end";
}) {
	const { setTheme } = useTheme();
	const { t } = useTranslation("common");
	const label = t("theme.toggleTheme");

	return (
		<DropdownMenu>
			<DropdownMenuTrigger asChild>
				<Button
					type="button"
					variant="ghost"
					size="icon"
					data-testid="theme-toggle-trigger"
					aria-label={label}
					title={label}
					className={cn(
						"text-muted-foreground hover:text-primary relative h-8 w-8 border-0 p-0 ring-offset-0 outline-none select-none focus-visible:ring-2",
						className,
					)}
				>
					<Sun className="h-4.5 w-4.5 scale-100 rotate-0 transition-all dark:scale-0 dark:-rotate-90" strokeWidth={2} />
					<Moon className="absolute h-4.5 w-4.5 scale-0 rotate-90 transition-all dark:scale-100 dark:rotate-0" strokeWidth={2} />
					<span className="sr-only">{label}</span>
				</Button>
			</DropdownMenuTrigger>
			<DropdownMenuContent side={menuSide} align={menuAlign}>
				<DropdownMenuItem onClick={() => setTheme("light")}>{t("theme.light")}</DropdownMenuItem>
				<DropdownMenuItem onClick={() => setTheme("dark")}>{t("theme.dark")}</DropdownMenuItem>
				<DropdownMenuItem onClick={() => setTheme("system")}>{t("theme.system")}</DropdownMenuItem>
			</DropdownMenuContent>
		</DropdownMenu>
	);
}