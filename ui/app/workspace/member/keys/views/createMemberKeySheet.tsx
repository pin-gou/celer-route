import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";
import { getErrorMessage, useCreateMemberVirtualKeyMutation, useMemberMeQuery } from "@/lib/store";
import type { MemberVirtualKeyCreated } from "@/lib/store/apis/sessionApi";
import { AlertTriangle, Check, Copy, KeyRound, Loader2 } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

interface CreateMemberKeySheetProps {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	/** Fired once the key exists, so the list can refresh before the sheet closes. */
	onCreated?: (vk: MemberVirtualKeyCreated) => void;
}

type Translate = (key: string, options?: Record<string, unknown>) => string;

/**
 * Maps the member-create endpoint's documented failures onto readable copy.
 *
 * The handler returns 400 for "no team" / "multiple teams, pick one", 403
 * for a team the caller does not belong to, and 409 when the team has no
 * team-owned shared key yet (an administrator still has to attach the
 * team's provider keys). Status is the primary signal; the message match is
 * only a fallback for older gateways that collapse the 400 cases.
 */
export function describeCreateMemberKeyError(error: unknown, t: Translate): string {
	const status = typeof error === "object" && error && "status" in error ? (error as { status?: unknown }).status : undefined;
	const raw = getErrorMessage(error).toLowerCase();

	// Message first: 409 also covers a duplicate explicit name, which must not
	// be mistaken for "the team has no shared configuration".
	if (raw.includes("shared provider configuration")) {
		return t("users.memberKeys.create.errorNoTeamConfig");
	}
	if (raw.includes("multiple teams")) {
		return t("users.memberKeys.create.errorMultipleTeams");
	}
	if (raw.includes("not an active member of any team")) {
		return t("users.memberKeys.create.errorNoTeam");
	}
	if (raw.includes("not an active member of the requested team") || status === 403) {
		return t("users.memberKeys.create.errorNotMember");
	}
	if (status === 409 && !raw.includes("already exists")) {
		return t("users.memberKeys.create.errorNoTeamConfig");
	}
	return getErrorMessage(error);
}

/**
 * Member self-service key creation.
 *
 * The key inherits the team's shared provider configuration server-side, so
 * the member only names it, picks a team when they belong to more than one,
 * and optionally sets an expiry. The plaintext value is returned exactly
 * once — the sheet stays on a dedicated reveal state until the member
 * acknowledges they saved it.
 */
