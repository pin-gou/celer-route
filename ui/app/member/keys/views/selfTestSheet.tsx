import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";
import { useMemberModelsQuery } from "@/lib/store";
import type { MemberVirtualKey } from "@/lib/store/apis/sessionApi";
import { executeMemberSelfTest, issueMemberSelfTestToken, type MemberSelfTestResult } from "@/lib/store/apis/memberSelfTestApi";
import { AlertTriangle, CheckCircle2, Copy, Play, ShieldCheck, XCircle } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

interface Props {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	keys: MemberVirtualKey[];
	initialKeyID?: string | null;
}

export function SelfTestSheet({ open, onOpenChange, keys, initialKeyID }: Props) {
	const { t } = useTranslation("governance-ui");
	const { copy } = useCopyToClipboard({ toastOnSuccess: false });
	const modelsQuery = useMemberModelsQuery(undefined, { skip: !open });
	const models = modelsQuery.data?.models ?? [];

	const [vkID, setVkID] = useState("");
	const [modelID, setModelID] = useState("");
	const [running, setRunning] = useState(false);
	const [result, setResult] = useState<MemberSelfTestResult | null>(null);
	const [error, setError] = useState<string | null>(null);

	useEffect(() => {
		if (!open) {
			setRunning(false);
			setResult(null);
			setError(null);
			return;
		}
		const preferred = initialKeyID && keys.some((k) => k.id === initialKeyID) ? initialKeyID : (keys[0]?.id ?? "");
		setVkID(preferred);
		setResult(null);
		setError(null);
	}, [open, initialKeyID, keys]);

	useEffect(() => {
		if (!open) return;
		if (modelID && models.some((m) => m.id === modelID)) return;
		setModelID(models[0]?.id ?? "");
	}, [open, models, modelID]);

	const selectedKey = keys.find((k) => k.id === vkID);

	const runTest = async () => {
		if (!vkID || !modelID || running) return;
		setRunning(true);
		setResult(null);
		setError(null);
		try {
			// The temp token lives only in this local scope; it is never stored in
			// React state, Redux, localStorage or logs, and is discarded after use.
			const issued = await issueMemberSelfTestToken(vkID);
			const res = await executeMemberSelfTest(vkID, modelID, issued.token);
			setResult(res);
		} catch (e) {
			setError(e instanceof Error ? e.message : String(e));
		} finally {
			setRunning(false);
		}
	};

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent className="w-full overflow-y-auto p-6 sm:max-w-lg" data-testid="member-key-self-test-sheet">
				<SheetHeader className="mb-4">
					<SheetTitle className="flex items-center gap-2">
						<ShieldCheck className="h-4 w-4" />
						{t("users.memberKeys.selfTest.title")}
					</SheetTitle>
					<SheetDescription>{t("users.memberKeys.selfTest.description")}</SheetDescription>
				</SheetHeader>

				<div className="space-y-4">
					<div className="space-y-1">
						<Label>{t("users.memberKeys.selfTest.keyLabel")}</Label>
						<Select value={vkID} onValueChange={setVkID}>
							<SelectTrigger data-testid="member-key-self-test-vk-select">
								<SelectValue placeholder={t("users.memberKeys.selfTest.selectKey")} />
							</SelectTrigger>
							<SelectContent>
								{keys.map((k) => (
									<SelectItem key={k.id} value={k.id}>
										{k.name}
									</SelectItem>
								))}
							</SelectContent>
						</Select>
						{selectedKey ? <p className="text-muted-foreground font-mono text-xs">{selectedKey.id}</p> : null}
					</div>

					<div className="space-y-1">
						<Label>{t("users.memberKeys.selfTest.modelLabel")}</Label>
						<Select value={modelID} onValueChange={setModelID} disabled={models.length === 0}>
							<SelectTrigger data-testid="member-key-self-test-model-select">
								<SelectValue placeholder={t("users.memberKeys.selfTest.selectModel")} />
							</SelectTrigger>
							<SelectContent>
								{models.map((m) => (
									<SelectItem key={m.id} value={m.id}>
										{m.id}
									</SelectItem>
								))}
							</SelectContent>
						</Select>
						{modelsQuery.isLoading ? (
							<p className="text-muted-foreground text-xs">{t("users.memberKeys.selfTest.loadingModels")}</p>
						) : models.length === 0 ? (
							<p className="text-muted-foreground text-xs" data-testid="member-key-self-test-no-models">
								{t("users.memberKeys.selfTest.noModels")}
							</p>
						) : null}
					</div>

					<div className="flex flex-wrap items-center gap-2">
						<Button
							onClick={() => void runTest()}
							disabled={!vkID || !modelID || !selectedKey?.is_active}
							isLoading={running}
							data-testid="member-key-self-test-run"
						>
							<Play className="mr-1 h-4 w-4" />
							{t("users.memberKeys.selfTest.run")}
						</Button>
						<span className="text-muted-foreground text-xs">{t("users.memberKeys.selfTest.hint")}</span>
					</div>

					{error ? (
						<Alert variant="destructive" data-testid="member-key-self-test-error">
							<AlertTriangle className="h-4 w-4" />
							<AlertDescription>{error}</AlertDescription>
						</Alert>
					) : null}

					{result ? (
						<div
							className={`space-y-2 rounded-md border p-3 ${result.ok ? "border-green-500/50 bg-green-50 dark:bg-green-950/20" : "border-destructive/50 bg-destructive/5"}`}
							data-testid="member-key-self-test-result"
						>
							<div className="flex items-center gap-2">
								{result.ok ? <CheckCircle2 className="h-4 w-4 text-green-600" /> : <XCircle className="text-destructive h-4 w-4" />}
								<span className="text-sm font-medium" data-testid="member-key-self-test-result-status">
									{result.ok ? t("users.memberKeys.selfTest.success") : t("users.memberKeys.selfTest.failed")}
								</span>
								<Badge variant={result.ok ? "success" : "destructive"}>HTTP {result.status_code}</Badge>
							</div>
							<div className="text-muted-foreground grid grid-cols-2 gap-1 text-xs">
								<span>{t("users.memberKeys.selfTest.resultModel")}</span>
								<span className="text-foreground font-mono break-all">
									{result.model}
									{result.provider ? ` (${result.provider})` : ""}
								</span>
								<span>{t("users.memberKeys.selfTest.resultLatency")}</span>
								<span className="text-foreground">{result.latency_ms} ms</span>
								{result.request_id ? (
									<>
										<span>{t("users.memberKeys.selfTest.resultRequestId")}</span>
										<button
											type="button"
											className="text-foreground inline-flex items-center gap-1 text-left font-mono"
											onClick={() => copy(result.request_id ?? "")}
											data-testid="member-key-self-test-copy-request-id"
										>
											<span className="truncate">{result.request_id}</span>
											<Copy className="h-3 w-3" />
										</button>
									</>
								) : null}
							</div>
							{result.error ? (
								<p className="text-destructive text-xs" data-testid="member-key-self-test-error-summary">
									{result.error.category} ({result.error.status_code}): {result.error.message}
								</p>
							) : null}
						</div>
					) : null}

					<p className="text-muted-foreground text-xs" data-testid="member-key-self-test-boundary-note">
						{t("users.memberKeys.selfTest.boundaryNote")}
					</p>
				</div>
			</SheetContent>
		</Sheet>
	);
}