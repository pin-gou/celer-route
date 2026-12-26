import { MemberLogsPanel } from "@/components/memberLogs/memberLogsPanel";
import { FileText } from "lucide-react";
import { useTranslation } from "react-i18next";

export default function MemberLogsView() {
	const { t } = useTranslation("governance-ui");
	return (
		<div className="mx-auto max-w-6xl space-y-6 p-6 md:p-8" data-testid="member-logs">
			<header>
				<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold" data-testid="member-logs-title">
					<FileText className="h-6 w-6" />
					{t("memberLogs.title")}
				</h1>
				<p className="text-muted-foreground mt-1 text-sm">{t("memberLogs.subtitle")}</p>
			</header>
			<MemberLogsPanel />
		</div>
	);
}