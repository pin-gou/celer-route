import { KnownProvidersNames } from "@/lib/constants/logs";
import { getPasswordPolicyFailureKeys, isRedacted, type PasswordPolicyFailureKey } from "@/lib/utils/validation";
import { z } from "zod";
import i18n from "@/lib/i18n/config";

const t = (key: string, opts?: Record<string, unknown>) => i18n.t(key, opts);

// Global error map - turns Zod's default messages into readable, human-friendly ones.
// Individual schemas can still override by passing their own message.
z.config({
	customError: (issue) => {
		if (issue.code === "invalid_type") {
			// Field is missing / undefined
			if (issue.input === undefined || issue.input === null) {
				return t("validation.required");
			}
			const expected = issue.expected;
			const received = typeof issue.input;
			if (expected === "number") return t("validation.numberExpected");
			if (expected === "string") return t("validation.textExpected");
			if (expected === "boolean") return t("validation.booleanExpected");
			return t("validation.expectedType", { expected, received });
		}
		if (issue.code === "too_small") {
			if (issue.origin === "string" && issue.minimum === 1) {
				return t("validation.required");
			}
			if (issue.origin === "number") {
				return t("validation.minNumber", { n: String(issue.minimum) });
			}
			if (issue.origin === "array" && issue.minimum === 1) {
				return t("validation.oneItemRequired");
			}
		}
		if (issue.code === "too_big") {
			if (issue.origin === "number") {
				return t("validation.maxNumber", { n: String(issue.maximum) });
			}
			if (issue.origin === "string") {
				return t("validation.maxCharacters", { n: String(issue.maximum) });
			}
		}
		if (issue.code === "invalid_format") {
			if (issue.format === "url") return t("validation.urlInvalid");
			if (issue.format === "email") return t("validation.emailInvalid");
		}
		// For unions, surface the first child error message so that validation
		// constraints (e.g. .url()) are visible at the top level.
		if (issue.code === "invalid_union" && issue.errors?.[0]?.[0]?.message) {
			return issue.errors[0][0].message;
		}
		return undefined; // fall back to Zod default
	},
});

// Base Zod schemas matching the TypeScript types

// Known provider schema
export const knownProviderSchema = z.enum(KnownProvidersNames as unknown as [string, ...string[]]);

// Custom provider name schema (branded type simulation)
export const customProviderNameSchema = z.string().min(1, t("validation.fieldRequired", { field: "Custom provider name" }));

// Model provider name schema (union of known and custom providers)
export const modelProviderNameSchema = z.union([knownProviderSchema, customProviderNameSchema]);

// SecretVar schema - matches the Go SecretVar type from schemas/secretvar.go
export const _secretVarBase = z.object({
	value: z.string().optional(),
	ref: z.string().optional(),
	type: z.enum(["plain_text", "env", "vault"]).optional(),
});

// Extending the base schema
export const secretVarSchema = Object.assign(_secretVarBase, {
	required: (message: string) => _secretVarBase.refine((v) => !!v?.value?.trim() || !!v?.ref?.trim(), message),
});

// Helper to check if a secretVar field has a value or secret reference
function isSecretVarSet(v: { value?: string; ref?: string } | undefined): boolean {
	if (!v) return false;
	return !!v.value?.trim() || !!v.ref?.trim();
}

// Azure key config schema
export const azureKeyConfigSchema = z
	.object({
		_auth_type: z.enum(["api_key", "entra_id", "default_credential"]).optional(),
		endpoint: secretVarSchema.optional(),
		client_id: secretVarSchema.optional(),
		client_secret: secretVarSchema.optional(),
		tenant_id: secretVarSchema.optional(),
		scopes: z.array(z.string()).optional(),
	})
	.refine((data) => isSecretVarSet(data.endpoint), {
		message: t("validation.fieldRequired", { field: "Endpoint" }),
		path: ["endpoint"],
	})
	.refine(
		(data) => {
			// When using Entra ID, all three fields are required
			if (data._auth_type === "entra_id") {
				return isSecretVarSet(data.client_id) && isSecretVarSet(data.client_secret) && isSecretVarSet(data.tenant_id);
			}
			// Otherwise, if any Entra ID field is set, all three must be set
			const hasClientId = isSecretVarSet(data.client_id);
			const hasClientSecret = isSecretVarSet(data.client_secret);
			const hasTenantId = isSecretVarSet(data.tenant_id);
			const anyEntraField = hasClientId || hasClientSecret || hasTenantId;
			if (!anyEntraField) return true;
			return hasClientId && hasClientSecret && hasTenantId;
		},
		{
			message: t("validation.fieldRequired", { field: "Client ID, Client Secret, and Tenant ID" }),
			path: ["client_id"],
		},
	);

// Vertex key config schema
export const vertexKeyConfigSchema = z
	.object({
		_auth_type: z.enum(["service_account", "service_account_json", "api_key"]).optional(),
		project_id: secretVarSchema.optional(),
		project_number: secretVarSchema.optional(),
		region: secretVarSchema.optional(),
		auth_credentials: secretVarSchema.optional(),
		force_single_region: z.boolean().optional(),
	})
	.refine((data) => isSecretVarSet(data.project_id), {
		message: t("validation.fieldRequired", { field: "Project ID" }),
		path: ["project_id"],
	})
	.refine((data) => isSecretVarSet(data.region), {
		message: t("validation.fieldRequired", { field: "Region" }),
		path: ["region"],
	})
	.refine(
		(data) => {
			// When using service_account_json auth, auth_credentials is required
			if (data._auth_type === "service_account_json") {
				return isSecretVarSet(data.auth_credentials);
			}
			return true;
		},
		{
			message: t("validation.fieldRequired", { field: "Auth Credentials" }),
			path: ["auth_credentials"],
		},
	);

// S3 bucket configuration for Bedrock batch operations
export const s3BucketConfigSchema = z.object({
	bucket_name: z.string().min(1, t("validation.fieldRequired", { field: "Bucket name" })),
	prefix: z.string().optional(),
	is_default: z.boolean().optional(),
});

export const batchS3ConfigSchema = z.object({
	buckets: z.array(s3BucketConfigSchema).optional(),
});

// Interface VPC endpoint hosts, one per AWS endpoint service celer-route dials for Bedrock.
export const bedrockEndpointsSchema = z.object({
	runtime: secretVarSchema.optional(),
	control_plane: secretVarSchema.optional(),
	mantle: secretVarSchema.optional(),
	agent_runtime: secretVarSchema.optional(),
	s3: secretVarSchema.optional(),
});

// Bedrock key config schema
export const bedrockKeyConfigSchema = z
	.object({
		_auth_type: z.enum(["iam_role", "explicit", "api_key"]).optional(),
		access_key: secretVarSchema.optional(),
		secret_key: secretVarSchema.optional(),
		session_token: secretVarSchema.optional(),
		region: secretVarSchema.optional(),
		role_arn: secretVarSchema.optional(),
		external_id: secretVarSchema.optional(),
		session_name: secretVarSchema.optional(),
		batch_role_arn: secretVarSchema.optional(),
		arn: secretVarSchema.optional(),
		project_id: secretVarSchema.optional(),
		batch_s3_config: batchS3ConfigSchema.optional(),
		endpoints: bedrockEndpointsSchema.optional(),
	})
	.refine(
		(data) => {
			// Region is required for Bedrock
			return isSecretVarSet(data.region);
		},
		{
			message: t("validation.fieldRequired", { field: "Region" }),
			path: ["region"],
		},
	)
	.refine(
		(data) => {
			// When using explicit credentials, both access_key and secret_key are required
			if (data._auth_type === "explicit") {
				return isSecretVarSet(data.access_key) && isSecretVarSet(data.secret_key);
			}
			// Otherwise, if either is set both must be set
			const hasAccessKey = isSecretVarSet(data.access_key);
			const hasSecretKey = isSecretVarSet(data.secret_key);
			if (!hasAccessKey && !hasSecretKey) return true;
			return hasAccessKey && hasSecretKey;
		},
		{
			message: t("validation.fieldRequired", { field: "Access Key and Secret Key" }),
			path: ["access_key"],
		},
	);

// Bedrock Mantle key config schema (SigV4 credentials; no ARN / batch S3 config)
export const bedrockMantleKeyConfigSchema = z
	.object({
		_auth_type: z.enum(["iam_role", "explicit", "api_key"]).optional(),
		access_key: secretVarSchema.optional(),
		secret_key: secretVarSchema.optional(),
		session_token: secretVarSchema.optional(),
		region: secretVarSchema.optional(),
		role_arn: secretVarSchema.optional(),
		external_id: secretVarSchema.optional(),
		session_name: secretVarSchema.optional(),
		project_id: secretVarSchema.optional(),
		endpoints: bedrockEndpointsSchema.optional(),
	})
	.refine((data) => isSecretVarSet(data.region), {
		message: t("validation.fieldRequired", { field: "Region" }),
		path: ["region"],
	})
	.refine(
		(data) => {
			// Explicit auth must carry both keys; a region-only config fails at request time.
			if (data._auth_type === "explicit") {
				return isSecretVarSet(data.access_key) && isSecretVarSet(data.secret_key);
			}
			// If either access_key or secret_key is set, both must be set.
			const hasAccessKey = isSecretVarSet(data.access_key);
			const hasSecretKey = isSecretVarSet(data.secret_key);
			// IAM-role path: both keys empty is valid, but a lone session token cannot sign SigV4.
			if (!hasAccessKey && !hasSecretKey) return !isSecretVarSet(data.session_token);
			return hasAccessKey && hasSecretKey;
		},
		{
			message: t("validation.fieldRequired", { field: "Access Key and Secret Key" }),
			path: ["access_key"],
		},
	);

// VLLM key config schema
export const vllmKeyConfigSchema = z
	.object({
		url: secretVarSchema.optional(),
		model_name: z
			.string()
			.trim()
			.min(1, t("validation.fieldRequired", { field: "Model name" })),
	})
	.refine((data) => isSecretVarSet(data.url), {
		message: t("validation.fieldRequired", { field: "Server URL" }),
		path: ["url"],
	});

export const replicateKeyConfigSchema = z.object({
	use_deployments_endpoint: z.boolean(),
});

// Ollama key config schema
export const ollamaKeyConfigSchema = z
	.object({
		url: secretVarSchema.optional(),
	})
	.refine((data) => isSecretVarSet(data.url), {
		message: t("validation.fieldRequired", { field: "Server URL" }),
		path: ["url"],
	});

