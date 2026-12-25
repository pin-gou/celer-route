import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { getErrorMessage, useRotateMemberVirtualKeyMutation } from "@/lib/store";
import type { MemberVirtualKey, MemberVirtualKeyCreated } from "@/lib/store/apis/sessionApi";
import { localizeSecurityErrorMessage } from "@/lib/utils/securityErrorMessages";
import { AlertTriangle, KeyRound, Loader2, RefreshCw } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { OneTimeSecretReveal } from "./oneTimeSecretReveal";

interface RotateMemberKeySheetProps {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	vk: MemberVirtualKey | null;
	/** Fired after the rotation succeeds so the list can refresh. */
	onRotated?: (vk: MemberVirtualKeyCreated) => void;
}

/**
 * Rotates a member-owned VK value. The old secret is invalidated immediately
 * and the new plaintext value is returned once — the sheet stays on a reveal
 * state until the member explicitly acknowledges they saved it.
 */
export function RotateMemberKeySheet({ open, onOpenChange, vk, onRotated }: RotateMemberKeySheetProps) {
	const { t } = useTranslation("governance-ui");
	const [rotateKey, { isLoading }] = useRotateMemberVirtualKeyMutation();
	const [rotated, setRotated] = useState<MemberVirtualKeyCreated | null>(null);
	const [error, setError] = useState<string | null>(null);

	// Reset only on close (mirrors CreateMemberKeySheet): invalidating the list
	// tag after rotation must not wipe the one-time reveal.
	useEffect(() => {
		if (open) return;
		setRotated(null);
		setError(null);
	}, [open]);

	const handleRotate = async () => {
		if (!vk || isLoading) return;
		setError(null);
		try {
			const res = await rotateKey({ vkID: vk.id }).unwrap();
			setRotated(res.virtual_key);
			onRotated?.(res.virtual_key);
		} catch (e) {
			setError(localizeSecurityErrorMessage(getErrorMessage(e), t));
		}
	};

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent
				className="flex w-full flex-col gap-4 sm:max-w-lg"
				data-testid="member-key-rotate-sheet"
				onInteractOutside={(event) => {
					// The new plaintext value is unrecoverable; require the explicit
					// "I saved it" action while it is on screen.
					if (rotated) event.preventDefault();
				}}
			>
				<SheetHeader>
					<SheetTitle className="flex items-center gap-2">
						{rotated ? <KeyRound className="h-4 w-4" /> : <RefreshCw className="h-4 w-4" />}
						{rotated ? t("users.memberKeys.rotate.successTitle") : t("users.memberKeys.rotate.title")}
					</SheetTitle>
					<SheetDescription>
						{rotated ? t("users.memberKeys.create.successDesc") : t("users.memberKeys.rotate.description", { name: vk?.name ?? "" })}
					</SheetDescription>
				</SheetHeader>

				{rotated ? (
					<OneTimeSecretReveal
						value={rotated.value}
						name={rotated.name}
						onDone={() => onOpenChange(false)}
						warningTestId="member-key-rotate-created-warning"
						valueTestId="member-key-rotate-created-value"
						copyTestId="member-key-rotate-created-copy"
						doneTestId="member-key-rotate-done"
					/>
				) : (
					<div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-4">
						<Alert variant="destructive" data-testid="member-key-rotate-warning">
							<AlertTriangle className="h-4 w-4" />
							<AlertDescription>{t("users.memberKeys.rotate.warning", { name: vk?.name ?? "" })}</AlertDescription>
						</Alert>

						{error && (
							<Alert variant="destructive" data-testid="member-key-rotate-error">
								<AlertTriangle className="h-4 w-4" />
								<AlertDescription>{error}</AlertDescription>
							</Alert>
						)}

						<div className="mt-auto flex justify-end gap-2">
							<Button type="button" variant="outline" onClick={() => onOpenChange(false)} data-testid="member-key-rotate-cancel">
								{t("users.memberKeys.create.cancel")}
							</Button>
							<Button type="button" onClick={() => void handleRotate()} disabled={!vk || isLoading} data-testid="member-key-rotate-submit">
								{isLoading ? <Loader2 className="mr-2 h-4 w-4 animate-spin" /> : <RefreshCw className="mr-2 h-4 w-4" />}
								{isLoading ? t("users.memberKeys.rotate.submitting") : t("users.memberKeys.rotate.confirm")}
							</Button>
						</div>
					</div>
				)}
			</SheetContent>
		</Sheet>
	);
}