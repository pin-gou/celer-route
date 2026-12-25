// @vitest-environment jsdom
//
// Phase 3 (S1/T3): the security settings page renders a read-only Storage
// Encryption card from GET /api/config storage_encryption, with plaintext-mode
// and plaintext-row warnings plus next-step CLI commands and docs link.
import { render, screen } from "@testing-library/react";
import i18n from "i18next";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { BifrostConfig, StorageEncryptionStatus } from "@/lib/types/config";
import { DefaultCoreConfig } from "@/lib/types/config";
import configEn from "@/locales/en/config.json";
import SecurityView from "@/app/workspace/config/views/securityView";

const mocks = vi.hoisted(() => ({
	config: undefined as BifrostConfig | undefined,
}));

vi.mock("@/lib/store", () => ({
	useGetCoreConfigQuery: () => ({ data: mocks.config }),
	useUpdateCoreConfigMutation: () => [vi.fn(), { isLoading: false }],
	getErrorMessage: (error: unknown) => String(error),
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
}));

// The shared test setup initializes i18n with only the plugins namespace.
i18n.addResourceBundle("en", "config", configEn, true, true);

function makeConfig(storageEncryption?: StorageEncryptionStatus): BifrostConfig {
	return {
		client_config: {
			...DefaultCoreConfig,
			allowed_origins: [],
			allowed_headers: [],
			required_headers: [],
			whitelisted_routes: [],
		},
		framework_config: {} as BifrostConfig["framework_config"],
		is_db_connected: true,
		is_cache_connected: false,
		is_logs_connected: false,
		is_git_available: true,
		auth_config: {
			admin_username: { value: "admin", ref: "" },
			admin_password: { value: "<redacted>", ref: "" },
			is_enabled: true,
		},
		storage_encryption: storageEncryption,
	};
}

describe("SecurityView storage encryption card", () => {
	beforeEach(() => {
		mocks.config = undefined;
	});

	it("renders enabled status, custom salt, zero count and docs link", () => {
		mocks.config = makeConfig({
			enabled: true,
			plaintext_storage_allowed: false,
			custom_salt_configured: true,
			plaintext_row_count: 0,
			plaintext_rows_by_table: {},
		});

		render(<SecurityView />);

		expect(screen.getByTestId("security-encryption-card")).toBeTruthy();
		expect(screen.getByTestId("security-encryption-status").textContent).toBe("Encryption enabled");
		expect(screen.getByText("Configured")).toBeTruthy();
		expect(screen.getByTestId("security-encryption-plaintext-count").textContent).toBe("0 rows");
		expect(screen.queryByTestId("security-encryption-warning")).toBeNull();

		const docsLink = screen.getByTestId("security-encryption-docs-link");
		expect(docsLink.getAttribute("href")).toBe("https://pin-gou.github.io/celer-route/features/encryption");
	});

	it("renders plaintext mode warning with re-encrypt dry-run/confirm commands", () => {
		mocks.config = makeConfig({
			enabled: false,
			plaintext_storage_allowed: true,
			custom_salt_configured: null,
		});

		render(<SecurityView />);

		expect(screen.getByTestId("security-encryption-status").textContent).toBe("Plaintext mode");
		expect(screen.getByTestId("security-encryption-plaintext-count").textContent).toBe("Unknown");
		const warning = screen.getByTestId("security-encryption-warning");
		expect(warning.textContent).toContain("Plaintext storage is enabled");
		expect(warning.textContent).toContain("celer-route-admin admin re-encrypt");
		expect(screen.getByText("celer-route-admin admin re-encrypt --dry-run")).toBeTruthy();
		expect(screen.getByText("celer-route-admin admin re-encrypt --confirm")).toBeTruthy();
	});

	it("renders plaintext row counts and per-table breakdown warning", () => {
		mocks.config = makeConfig({
			enabled: true,
			plaintext_storage_allowed: false,
			custom_salt_configured: false,
			plaintext_row_count: 3,
			plaintext_rows_by_table: { config_keys: 2, config_providers: 1, sessions: 0 },
		});

		render(<SecurityView />);

		expect(screen.getByText("Using default salt")).toBeTruthy();
		const count = screen.getByTestId("security-encryption-plaintext-count");
		expect(count.textContent).toBe("3 rows (config_keys=2, config_providers=1)");
		const warning = screen.getByTestId("security-encryption-warning");
		expect(warning.textContent).toContain("Plaintext rows still exist");
		expect(warning.textContent).toContain("config_keys=2");
		expect(warning.textContent).toContain("--dry-run");
		expect(warning.textContent).toContain("--confirm");
	});

	it("renders unknown state without crashing when storage_encryption is missing", () => {
		mocks.config = makeConfig(undefined);

		render(<SecurityView />);

		expect(screen.getByTestId("security-encryption-card")).toBeTruthy();
		expect(screen.getByTestId("security-encryption-status").textContent).toBe("Unknown");
		expect(screen.getByTestId("security-encryption-plaintext-count").textContent).toBe("Unknown");
		expect(screen.getByTestId("security-encryption-warning").textContent).toContain("Encryption status is unavailable");
	});

	it("warns when plaintext opt-in is still on while encryption is enabled", () => {
		mocks.config = makeConfig({
			enabled: true,
			plaintext_storage_allowed: true,
			custom_salt_configured: false,
			plaintext_row_count: 0,
		});

		render(<SecurityView />);

		expect(screen.getByTestId("security-encryption-status").textContent).toBe("Encryption enabled (plaintext storage opt-in still on)");
		expect(screen.getByTestId("security-encryption-warning").textContent).toContain("Remove the plaintext storage opt-in");
	});

	it("shows configuration error when encryption is disabled without plaintext opt-in", () => {
		mocks.config = makeConfig({
			enabled: false,
			plaintext_storage_allowed: false,
			custom_salt_configured: null,
		});

		render(<SecurityView />);

		expect(screen.getByTestId("security-encryption-status").textContent).toBe("Configuration error");
		expect(screen.getByTestId("security-encryption-warning").textContent).toContain("Encryption is not configured");
	});
});