// SGL key config schema
export const sglKeyConfigSchema = z
	.object({
		url: secretVarSchema.optional(),
	})
	.refine((data) => isSecretVarSet(data.url), {
		message: t("validation.fieldRequired", { field: "Server URL" }),
		path: ["url"],
	});

// Model family enum schema — must mirror schemas.ModelFamily in Go.
export const modelFamilySchema = z.enum([
	"anthropic",
	"openai",
	"mistral",
	"cohere",
	"gemini",
	"gemma",
	"llama",
	"imagen",
	"veo",
	"nova",
	"titan",
]);

// AliasConfig schema — mirrors schemas.AliasConfig with the embedded
// provider sub-configs flattened to top-level optional fields (matches Go's
// embedded-pointer-struct JSON output).
const aliasConfigObjectSchema = z.object({
	model_id: z
		.string()
		.trim()
		.min(1, t("validation.fieldRequired", { field: "Model ID" })),
	model_name: z.string().trim().optional(),
	model_family: modelFamilySchema.optional(),
	description: z.string().optional(),
	region: secretVarSchema.optional(),
	// Azure overrides
	api_version: z.string().optional(),
	anthropic_version: z.string().optional(),
	endpoint: secretVarSchema.optional(),
	// Shared per-alias project override (Vertex / Bedrock / Bedrock Mantle)
	project_id: secretVarSchema.optional(),
	// Vertex overrides
	project_number: secretVarSchema.optional(),
	force_single_region: z.boolean().optional(),
	// Bedrock overrides
	inference_profile_arn: secretVarSchema.optional(),
	// Replicate overrides
	use_deployments_endpoint: z.boolean().optional(),
	use_anthropic_endpoints: z.boolean().optional(),
});

// The Go server emits the legacy string wire shape (`{"my-alias": "model-id"}`)
// for aliases that only carry ModelID — see AliasConfig.MarshalJSON. Accept
// both shapes here so edit-time validation doesn't reject hydrated state.
export const aliasConfigSchema = z.preprocess(
	(value) => (typeof value === "string" ? { model_id: value } : value),
	aliasConfigObjectSchema,
);

// Model provider key schema
export const modelProviderKeySchema = z
	.object({
		id: z.string().min(1, t("validation.fieldRequired", { field: "Id" })),
		name: z.string().min(1, t("validation.fieldRequired", { field: "Name" })),
		value: secretVarSchema.optional(),
		models: z.array(z.string()).optional().default(["*"]),
		blacklisted_models: z.array(z.string()).default([]).optional(),
		weight: z
			.union([z.number(), z.string()])
			.transform((val, ctx) => {
				if (typeof val === "number") return val;
				if (val.trim() === "") return 1.0;
				// Use Number() rather than parseFloat() so that strings like "0.5abc"
				// are rejected outright instead of silently parsing to 0.5.
				const num = Number(val);
				if (!Number.isFinite(num)) {
					ctx.addIssue({
						code: "custom",
						message: t("validation.rangeOutOfBounds", { field: "Weight", min: "0", max: "1" }),
					});
					return z.NEVER;
				}
				return num;
			})
			.pipe(
				z
					.number()
					.min(0, t("validation.minNumber", { n: "0" }))
					.max(1, t("validation.maxNumber", { n: "1" })),
			),
		aliases: z.record(z.string(), aliasConfigSchema).optional(),
		azure_key_config: azureKeyConfigSchema.optional(),
		vertex_key_config: vertexKeyConfigSchema.optional(),
		bedrock_key_config: bedrockKeyConfigSchema.optional(),
		bedrock_mantle_key_config: bedrockMantleKeyConfigSchema.optional(),
		vllm_key_config: vllmKeyConfigSchema.optional(),
		replicate_key_config: replicateKeyConfigSchema.optional(),
		ollama_key_config: ollamaKeyConfigSchema.optional(),
		sgl_key_config: sglKeyConfigSchema.optional(),
		use_for_batch_api: z.boolean().optional(),
		use_anthropic_endpoints: z.boolean().optional(),
		enabled: z.boolean().optional(),
	})
	.refine(
		(data) => {
			// Providers with dedicated config that never need a top-level API key
			if (data.vllm_key_config || data.replicate_key_config || data.ollama_key_config || data.sgl_key_config) {
				return true;
			}
			// Bedrock Mantle authenticates via SigV4 (its key config) or a Bearer key — only require
			// a top-level API key when the user explicitly chose the api_key auth method.
			if (data.bedrock_mantle_key_config) {
				if (data.bedrock_mantle_key_config._auth_type === "api_key") {
					return isSecretVarSet(data.value);
				}
				return true;
			}
			// Azure requires API key only when using api_key auth
			if (data.azure_key_config) {
				if (data.azure_key_config._auth_type === "api_key") {
					return isSecretVarSet(data.value);
				}
				return true;
			}
			// Bedrock only requires API key when using api_key auth
			if (data.bedrock_key_config) {
				if (data.bedrock_key_config._auth_type === "api_key") {
					return isSecretVarSet(data.value);
				}
				return true;
			}
			// Vertex requires API key only when using api_key auth
			if (data.vertex_key_config) {
				if (data.vertex_key_config._auth_type === "api_key") {
					return isSecretVarSet(data.value);
				}
				return true;
			}
			// Otherwise, value is required
			return isSecretVarSet(data.value);
		},
		{
			message: t("validation.fieldRequired", { field: "API Key" }),
			path: ["value"],
		},
	);

// Network config schema
export const networkConfigSchema = z
	.object({
		base_url: z.union([z.string().url(t("validation.urlInvalid")), z.string().length(0)]).optional(),
		extra_headers: z.record(z.string(), z.string()).optional(),
		default_request_timeout_in_seconds: z
			.number()
			.min(1, t("validation.minNumber", { n: "0" }))
			.max(3600, t("validation.maxNumber", { n: "3600" })),
		max_retries: z
			.number()
			.min(0, t("validation.minNumber", { n: "0" }))
			.max(10, t("validation.maxNumber", { n: "10" })),
		retry_backoff_initial: z.number().min(100),
		retry_backoff_max: z.number().min(100),
		insecure_skip_verify: z.boolean().optional(),
		ca_cert_pem: secretVarSchema.optional(),
		stream_idle_timeout_in_seconds: z
			.number()
			.int(t("validation.integerExpected"))
			.min(5, t("validation.minNumber", { n: "5" }))
			.max(3600, t("validation.maxNumber", { n: "3600" }))
			.optional(),
		keep_alive_timeout_in_seconds: z
			.number()
			.int(t("validation.integerExpected"))
			.min(1, t("validation.minNumber", { n: "1" }))
			.max(3600, t("validation.maxNumber", { n: "3600" }))
			.optional(),
		max_conns_per_host: z
			.number()
			.int(t("validation.integerExpected"))
			.min(1, t("validation.minNumber", { n: "1" }))
			.max(10000, t("validation.maxNumber", { n: "10000" }))
			.optional(),
		enforce_http2: z.boolean().optional(),
		http2_ping_interval_in_seconds: z
			.number()
			.int(t("validation.integerExpected"))
			.min(0, t("validation.minNumber", { n: "0" }))
			.max(3600, t("validation.maxNumber", { n: "3600" }))
			.optional(),
		allow_private_network: z.boolean().optional(),
	})
	.refine((d) => d.retry_backoff_initial <= d.retry_backoff_max, {
		message: t("validation.rangeOutOfBounds", { field: "retry_backoff_initial", min: "", max: "retry_backoff_max" }),
		path: ["retry_backoff_initial"],
	});

// Network form schema - more lenient for form inputs
export const networkFormConfigSchema = z
	.object({
		base_url: z
			.union([
				z
					.string()
					.url(t("validation.urlInvalid"))
					.refine((url) => url.startsWith("https://") || url.startsWith("http://"), {
						message: t("validation.urlInvalid"),
					}),
				z.string().length(0),
			])
			.optional(),
		extra_headers: z.record(z.string(), z.string()).optional(),
		default_request_timeout_in_seconds: z.coerce
			.number(t("validation.numberExpected"))
			.min(1, t("validation.minNumber", { n: "0" }))
			.max(172800, t("validation.maxNumber", { n: "172800" })),
		max_retries: z.coerce
			.number(t("validation.numberExpected"))
			.min(0, t("validation.minNumber", { n: "0" }))
			.max(10, t("validation.maxNumber", { n: "10" })),
		retry_backoff_initial: z.coerce
			.number(t("validation.numberExpected"))
			.min(100, t("validation.minNumber", { n: "100" }))
			.max(1000000, t("validation.maxNumber", { n: "1000000" })),
		retry_backoff_max: z.coerce
			.number(t("validation.numberExpected"))
			.min(100, t("validation.minNumber", { n: "100" }))
			.max(1000000, t("validation.maxNumber", { n: "1000000" })),
		insecure_skip_verify: z.boolean().optional(),
		ca_cert_pem: secretVarSchema.optional(),
		stream_idle_timeout_in_seconds: z.coerce
			.number(t("validation.numberExpected"))
			.int(t("validation.integerExpected"))
			.min(5, t("validation.minNumber", { n: "5" }))
			.max(3600, t("validation.maxNumber", { n: "3600" }))
			.optional(),
		keep_alive_timeout_in_seconds: z.coerce
			.number(t("validation.numberExpected"))
			.int(t("validation.integerExpected"))
			.min(1, t("validation.minNumber", { n: "1" }))
			.max(3600, t("validation.maxNumber", { n: "3600" }))
			.optional(),
		max_conns_per_host: z.coerce
			.number(t("validation.numberExpected"))
			.int(t("validation.integerExpected"))
			.min(1, t("validation.minNumber", { n: "1" }))
			.max(10000, t("validation.maxNumber", { n: "10000" }))
			.optional(),
		enforce_http2: z.boolean().optional(),
		http2_ping_interval_in_seconds: z.coerce
			.number(t("validation.numberExpected"))
			.int(t("validation.integerExpected"))
			.min(0, t("validation.minNumber", { n: "0" }))
			.max(3600, t("validation.maxNumber", { n: "3600" }))
			.optional(),
		allow_private_network: z.boolean().optional(),
	})
	.refine((d) => d.retry_backoff_initial <= d.retry_backoff_max, {
		message: t("validation.rangeOutOfBounds", { field: "Initial backoff", min: "", max: "max backoff" }),
		path: ["retry_backoff_initial"],
	});

