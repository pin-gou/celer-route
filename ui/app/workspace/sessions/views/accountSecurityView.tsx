import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import FullPageLoader from "@/components/fullPageLoader";
import {
	getErrorMessage,
	useChangeAdminPasswordMutation,
	useGetAdminSessionMeQuery,
	useListAdminSessionsQuery,
	useRevokeAdminSessionMutation,
	useRevokeOtherAdminSessionsMutation,
	useTotpDisableMutation,
	useTotpEnableMutation,
	useTotpSetupMutation,
	type TotpSetupResponse,
} from "@/lib/store";
import { getPasswordPolicyFailures } from "@/lib/utils/validation";
import { AlertTriangle, KeyRound, LogOut, RefreshCw, ShieldCheck } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

function formatTime(value: string | null | undefined) {
	if (!value) return "—";
	try {
		return new Date(value).toLocaleString();
	} catch {
		return value;
	}
}

export default function AccountSecurityView() {
	const { t } = useTranslation("governance-ui");
	const { data: me, isLoading: meLoading, error: meError, refetch: refetchMe } = useGetAdminSessionMeQuery();

	const [kindFilter, setKindFilter] = useState<"all" | "admin" | "member">("all");
	const {
		data: sessionsData,
		isLoading: sessionsLoading,
		isFetching: sessionsFetching,
		error: sessionsError,
		refetch: refetchSessions,
	} = useListAdminSessionsQuery(
		{ kind: kindFilter === "all" ? undefined : kindFilter, limit: 200, offset: 0 },
		{ skip: !me?.authenticated },
	);

	const [changePassword, { isLoading: changingPassword }] = useChangeAdminPasswordMutation();
	const [totpSetup, { isLoading: settingUpTotp }] = useTotpSetupMutation();
	const [totpEnable, { isLoading: enablingTotp }] = useTotpEnableMutation();
	const [totpDisable, { isLoading: disablingTotp }] = useTotpDisableMutation();
	const [revokeSession, { isLoading: revokingSession }] = useRevokeAdminSessionMutation();
	const [revokeOthers, { isLoading: revokingOthers }] = useRevokeOtherAdminSessionsMutation();

	const [pwdForm, setPwdForm] = useState({ current_password: "", new_password: "", confirm_password: "" });
	const [pwdError, setPwdError] = useState("");

	const [setupData, setSetupData] = useState<TotpSetupResponse | null>(null);
	const [enableCode, setEnableCode] = useState("");
	const [enableError, setEnableError] = useState("");
	const [backupCodes, setBackupCodes] = useState<string[]>([]);
	const [disableForm, setDisableForm] = useState({ password: "", code: "" });
	const [disableError, setDisableError] = useState("");

	if (meLoading) return <FullPageLoader />;
	if (meError || !me) {
		return (
			<div className="text-destructive p-6 text-sm" data-testid="account-security-error">
				{getErrorMessage(meError)}
			</div>
		);
	}

	const submitPassword = async (e: React.FormEvent<HTMLFormElement>) => {
		e.preventDefault();
		setPwdError("");
		if (pwdForm.new_password !== pwdForm.confirm_password) {
			setPwdError(t("accountSecurity.passwordMismatch"));
			return;
		}
		const failures = getPasswordPolicyFailures(pwdForm.new_password);
		if (failures.length > 0) {
			setPwdError(t("accountSecurity.passwordPolicyError", { failures: failures.join(", ") }));
			return;
		}
		try {
			await changePassword({ current_password: pwdForm.current_password, new_password: pwdForm.new_password }).unwrap();
			toast.success(t("accountSecurity.passwordChanged"));
			setPwdForm({ current_password: "", new_password: "", confirm_password: "" });
			refetchSessions();
		} catch (err) {
			setPwdError(getErrorMessage(err));
		}
	};

	const startTotpSetup = async () => {
		setEnableError("");
		setBackupCodes([]);
		try {
			const res = await totpSetup().unwrap();
			setSetupData(res);
			setEnableCode("");
		} catch (err) {
			toast.error(getErrorMessage(err));
		}
	};

	const confirmTotpEnable = async (e: React.FormEvent<HTMLFormElement>) => {
		e.preventDefault();
		setEnableError("");
		try {
			const res = await totpEnable({ code: enableCode.trim() }).unwrap();
			setBackupCodes(res.backup_codes ?? []);
			setSetupData(null);
			setEnableCode("");
			toast.success(t("accountSecurity.totpEnabledToast"));
			refetchMe();
		} catch (err) {
			setEnableError(getErrorMessage(err));
		}
	};

	const submitTotpDisable = async (e: React.FormEvent<HTMLFormElement>) => {
		e.preventDefault();
		setDisableError("");
		try {
			await totpDisable({ password: disableForm.password, code: disableForm.code.trim() }).unwrap();
			setDisableForm({ password: "", code: "" });
			setBackupCodes([]);
			toast.success(t("accountSecurity.totpDisabledToast"));
			refetchMe();
		} catch (err) {
			setDisableError(getErrorMessage(err));
		}
	};

	const handleRevoke = async (id: number) => {
		try {
			const res = await revokeSession(id).unwrap();
			if (res.current) {
				window.location.href = "/login";
				return;
			}
			toast.success(t("accountSecurity.sessionRevoked"));
			refetchSessions();
		} catch (err) {
			toast.error(getErrorMessage(err));
		}
	};

	const handleRevokeOthers = async () => {
		try {
			const res = await revokeOthers().unwrap();
			toast.success(t("accountSecurity.otherSessionsRevoked", { count: res.revoked_count }));
			refetchSessions();
		} catch (err) {
			toast.error(getErrorMessage(err));
		}
	};

	const roleLabel = (role: string) => t(`adminUsers.roles.${role}`, { defaultValue: role });
	const sessions = sessionsData?.sessions ?? [];

	return (
		<div className="flex h-full w-full flex-col gap-4 p-6" data-testid="account-security-view">
			<header>
				<h1 className="text-foreground text-2xl font-semibold" data-testid="account-security-title">
					{t("accountSecurity.title")}
				</h1>
				<p className="text-muted-foreground mt-1 text-sm">{t("accountSecurity.subtitle")}</p>
			</header>

			<Card className="py-0" data-testid="account-security-identity-card">
				<CardHeader className="px-5 py-4">
					<CardTitle className="flex items-center gap-2 text-base">
						<ShieldCheck className="h-4 w-4" />
						{me.username}
					</CardTitle>
					<CardDescription>{me.display_name || me.username}</CardDescription>
				</CardHeader>
				<CardContent className="flex flex-wrap items-center gap-3 px-5 pb-5 text-sm">
					<Badge data-testid="account-security-role">{roleLabel(me.role)}</Badge>
					<Badge variant="secondary" data-testid="account-security-auth-type">
						{me.legacy_admin ? t("accountSecurity.legacyAdmin") : t("accountSecurity.adminUserAccount")}
					</Badge>
					{me.auth_bypassed && <Badge variant="outline">{t("accountSecurity.authBypassed")}</Badge>}
				</CardContent>
			</Card>

			{/* Change password */}
			<Card className="py-0" data-testid="account-security-password-card">
				<CardHeader className="px-5 py-4">
					<CardTitle className="flex items-center gap-2 text-base">
						<KeyRound className="h-4 w-4" />
						{t("accountSecurity.passwordTitle")}
					</CardTitle>
					<CardDescription>{t("accountSecurity.passwordDescription")}</CardDescription>
				</CardHeader>
				<CardContent className="px-5 pb-5">
					{me.legacy_admin ? (
						<Alert data-testid="account-security-legacy-password-note">
							<AlertTriangle className="h-4 w-4" />
							<AlertTitle>{t("accountSecurity.legacyPasswordTitle")}</AlertTitle>
							<AlertDescription>
								{t("accountSecurity.legacyPasswordDescription")}{" "}
								<a href="/workspace/config/security" className="underline">
									{t("accountSecurity.goToSecuritySettings")}
								</a>
							</AlertDescription>
						</Alert>
					) : (
						<form onSubmit={submitPassword} className="space-y-3" data-testid="account-security-password-form">
							{pwdError && (
								<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="account-security-password-error">
									{pwdError}
								</div>
							)}
							<div className="grid gap-3 md:grid-cols-3">
								<div className="space-y-1">
									<Label htmlFor="current-password">{t("accountSecurity.currentPassword")}</Label>
									<Input
										id="current-password"
										type="password"
										autoComplete="current-password"
										value={pwdForm.current_password}
										onChange={(e) => setPwdForm((f) => ({ ...f, current_password: e.target.value }))}
										data-testid="account-security-current-password"
									/>
								</div>
								<div className="space-y-1">
									<Label htmlFor="new-password">{t("accountSecurity.newPassword")}</Label>
									<Input
										id="new-password"
										type="password"
										autoComplete="new-password"
										value={pwdForm.new_password}
										onChange={(e) => setPwdForm((f) => ({ ...f, new_password: e.target.value }))}
										data-testid="account-security-new-password"
									/>
								</div>
								<div className="space-y-1">
									<Label htmlFor="confirm-password">{t("accountSecurity.confirmPassword")}</Label>
									<Input
										id="confirm-password"
										type="password"
										autoComplete="new-password"
										value={pwdForm.confirm_password}
										onChange={(e) => setPwdForm((f) => ({ ...f, confirm_password: e.target.value }))}
										data-testid="account-security-confirm-password"
									/>
								</div>
							</div>
							<p className="text-muted-foreground text-xs">{t("accountSecurity.passwordHint")}</p>
							<Button type="submit" isLoading={changingPassword} disabled={changingPassword} data-testid="account-security-password-submit">
								{t("accountSecurity.changePassword")}
							</Button>
						</form>
					)}
				</CardContent>
			</Card>

			{/* TOTP 2FA */}
			<Card className="py-0" data-testid="account-security-totp-card">
				<CardHeader className="px-5 py-4">
					<CardTitle className="flex items-center gap-2 text-base">
						<ShieldCheck className="h-4 w-4" />
						{t("accountSecurity.totpTitle")}
					</CardTitle>
					<CardDescription>{t("accountSecurity.totpDescription")}</CardDescription>
				</CardHeader>
				<CardContent className="space-y-4 px-5 pb-5">
					{backupCodes.length > 0 && (
						<Alert data-testid="account-security-totp-backup-codes">
							<AlertTriangle className="h-4 w-4" />
							<AlertTitle>{t("accountSecurity.backupCodesTitle")}</AlertTitle>
							<AlertDescription>
								<p className="mb-2">{t("accountSecurity.backupCodesDescription")}</p>
								<div className="grid grid-cols-2 gap-2 font-mono text-xs md:grid-cols-4">
									{backupCodes.map((code) => (
										<span key={code} className="bg-muted rounded px-2 py-1">
											{code}
										</span>
									))}
								</div>
							</AlertDescription>
						</Alert>
					)}
					{!me.totp_available && !me.totp_enabled ? (
						<p className="text-muted-foreground text-sm" data-testid="account-security-totp-unavailable">
							{t("accountSecurity.totpLegacyUnavailable")}
						</p>
					) : me.totp_enabled ? (
						<div className="space-y-3">
							<Badge data-testid="account-security-totp-enabled-badge">{t("accountSecurity.totpEnabledLabel")}</Badge>
							<form onSubmit={submitTotpDisable} className="space-y-3" data-testid="account-security-totp-disable-form">
								{disableError && (
									<div
										className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm"
										data-testid="account-security-totp-disable-error"
									>
										{disableError}
									</div>
								)}
								<div className="grid gap-3 md:grid-cols-2">
									<div className="space-y-1">
										<Label htmlFor="totp-disable-password">{t("accountSecurity.currentPassword")}</Label>
										<Input
											id="totp-disable-password"
											type="password"
											autoComplete="current-password"
											value={disableForm.password}
											onChange={(e) => setDisableForm((f) => ({ ...f, password: e.target.value }))}
											data-testid="account-security-totp-disable-password"
										/>
									</div>
									<div className="space-y-1">
										<Label htmlFor="totp-disable-code">{t("accountSecurity.totpCodeLabel")}</Label>
										<Input
											id="totp-disable-code"
											value={disableForm.code}
											onChange={(e) => setDisableForm((f) => ({ ...f, code: e.target.value }))}
											placeholder={t("accountSecurity.totpCodePlaceholder")}
											data-testid="account-security-totp-disable-code"
										/>
									</div>
								</div>
								<Button
									type="submit"
									variant="destructive"
									isLoading={disablingTotp}
									disabled={disablingTotp}
									data-testid="account-security-totp-disable-button"
								>
									{t("accountSecurity.disableTotp")}
								</Button>
							</form>
						</div>
					) : setupData ? (
						<div className="space-y-4" data-testid="account-security-totp-setup-panel">
							<div className="space-y-1">
								<p className="text-sm font-medium">{t("accountSecurity.setupSecretLabel")}</p>
								<code className="bg-muted block rounded px-2 py-1 font-mono text-sm break-all" data-testid="account-security-totp-secret">
									{setupData.secret}
								</code>
							</div>
							<div className="space-y-1">
								<p className="text-sm font-medium">{t("accountSecurity.setupUriLabel")}</p>
								<code className="bg-muted block rounded px-2 py-1 font-mono text-xs break-all" data-testid="account-security-totp-uri">
									{setupData.otpauth_uri}
								</code>
							</div>
							<form onSubmit={confirmTotpEnable} className="space-y-3" data-testid="account-security-totp-enable-form">
								{enableError && (
									<div
										className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm"
										data-testid="account-security-totp-enable-error"
									>
										{enableError}
									</div>
								)}
								<div className="space-y-1">
									<Label htmlFor="totp-enable-code">{t("accountSecurity.totpCodeLabel")}</Label>
									<Input
										id="totp-enable-code"
										value={enableCode}
										onChange={(e) => setEnableCode(e.target.value)}
										placeholder={t("accountSecurity.totpCodePlaceholder")}
										data-testid="account-security-totp-enable-code"
									/>
								</div>
								<div className="flex items-center gap-2">
									<Button type="submit" isLoading={enablingTotp} disabled={enablingTotp} data-testid="account-security-totp-enable-button">
										{t("accountSecurity.enableTotp")}
									</Button>
									<Button
										type="button"
										variant="outline"
										onClick={() => {
											setSetupData(null);
											setEnableError("");
										}}
									>
										{t("adminUsers.cancel")}
									</Button>
								</div>
							</form>
						</div>
					) : (
						<Button
							onClick={startTotpSetup}
							isLoading={settingUpTotp}
							disabled={settingUpTotp}
							data-testid="account-security-totp-setup-button"
						>
							{t("accountSecurity.setupTotp")}
						</Button>
					)}
				</CardContent>
			</Card>

			{/* Sessions */}
			<Card className="py-0" data-testid="admin-sessions-card">
				<CardHeader className="flex flex-col gap-3 px-5 py-4 md:flex-row md:items-center md:justify-between">
					<div>
						<CardTitle className="flex items-center gap-2 text-base">
							<LogOut className="h-4 w-4" />
							{t("accountSecurity.sessionsTitle")}
						</CardTitle>
						<CardDescription>{t("accountSecurity.sessionsDescription")}</CardDescription>
					</div>
					<div className="flex items-center gap-2">
						{me.is_platform_admin && (
							<Select value={kindFilter} onValueChange={(v) => setKindFilter(v as "all" | "admin" | "member")}>
								<SelectTrigger className="h-8 w-32 text-sm" data-testid="admin-sessions-filter-kind">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{t("accountSecurity.kindAll")}</SelectItem>
									<SelectItem value="admin">{t("accountSecurity.kindAdmin")}</SelectItem>
									<SelectItem value="member">{t("accountSecurity.kindMember")}</SelectItem>
								</SelectContent>
							</Select>
						)}
						<Button
							variant="outline"
							size="sm"
							onClick={() => refetchSessions()}
							isLoading={sessionsFetching}
							data-testid="admin-sessions-refresh"
						>
							<RefreshCw className="mr-1 h-4 w-4" />
							{t("accountSecurity.refresh")}
						</Button>
						<Button
							variant="outline"
							size="sm"
							onClick={handleRevokeOthers}
							isLoading={revokingOthers}
							data-testid="admin-sessions-revoke-others"
						>
							{t("accountSecurity.revokeOthers")}
						</Button>
					</div>
				</CardHeader>
				<CardContent className="px-0 pb-0">
					{sessionsError ? (
						<div className="text-destructive px-5 py-6 text-sm" data-testid="admin-sessions-error">
							{getErrorMessage(sessionsError)}
						</div>
					) : sessionsLoading ? (
						<div className="text-muted-foreground px-5 py-10 text-center text-sm" data-testid="admin-sessions-loading">
							{t("accountSecurity.loadingSessions")}
						</div>
					) : sessions.length === 0 ? (
						<div className="text-muted-foreground px-5 py-10 text-center text-sm" data-testid="admin-sessions-empty">
							{t("accountSecurity.emptySessions")}
						</div>
					) : (
						<Table data-testid="admin-sessions-table">
							<TableHeader>
								<TableRow>
									<TableHead>{t("accountSecurity.colSession")}</TableHead>
									<TableHead>{t("accountSecurity.colActor")}</TableHead>
									<TableHead>{t("accountSecurity.colToken")}</TableHead>
									<TableHead>{t("accountSecurity.colCreated")}</TableHead>
									<TableHead>{t("accountSecurity.colExpires")}</TableHead>
									<TableHead>{t("accountSecurity.colStatus")}</TableHead>
									<TableHead className="text-right">{t("accountSecurity.colAction")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{sessions.map((s) => (
									<TableRow key={s.id} data-testid={`admin-sessions-row-${s.id}`}>
										<TableCell className="font-mono text-xs">#{s.id}</TableCell>
										<TableCell>
											<div className="font-medium">{s.actor}</div>
											<div className="text-muted-foreground text-xs">
												{s.kind} · {s.actor_type}
											</div>
										</TableCell>
										<TableCell className="font-mono text-xs">{s.token_masked}</TableCell>
										<TableCell className="text-muted-foreground text-xs">{formatTime(s.created_at)}</TableCell>
										<TableCell className="text-muted-foreground text-xs">{formatTime(s.expires_at)}</TableCell>
										<TableCell>
											<div className="flex items-center gap-1">
												{s.current && <Badge>{t("accountSecurity.currentBadge")}</Badge>}
												{s.expired && <Badge variant="outline">{t("accountSecurity.expiredBadge")}</Badge>}
											</div>
										</TableCell>
										<TableCell className="text-right">
											<Button
												variant="outline"
												size="sm"
												onClick={() => handleRevoke(s.id)}
												isLoading={revokingSession}
												data-testid={`admin-sessions-revoke-${s.id}`}
											>
												{t("accountSecurity.revoke")}
											</Button>
										</TableCell>
									</TableRow>
								))}
							</TableBody>
						</Table>
					)}
				</CardContent>
			</Card>
		</div>
	);
}