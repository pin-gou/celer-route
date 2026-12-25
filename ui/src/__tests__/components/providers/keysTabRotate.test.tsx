// @vitest-environment jsdom
//
// Phase 8 (R3/R4/K4/V4) — KeysTab must show credential provenance without
// leaking plaintext, surface rotation consequences + config_hash sync alert in
// the rotate dialog, report refresh failures instead of a pure success toast,
// and localize known rotation API errors.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { TooltipProvider } from "@/components/ui/tooltip";
import i18n from "i18next";
import { beforeEach, describe, expect, it, vi } from "vitest";
import zhProviders from "@/locales/zh-CN/providers.json";
import zhCommon from "@/locales/zh-CN/common.json";

const mocks = vi.hoisted(() => ({
	keys: [] as Array<Record<string, unknown>>,
	rotate: vi.fn(),
	refetch: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
	toastWarning: vi.fn(),
	toastInfo: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	getErrorMessage: (error: unknown) => {
		if (
			error &&
			typeof error === "object" &&
			"data" in error &&
			error.data &&
			typeof error.data === "object" &&
			"error" in error.data &&
			error.data.error &&
			typeof error.data.error === "object" &&
			"message" in error.data.error &&
			typeof error.data.error.message === "string"
		) {
			return error.data.error.message;
		}
		if (error instanceof Error) return error.message;
		return String(error);
	},
}));

vi.mock("@/lib/store/apis/providersApi", () => ({
	useGetProviderKeysQuery: () => ({ data: mocks.keys, isLoading: false, refetch: mocks.refetch }),
	useUpdateProviderKeyMutation: () => [vi.fn(), { isLoading: false }],
	useDeleteProviderKeyMutation: () => [vi.fn(), { isLoading: false }],
	useRotateProviderKeyMutation: () => [mocks.rotate, { isLoading: false }],
	useRefreshProviderModelsMutation: () => [vi.fn(), { isLoading: false }],
	useRefreshProviderKeyModelsMutation: () => [vi.fn(), { isLoading: false }],
	useBatchUpdateProviderKeysMutation: () => [vi.fn(), { isLoading: false }],
}));

vi.mock("@/lib/rbac", () => ({
	RbacOperation: { Create: "create", Update: "update", View: "view", Delete: "delete" },
	RbacResource: { ModelProvider: "modelProvider" },
	useRbac: () => true,
}));

vi.mock("sonner", () => ({
	toast: {
		success: (...args: unknown[]) => mocks.toastSuccess(...args),
		error: (...args: unknown[]) => mocks.toastError(...args),
		warning: (...args: unknown[]) => mocks.toastWarning(...args),
		info: (...args: unknown[]) => mocks.toastInfo(...args),
	},
}));

vi.mock("@/app/workspace/providers/dialogs/addNewKeySheet", () => ({
	default: () => null,
}));

if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
	Element.prototype.scrollIntoView = () => {};
}

import { KeysTab } from "@/app/workspace/providers/$id/views/KeysTab";
import type { ModelProvider } from "@/lib/types/config";

const provider = { name: "openai" } as ModelProvider;

function renderKeysTab() {
	return render(
		<TooltipProvider>
			<KeysTab provider={provider} />
		</TooltipProvider>,
	);
}

function key(id: string, overrides: Record<string, unknown> = {}) {
	return {
		id,
		name: `key-${id}`,
		weight: 1,
		enabled: true,
		models: ["*"],
		...overrides,
	};
}

async function openRotateDialog(keyId: string) {
	fireEvent.click(screen.getByTestId(`provider-key-rotate-${keyId}`));
	await waitFor(() => expect(screen.getByTestId("provider-key-rotate-dialog")).toBeTruthy());
}