// Concurrency and buffer size schema
export const concurrencyAndBufferSizeSchema = z.object({
	concurrency: z
		.number()
		.min(1, t("validation.minNumber", { n: "0" }))
		.max(100, t("validation.maxNumber", { n: "100" })),
	buffer_size: z
		.number()
		.min(1, t("validation.minNumber", { n: "0" }))
		.max(1000, t("validation.maxNumber", { n: "1000" })),
});

// Proxy type schema
export const proxyTypeSchema = z.enum(["none", "http", "socks5", "environment"]);

// Proxy config schema
export const proxyConfigSchema = z
	.object({
		type: proxyTypeSchema,
		url: secretVarSchema.optional(),
		username: secretVarSchema.optional(),
		password: secretVarSchema.optional(),
		ca_cert_pem: secretVarSchema.optional(),
	})
	.refine(
		(data) =>
			!(data.type === "http" || data.type === "socks5") ||
			data.url?.type === "env" ||
			data.url?.type === "vault" ||
			(data.url?.value && data.url.value.trim().length > 0),
		{
			message: t("validation.fieldRequired", { field: "Proxy URL" }),
			path: ["url"],
		},
	)
	.refine(
		(data) => {
			if ((data.type === "http" || data.type === "socks5") && data.url?.value?.trim()) {
				if (isRedacted(data.url.value)) {
					return true;
				}
				try {
					new URL(data.url.value);
					return true;
				} catch {
					return false;
				}
			}
			return true;
		},
		{
			message: t("validation.urlInvalid"),
			path: ["url"],
		},
	);

// Proxy form schema - more lenient for form inputs with conditional validation
export const proxyFormConfigSchema = z
	.object({
		type: proxyTypeSchema,
		url: secretVarSchema.optional(),
		username: secretVarSchema.optional(),
		password: secretVarSchema.optional(),
		ca_cert_pem: secretVarSchema.optional(),
	})
	.refine(
		(data) => {
			if (data.type === "none") {
				return true;
			}
			// URL is required when proxy type is http or socks5
			if (data.type === "http" || data.type === "socks5") {
				// Env-backed URLs may have empty resolved value before env resolution.
				if (!!(data.url?.type && data.url?.type !== "plain_text") || data.url?.ref) return true;
				// Literal URLs must be non-empty.
				if (!data.url?.value || data.url.value.trim().length === 0) return false;
			}
			return true;
		},
		{
			message: t("validation.fieldRequired", { field: "Proxy URL" }),
			path: ["url"],
		},
	)
	.refine(
		(data) => {
			// URL must be valid format when provided and proxy type requires it
			if ((data.type === "http" || data.type === "socks5") && data.url?.value && data.url.value.trim().length > 0) {
				if (isRedacted(data.url.value)) {
					return true;
				}
				try {
					new URL(data.url.value);
					return true;
				} catch {
					return false;
				}
			}
			return true;
		},
		{
			message: t("validation.urlInvalid"),
			path: ["url"],
		},
	);

// OpenAI Config tab
export const openaiConfigFormSchema = z.object({
	disable_store: z.boolean(),
});

export type OpenAIConfigFormSchema = z.infer<typeof openaiConfigFormSchema>;

// Default Parameters tab — generic per-model request parameter defaults
// (model → param → value). Rows are converted to a nested map on save; the map
// is flattened back to rows on load. Known params are driven by a registry that
// also dictates the value editor (currently only "reasoning_effort").
export const defaultParameterRowSchema = z.object({
	model: z.string().min(1, { message: t("validation.required") }),
	param: z.string().min(1, { message: t("validation.required") }),
	value: z.string().min(1, { message: t("validation.required") }),
});

export const defaultParametersFormSchema = z.object({
	rows: z.array(defaultParameterRowSchema),
});

export type DefaultParameterRowSchema = z.infer<typeof defaultParameterRowSchema>;
export type DefaultParametersFormSchema = z.infer<typeof defaultParametersFormSchema>;

// Cooldown policy schemas — mirror backend's CooldownPolicy / CooldownPolicyRule
// / CooldownPolicyMatch. Each match must have at least one predicate set;
// backend rejects fully empty matches as no-ops. ttl_seconds is required.
export const cooldownPolicyMatchSchema = z
	.object({
		status_code: z.number().int().min(100).max(599).optional(),
		message_contains: z.array(z.string().min(1)).optional(),
		type: z.array(z.string().min(1)).optional(),
		code: z.array(z.string().min(1)).optional(),
		// Pinned limiter dimension; absent = automatic detection from the error
		// body. Declared so a value configured through config.json/API survives a
		// save from this form instead of being stripped by zod.
		dimension: z.enum(["rpm", "tpm"]).optional(),
	})
	.refine(
		(m) =>
			m.status_code !== undefined ||
			(m.message_contains && m.message_contains.length > 0) ||
			(m.type && m.type.length > 0) ||
			(m.code && m.code.length > 0),
		{ message: "match must include at least one of status_code, message_contains, type, or code" },
	);

export const cooldownPolicyRuleSchema = z.object({
	match: z.array(cooldownPolicyMatchSchema).min(1),
	match_mode: z.enum(["any", "all"]).default("any"),
	ttl_seconds: z.number().int().min(1),
	// Rate-limit-only dimension split. Optional and 0/absent means "fall back
	// to ttl_seconds"; declared so a configured value is not stripped by zod
	// on the next save even when the form leaves the inputs blank. The bounds
	// mirror the backend (>= 0, no upper bound — same as ttl_seconds).
	rpm_ttl_seconds: z.number().int().min(0).optional(),
	tpm_ttl_seconds: z.number().int().min(0).optional(),
	enabled: z.boolean().optional(),
	scope: z.enum(["key", "model"]).optional(),
	// How ttl_seconds combines with the provider's Retry-After hint. Must be
	// declared here even if the UI never sets it: zod strips unknown keys, so
	// omitting it would silently erase a value configured via config.json/API
	// the next time anyone saves the policy from this form.
	retry_after_mode: z.enum(["off", "cap", "exact"]).optional(),
});

// ---------------------------------------------------------------------------
// Provider cooldown — optional capability sections (escalation / capacity /
// learning)
// ---------------------------------------------------------------------------
// These mirror schemas.CooldownEscalationConfig / CooldownCapacityConfig /
// CooldownLearningConfig. The same three sections exist in two places:
//
//   - the provider-cooldown *plugin* config (plugin-wide defaults), and
//   - a provider's own cooldown_policy (per-provider override).
//
// A provider-level section is tri-state: absent → inherit the plugin default,
// `{ enabled: false }` → explicitly off, otherwise → custom. Because of that,
// the per-provider variants are declared `.partial()` below: a provider only
// has to send the fields it cares about. Resolution is whole-section — a
// present section does NOT merge with the plugin default; fields it omits fall
// back to the built-in defaults (0 / "" meaning "use the backend default").
//
// Sections are declared before cooldownPolicySchema so it can reuse them
// instead of duplicating field definitions.

// Adaptive TTL upgrade — a key's cooldown TTL grows (1x, 2x, 4x …) while it
// keeps failing. max_multiplier is clamped to 1..16 by the backend (<= 0 → 4).
//
// `chronic` is declared but not edited here: it is the optional long-backoff
// sub-section configured via config.json / API. Declaring it is what keeps zod
// from stripping a stored block when this form saves an unrelated edit (zod
// drops unknown keys). Every field is optional so any partial stored object
// round-trips unchanged.
export const providerCooldownChronicConfigSchema = z.object({
	enabled: z.boolean().optional(),
	success_rate_threshold: z
		.number({ error: t("validation.numberExpected") })
		.gt(0, t("validation.minNumber", { n: "0" }))
		.lt(1, t("validation.maxNumber", { n: "1" }))
		.optional(),
	min_samples: z
		.number({ error: t("validation.numberExpected") })
		.int(t("validation.integerExpected"))
		.min(1, t("validation.minNumber", { n: "1" }))
		.max(1000, t("validation.maxNumber", { n: "1000" }))
		.optional(),
	chronic_max_ttl_seconds: z
		.number({ error: t("validation.numberExpected") })
		.int(t("validation.integerExpected"))
		.min(30, t("validation.minNumber", { n: "30" }))
		.max(86400, t("validation.maxNumber", { n: "86400" }))
		.optional(),
	jitter_ratio: z
		.number({ error: t("validation.numberExpected") })
		.min(0, t("validation.minNumber", { n: "0" }))
		.max(1, t("validation.maxNumber", { n: "1" }))
		.optional(),
	recovery_successes: z
		.number({ error: t("validation.numberExpected") })
		.int(t("validation.integerExpected"))
		.min(1, t("validation.minNumber", { n: "1" }))
		.max(1000, t("validation.maxNumber", { n: "1000" }))
		.optional(),
});

export const providerCooldownEscalationConfigSchema = z.object({
	enabled: z.boolean(),
	max_multiplier: z
		.number({ error: t("validation.numberExpected") })
		.int(t("validation.integerExpected"))
		.min(1, t("validation.minNumber", { n: "1" }))
		.max(16, t("validation.maxNumber", { n: "16" })),
	chronic: providerCooldownChronicConfigSchema.optional(),
});