export function CreateMemberKeySheet({ open, onOpenChange, onCreated }: CreateMemberKeySheetProps) {
	const { t } = useTranslation("governance-ui");
	const { copy, copied } = useCopyToClipboard({ toastOnSuccess: true });
	const me = useMemberMeQuery();
	const [createKey, { isLoading }] = useCreateMemberVirtualKeyMutation();

	const teams = useMemo(() => me.data?.teams ?? [], [me.data]);

	const [name, setName] = useState("");
	const [teamId, setTeamId] = useState("");
	const [expiresAt, setExpiresAt] = useState("");
	const [created, setCreated] = useState<MemberVirtualKeyCreated | null>(null);
	const [error, setError] = useState<string | null>(null);

	// State is reset when the sheet closes, not when it opens: creating a key
	// invalidates the member tag, which refetches /member/me and hands back a
	// new `teams` identity. Resetting on open would then wipe the one-time
	// reveal the moment the secret arrives.
	useEffect(() => {
		if (open) return;
		setName("");
		setExpiresAt("");
		setError(null);
		setCreated(null);
		setTeamId("");
	}, [open]);

	const noTeam = !me.isLoading && teams.length === 0;
	const needsTeamChoice = teams.length > 1;
	const canSubmit = !me.isLoading && !noTeam && (!needsTeamChoice || !!teamId);

	const handleSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
		event.preventDefault();
		if (!canSubmit || isLoading) return;
		setError(null);
		// A single membership needs no picker; name it explicitly so the
		// request is unambiguous even if the member joins another team later.
		const effectiveTeamId = teams.length === 1 ? teams[0].id : teamId;
		try {
			const res = await createKey({
				name: name.trim() || undefined,
				team_id: effectiveTeamId || undefined,
				expires_at: expiresAt ? new Date(expiresAt).toISOString() : undefined,
			}).unwrap();
			setCreated(res.virtual_key);
			onCreated?.(res.virtual_key);
		} catch (e) {
			setError(describeCreateMemberKeyError(e, t));
		}
	};

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent
				className="flex w-full flex-col gap-4 sm:max-w-lg"
				data-testid="member-key-create-sheet"
				onInteractOutside={(event) => {
					// The plaintext value is unrecoverable; require the explicit
					// "I saved it" action while it is on screen.
					if (created) event.preventDefault();
				}}
			>
				<SheetHeader>
					<SheetTitle className="flex items-center gap-2">
						<KeyRound className="h-4 w-4" />
						{created ? t("users.memberKeys.create.successTitle") : t("users.memberKeys.create.title")}
					</SheetTitle>
					<SheetDescription>
						{created ? t("users.memberKeys.create.successDesc") : t("users.memberKeys.create.description")}
					</SheetDescription>
				</SheetHeader>

				{created ? (
					<div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-4">
						<Alert variant="destructive" data-testid="member-key-created-warning">
							<AlertTriangle className="h-4 w-4" />
							<AlertDescription>{t("users.memberKeys.create.shownOnce")}</AlertDescription>
						</Alert>

						<div className="space-y-2">
							<Label>{t("users.memberKeys.create.valueLabel")}</Label>
							<div className="bg-muted flex items-start gap-2 rounded-sm p-3">
								<code
									className="min-w-0 flex-1 font-mono text-base leading-relaxed break-all select-all"
									data-testid="member-key-created-value"
								>
									{created.value}
								</code>
								<Button type="button" variant="outline" size="sm" onClick={() => copy(created.value)} data-testid="member-key-created-copy">
									{copied ? <Check className="mr-1 h-4 w-4" /> : <Copy className="mr-1 h-4 w-4" />}
									{t("users.memberKeys.create.copy")}
								</Button>
							</div>
							<p className="text-muted-foreground text-xs">{t("users.memberKeys.create.nameHint", { name: created.name })}</p>
						</div>

						<div className="mt-auto flex justify-end">
							<Button type="button" onClick={() => onOpenChange(false)} data-testid="member-key-create-done">
								{t("users.memberKeys.create.done")}
							</Button>
						</div>
					</div>
				) : (
					<form className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-4" onSubmit={handleSubmit}>
						{noTeam && (
							<Alert variant="destructive" data-testid="member-key-create-no-team">
								<AlertTriangle className="h-4 w-4" />
								<AlertDescription>{t("users.memberKeys.create.errorNoTeam")}</AlertDescription>
							</Alert>
						)}

						<div className="space-y-2">
							<Label htmlFor="member-key-name">{t("users.memberKeys.create.nameLabel")}</Label>
							<Input
								id="member-key-name"
								value={name}
								onChange={(e) => setName(e.target.value)}
								placeholder={t("users.memberKeys.create.namePlaceholder")}
								data-testid="member-key-create-name"
							/>
						</div>

						{needsTeamChoice && (
							<div className="space-y-2">
								<Label>{t("users.memberKeys.create.teamLabel")}</Label>
								<Select value={teamId} onValueChange={setTeamId}>
									<SelectTrigger data-testid="member-key-create-team">
										<SelectValue placeholder={t("users.memberKeys.create.teamPlaceholder")} />
									</SelectTrigger>
									<SelectContent>
										{teams.map((team) => (
											<SelectItem key={team.id} value={team.id}>
												{team.name}
											</SelectItem>
										))}
									</SelectContent>
								</Select>
								<p className="text-muted-foreground text-xs">{t("users.memberKeys.create.teamHint")}</p>
							</div>
						)}

						{!needsTeamChoice && teams.length === 1 && (
							<div className="space-y-2">
								<Label>{t("users.memberKeys.create.teamLabel")}</Label>
								<p className="text-sm" data-testid="member-key-create-team-resolved">
									{teams[0].name}
								</p>
							</div>
						)}

						<div className="space-y-2">
							<Label htmlFor="member-key-expiry">{t("users.memberKeys.create.expiryLabel")}</Label>
							<Input
								id="member-key-expiry"
								type="datetime-local"
								value={expiresAt}
								onChange={(e) => setExpiresAt(e.target.value)}
								data-testid="member-key-create-expiry"
							/>
							<p className="text-muted-foreground text-xs">{t("users.memberKeys.create.expiryHint")}</p>
						</div>

						{error && (
							<Alert variant="destructive" data-testid="member-key-create-error">
								<AlertTriangle className="h-4 w-4" />
								<AlertDescription>{error}</AlertDescription>
							</Alert>
						)}

						<div className="mt-auto flex justify-end gap-2">
							<Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
								{t("users.memberKeys.create.cancel")}
							</Button>
							<Button type="submit" disabled={!canSubmit || isLoading} data-testid="member-key-create-submit">
								{isLoading ? <Loader2 className="mr-2 h-4 w-4 animate-spin" /> : <KeyRound className="mr-2 h-4 w-4" />}
								{t("users.memberKeys.create.submit")}
							</Button>
						</div>
					</form>
				)}
			</SheetContent>
		</Sheet>
	);
}