describe("KeysTab — credential rotation experience", () => {
	beforeEach(async () => {
		mocks.keys = [];
		mocks.rotate.mockReset();
		mocks.refetch.mockReset();
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
		mocks.toastWarning.mockReset();
		mocks.toastInfo.mockReset();

		i18n.addResourceBundle("zh-CN", "providers", zhProviders, true, true);
		i18n.addResourceBundle("zh-CN", "common", zhCommon, true, true);
		await i18n.changeLanguage("zh-CN");
	});

	it("shows plain/env/vault credential sources with refs and never renders plaintext values", () => {
		mocks.keys = [
			key("plain", {
				value: { value: "sk-plaintext-secret-0123456789", ref: "", type: "plain_text" },
			}),
			key("env", {
				value: { value: "sk-env-resolved-secret-0123456789", ref: "env.OPENAI_API_KEY", type: "env" },
			}),
			key("vault", {
				value: { value: "sk-vault-resolved-secret-0123456789", ref: "vault.openai/key", type: "vault" },
			}),
			key("infer", {
				value: { ref: "env.INFERRED_OPENAI_KEY" },
			}),
		];

		renderKeysTab();

		expect(screen.getByTestId("provider-key-source-plain").textContent).toContain("明文存储");
		expect(screen.getByTestId("provider-key-source-env").textContent).toContain("环境变量");
		expect(screen.getByTestId("provider-key-source-env").textContent).toContain("env.OPENAI_API_KEY");
		expect(screen.getByTestId("provider-key-source-vault").textContent).toContain("Vault 密钥");
		expect(screen.getByTestId("provider-key-source-vault").textContent).toContain("vault.openai/key");
		expect(screen.getByTestId("provider-key-source-infer").textContent).toContain("环境变量");
		expect(screen.getByTestId("provider-key-source-infer").textContent).toContain("env.INFERRED_OPENAI_KEY");

		const bodyText = document.body.textContent ?? "";
		expect(bodyText).not.toContain("sk-plaintext-secret-0123456789");
		expect(bodyText).not.toContain("sk-env-resolved-secret-0123456789");
		expect(bodyText).not.toContain("sk-vault-resolved-secret-0123456789");

		expect(screen.getByTestId("provider-key-rotate-env")).toBeTruthy();
	});

	it("shows source, consequences, and config_hash sync alert in the rotate dialog", async () => {
		mocks.keys = [
			key("env", {
				value: { value: "sk-env-resolved-secret-0123456789", ref: "env.OPENAI_API_KEY", type: "env" },
				config_hash: "abc123",
			}),
		];

		renderKeysTab();
		await openRotateDialog("env");

		const source = screen.getByTestId("provider-key-rotate-source");
		expect(source.textContent).toContain("env.OPENAI_API_KEY");
		expect(source.textContent).not.toContain("sk-env-resolved-secret-0123456789");

		const warning = screen.getByTestId("provider-key-rotate-warning");
		expect(warning.textContent).toContain("旧凭证立即失效");
		expect(warning.textContent).toContain("新凭证将写入存储");
		expect(warning.textContent).toContain("替换为存储值");
		expect(warning.textContent).toContain("不支持自动回滚");

		const configSync = screen.getByTestId("provider-key-rotate-config-sync");
		expect(configSync.textContent).toContain("config.json");
	});

	it("omits the config_hash sync alert when the key is not synced from config.json", async () => {
		mocks.keys = [
			key("plain", {
				value: { value: "sk-plaintext-secret-0123456789", ref: "", type: "plain_text" },
			}),
		];

		renderKeysTab();
		await openRotateDialog("plain");

		expect(screen.queryByTestId("provider-key-rotate-config-sync")).toBeNull();
	});

	it("shows success toast for refreshed status and warning toast for failed refresh", async () => {
		mocks.keys = [
			key("plain", {
				value: { value: "sk-plaintext-secret-0123456789", ref: "", type: "plain_text" },
			}),
		];
		mocks.rotate.mockReturnValue({
			unwrap: () =>
				Promise.resolve({
					message: "Provider key rotated",
					key: key("plain", { value: { value: "sk-redacted****", ref: "", type: "plain_text" } }),
					refresh_status: "refreshed",
				}),
		});

		const firstRender = renderKeysTab();
		await openRotateDialog("plain");
		fireEvent.change(screen.getByTestId("provider-key-rotate-input"), { target: { value: "sk-new-secret-0123456789" } });
		fireEvent.click(screen.getByTestId("provider-key-rotate-confirm"));

		await waitFor(() => expect(mocks.toastSuccess).toHaveBeenCalled());
		expect(mocks.toastWarning).not.toHaveBeenCalled();
		expect(mocks.toastSuccess.mock.calls[0]?.[0]).toBe("Provider 凭证已轮换");
		expect(mocks.toastSuccess.mock.calls[0]?.[1]?.description).toContain("旧凭证已失效");
		expect(mocks.rotate).toHaveBeenCalledWith({
			provider: "openai",
			keyId: "plain",
			value: "sk-new-secret-0123456789",
		});
		firstRender.unmount();

		mocks.toastSuccess.mockReset();
		mocks.toastWarning.mockReset();
		mocks.keys = [
			key("plain", {
				value: { value: "sk-plaintext-secret-0123456789", ref: "", type: "plain_text" },
			}),
		];
		mocks.rotate.mockReturnValue({
			unwrap: () =>
				Promise.resolve({
					message: "Provider key rotated",
					key: key("plain", { value: { value: "sk-redacted****", ref: "", type: "plain_text" } }),
					refresh_status: "failed",
					warnings: ["credential saved, but model refresh failed: catalog unavailable"],
				}),
		});

		const { unmount } = renderKeysTab();
		await openRotateDialog("plain");
		fireEvent.change(screen.getByTestId("provider-key-rotate-input"), { target: { value: "sk-new-secret-0123456789" } });
		fireEvent.click(screen.getByTestId("provider-key-rotate-confirm"));

		await waitFor(() => expect(mocks.toastWarning).toHaveBeenCalled());
		expect(mocks.toastWarning.mock.calls[0]?.[0]).toBe("Provider 凭证已轮换，但模型刷新失败");
		expect(mocks.toastWarning.mock.calls[0]?.[1]?.description).toContain("catalog unavailable");
		expect(mocks.toastSuccess).not.toHaveBeenCalled();
		expect(screen.getByTestId("provider-key-rotate-refresh-warning").textContent).toContain("catalog unavailable");
		unmount();
	});

	it("shows skipped hint when refresh was skipped", async () => {
		mocks.keys = [
			key("plain", {
				value: { value: "sk-plaintext-secret-0123456789", ref: "", type: "plain_text" },
			}),
		];
		mocks.rotate.mockReturnValue({
			unwrap: () =>
				Promise.resolve({
					message: "Provider key rotated",
					key: key("plain", { value: { value: "sk-redacted****", ref: "", type: "plain_text" } }),
					refresh_status: "skipped",
				}),
		});

		renderKeysTab();
		await openRotateDialog("plain");
		fireEvent.change(screen.getByTestId("provider-key-rotate-input"), { target: { value: "sk-new-secret-0123456789" } });
		fireEvent.click(screen.getByTestId("provider-key-rotate-confirm"));

		await waitFor(() => expect(mocks.toastSuccess).toHaveBeenCalled());
		expect(mocks.toastSuccess.mock.calls[0]?.[1]?.description).toContain("已跳过该密钥的模型刷新");
		expect(mocks.toastWarning).not.toHaveBeenCalled();
	});

	it("maps known rotation API errors to localized Chinese text", async () => {
		const cases: Array<[string, string]> = [
			["value is required: paste the new credential", "必须提供新凭证"],
			["masked previews cannot be rotated: paste the new credential in plaintext", "脱敏占位符不能用于轮换"],
			["new value must differ from the current credential: enter a different key", "新凭证不能与当前凭证相同"],
			["Cannot rotate keys on a keyless provider; this provider does not use credentials", "无法轮换密钥"],
			["Provider key not found; refresh the key list and try again", "未找到该提供商密钥"],
			["Provider not found; refresh the provider list and try again", "未找到该提供商"],
		];
		for (const [raw, expected] of cases) {
			mocks.keys = [
				key("plain", {
					value: { value: "sk-plaintext-secret-0123456789", ref: "", type: "plain_text" },
				}),
			];
			mocks.rotate.mockReturnValue({
				unwrap: () => Promise.reject({ status: 400, data: { error: { message: raw } } }),
			});
			mocks.toastError.mockReset();

			const { unmount } = renderKeysTab();
			await openRotateDialog("plain");
			fireEvent.change(screen.getByTestId("provider-key-rotate-input"), { target: { value: "sk-new-secret-0123456789" } });
			fireEvent.click(screen.getByTestId("provider-key-rotate-confirm"));

			await waitFor(() => expect(mocks.toastError).toHaveBeenCalled());
			expect(mocks.toastError.mock.calls[0]?.[1]?.description).toContain(expected);
			unmount();
		}
	});

	it("surfaces localized inline + toast errors for failed rotation requests", async () => {
		mocks.keys = [
			key("plain", {
				value: { value: "sk-plaintext-secret-0123456789", ref: "", type: "plain_text" },
			}),
		];
		mocks.rotate.mockReturnValue({
			unwrap: () =>
				Promise.reject({
					status: 400,
					data: {
						error: {
							message: "masked previews cannot be rotated: paste the new credential in plaintext",
						},
					},
				}),
		});

		renderKeysTab();
		await openRotateDialog("plain");
		fireEvent.change(screen.getByTestId("provider-key-rotate-input"), { target: { value: "abcd************wxyz" } });
		fireEvent.click(screen.getByTestId("provider-key-rotate-confirm"));

		await waitFor(() => expect(mocks.toastError).toHaveBeenCalled());
		expect(mocks.toastError.mock.calls[0]?.[1]?.description).toContain("脱敏占位符不能用于轮换");
		expect(screen.getByTestId("provider-key-rotate-error").textContent).toContain("脱敏占位符不能用于轮换");
		expect(screen.getByTestId("provider-key-rotate-dialog")).toBeTruthy();
	});
});