// Retrospective capacity gate — real usage is summed over a rolling window and
// subsequent requests are gated once limit*headroom is crossed.
// window_seconds is clamped to 10..3600 (<= 0 → 60), headroom to 0.1..1.0
// (<= 0 → 0.9). token_limit / request_limit of 0 mean "no limit".
export const providerCooldownCapacityConfigSchema = z.object({
	enabled: z.boolean(),
	token_limit: z
		.number({ error: t("validation.numberExpected") })
		.int(t("validation.integerExpected"))
		.min(0, t("validation.minNumber", { n: "0" })),
	request_limit: z
		.number({ error: t("validation.numberExpected") })
		.int(t("validation.integerExpected"))
		.min(0, t("validation.minNumber", { n: "0" })),
	window_seconds: z
		.number({ error: t("validation.numberExpected") })
		.int(t("validation.integerExpected"))
		.min(10, t("validation.minNumber", { n: "10" }))
		.max(3600, t("validation.maxNumber", { n: "3600" })),
	headroom: z
		.number({ error: t("validation.numberExpected") })
		.min(0.1, t("validation.minNumber", { n: "0.1" }))
		.max(1, t("validation.maxNumber", { n: "1" })),
	scope: z.enum(["provider", "provider_model", "key"], {
		error: t("validation.fieldRequired", { field: "Scope" }),
	}),
	action: z.enum(["fallback", "reject"], {
		error: t("validation.fieldRequired", { field: "Action" }),
	}),
	// Per-credential overrides, keyed by the key's NAME. Only meaningful with
	// scope "key"; the payload builder strips them under the other scopes
	// because the backend rejects that combination. An empty entry is rejected
	// here for the same reason the backend rejects it: it would silently do
	// nothing.
	key_limits: z
		.record(
			z.string(),
			z
				.object({
					token_limit: z
						.number({ error: t("validation.numberExpected") })
						.int(t("validation.integerExpected"))
						.min(0, t("validation.minNumber", { n: "0" }))
						.optional(),
					request_limit: z
						.number({ error: t("validation.numberExpected") })
						.int(t("validation.integerExpected"))
						.min(0, t("validation.minNumber", { n: "0" }))
						.optional(),
					// Per-model overrides inside a credential: the most specific
					// layer, for accounts whose quota differs by model. Each
					// entry follows the same "at least one field" rule.
					models: z
						.record(
							z.string(),
							z
								.object({
									token_limit: z
										.number({ error: t("validation.numberExpected") })
										.int(t("validation.integerExpected"))
										.min(0, t("validation.minNumber", { n: "0" }))
										.optional(),
									request_limit: z
										.number({ error: t("validation.numberExpected") })
										.int(t("validation.integerExpected"))
										.min(0, t("validation.minNumber", { n: "0" }))
										.optional(),
								})
								.refine((value) => value.token_limit !== undefined || value.request_limit !== undefined, {
									message: t("validation.fieldRequired", { field: "token_limit / request_limit" }),
								}),
						)
						.optional(),
				})
				.refine(
					(value) =>
						value.token_limit !== undefined ||
						value.request_limit !== undefined ||
						(value.models !== undefined && Object.keys(value.models).length > 0),
					{
						message: t("validation.fieldRequired", { field: "token_limit / request_limit" }),
					},
				),
		)
		.optional(),
});

// Read-only limit learner — watches upstream rate-limit rejections and
// derives an estimate of the provider's effective per-window limit.
// window_seconds is clamped to 10..3600 (<= 0 → 60), max_samples to 5..500
// (<= 0 → 50), min_samples to 1..100 (<= 0 → 5).
export const providerCooldownLearningConfigSchema = z.object({
	enabled: z.boolean(),
	window_seconds: z
		.number({ error: t("validation.numberExpected") })
		.int(t("validation.integerExpected"))
		.min(10, t("validation.minNumber", { n: "10" }))
		.max(3600, t("validation.maxNumber", { n: "3600" })),
	max_samples: z
		.number({ error: t("validation.numberExpected") })
		.int(t("validation.integerExpected"))
		.min(5, t("validation.minNumber", { n: "5" }))
		.max(500, t("validation.maxNumber", { n: "500" })),
	min_samples: z
		.number({ error: t("validation.numberExpected") })
		.int(t("validation.integerExpected"))
		.min(1, t("validation.minNumber", { n: "1" }))
		.max(100, t("validation.maxNumber", { n: "100" })),
});

// The provider's cooldown policy as edited from the provider detail page.
// rate_limit / quota are the cooldown rule sets; capacity / escalation /
// learning are optional per-provider overrides of the plugin-level
// capabilities. They are `.partial()` because a provider-level override may
// carry only the fields it changes (or just `{ enabled: false }`). A present
// section replaces the plugin default wholesale — omitted fields fall back to
// the built-in defaults, not to the plugin default.
export const cooldownPolicySchema = z.object({
	rate_limit: cooldownPolicyRuleSchema.optional(),
	quota: cooldownPolicyRuleSchema.optional(),
	capacity: providerCooldownCapacityConfigSchema.partial().optional(),
	escalation: providerCooldownEscalationConfigSchema.partial().optional(),
	learning: providerCooldownLearningConfigSchema.partial().optional(),
});

export type CooldownPolicyFormSchema = z.infer<typeof cooldownPolicySchema>;
export type CooldownPolicyRuleFormSchema = z.infer<typeof cooldownPolicyRuleSchema>;
export type CooldownPolicyMatchFormSchema = z.infer<typeof cooldownPolicyMatchSchema>;
export type CooldownCapacityConfigFormSchema = z.infer<typeof cooldownPolicySchema>["capacity"];
export type CooldownEscalationConfigFormSchema = z.infer<typeof cooldownPolicySchema>["escalation"];
export type CooldownLearningConfigFormSchema = z.infer<typeof cooldownPolicySchema>["learning"];

// The plugin's capability sections as a whole. Each section may be absent
// (undefined) — the backend then treats that capability as not configured.
//
// `capacity` is read-only here: it still exists in a stored config.json as a
// deprecated fleet-wide default, but the plugin page no longer edits it (a
// single global token limit inherited by every unconfigured provider is
// exactly what per-provider configuration replaced). The provider detail page
// owns the capacity gate; see `cooldownPolicySchema.capacity`.
export const providerCooldownPluginConfigSchema = z.object({
	escalation: providerCooldownEscalationConfigSchema.optional(),
	capacity: providerCooldownCapacityConfigSchema.optional(),
	learning: providerCooldownLearningConfigSchema.optional(),
});

// Form variant for the plugin page. escalation and learning are always
// present so that turning a section off keeps its last values and still
// submits them with `enabled: false` (omitting the key would leave the old
// value in place on the backend).
// `capacity` is deliberately absent — it is not editable plugin-wide anymore.
export const providerCooldownPluginConfigFormSchema = z.object({
	escalation: providerCooldownEscalationConfigSchema,
	learning: providerCooldownLearningConfigSchema,
});

export type ProviderCooldownEscalationConfigFormSchema = z.infer<typeof providerCooldownEscalationConfigSchema>;
export type ProviderCooldownCapacityConfigFormSchema = z.infer<typeof providerCooldownCapacityConfigSchema>;
export type ProviderCooldownLearningConfigFormSchema = z.infer<typeof providerCooldownLearningConfigSchema>;
export type ProviderCooldownPluginConfigFormSchema = z.infer<typeof providerCooldownPluginConfigFormSchema>;

// Allowed requests schema
export const allowedRequestsSchema = z.object({
	text_completion: z.boolean(),
	text_completion_stream: z.boolean(),
	chat_completion: z.boolean(),
	chat_completion_stream: z.boolean(),
	responses: z.boolean(),
	responses_stream: z.boolean(),
	responses_retrieve: z.boolean().optional(),
	responses_delete: z.boolean().optional(),
	responses_cancel: z.boolean().optional(),
	responses_input_items: z.boolean().optional(),
	embedding: z.boolean(),
	speech: z.boolean(),
	speech_stream: z.boolean(),
	transcription: z.boolean(),
	transcription_stream: z.boolean(),
	image_generation: z.boolean(),
	image_generation_stream: z.boolean(),
	image_edit: z.boolean(),
	image_edit_stream: z.boolean(),
	image_variation: z.boolean(),
	ocr: z.boolean().optional(),
	ocr_stream: z.boolean().optional(),
	rerank: z.boolean(),
	video_generation: z.boolean(),
	video_retrieve: z.boolean(),
	video_download: z.boolean(),
	video_delete: z.boolean(),
	video_list: z.boolean(),
	video_remix: z.boolean(),
	count_tokens: z.boolean(),
	list_models: z.boolean(),
	websocket_responses: z.boolean(),
	realtime: z.boolean(),
});

// Custom provider config schema
export const customProviderConfigSchema = z
	.object({
		base_provider_type: knownProviderSchema,
		is_key_less: z.boolean().optional(),
		allowed_requests: allowedRequestsSchema.optional(),
		request_path_overrides: z.record(z.string(), z.string().optional()).optional(),
	})
	.refine(
		(data) => {
			if (data.base_provider_type === "bedrock") {
				return !data.is_key_less;
			}
			return true;
		},
		{
			message: t("validation.notAllowed"),
			path: ["is_key_less"],
		},
	);

// Form-specific custom provider config schema
export const formCustomProviderConfigSchema = z
	.object({
		base_provider_type: z.string().min(1, t("validation.fieldRequired", { field: "Base provider type" })),
		is_key_less: z.boolean().optional(),
		allowed_requests: allowedRequestsSchema.optional(),
		request_path_overrides: z.record(z.string(), z.string().optional()).optional(),
	})
	.refine(
		(data) => {
			if (data.base_provider_type === "bedrock") {
				return !data.is_key_less;
			}
			return true;
		},
		{
			message: t("validation.notAllowed"),
			path: ["is_key_less"],
		},
	);

// Full model provider config schema
export const modelProviderConfigSchema = z.object({
	keys: z.array(modelProviderKeySchema).min(1, t("validation.oneItemRequired")),
	network_config: networkConfigSchema.optional(),
	concurrency_and_buffer_size: concurrencyAndBufferSizeSchema.optional(),
	proxy_config: proxyConfigSchema.optional(),
	send_back_raw_request: z.boolean().optional(),
	send_back_raw_response: z.boolean().optional(),
	store_raw_request_response: z.boolean().optional(),
	custom_provider_config: customProviderConfigSchema.optional(),
});

// Model provider schema
export const modelProviderSchema = modelProviderConfigSchema.extend({
	name: modelProviderNameSchema,
});

// Form-specific model provider config schema
export const formModelProviderConfigSchema = z.object({
	keys: z.array(modelProviderKeySchema).min(1, t("validation.oneItemRequired")),
	network_config: networkConfigSchema.optional(),
	concurrency_and_buffer_size: concurrencyAndBufferSizeSchema.optional(),
	proxy_config: proxyConfigSchema.optional(),
	send_back_raw_request: z.boolean().optional(),
	send_back_raw_response: z.boolean().optional(),
	store_raw_request_response: z.boolean().optional(),
	custom_provider_config: formCustomProviderConfigSchema.optional(),
});

// Flexible model provider schema for form data - allows any string for name
export const formModelProviderSchema = formModelProviderConfigSchema.extend({
	name: z.string().min(1, t("validation.fieldRequired", { field: "Provider name" })),
});

// Add provider request schema
export const addProviderRequestSchema = z.object({
	provider: modelProviderNameSchema,
	keys: z.array(modelProviderKeySchema).min(1, t("validation.oneItemRequired")),
	network_config: networkConfigSchema.optional(),
	concurrency_and_buffer_size: concurrencyAndBufferSizeSchema.optional(),
	proxy_config: proxyConfigSchema.optional(),
	send_back_raw_request: z.boolean().optional(),
	send_back_raw_response: z.boolean().optional(),
	store_raw_request_response: z.boolean().optional(),
	custom_provider_config: customProviderConfigSchema.optional(),
	openai_config: openaiConfigFormSchema.optional(),
	cooldown_policy: cooldownPolicySchema.optional(),
});

