import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";
import { AlertTriangle, Check, Copy } from "lucide-react";
import { useTranslation } from "react-i18next";

interface OneTimeSecretRevealProps {
	/** Plaintext secret value. Shown exactly once per create/rotate flow. */
	value: string;
	/** Key name shown under the value so the member knows which key this is. */
	name: string;
	/** Invoked by the explicit "I saved it" acknowledgement. */
	onDone: () => void;
	warningTestId: string;
	valueTestId: string;
	copyTestId: string;
	doneTestId: string;
}

/**
 * Shared one-time secret reveal body used by both member-key creation and
 * rotation sheets. The caller owns the Sheet chrome and must keep it from
 * closing on outside interaction while this is visible — the plaintext value
 * cannot be retrieved again.
 */
export function OneTimeSecretReveal({ value, name, onDone, warningTestId, valueTestId, copyTestId, doneTestId }: OneTimeSecretRevealProps) {
	const { t } = useTranslation("governance-ui");
	const { copy, copied } = useCopyToClipboard({ toastOnSuccess: true });

	return (
		<div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-4">
			<Alert variant="destructive" data-testid={warningTestId}>
				<AlertTriangle className="h-4 w-4" />
				<AlertDescription>{t("users.memberKeys.create.shownOnce")}</AlertDescription>
			</Alert>

			<div className="space-y-2">
				<Label>{t("users.memberKeys.create.valueLabel")}</Label>
				<div className="bg-muted flex items-start gap-2 rounded-sm p-3">
					<code className="min-w-0 flex-1 font-mono text-base leading-relaxed break-all select-all" data-testid={valueTestId}>
						{value}
					</code>
					<Button type="button" variant="outline" size="sm" onClick={() => copy(value)} data-testid={copyTestId}>
						{copied ? <Check className="mr-1 h-4 w-4" /> : <Copy className="mr-1 h-4 w-4" />}
						{t("users.memberKeys.create.copy")}
					</Button>
				</div>
				<p className="text-muted-foreground text-xs">{t("users.memberKeys.create.nameHint", { name })}</p>
			</div>

			<div className="mt-auto flex justify-end">
				<Button type="button" onClick={onDone} data-testid={doneTestId}>
					{t("users.memberKeys.create.done")}
				</Button>
			</div>
		</div>
	);
}