// Update provider request schema
export const updateProviderRequestSchema = z.object({
	keys: z.array(modelProviderKeySchema).min(1, t("validation.oneItemRequired")),
	network_config: networkConfigSchema,
	concurrency_and_buffer_size: concurrencyAndBufferSizeSchema,
	proxy_config: proxyConfigSchema,
	send_back_raw_request: z.boolean().optional(),
	send_back_raw_response: z.boolean().optional(),
	store_raw_request_response: z.boolean().optional(),
	custom_provider_config: customProviderConfigSchema.optional(),
	openai_config: openaiConfigFormSchema.optional(),
	cooldown_policy: cooldownPolicySchema.nullish(),
});

// Cache config schema
const baseCacheConfigSchema = z.object({
	ttl: z.number().int().min(1).default(3600),
	threshold: z.number().min(0).max(1).default(0.8),
	conversation_history_threshold: z.number().int().min(0).optional(),
	exclude_system_prompt: z.boolean().optional(),
	cache_by_model: z.boolean().default(false),
	cache_by_provider: z.boolean().default(false),
	vector_store_namespace: z.string().min(1).optional(),
	default_cache_key: z.string().min(1).optional(),
	created_at: z.string().optional(),
	updated_at: z.string().optional(),
});

const directCacheConfigSchema = baseCacheConfigSchema
	.extend({
		dimension: z.literal(1),
		keys: z.array(modelProviderKeySchema).optional(),
	})
	.strict();

const providerBackedCacheConfigSchema = baseCacheConfigSchema
	.extend({
		provider: modelProviderNameSchema,
		keys: z.array(modelProviderKeySchema).optional(),
		embedding_model: z.string().min(1, t("validation.fieldRequired", { field: "Embedding model" })),
		dimension: z
			.number()
			.int()
			.min(2, t("validation.minNumber", { n: "1" })),
	})
	.strict();

export const cacheConfigSchema = z.union([directCacheConfigSchema, providerBackedCacheConfigSchema]);

// Core config schema
export const coreConfigSchema = z.object({
	drop_excess_requests: z.boolean().default(false),
	initial_pool_size: z.number().min(1).default(10),
	prometheus_labels: z.array(z.string()).default([]),
	enable_logging: z.boolean().default(true),
	disable_content_logging: z.boolean().default(false),
	payload_retention_days: z.number().min(0).default(0),
	enforce_auth_on_inference: z.boolean().default(false),
	hide_deleted_virtual_keys_in_filters: z.boolean().default(false),
	allowed_origins: z.array(z.string()).default(["*"]),
	max_request_body_size_mb: z.number().min(1).default(100),
	mcp_agent_depth: z.number().min(1).default(10),
	mcp_tool_execution_timeout: z.number().min(1).default(30),
	mcp_code_mode_binding_level: z.enum(["server", "tool"]).default("server"),
	mcp_disable_auto_tool_inject: z.boolean().default(false),
	mcp_enable_temp_token_auth: z.boolean().default(false),
});

// celer-route config schema
export const bifrostConfigSchema = z.object({
	client_config: coreConfigSchema,
	is_db_connected: z.boolean(),
	is_cache_connected: z.boolean(),
	is_logs_connected: z.boolean(),
	is_git_available: z.boolean().optional().default(false),
});

// Network and proxy form schema - combined for the NetworkFormFragment
export const networkAndProxyFormSchema = z.object({
	network_config: networkFormConfigSchema.optional(),
	proxy_config: proxyFormConfigSchema.optional(),
});

// Proxy-only form schema for the ProxyFormFragment
export const proxyOnlyFormSchema = z.object({
	proxy_config: proxyFormConfigSchema.optional(),
});

// Network-only form schema for the NetworkFormFragment
export const networkOnlyFormSchema = z.object({
	network_config: networkFormConfigSchema.optional(),
});

// Performance form schema for the PerformanceFormFragment (concurrency/buffer only; raw request/response are in Debugging tab)
export const performanceFormSchema = z.object({
	concurrency_and_buffer_size: z
		.object({
			concurrency: z
				.number({ error: "Concurrency must be a number" })
				.min(1, t("validation.minNumber", { n: "0" }))
				.max(100000, t("validation.maxNumber", { n: "100000" })),
			buffer_size: z
				.number({ error: "Buffer size must be a number" })
				.min(1, t("validation.minNumber", { n: "0" }))
				.max(100000, t("validation.maxNumber", { n: "100000" })),
		})
		.refine((data) => data.concurrency <= data.buffer_size, {
			message: t("validation.rangeOutOfBounds", { field: "Concurrency", min: "", max: "buffer size" }),
			path: ["concurrency"],
		}),
	// Per-API-key in-flight concurrency cap. 0 means "no limit".
	max_concurrent_requests_per_key: z
		.number({ error: t("validation.numberExpected") })
		.int(t("validation.integerExpected"))
		.min(0, t("validation.minNumber", { n: "0" }))
		.default(0),
});

// Debugging tab (raw request/response toggles)
export const debuggingFormSchema = z.object({
	send_back_raw_request: z.boolean(),
	send_back_raw_response: z.boolean(),
	store_raw_request_response: z.boolean(),
});

export type DebuggingFormSchema = z.infer<typeof debuggingFormSchema>;

// Beta Headers tab
export const betaHeadersFormSchema = z.object({
	beta_header_overrides: z.record(z.string(), z.boolean()).optional(),
});

export type BetaHeadersFormSchema = z.infer<typeof betaHeadersFormSchema>;

// OTEL Configuration Schema
export const otelConfigSchema = z
	.object({
		// Per-profile enable toggle. A disabled profile exports nothing and is not validated.
		enabled: z.boolean().default(true),
		// Trace export toggle. When false the profile is metrics-only; collector_url isn't required.
		traces_enabled: z.boolean().default(true),
		service_name: z.string().optional(),
		collector_url: secretVarSchema.default({ value: "" }),
		trace_type: z
			.enum(["genai_extension", "vercel", "open_inference"], {
				message: t("validation.fieldRequired", { field: "Trace type" }),
			})
			.default("genai_extension"),
		// Common headers go to both endpoints; per-signal headers override on collision.
		headers: z.record(z.string(), secretVarSchema).optional(),
		trace_headers: z.record(z.string(), secretVarSchema).optional(),
		metrics_headers: z.record(z.string(), secretVarSchema).optional(),
		protocol: z
			.enum(["http", "grpc"], {
				message: t("validation.fieldRequired", { field: "Protocol" }),
			})
			.default("http"),
		// TLS configuration
		tls_ca_cert: z.string().optional(),
		insecure: z.boolean().default(true),
		// Bounds a single trace export. gRPC exports have no other timeout, so an
		// endpoint that accepts the connection but never replies would otherwise block
		// an export goroutine indefinitely.
		export_timeout: z.number().int().min(1).max(60).default(5),
		// Metrics push configuration
		metrics_enabled: z.boolean().default(false),
		metrics_endpoint: secretVarSchema.optional(),
		metrics_push_interval: z.number().int().min(1).max(300).default(15),
		request_headers: z.array(z.string()).default([]),
		disable_content_logging: z.boolean().default(false),
		group_traces_by_session: z.boolean().default(false),
		disable_root_span_content: z.boolean().default(false),
	})
	.superRefine((data, ctx) => {
		// A disabled profile is not sent anywhere, so skip all validation for it.
		if (data.enabled === false) return;

		const protocol = data.protocol;
		const hostPortRegex = /^(?!https?:\/\/)([a-zA-Z0-9.-]+|\[[0-9a-fA-F:]+\]|\d{1,3}(?:\.\d{1,3}){3}):(\d{1,5})$/;

		// Helper to validate URL format
		const validateHttpUrl = (url: string, path: string[]) => {
			try {
				const u = new URL(url);
				if (!(u.protocol === "http:" || u.protocol === "https:")) {
					ctx.addIssue({
						code: "custom",
						path,
						message: t("validation.urlInvalid"),
					});
					return false;
				}
				return true;
			} catch {
				ctx.addIssue({
					code: "custom",
					path,
					message: t("validation.urlInvalid"),
				});
				return false;
			}
		};

		// Helper to validate host:port format
		const validateHostPort = (value: string, path: string[], example: string) => {
			const match = value.match(hostPortRegex);
			if (!match) {
				ctx.addIssue({
					code: "custom",
					path,
					message: `Must be in the format <host>:<port> for gRPC (e.g. ${example})`,
				});
				return false;
			}
			const port = Number(match[2]);
			if (!(port >= 1 && port <= 65535)) {
				ctx.addIssue({
					code: "custom",
					path,
					message: t("validation.rangeOutOfBounds", { field: "Port", min: "1", max: "65535" }),
				});
				return false;
			}
			return true;
		};

		// collector_url is required and validated only when traces are enabled.
		if (data.traces_enabled) {
			if (!isSecretVarSet(data.collector_url)) {
				ctx.addIssue({
					code: "custom",
					path: ["collector_url"],
					message: t("validation.fieldRequired", { field: "Collector address" }),
				});
			}

			// Validate collector_url format — skip format check for env var references
			const collectorUrl = (data.collector_url?.value || "").trim();
			if (collectorUrl && (data.collector_url?.type === "plain_text" || !data.collector_url?.type) && protocol === "http") {
				validateHttpUrl(collectorUrl, ["collector_url"]);
			} else if (collectorUrl && (data.collector_url?.type === "plain_text" || !data.collector_url?.type) && protocol === "grpc") {
				validateHostPort(collectorUrl, ["collector_url"], "otel-collector:4317");
			}
		}

		// Validate metrics_endpoint when metrics_enabled is true
		if (data.metrics_enabled) {
			const metricsEndpoint = (data.metrics_endpoint?.value || "").trim();
			if (!isSecretVarSet(data.metrics_endpoint)) {
				ctx.addIssue({
					code: "custom",
					path: ["metrics_endpoint"],
					message: t("validation.fieldRequired", { field: "Metrics endpoint" }),
				});
			} else if (metricsEndpoint && (data.metrics_endpoint?.type === "plain_text" || !data.metrics_endpoint?.type) && protocol === "http") {
				validateHttpUrl(metricsEndpoint, ["metrics_endpoint"]);
			} else if (metricsEndpoint && (data.metrics_endpoint?.type === "plain_text" || !data.metrics_endpoint?.type) && protocol === "grpc") {
				validateHostPort(metricsEndpoint, ["metrics_endpoint"], "otel-collector:4317");
			}
		}
	});

// OTEL form schema for the OtelFormFragment. The plugin itself is gated by `enabled`;
// it carries one or more export profiles, each independently enable-able.
export const otelFormSchema = z.object({
	enabled: z.boolean().default(true),
	profiles: z.array(otelConfigSchema).min(1, t("validation.oneItemRequired")),
});

// Maxim Configuration Schema
export const maximConfigSchema = z.object({
	api_key: z.string().default(""),
	log_repo_id: z.string().optional(),
	request_headers: z.array(z.string()).default([]),
});

// Maxim form schema for the MaximFormFragment
export const maximFormSchema = z
	.object({
		enabled: z.boolean().default(true),
		maxim_config: maximConfigSchema,
	})
	.superRefine((data, ctx) => {
		if (data.enabled) {
			const apiKey = (data.maxim_config.api_key || "").trim();
			if (!apiKey) {
				ctx.addIssue({
					code: "custom",
					path: ["maxim_config", "api_key"],
					message: t("validation.fieldRequired", { field: "API key" }),
				});
			} else if (!apiKey.startsWith("sk_mx_")) {
				ctx.addIssue({
					code: "custom",
					path: ["maxim_config", "api_key"],
					message: t("validation.invalidFormat"),
				});
			}
		}
	});

// Prometheus Push Gateway Configuration Schema
export const prometheusConfigSchema = z
	.object({
		push_gateway_url: secretVarSchema.optional(),
		job_name: z.string().default("bifrost"),
		instance_id: z.string().optional(),
		push_interval: z.number().min(1).max(300).default(15),
		basic_auth_username: secretVarSchema.optional(),
		basic_auth_password: secretVarSchema.optional(),
	})
	.superRefine((data, ctx) => {
		// Validate push_gateway_url format — skip for env var references
		const url = (data.push_gateway_url?.value || "").trim();
		if (url && (data.push_gateway_url?.type === "plain_text" || !data.push_gateway_url?.type)) {
			try {
				const u = new URL(url);
				if (!(u.protocol === "http:" || u.protocol === "https:")) {
					ctx.addIssue({
						code: "custom",
						path: ["push_gateway_url"],
						message: t("validation.urlInvalid"),
					});
				}
			} catch {
				ctx.addIssue({
					code: "custom",
					path: ["push_gateway_url"],
					message: t("validation.urlInvalid"),
				});
			}
		}

		// Validate basic auth: if one credential is provided, both must be provided
		const hasUsername = isSecretVarSet(data.basic_auth_username);
		const hasPassword = isSecretVarSet(data.basic_auth_password);
		if (hasUsername && !hasPassword) {
			ctx.addIssue({
				code: "custom",
				path: ["basic_auth_password"],
				message: t("validation.fieldRequired", { field: "Password" }),
			});
		}
		if (hasPassword && !hasUsername) {
			ctx.addIssue({
				code: "custom",
				path: ["basic_auth_username"],
				message: t("validation.fieldRequired", { field: "Username" }),
			});
		}
	});

// Prometheus form schema for the PrometheusFormFragment.
export const prometheusFormSchema = z
	.object({
		metrics_enabled: z.boolean().default(true),
		push_gateway_enabled: z.boolean().default(false),
		prometheus_config: prometheusConfigSchema,
	})
	.superRefine((data, ctx) => {
		if (data.push_gateway_enabled) {
			const urlIsSet = isSecretVarSet(data.prometheus_config.push_gateway_url);
			if (!urlIsSet) {
				ctx.addIssue({
					code: "custom",
					path: ["prometheus_config", "push_gateway_url"],
					message: t("validation.fieldRequired", { field: "Push Gateway URL" }),
				});
			}
		}
	});

// MCP Client update schema
export const mcpClientUpdateSchema = z
	.object({
		is_code_mode_client: z.boolean().optional(),
		is_ping_available: z.boolean().optional(),
		needs_session_stickiness: z.boolean().optional(),
		allow_on_all_virtual_keys: z.boolean().optional(),
		disabled: z.boolean().optional(),
		name: z
			.string()
			.min(1, t("validation.fieldRequired", { field: "Name" }))
			.refine((val) => !val.includes("-"), {
				message: t("validation.invalidFormat"),
			})
			.refine((val) => !val.includes(" "), {
				message: t("validation.invalidFormat"),
			})
			.refine((val) => !/^[0-9]/.test(val), {
				message: t("validation.invalidFormat"),
			}),
		headers: z.record(z.string(), secretVarSchema).optional().nullable(),
		per_user_header_keys: z
			.array(
				z
					.string()
					.trim()
					.min(1, t("validation.fieldRequired", { field: "Header name" })),
			)
			.optional()
			.refine(
				(headers) => {
					if (!headers) return true;
					const normalized = headers.map((h) => h.trim().toLowerCase());
					return normalized.length === new Set(normalized).size;
				},
				{ message: t("validation.duplicateNotAllowed") },
			),
		tools_to_execute: z
			.array(z.string())
			.optional()
			.refine(
				(tools) => {
					if (!tools || tools.length === 0) return true;
					const hasWildcard = tools.includes("*");
					return !hasWildcard || tools.length === 1;
				},
				{ message: t("validation.wildcardConflict") },
			)
			.refine(
				(tools) => {
					if (!tools) return true;
					return tools.length === new Set(tools).size;
				},
				{ message: t("validation.duplicateNotAllowed") },
			),
		tools_to_auto_execute: z
			.array(z.string())
			.optional()
			.refine(
				(tools) => {
					if (!tools || tools.length === 0) return true;
					const hasWildcard = tools.includes("*");
					return !hasWildcard || tools.length === 1;
				},
				{ message: t("validation.wildcardConflict") },
			)
			.refine(
				(tools) => {
					if (!tools) return true;
					return tools.length === new Set(tools).size;
				},
				{ message: t("validation.duplicateNotAllowed") },
			),
		tool_pricing: z.record(z.string(), z.number().min(0, t("validation.minNumber", { n: "0" }))).optional(),
		tool_sync_interval: z.number().optional(), // -1 = disabled, 0 = use global, >0 = custom interval in minutes
		tool_execution_timeout: z.number().int().min(0).optional(), // 0 = use global, >0 = per-server timeout in seconds
		allowed_extra_headers: z
			.array(z.string())
			.optional()
			.refine(
				(headers) => {
					if (!headers || headers.length === 0) return true;
					const hasWildcard = headers.includes("*");
					return !hasWildcard || headers.length === 1;
				},
				{ message: t("validation.wildcardConflict") },
			),
		oauth_config: z
			.object({
				client_id: secretVarSchema.optional(),
				client_secret: secretVarSchema.optional(),
				authorize_url: z
					.string()
					.optional()
					.refine((val) => !val || /^https?:\/\/.+$/.test(val), { message: t("validation.urlInvalid") }),
				token_url: z
					.string()
					.optional()
					.refine((val) => !val || /^https?:\/\/.+$/.test(val), { message: t("validation.urlInvalid") }),
				registration_url: z
					.string()
					.optional()
					.refine((val) => !val || /^https?:\/\/.+$/.test(val), { message: t("validation.urlInvalid") }),
				scopes: z.array(z.string()).optional(),
				resource: z.string().optional(),
			})
			.optional(),
		token_exchange: z
			.object({
				audience: z
					.string()
					.trim()
					.min(1, t("validation.fieldRequired", { field: "Audience" })),
				use_idp_credentials: z.boolean().optional(),
				client_id: secretVarSchema.optional(),
				client_secret: secretVarSchema.optional(),
				authorization_server_url: z
					.string()
					.optional()
					.refine((val) => !val || /^https?:\/\/.+$/.test(val), {
						message: t("validation.urlInvalid"),
					}),
				scopes: z.array(z.string()).optional(),
			})
			.optional(),
		tls_config: z
			.object({
				insecure_skip_verify: z.boolean().optional(),
				ca_cert_pem: secretVarSchema.optional(),
			})
			.optional(),
	})
	.superRefine((data, ctx) => {
		// per_user_header_keys is only ever set on the form for per_user_headers
		// auth clients (undefined otherwise), so an empty array here means the
		// admin cleared every entry, not that the field doesn't apply.
		if (data.per_user_header_keys !== undefined && data.per_user_header_keys.length === 0) {
			ctx.addIssue({
				code: "custom",
				path: ["per_user_header_keys"],
				message: t("validation.oneItemRequired"),
			});
		}
	});

// Global proxy type schema
export const globalProxyTypeSchema = z.enum(["http", "socks5", "tcp"]);

// Global proxy configuration schema
export const globalProxyConfigSchema = z
	.object({
		enabled: z.boolean(),
		type: globalProxyTypeSchema,
		url: z.string(),
		username: z.string().optional(),
		password: z.string().optional(),
		ca_cert_pem: z.string().optional(),
		no_proxy: z.string().optional(),
		timeout: z.number().min(0).optional(),
		skip_tls_verify: z.boolean().optional(),
		enable_for_scim: z.boolean(),
		enable_for_inference: z.boolean(),
		enable_for_api: z.boolean(),
	})
	.refine(
		(data) => {
			// URL is required when proxy is enabled
			if (data.enabled && (!data.url || data.url.trim().length === 0)) {
				return false;
			}
			return true;
		},
		{
			message: t("validation.fieldRequired", { field: "Proxy URL" }),
			path: ["url"],
		},
	)
	.refine(
		(data) => {
			// Validate URL format when provided and enabled
			if (data.enabled && data.url && data.url.trim().length > 0) {
				try {
					new URL(data.url);
					return true;
				} catch {
					return false;
				}
			}
			return true;
		},
		{
			message: t("validation.urlInvalid"),
			path: ["url"],
		},
	);

// Global proxy form schema for the ProxyView
export const globalProxyFormSchema = z.object({
	proxy_config: globalProxyConfigSchema,
});

// Global header filter configuration schema
// Controls which headers with the x-bf-eh-* prefix are forwarded to LLM providers
export const globalHeaderFilterConfigSchema = z.object({
	allowlist: z.array(z.string()).optional(), // If non-empty, only these headers are allowed
	denylist: z.array(z.string()).optional(), // Headers to always block
});

// Global header filter form schema for the HeaderFilterView
export const globalHeaderFilterFormSchema = z.object({
	header_filter_config: globalHeaderFilterConfigSchema,
});

// Routing rule creation schema
export const routingRuleSchema = z
	.object({
		name: z
			.string()
			.min(1, t("validation.fieldRequired", { field: "Rule name" }))
			.max(255, t("validation.maxCharacters", { n: "255" })),
		description: z
			.string()
			.max(1000, t("validation.maxCharacters", { n: "1000" }))
			.optional(),
		cel_expression: z.string().optional(),
		provider: z.string().min(1, t("validation.fieldRequired", { field: "Provider" })),
		model: z.string().optional(),
		fallbacks: z.array(z.string()).optional().default([]),
		scope: z.enum(["global", "team", "customer", "virtual_key"]),
		scope_id: z.string().optional(),
		priority: z
			.number()
			.min(0, t("validation.minNumber", { n: "0" }))
			.max(1000, t("validation.maxNumber", { n: "1000" })),
		enabled: z.boolean().default(true),
		chain_rule: z.boolean().default(false),
	})
	.refine((data) => data.scope === "global" || (data.scope_id != null && data.scope_id.trim() !== ""), {
		message: t("validation.fieldRequired", { field: "Scope ID" }),
		path: ["scope_id"],
	});

// Budget override form schema (BudgetOverrideDialog)
export const budgetOverrideFormSchema = z
	.object({
		amount: z.number(t("validation.numberExpected")).positive(t("validation.budgetAmountPositive")),
		mode: z.enum(["cycles", "forever"]),
		cycles: z.number().optional(),
	})
	.refine((data) => data.mode !== "cycles" || (data.cycles !== undefined && Number.isSafeInteger(data.cycles) && data.cycles > 0), {
		message: t("validation.cyclesWholePositive"),
		path: ["cycles"],
	});

// Shared password-policy copy mapping for member-facing forms. The rule set
// itself lives in getPasswordPolicyFailureKeys (same 12+ / upper / lower /
// digit / special baseline the Go backend enforces via
// framework/auth.GetPasswordPolicyFailures), so UI and backend never drift.
const PASSWORD_POLICY_FAILURE_SUFFIX: Record<PasswordPolicyFailureKey, string> = {
	tooShort: "TooShort",
	uppercase: "RequiresUppercase",
	lowercase: "RequiresLowercase",
	number: "RequiresNumber",
	special: "RequiresSpecial",
};

function passwordPolicyIssueMessage(password: string, namespace: "inviteAccept" | "memberSettings" | "passwordReset"): string {
	const firstFailure = getPasswordPolicyFailureKeys(password, false)[0];
	if (!firstFailure) return "";
	const prefix = namespace === "memberSettings" ? "newPassword" : "password";
	return t(`governance-ui:${namespace}.errors.${prefix}${PASSWORD_POLICY_FAILURE_SUFFIX[firstFailure]}`);
}

// Invitation accept form schema (/invite/$token), also used for admin-issued
// password reset links. The backend enforces the same policy before hashing.
export const inviteAcceptFormSchema = z
	.object({
		display_name: z.string().trim().max(100, t("governance-ui:inviteAccept.errors.displayNameTooLong")).optional(),
		password: z
			.string()
			.min(1, t("governance-ui:inviteAccept.errors.passwordRequired"))
			.superRefine((value, ctx) => {
				if (value === "") return;
				const message = passwordPolicyIssueMessage(value, "inviteAccept");
				if (message) {
					ctx.addIssue({ code: "custom", message });
				}
			}),
		confirm_password: z.string().min(1, t("governance-ui:inviteAccept.errors.confirmPasswordRequired")),
	})
	.refine((data) => data.password === data.confirm_password, {
		message: t("governance-ui:inviteAccept.errors.passwordMismatch"),
		path: ["confirm_password"],
	});

export type InviteAcceptFormSchema = z.infer<typeof inviteAcceptFormSchema>;

// Dedicated password-reset form (/reset-password/$token). Reuses the same
// password policy rules/messages as the invitation flow via passwordReset.*
// locale keys so reset links never show the "join a team" copy.
export const passwordResetFormSchema = z
	.object({
		password: z
			.string()
			.min(1, t("governance-ui:passwordReset.errors.passwordRequired"))
			.superRefine((value, ctx) => {
				if (value === "") return;
				const message = passwordPolicyIssueMessage(value, "passwordReset");
				if (message) {
					ctx.addIssue({ code: "custom", message });
				}
			}),
		confirm_password: z.string().min(1, t("governance-ui:passwordReset.errors.confirmPasswordRequired")),
	})
	.refine((data) => data.password === data.confirm_password, {
		message: t("governance-ui:passwordReset.errors.passwordMismatch"),
		path: ["confirm_password"],
	});

export type PasswordResetFormSchema = z.infer<typeof passwordResetFormSchema>;

// ── Member self-service account settings (Phase 6) ────────────────────────

export const memberProfileFormSchema = z.object({
	display_name: z
		.string()
		.trim()
		.min(1, t("governance-ui:memberSettings.errors.displayNameRequired"))
		.max(100, t("governance-ui:memberSettings.errors.displayNameTooLong")),
});

export type MemberProfileFormSchema = z.infer<typeof memberProfileFormSchema>;

export const memberPasswordFormSchema = z
	.object({
		current_password: z.string().min(1, t("governance-ui:memberSettings.errors.currentPasswordRequired")),
		new_password: z
			.string()
			.min(1, t("governance-ui:memberSettings.errors.newPasswordRequired"))
			.superRefine((value, ctx) => {
				if (value === "") return;
				const message = passwordPolicyIssueMessage(value, "memberSettings");
				if (message) {
					ctx.addIssue({ code: "custom", message });
				}
			}),
		confirm_password: z.string().min(1, t("governance-ui:memberSettings.errors.confirmPasswordRequired")),
	})
	.refine((data) => data.new_password === data.confirm_password, {
		message: t("governance-ui:memberSettings.errors.passwordMismatch"),
		path: ["confirm_password"],
	});

export type MemberPasswordFormSchema = z.infer<typeof memberPasswordFormSchema>;

// Admin user edit (users list + detail): display name and role only. Email is
// intentionally not editable (the invitation contract keys off it).
export const adminEditUserFormSchema = z.object({
	display_name: z.string().trim().max(100, t("governance-ui:users.edit.errors.displayNameTooLong")),
	role: z.enum(["admin", "member"], {
		message: t("governance-ui:users.edit.errors.roleInvalid"),
	}),
});

export type AdminEditUserFormSchema = z.infer<typeof adminEditUserFormSchema>;

// ── Key request forms (member apply sheets + admin decision dialog) ──────

const parsePositiveAmount = (value: string | undefined): number | null => {
	const trimmed = (value ?? "").trim();
	if (!trimmed) return null;
	const parsed = Number(trimmed);
	if (!Number.isFinite(parsed) || parsed <= 0) return null;
	return parsed;
};

export const joinTeamRequestSchema = z.object({
	team_id: z.string().trim().min(1, t("governance-ui:users.keyRequests.errors.teamRequired")),
	purpose: z.string().trim().min(1, t("governance-ui:users.keyRequests.errors.purposeRequired")),
});

export type JoinTeamRequestFormSchema = z.infer<typeof joinTeamRequestSchema>;

// extend_quota asks for a new quota TOTAL (approval overwrites the member's
// current user-scoped budget rather than adding to it), so both budget_limit
// and reset_duration stay required and must always be sent in the payload.
export const extendQuotaRequestSchema = z.object({
	team_id: z.string().trim().min(1, t("governance-ui:users.keyRequests.errors.teamRequired")),
	budget_limit: z
		.string()
		.trim()
		.min(1, t("governance-ui:users.keyRequests.errors.budgetInvalid"))
		.refine((value) => parsePositiveAmount(value) !== null, {
			message: t("governance-ui:users.keyRequests.errors.budgetInvalid"),
		}),
	reset_duration: z.string().trim().min(1, t("governance-ui:users.keyRequests.errors.resetDurationRequired")),
	purpose: z.string().trim().min(1, t("governance-ui:users.keyRequests.errors.purposeRequired")),
});

export type ExtendQuotaRequestFormSchema = z.infer<typeof extendQuotaRequestSchema>;

export const addVkRequestSchema = z.object({
	team_id: z.string().trim().min(1, t("governance-ui:users.keyRequests.errors.teamRequired")),
	purpose: z.string().trim().min(1, t("governance-ui:users.keyRequests.errors.purposeRequired")),
	requested_models: z.string().max(500, t("governance-ui:users.keyRequests.errors.modelsTooLong")).optional(),
});

export type AddVkRequestFormSchema = z.infer<typeof addVkRequestSchema>;

// Admin approve: for extend_quota a grant is either empty (status flip only)
// or both halves together. A limit with no window (or vice versa) is rejected
// inline — mirrors the backend's paired-field check.
export const approveKeyRequestSchema = z
	.object({
		budget_limit: z.string().optional(),
		reset_duration: z.string().optional(),
		virtual_key_id: z.string().optional(),
		decision_note: z.string().optional(),
	})
	.superRefine((data, ctx) => {
		const limitRaw = (data.budget_limit ?? "").trim();
		const durationRaw = (data.reset_duration ?? "").trim();
		const hasLimit = limitRaw !== "";
		const hasDuration = durationRaw !== "";
		if (hasLimit !== hasDuration) {
			ctx.addIssue({
				code: "custom",
				path: [hasLimit ? "reset_duration" : "budget_limit"],
				message: t("governance-ui:keyRequestsAdmin.errors.grantPair"),
			});
			return;
		}
		if (hasLimit && parsePositiveAmount(limitRaw) === null) {
			ctx.addIssue({
				code: "custom",
				path: ["budget_limit"],
				message: t("governance-ui:keyRequestsAdmin.errors.budgetPositive"),
			});
		}
	});

export type ApproveKeyRequestFormSchema = z.infer<typeof approveKeyRequestSchema>;

export const rejectKeyRequestSchema = z.object({
	decision_note: z.string().trim().min(1, t("governance-ui:keyRequestsAdmin.errors.decisionNoteRequired")),
});

export type RejectKeyRequestFormSchema = z.infer<typeof rejectKeyRequestSchema>;

// ── Reconciliation forms (Phase 5) ────────────────────────────────
// Invoice upload caps mirror the backend handler limits
// (maxInvoiceUploadBytes = 10 MB, maxInvoiceUploadRows = 50k).
export const RECONCILIATION_INVOICE_MAX_BYTES = 10 * 1024 * 1024;

const reconciliationPeriodField = z
	.string()
	.trim()
	.refine((v) => v === "" || /^\d{4}-\d{2}$/.test(v), { message: t("reports:reconciliation.errors.periodInvalid") });

const reconciliationNonNegativeIntField = (messageKey: string) =>
	z
		.string()
		.trim()
		.refine((v) => v === "" || /^\d+$/.test(v), { message: t(messageKey) });

export const reconciliationInvoiceUploadSchema = z.object({
	provider: z.string().trim().min(1, t("reports:reconciliation.errors.providerRequired")),
	period: reconciliationPeriodField,
	file: z
		.custom<File | null>((v) => typeof File !== "undefined" && v instanceof File, {
			message: t("reports:reconciliation.errors.fileRequired"),
		})
		.refine((f) => !f || f.size <= RECONCILIATION_INVOICE_MAX_BYTES, {
			message: t("reports:reconciliation.errors.fileTooLarge"),
		}),
});

export type ReconciliationInvoiceUploadFormValues = z.infer<typeof reconciliationInvoiceUploadSchema>;

export const reconciliationManualItemSchema = z.object({
	model: z.string().trim().min(1, t("reports:reconciliation.errors.modelRequired")),
	provider_requests: reconciliationNonNegativeIntField("reports:reconciliation.errors.requestsInvalid"),
	provider_tokens: reconciliationNonNegativeIntField("reports:reconciliation.errors.tokensInvalid"),
	provider_cost: z
		.string()
		.trim()
		.refine((v) => /^\d+(\.\d+)?$/.test(v), { message: t("reports:reconciliation.errors.costInvalid") }),
});

export const reconciliationManualSchema = z.object({
	provider: z.string().trim().min(1, t("reports:reconciliation.errors.providerRequired")),
	period: reconciliationPeriodField,
	items: z.array(reconciliationManualItemSchema).min(1, t("reports:reconciliation.errors.itemsRequired")),
});

export type ReconciliationManualFormValues = z.infer<typeof reconciliationManualSchema>;
export type ReconciliationManualItemFormValues = z.infer<typeof reconciliationManualItemSchema>;

// ── Standard price book + team pricing profile (Phase 6) ──────────
const nonNegativeAmountField = (messageKey: string) =>
	z
		.string()
		.trim()
		.refine((v) => v !== "" && Number.isFinite(Number(v)) && Number(v) >= 0, { message: t(messageKey) });

const optionalNonNegativeAmountField = (messageKey: string) =>
	z
		.string()
		.trim()
		.refine((v) => v === "" || (Number.isFinite(Number(v)) && Number(v) >= 0), { message: t(messageKey) });

export const standardPriceFormSchema = z.object({
	provider: z.string().trim().min(1, t("reports:standardPrices.errors.providerRequired")),
	model: z.string().trim().min(1, t("reports:standardPrices.errors.modelRequired")),
	input_cost_per_million: nonNegativeAmountField("reports:standardPrices.errors.amountInvalid"),
	output_cost_per_million: nonNegativeAmountField("reports:standardPrices.errors.amountInvalid"),
	cache_read_cost_per_million: optionalNonNegativeAmountField("reports:standardPrices.errors.amountInvalid"),
	cost_per_request: optionalNonNegativeAmountField("reports:standardPrices.errors.amountInvalid"),
	effective_from: z
		.string()
		.trim()
		.min(1, t("reports:standardPrices.errors.effectiveFromInvalid"))
		.refine((v) => !Number.isNaN(new Date(v).getTime()), { message: t("reports:standardPrices.errors.effectiveFromInvalid") }),
});

export type StandardPriceFormValues = z.infer<typeof standardPriceFormSchema>;

const pricingMarginField = z
	.string()
	.trim()
	.refine((v) => v !== "" && Number.isFinite(Number(v)) && Number(v) >= 1, {
		message: t("governance-ui:teams.pricingProfile.errors.marginInvalid"),
	});

export const teamPricingProfileSchema = z.object({
	mode: z.enum(["standard", "actual"], {
		message: t("governance-ui:teams.pricingProfile.errors.modeInvalid"),
	}),
	margin_multiplier: pricingMarginField,
});

export type TeamPricingProfileFormValues = z.infer<typeof teamPricingProfileSchema>;

// ── Webhook endpoint form ──────────────────────────────────────────────────
// Enum values mirror framework/configstore/tables/webhooks.go and
// transports/config.schema.json webhooks[].events. Legacy async job events and
// alert delivery events share the same subscription list.
export const WEBHOOK_EVENT_VALUES = [
	"async_job.completed",
	"async_job.failed",
	"alert.budget_threshold",
	"alert.spend_rate",
	"alert.error_rate",
	"alert.rate_limit_rate",
	"alert.latency_p95",
	"budget.exceeded",
] as const;

export const webhookEventSchema = z.enum(WEBHOOK_EVENT_VALUES);

export const webhookEndpointFormSchema = z
	.object({
		name: z.string().trim().min(1, "Name is required"),
		url: z
			.string()
			.trim()
			.min(1, "URL is required")
			.refine((value) => {
				try {
					const parsed = new URL(value);
					return ["http:", "https:"].includes(parsed.protocol) && Boolean(parsed.hostname);
				} catch {
					return false;
				}
			}, "Enter a valid HTTP(S) URL"),
		events: z.array(webhookEventSchema).min(1, "Subscribe to at least one event"),
		include_response: z.boolean(),
		allow_private_network: z.boolean(),
		max_retries: z.number().int().min(0).optional(),
		retry_backoff_initial_seconds: z.number().int().min(0).optional(),
		retry_backoff_max_seconds: z.number().int().min(0).optional(),
		attempt_timeout_seconds: z.number().int().min(0).optional(),
		max_response_payload_kbs: z.number().int().min(0).optional(),
		max_concurrent_deliveries: z.number().int().min(0).optional(),
	})
	.refine((data) => data.allow_private_network || !data.url.startsWith("http://"), {
		message: 'http:// URLs require "Allow private network" to be enabled',
		path: ["url"],
	});

export type WebhookEndpointFormValues = z.infer<typeof webhookEndpointFormSchema>;

// ── Alert rule sheet (Phase 3) ─────────────────────────────────────────────
// Mirrors the canonical backend contract: budget_usage_percent /
// budget_usage_amount, gte / lte, enabled / disabled, webhook_id channels.
// Threshold and cooldown stay strings so empty / non-numeric input fails
// validation inline instead of silently falling back to 0 / 15.
const alertRuleThresholdField = z
	.string()
	.trim()
	.min(1, t("alerting:validation.thresholdRequired"))
	.refine((value) => Number.isFinite(Number(value)), {
		message: t("alerting:validation.thresholdInvalid"),
	});

const alertRuleCooldownField = z
	.string()
	.trim()
	.min(1, t("alerting:validation.cooldownRequired"))
	.refine(
		(value) => {
			const parsed = Number(value);
			return Number.isInteger(parsed) && parsed >= 0;
		},
		{ message: t("alerting:validation.cooldownInvalid") },
	);

export const alertRuleFormSchema = z
	.object({
		name: z.string().trim().min(1, t("alerting:validation.nameRequired")),
		scope_type: z.enum(["global", "team", "customer", "virtual_key", "user", "model"], {
			message: t("alerting:validation.scopeTypeInvalid"),
		}),
		scope_id: z.string().trim(),
		metric: z.enum(["budget_usage_percent", "budget_usage_amount", "spend_rate", "error_rate", "rate_limit_rate", "latency_p95_ms"], {
			message: t("alerting:validation.metricInvalid"),
		}),
		threshold: alertRuleThresholdField,
		comparison: z.enum(["gte", "lte"], {
			message: t("alerting:validation.comparisonInvalid"),
		}),
		cooldown_minutes: alertRuleCooldownField,
		status: z.enum(["enabled", "disabled"], {
			message: t("alerting:validation.statusInvalid"),
		}),
		severity: z.enum(["info", "warning", "critical"], {
			message: t("alerting:validation.severityInvalid"),
		}),
		channels: z
			.array(
				z.object({
					type: z.literal("webhook"),
					webhook_id: z.string().trim().min(1, t("alerting:validation.channelWebhookRequired")),
				}),
			)
			.min(1, t("alerting:validation.channelsRequired")),
	})
	.superRefine((data, ctx) => {
		if (data.scope_type !== "global" && !data.scope_id.trim()) {
			ctx.addIssue({
				code: "custom",
				path: ["scope_id"],
				message: t("alerting:validation.scopeRequired"),
			});
		}
	});

export type AlertRuleFormValues = z.infer<typeof alertRuleFormSchema>;

// Export type inference helpers
export type SecretVar = z.infer<typeof secretVarSchema>;
export type MCPClientUpdateSchema = z.infer<typeof mcpClientUpdateSchema>;
export type ModelProviderKeySchema = z.infer<typeof modelProviderKeySchema>;
export type NetworkConfigSchema = z.infer<typeof networkConfigSchema>;
export type NetworkFormConfigSchema = z.infer<typeof networkFormConfigSchema>;
export type ProxyFormConfigSchema = z.infer<typeof proxyFormConfigSchema>;
export type NetworkAndProxyFormSchema = z.infer<typeof networkAndProxyFormSchema>;
export type ProxyOnlyFormSchema = z.infer<typeof proxyOnlyFormSchema>;
export type OtelConfigSchema = z.infer<typeof otelConfigSchema>;
export type OtelFormSchema = z.infer<typeof otelFormSchema>;
export type MaximConfigSchema = z.infer<typeof maximConfigSchema>;
export type MaximFormSchema = z.infer<typeof maximFormSchema>;
export type PrometheusConfigSchema = z.infer<typeof prometheusConfigSchema>;
export type PrometheusFormSchema = z.infer<typeof prometheusFormSchema>;
export type NetworkOnlyFormSchema = z.infer<typeof networkOnlyFormSchema>;
export type PerformanceFormSchema = z.infer<typeof performanceFormSchema>;
export type CustomProviderConfigSchema = z.infer<typeof customProviderConfigSchema>;
export type GlobalProxyConfigSchema = z.infer<typeof globalProxyConfigSchema>;
export type GlobalProxyFormSchema = z.infer<typeof globalProxyFormSchema>;
export type GlobalHeaderFilterConfigSchema = z.infer<typeof globalHeaderFilterConfigSchema>;
export type GlobalHeaderFilterFormSchema = z.infer<typeof globalHeaderFilterFormSchema>;
export type RoutingRuleSchema = z.infer<typeof routingRuleSchema>;
export type BudgetOverrideFormSchema = z.infer<typeof budgetOverrideFormSchema>;