# AGENTS.md — celer-route AI Gateway

> Context for AI agents (Claude Code, Copilot, Cursor, etc.) working on this codebase. Read this fully before making changes.

> This project is a fork of the Bifrost AI Gateway, rebranded to **celer-route**. Go identifiers and filenames that reference the upstream brand (`BifrostContext`, `bifrost.Bifrost`, `core/bifrost.go`, etc.) are internal code symbols and are kept as-is.

## What is celer-route?

celer-route is a high-performance AI gateway that unifies 20+ LLM providers behind a single OpenAI-compatible API with ~11µs overhead at 5,000 RPS. It also serves as an MCP (Model Context Protocol) gateway, turning static chat models into tool-calling agents.

GitHub: `pin-gou/celer-route`

---

## Repository Layout

```
celer-route/
├── core/                           # Go core library — the engine
│   ├── bifrost.go                  # Main struct, request queuing, provider lifecycle
│   ├── inference.go                # Inference routing, fallbacks, streaming dispatch
│   ├── encryptedreasoning.go       # Encrypted reasoning support
│   ├── mcp.go                      # MCP integration entry point
│   ├── schemas/                    # ALL shared Go types — 101 files
│   │   ├── bifrost.go              # BifrostConfig, ModelProvider enum, RequestType enum, context keys
│   │   ├── provider.go             # Provider interface (30+ methods), NetworkConfig, ProviderConfig
│   │   ├── plugin.go               # LLMPlugin, MCPPlugin, HTTPTransportPlugin, ObservabilityPlugin
│   │   ├── context.go              # BifrostContext (custom context.Context with mutable values)
│   │   ├── chatcompletions.go      # Chat completion request/response types
│   │   ├── responses.go            # OpenAI Responses API types
│   │   ├── embedding.go            # Embedding types
│   │   ├── images.go               # Image generation types
│   │   ├── batch.go                # Batch operation types
│   │   ├── files.go                # File management types
│   │   ├── containers.go           # Container types
│   │   ├── mcp.go                  # MCP types
│   │   ├── realtime.go             # WebRTC/Realtime types
│   │   ├── trace.go                # Tracer interface
│   │   ├── logger.go               # Logger interface
│   │   ├── redaction.go            # Redaction utilities
│   │   ├── vault.go                # Vault/secret types
│   │   ├── websocket.go            # WebSocket types
│   │   └── ... (count_tokens, enrichment, guardraildebug, mux, oauth, ocr, pagination, passthrough, rerank, secretvar, speech, textcompletions, videos, etc.)
│   ├── providers/                  # 30 provider implementations
│   │   ├── openai/                 # Reference implementation (largest, most complete)
│   │   ├── anthropic/              # Non-OpenAI-compatible example
│   │   ├── bedrock/                # AWS event-stream protocol
│   │   ├── gemini/                 # Google-specific API shape
│   │   ├── groq/                   # OpenAI-compatible (minimal, delegates to openai/)
│   │   ├── deepseek/               # DeepSeek provider
│   │   ├── fireworks/              # Fireworks AI provider
│   │   ├── mistral/                # Mistral AI provider
│   │   ├── vertex/                 # Vertex AI provider
│   │   ├── vllm/                   # vLLM provider
│   │   ├── wafer/                  # Wafer provider
│   │   ├── opencode/               # Opencode provider
│   │   ├── elevenlabs/             # ElevenLabs (speech)
│   │   ├── runware/                # Runware (image generation)
│   │   ├── runway/                 # Runway (video generation)
│   │   ├── sarvam/                 # Sarvam AI provider
│   │   └── utils/                  # Shared: HTTP client, SSE parsing, error handling, scanner pool
│   ├── mcp/                        # MCP protocol implementation
│   │   ├── agent.go                # Agent orchestration loop (multi-turn tool calling)
│   │   ├── clientmanager.go        # MCP client lifecycle management
│   │   ├── toolmanager.go          # Tool registration, discovery, filtering
│   │   ├── healthmonitor.go        # Client health monitoring
│   │   ├── connectionchecker.go    # Connection health checking
│   │   ├── codemode/               # Code mode execution (Starlark sandbox)
│   │   ├── credstore/              # Credential storage
│   │   └── utils/                  # MCP utilities
│   ├── network/                    # HTTP client, multipart, SSRF protection
│   ├── keyselectors/               # Key selection strategies (weighted random)
│   └── internal/
│       ├── llmtests/               # LLM integration test infra (scenario-based)
│       └── mcptests/               # MCP/Agent test infra (mock-based)
│
├── framework/                     # Data persistence, streaming, ecosystem utilities
│   ├── configstore/               # Config storage backends (file, postgres)
│   ├── logstore/                  # Log storage backends (file, postgres)
│   ├── vectorstore/               # Vector storage (Weaviate, Qdrant, Redis, Pinecone)
│   ├── streaming/                 # Streaming accumulator, delta copying, response marshaling
│   │   ├── accumulator.go         # Chunk accumulation into full response
│   │   ├── chat.go                # Chat stream handling
│   │   └── responses.go           # Response stream marshaling
│   ├── modelcatalog/              # Model metadata registry
│   ├── tracing/                   # Distributed tracing helpers
│   ├── encrypt/                   # Encryption utilities
│   ├── oauth2/                    # OAuth2 helpers
│   ├── webhooks/                  # Webhook dispatch
│   ├── kvstore/                   # Key-value store abstraction
│   ├── lrucache/                  # LRU cache
│   ├── migrator/                  # Database migration utilities
│   ├── routing/                   # Routing rule evaluation
│   ├── sidekiq/                   # Background job processing
│   ├── featureflags/              # Feature flag system
│   ├── mcp_headers/               # MCP header utilities
│   ├── mcpcatalog/                # MCP catalog
│   ├── envutils/                  # Environment utilities
│   ├── plugins/                   # Shared plugin utilities
│   ├── postgresconn/              # Postgres connection management
│   ├── queryscope/                # Query scoping
│   ├── temptoken/                 # Temporary token management
│   └── objectstore/               # Object storage abstraction
│
├── cli/                           # CLI tool (separate go module)
│   └── internal/
│       ├── apis/                  # API client
│       ├── app/                   # App commands
│       ├── config/                # Config management
│       ├── harness/               # Provider harness commands
│       ├── installer/             # Installation
│       ├── mcp/                   # MCP commands
│       ├── runtime/               # Runtime management
│       ├── secrets/               # Secrets management
│       ├── ui/                    # CLI UI
│       └── update/                # Update commands
│
├── transports/
│   ├── config.schema.json         # JSON Schema — THE source of truth for config.json
│   └── celer-route-http/            # HTTP gateway transport
│       ├── main.go                # Entry point
│       ├── handlers/              # 92 HTTP endpoint handlers
│       │   ├── inference.go       # Chat/text completions, responses API
│       │   ├── mcpinference.go    # MCP tool execution
│       │   ├── governance.go      # Virtual keys, teams, customers, budgets
│       │   ├── providers.go       # Provider CRUD, key management
│       │   ├── mcp.go             # MCP client registry management
│       │   ├── logging.go         # Log queries, stats, histograms
│       │   ├── config.go          # System configuration
│       │   ├── plugins.go         # Plugin CRUD
│       │   ├── cache.go           # Cache management
│       │   ├── session.go         # Auth/session management
│       │   ├── health.go          # Health checks
│       │   ├── mcpserver.go       # MCP server (SSE/streamable HTTP)
│       │   ├── websocket.go       # WebSocket handler
│       │   ├── devpprof.go        # Pool debug profiler
│       │   ├── middlewares.go     # Middleware definitions
│       │   ├── mcpoauth2*.go      # MCP OAuth2 flow
│       │   ├── mcpsessions.go     # MCP session management
│       │   ├── mcpheaders.go      # MCP per-user headers
│       │   ├── realtime*.go       # WebRTC/Realtime handlers
│       │   ├── skills*.go         # Skills serving
│       │   ├── webhooks.go        # Webhook management
│       │   ├── prompts.go         # Prompt management
│       │   ├── temptokens.go      # Temp token management
│       │   ├── cooldown.go        # Provider cooldown
│       │   ├── featureflags.go    # Feature flags
│       │   ├── pricing_override.go # Pricing overrides
│       │   ├── list_models_vk.go  # Model listing per virtual key
│       │   └── ui.go              # UI serving
│       ├── lib/                   # ChainMiddlewares, config, context conversion, validators, errors
│       ├── integrations/          # SDK compatibility layers
│       │   ├── openai.go          # OpenAI SDK drop-in compatibility
│       │   ├── anthropic.go       # Anthropic SDK compatibility
│       │   ├── bedrock.go         # AWS Bedrock SDK compatibility
│       │   ├── genai.go           # Google GenAI SDK compatibility
│       │   ├── langchain.go       # LangChain compatibility
│       │   ├── litellm.go         # LiteLLM compatibility
│       │   ├── pydanticai.go      # PydanticAI compatibility
│       │   ├── cohere.go          # Cohere SDK compatibility
│       │   ├── cursor.go          # Cursor SDK compatibility
│       │   ├── passthrough.go     # Passthrough integration
│       │   └── router.go          # Router integration
│       ├── server/                # Server lifecycle, route registration, OAuth2
│       ├── profiling/             # Profiling utilities
│       ├── tests/                 # Transport-level tests
│       ├── ui/                    # Embedded UI assets
│       └── websocket/             # WebSocket handling
│
├── plugins/                       # Go plugins — each has own go.mod
│   ├── governance/                # Budget, rate limiting, virtual keys, routing, RBAC
│   ├── telemetry/                 # Prometheus metrics, push gateway
│   ├── logging/                   # Request/response audit logging
│   ├── semanticcache/             # Semantic response caching via vector store
│   ├── otel/                      # OpenTelemetry tracing
│   ├── mocker/                    # Mock responses for testing
│   ├── jsonparser/                # JSON extraction utilities
│   ├── maxim/                     # Maxim observability
│   ├── compat/                    # LiteLLM SDK compatibility (HTTP transport)
│   ├── prompts/                   # Prompt management
│   ├── providercooldown/          # Provider cooldown management
│   └── modelcatalogresolver/      # Model catalog resolver
│
├── ui/                            # React + vite web interface
│   ├── app/                       # Routes & pages
│   │   ├── workspace/             # Feature pages (23 workspace sections)
│   │   ├── login/                 # Login page
│   │   ├── oauth/                 # OAuth pages
│   │   └── pprof/                 # pprof UI
│   ├── components/                # Shared React components
│   │   ├── ui/                    # Core design system (70 components)
│   │   ├── entitySelectors/       # Entity picker components
│   │   ├── filters/               # Filter sidebar components
│   │   ├── table/                 # Table components
│   │   ├── chat/                  # Chat components (ImageMessage)
│   │   └── prompts/               # Prompt components
│   ├── hooks/                     # Custom React hooks (13 hooks)
│   ├── lib/                       # Utilities, helpers, shared logic
│   │   ├── i18n/                  # i18n infrastructure (provider, config, hook, types)
│   │   ├── constants/             # Constants (config, icons, logs)
│   │   ├── store/                 # Redux store (slices, apis, hooks)
│   │   ├── types/                 # TypeScript types (14 files)
│   │   ├── utils/                 # Utility functions (22 files)
│   │   ├── schemas/               # Zod validation schemas
│   │   ├── validators/            # Custom validators
│   │   ├── registries/            # Runtime registries (OSS/enterprise)
│   │   ├── hooks/                 # Lib-level hooks (branding, timezone, table)
│   │   ├── config/                # Config helpers (CEL fields, operators)
│   │   ├── message/               # Message utilities
│   │   └── markdown/              # Markdown rendering (code plugin)
│   └── locales/                   # i18n locale files
│       ├── en/                    # English locale (15 JSON files)
│       └── zh-CN/                 # Simplified Chinese locale (15 JSON files)
│
├── tests/                         # Test infrastructure
│   ├── e2e/                       # Playwright E2E tests
│   │   ├── api/                   # API test collections (provider harness)
│   │   ├── core/                  # Fixtures, page objects, helpers
│   │   ├── features/              # Per-feature test suites
│   │   └── clis/                  # CLI tests
│   ├── integrations/              # SDK integration tests
│   │   ├── python/                # Python SDK tests
│   │   └── typescript/            # TypeScript SDK tests
│   ├── async/                     # Async test helpers
│   ├── governance/                # Governance-specific tests
│   ├── semanticcache/             # Semantic cache tests
│   ├── scripts/                   # Test scripts
│   ├── cmd/                       # Test seed commands
│   └── docker-compose.yml         # Test backing services
│
├── website/                       # Docusaurus documentation site
│   ├── docs/                      # MDX source (intro, deployment, features, providers, reference)
│   │   ├── intro.mdx
│   │   ├── deployment/            # sqlite, postgres
│   │   ├── features/              # dashboard-auth, i18n, provider-cooldown, data-storage
│   │   ├── providers/supported-providers/   # per-provider .mdx
│   │   └── reference/             # cooldown-logging
│   ├── sidebars.js                # Docusaurus navigation (replaces Mintlify docs.json)
│   ├── docusaurus.config.js       # Docusaurus site config
│   └── static/                    # static assets (img/, etc.)
│
├── examples/                      # Example configurations
│   ├── configs/                   # Config examples
│   ├── dockers/                   # Docker examples
│   ├── k8s/                       # Kubernetes examples
│   ├── mcps/                      # MCP examples
│   ├── plugins/                   # Plugin examples
│   └── webhooks/                  # Webhook examples
│
├── scripts/                       # Utility scripts
│   └── realtime-test/             # Realtime test scripts
│
├── community/                     # Community resources
│   └── mcp-library/               # MCP server library
│
├── cmd/                           # Auxiliary commands
│   └── e2eseed/                   # E2E seed data command
│
├── .claude/skills/                # Claude Code skill definitions (13 skills)
├── go.work                        # Go workspace — requires Go 1.26.6
├── Makefile                       # Build, test, dev commands
├── config.json                    # Default config file (empty template)
└── pulse.yaml                     # Build pipeline config
```

---

## Go Workspace

celer-route is a **multi-module Go workspace**. Each module has its own `go.mod`:

```
go.work
├── core/go.mod              # github.com/pin-gou/celer-route/core
├── framework/go.mod         # github.com/pin-gou/celer-route/framework
├── transports/go.mod        # github.com/pin-gou/celer-route/transports
└── plugins/*/go.mod         # 9 plugin modules (governance, telemetry, logging, etc.)
```

**Rules:**
- Run `go mod tidy` in the **specific module directory**, not the root
- Cross-module imports resolve via workspace locally, but need explicit `require` in `go.mod` for releases
- The workspace requires **Go 1.26.1** (`go.work` directive)

---

## Build, Test & Dev Commands

```bash
# Development
make dev                                 # Full local dev (UI + API with hot reload via air)
make build                               # Build celer-route-http binary

# Core tests (provider integration tests — hit live APIs)
make test-core                           # All providers
make test-core PROVIDER=openai           # Specific provider
make test-core PROVIDER=openai TESTCASE=TestSimpleChat  # Specific test
make test-core PATTERN=TestStreaming      # Tests matching pattern
make test-core DEBUG=1                   # With Delve debugger on :2345

# MCP/Agent tests (mock-based, no live APIs)
make test-mcp                            # All MCP tests
make test-mcp TESTCASE=TestAgentLoop     # Specific test
make test-mcp TYPE=agent                 # By category (agent|tool|connection|codemode)

# Framework tests (require local backing services — bring them up FIRST)
docker compose -f tests/docker-compose.yml up -d   # postgres, weaviate, qdrant, pinecone, and the 4 redis variants
make test-framework                                # All framework packages

# Plugin tests
make test-plugins                        # All plugins
make test-governance                     # Governance plugin specifically

# Integration tests (SDK compatibility)
make test-integrations-py                # Python SDK tests
make test-integrations-ts                # TypeScript SDK tests

# E2E tests (Playwright, requires running dev server)
make run-e2e                             # All E2E tests
make run-e2e FLOW=providers              # Specific feature

# Code quality
make lint                                # Linting
make fmt                                 # Format code
```

### Environment Lifecycle (local dev)

本地环境的 `celer-route-api` 服务生命周期由 **hooks 协议**管理，通过 `pg-invoke-hook.py` 调用（详见 [.pg/context/agent-protocol.md](.pg/context/agent-protocol.md) §2）。

```bash
# 生成一次任务会话 ID（整个任务期间复用）
PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-$(echo $RANDOM | md5sum | head -c 8)"

# 停止 celer-route-api
python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py \
  --caller pg-agent \
  --session "$PG_AGENT_SESSION" \
  --env local \
  --role celer-route-api \
  --action stop \
  --instance celer-route-api-1

# 构建（含 UI 同步）→ 启动 → 等待健康检查（120s 超时）
python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py \
  --caller pg-agent \
  --session "$PG_AGENT_SESSION" \
  --env local \
  --role celer-route-api \
  --action start \
  --instance celer-route-api-1

# 健康检查
python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py \
  --caller pg-agent \
  --session "$PG_AGENT_SESSION" \
  --env local \
  --role celer-route-api \
  --action health_check \
  --instance celer-route-api-1
```

**注意**：
- `pg-invoke-hook.py` 是唯一入口，禁止直接 `bash .pg/hooks/<x>.sh`（否则审计日志不可见）
- `--env`/`--role`/`--instance` 的值通过 `pg-parse-config.py pg-agent` 查询
- `--session` 一次任务用同一个，任务结束后换新
- `make build` 仅编译 Go 二进制，不包含环境管理；完整重启应走 hooks 协议

---

## Architecture

### Request Flow

```
Client HTTP Request
  → FastHTTP Transport (parsing, validation ~2µs)
    → SDK Integration Layer (OpenAI/Anthropic/Bedrock format → celer-route format)
      → Middleware Chain (lib.ChainMiddlewares, applied per-route)
        → HTTPTransportPreHook (HTTP-level plugins, can short-circuit)
          → PreLLMHook Pipeline (auth, rate-limit, cache check — registration order)
            → MCP Tool Discovery & Injection (if tool_choice present)
              → Provider Queue (channel-based, per-provider isolation)
                → Worker picks up request
                  → Key Selection (~10ns weighted random)
                    → Provider API Call (fasthttp client, connection pooling)
                      → Response / SSE Stream
                → PostLLMHook Pipeline (reverse order of PreLLMHooks)
              → Tool Execution Loop (if tool_calls in response, MCP agent loop)
            → HTTPTransportPostHook (reverse order)
          → Response Serialization
        → HTTP Response to Client
```

### Design Principles

- **Provider isolation**: Each provider has its own worker pool and queue. One provider going down doesn't cascade to others.
- **Channel-based async**: Request routing uses Go channels (`chan *ChannelMessage`), not mutexes. The `ProviderQueue` struct manages channel lifecycle with atomic flags.
- **Object pooling everywhere**: `sync.Pool` wrappers reduce GC pressure. Pools exist for: channel messages, response channels, error channels, stream channels, plugin pipelines, MCP requests, HTTP request/response objects, scanner buffers.
- **Plugin pipeline symmetry**: Pre-hooks execute in registration order, post-hooks in **reverse** order (LIFO). For every pre-hook executed, the corresponding post-hook is guaranteed to run.
- **Streaming**: SSE chunks flow through `chan chan *schemas.BifrostStreamChunk`. Accumulated into full response for post-hooks via `framework/streaming/accumulator.go`.

### BifrostContext — Custom Context

`BifrostContext` (`core/schemas/context.go`) is a custom `context.Context` with **thread-safe mutable values**. Unlike standard Go contexts, values can be set after creation:

```go
ctx := schemas.NewBifrostContext(parent, deadline)
ctx.SetValue(key, value)     // Thread-safe, uses RWMutex
ctx.WithValue(key, value)    // Chainable variant
```

**Reserved context keys** (set by celer-route internals — DO NOT set manually):
- `BifrostContextKeySelectedKeyID/Name` — Set by governance plugin
- `BifrostContextKeyGovernance*` — Set by governance plugin
- `BifrostContextKeyNumberOfRetries`, `BifrostContextKeyFallbackIndex` — Set by retry/fallback logic
- `BifrostContextKeyStreamEndIndicator` — Set by streaming infrastructure
- `BifrostContextKeyTrace*`, `BifrostContextKeySpan*` — Set by tracing middleware

**User-settable keys** (plugins and handlers can set these):
- `BifrostContextKeyVirtualKey` (`x-bf-vk`) — Virtual key for governance
- `BifrostContextKeyAPIKeyName` (`x-bf-api-key`) — Explicit key selection by name
- `BifrostContextKeyAPIKeyID` (`x-bf-api-key-id`) — Explicit key selection by ID (takes priority over name)
- `BifrostContextKeyRequestID` — Request ID
- `BifrostContextKeyExtraHeaders` — Extra headers to forward to provider
- `BifrostContextKeyURLPath` — Custom URL path for provider
- `BifrostContextKeySkipKeySelection` — Skip key selection (pass empty key)
- `BifrostContextKeyUseRawRequestBody` — Send raw body directly to provider

**Gotcha**: `BlockRestrictedWrites()` silently drops writes to reserved keys. This prevents plugins from accidentally overwriting internal state.

**Hard rule — never store stream-sized data in `BifrostContext`.** Context holds small handles only: IDs, durations, booleans, interface pointers. Any per-request state that scales with stream content (chunk buffers, accumulated payloads, replay queues, large per-request slices/maps) must live in a top-level manager keyed by `RequestID`, not in `ctx`. Reference implementations:

- `framework/streaming.Accumulator` — owns a `sync.Map` of per-stream `StreamAccumulator` entries keyed by `RequestID`. Only `BifrostContextKeyAccumulatorID` (the ID string) is stored on the context; the chunk buffers live in the manager. The pause/resume gate (`gate.go`) extends the same per-stream entry with a state machine — again, **no buffer in ctx**.
- The `Tracer` interface (in ctx as a small pointer) is the access path for plugins/providers to reach managers without putting bulky data on the context itself.

When in doubt: if your new ctx key would hold a slice/map that grows with request content, route the storage through a manager and keep only the ID in ctx.

---

## Core Patterns

### Provider Implementation

There are **two categories** of providers:

**Category 1: Non-OpenAI-compatible** (Anthropic, Bedrock, Gemini, Cohere, HuggingFace, Replicate, ElevenLabs):
```
core/providers/<name>/
├── <name>.go              # Controller: constructor, interface methods, HTTP orchestration
├── <name>_test.go         # Tests
├── types.go               # ALL provider-specific structs (PascalCase prefixed with provider name)
├── utils.go               # Constants, base URLs, helpers (camelCase for unexported)
├── errors.go              # Error parsing: provider HTTP error → *schemas.BifrostError
├── chat.go                # Chat request/response converters
├── embedding.go           # Embedding converters (if supported)
├── images.go              # Image generation (if supported)
├── speech.go              # TTS/STT (if supported)
└── responses.go           # Responses API + streaming converters
```

**Category 2: OpenAI-compatible** (Groq, Cerebras, Ollama, Perplexity, OpenRouter, Parasail, Nebius, xAI, SGL):
```
core/providers/<name>/
├── <name>.go              # Minimal — constructor + delegates to openai.HandleOpenAI* functions
└── <name>_test.go         # Tests
```

**Converter function naming convention:**
- `To<ProviderName><Feature>Request()` — celer-route schema → Provider API format
- `ToBifrost<Feature>Response()` — Provider API format → Bifrost schema
- These must be **pure transformation functions** — no HTTP calls, no logging, no side effects

**Provider constructor pattern:**
```go
func NewProvider(config schemas.ProviderConfig) (*Provider, error) {
    // Validate config, set up fasthttp.Client with connection pooling
    client := &fasthttp.Client{
        MaxConnsPerHost:     config.NetworkConfig.MaxConnsPerHost, // configurable, default 5000
        MaxIdleConnDuration: 30 * time.Second,
    }
    // After ConfigureProxy/ConfigureDialer/ConfigureTLS, build a sibling client
    // for streaming. BuildStreamingClient zeros ReadTimeout/WriteTimeout/MaxConnDuration
    // so streams aren't killed by fasthttp's whole-response deadline; per-chunk idle
    // is enforced at the app layer via NewIdleTimeoutReader.
    streamingClient := providerUtils.BuildStreamingClient(client)
    return &Provider{client: client, streamingClient: streamingClient, ...}, nil
}
```

**Streaming vs unary client:** Every provider holds two clients — `client` for unary requests (`ReadTimeout=30s` bounds the whole response) and `streamingClient` for SSE / EventStream / chunked paths (`ReadTimeout=0`; the per-chunk `NewIdleTimeoutReader` is the only governor). Pass `provider.streamingClient` to every `Handle*Streaming` / `Handle*StreamRequest` helper and to direct `Do` calls inside `*Stream` methods. For new providers, apply the same pattern — missing the switch means streams get killed at 30s.

**Note:** Bedrock uses `net/http` (not fasthttp) with HTTP/2 support. Its `http.Transport` is configured with `ForceAttemptHTTP2: true` and `MaxConnsPerHost` from `NetworkConfig` to allow multiple HTTP/2 connections when the server's per-connection stream limit (100 for AWS Bedrock) is reached. Use `providerUtils.BuildStreamingHTTPClient(client)` to derive the streaming variant — it shares the base `Transport` (safe for concurrent reuse) but clears `Client.Timeout`.

### The Provider Interface

`core/schemas/provider.go` defines the `Provider` interface with **30+ methods**. Every provider must implement all of them (returning "not supported" for unsupported operations). The interface covers:

- `ListModels`, `ChatCompletion`, `ChatCompletionStream`
- `Responses`, `ResponsesStream` (OpenAI Responses API)
- `TextCompletion`, `TextCompletionStream`
- `Embedding`, `Speech`, `SpeechStream`, `Transcription`, `TranscriptionStream`
- `ImageGeneration`, `ImageGenerationStream`, `ImageEdit`, `ImageEditStream`, `ImageVariation`
- `CountTokens`
- `Batch*` (Create, List, Retrieve, Cancel, Results)
- `File*` (Upload, List, Retrieve, Delete, Content)
- `Container*` and `ContainerFile*` (Create, List, Retrieve, Delete, Content)

**Streaming methods** receive a `PostHookRunner` callback and return `chan *BifrostStreamChunk`:
```go
ChatCompletionStream(ctx *BifrostContext, postHookRunner PostHookRunner, key Key, request *BifrostChatRequest) (chan *BifrostStreamChunk, *BifrostError)
```

### Error Handling

Each provider has `errors.go` with an `ErrorConverter` function:
```go
type ErrorConverter func(resp *fasthttp.Response, requestType schemas.RequestType, providerName schemas.ModelProvider, model string) *schemas.BifrostError
```

The shared utility `providerUtils.HandleProviderAPIError()` handles common HTTP error parsing. Provider-specific parsers add extra field mapping. Errors always carry metadata:
```go
bifrostErr.ExtraFields.Provider = providerName
bifrostErr.ExtraFields.ModelRequested = model
bifrostErr.ExtraFields.RequestType = requestType
```

### Plugin System

Four plugin interfaces exist:

| Interface | Hook Methods | When Called |
|-----------|-------------|------------|
| `LLMPlugin` | `PreLLMHook`, `PostLLMHook` | Every LLM request (SDK + HTTP) |
| `MCPPlugin` | `PreMCPHook`, `PostMCPHook` | Every MCP tool execution |
| `HTTPTransportPlugin` | `HTTPTransportPreHook`, `HTTPTransportPostHook`, `HTTPTransportStreamChunkHook` | HTTP gateway only (not Go SDK) |
| `ObservabilityPlugin` | `Inject(ctx, trace)` | Async, after response written to wire |

**Key plugin behaviors:**
- Plugin errors are **logged as warnings**, never returned to the caller
- Pre-hooks can **short-circuit** by returning `*LLMPluginShortCircuit` (cache hit, auth failure, rate limit)
- Post-hooks receive both response and error — either can be nil. Plugins can **recover from errors** (set error to nil, provide response) or **invalidate responses** (set response to nil, provide error)
- `BifrostError.AllowFallbacks` controls whether fallback providers are tried: `nil` or `&true` = allow, `&false` = block
- `HTTPTransportStreamChunkHook` is called **per-chunk** during streaming — can modify, skip, or abort the stream

### Pool System

`core/pool/` provides `Pool[T]` with two build modes:

```go
// Production (default): zero-overhead sync.Pool wrapper
// Debug (-tags pooldebug): tracks double-release, use-after-release, leaks with stack traces
p := pool.New[MyType]("descriptive-name", func() *MyType { return &MyType{} })
obj := p.Get()
// ... use obj ...
// MUST reset ALL fields before Put — pool does not auto-reset
p.Put(obj)
```

**Acquire/Release pattern** for types with complex reset logic (used in `schemas/plugin.go`):
```go
req := schemas.AcquireHTTPRequest()    // Get from pool, pre-allocated maps
defer schemas.ReleaseHTTPRequest(req)  // Clears all maps and fields, returns to pool
```

### HTTP Transport Layer

**Handler pattern:** Handlers are structs with injected dependencies:
```go
type CompletionHandler struct {
    client       *bifrost.Bifrost
    handlerStore lib.HandlerStore
    config       *lib.Config
}
```

**Route registration:** Each handler implements `RegisterRoutes(router, middlewares...)` — routes get middleware chains applied per-route via `lib.ChainMiddlewares()`.

**SDK integration layers** (`transports/celer-route-http/integrations/`) provide request/response converters between provider-native SDK formats and celer-route's internal format. This enables drop-in replacement of OpenAI SDK, Anthropic SDK, AWS Bedrock SDK, Google GenAI SDK, LangChain, and LiteLLM.

---

## Gotchas

### 1. Always Reset Pooled Objects Before Put

Every pooled object must have **all** fields zeroed before `pool.Put()`. Stale data leaks between requests. The debug build catches double-release and use-after-release but **not** missing resets.

```go
// WRONG — stale data from previous request leaks to next user
pool.Put(msg)

// RIGHT
msg.Response = nil
msg.Error = nil
msg.Context = nil
msg.ResponseStream = nil
pool.Put(msg)
```

### 2. Channel Lifecycle — ProviderQueue Pattern

`ProviderQueue` uses atomic flags and `sync.Once` to prevent "send on closed channel" panics:
```go
type ProviderQueue struct {
    queue      chan *ChannelMessage
    done       chan struct{}
    closing    uint32         // atomic: 0=open, 1=closing
    signalOnce sync.Once      // ensure signal fires only once
    closeOnce  sync.Once      // ensure close fires only once
}
```
Always check the atomic closing flag before sending. Never close a channel without this pattern.

### 3. NetworkConfig Duration Serialization

`RetryBackoffInitial` and `RetryBackoffMax` are `time.Duration` (nanoseconds) in Go but **milliseconds** (integers) in JSON. Custom `MarshalJSON`/`UnmarshalJSON` handles conversion. If adding new duration fields to any config struct, follow this pattern exactly.

### 4. ExtraHeaders — Defensive Map Copy

`NetworkConfig.ExtraHeaders` is deep-copied in `CheckAndSetDefaults()` to prevent data races between concurrent requests. Apply the same `maps.Copy()` pattern to any new map fields in config structs.

### 5. Provider Interface Has 30+ Methods

Adding a new operation type requires changes across the entire codebase:
1. Add method to `Provider` interface in `core/schemas/provider.go`
2. Implement in **all** 20+ providers (most return "not supported")
3. Add `RequestType` constant in `core/schemas/bifrost.go`
4. Add to `AllowedRequests` struct and `IsOperationAllowed()` switch
5. Add handler endpoint in `transports/celer-route-http/handlers/`
6. Wire up in `core/bifrost.go` and `core/inference.go`

### 6. OpenAI Provider Changes Cascade to 9+ Providers

Groq, Cerebras, Ollama, Perplexity, OpenRouter, Parasail, Nebius, xAI, and SGL all delegate to `openai.HandleOpenAI*` functions. **Any change to OpenAI converter logic affects all of them.** Always test broadly: `make test-core` (all providers).

### 7. Scanner Buffer Pool Has a Capacity Cap

The SSE scanner buffer pool in `core/providers/utils/utils.go` starts at 4KB. Buffers grow dynamically but those exceeding **64KB are discarded** (not returned to pool) to prevent memory bloat. Be aware when working with providers that send very large SSE events.

### 8. Plugin Execution Order is Meaningful

Pre-hooks: registration order (first registered → first to run). Post-hooks: **reverse** order. This creates "wrapping" semantics — the first plugin registered is the outermost wrapper (its pre-hook runs first, post-hook runs last). Changing registration order changes behavior.

### 9. Fallbacks Re-execute the Full Plugin Pipeline

When a provider fails and the request falls to a fallback, the **entire plugin pipeline** re-executes from scratch. Governance checks, caching, and logging all run again for each attempt. Intentional, but surprising when debugging request counts or cost tracking.

### 10. `AllowedRequests` Nil Semantics

A **nil** `*AllowedRequests` means "all operations allowed." A **non-nil** value only allows fields explicitly set to `true`. This applies to both `ProviderConfig.AllowedRequests` and `CustomProviderConfig.AllowedRequests`.

### 11. BifrostContext Reserved Keys Are Silently Dropped

When `BlockRestrictedWrites()` is active, writes to reserved keys (governance IDs, retry counts, fallback index, etc.) are **silently ignored** — no error. If your plugin needs to pass data through context, use your own custom key type.

### 12. `fasthttp`, Not `net/http`

celer-route uses `github.com/valyala/fasthttp` for provider HTTP calls. The API is different from `net/http`:
- Use `fasthttp.AcquireRequest()`/`fasthttp.ReleaseRequest()` for lifecycle
- `fasthttp.Client` pools connections per-host (`NetworkConfig.MaxConnsPerHost`, default 5000, 30s idle)
- Request/response bodies accessed via `resp.Body()` (returns `[]byte`, not `io.Reader`)
- **Exception:** Bedrock uses `net/http` (for AWS SigV4 signing) with `http.Transport` configured for HTTP/2 multi-connection support

### 13. `sonic`, Not `encoding/json`

JSON marshaling in hot paths uses `github.com/bytedance/sonic` for performance. `core/schemas/` uses standard `encoding/json` for custom marshaling (e.g., `NetworkConfig`). Don't mix them accidentally.

For reading or writing a **single field** (or a handful) inside a larger raw JSON payload, prefer `github.com/tidwall/gjson`/`github.com/tidwall/sjson` over decoding into `map[string]interface{}` and re-encoding — the shared helpers `providerUtils.GetJSONField`/`SetRawJSONField`/`DeleteJSONField`/`JSONFieldExists`/`GetJSONSubtree` (`core/providers/utils/utils.go`) wrap these and should be reused where the path is a lookup on an already-in-scope `[]byte`/`json.RawMessage`. Full-document decode into a map/struct is still correct when you need the whole shape (e.g. re-marshaling an entire object to normalize it) — the point is not to round-trip an entire object through a `map[string]interface{}` just to inspect one key. When marshaling back out, always use `providerUtils.MarshalSorted` (never a raw `sonic.Marshal`/`json.Marshal`), since unsorted map keys reorder nondeterministically and break prompt-cache-relevant byte stability.

### 14. Atomic Pointer for Hot Config Reload

`celer-route` uses `atomic.Pointer` for providers and plugins lists. On updates: create new slice → atomically swap pointer. **Never mutate the slice in place** — concurrent readers would see partial state.

### 15. MCP Tool Filtering is 4 Levels Deep

Tool access follows: Global filter → Client-level filter → Tool-level filter → Per-request filter (HTTP headers). All four levels must agree for a tool to be available. Changes to filtering logic must respect this hierarchy.

### 16. `config.schema.json` is the Source of Truth

`transports/config.schema.json` (~2700 lines) is the authoritative definition for all `config.json` fields. Documentation examples must match. When adding config fields: update schema first → handlers → docs.

### 17. UI `data-testid` Attributes Are Load-Bearing

E2E tests depend on `data-testid` attributes. Convention: `data-testid="<entity>-<element>-<qualifier>"`. If you rename or remove one, search `tests/e2e/` for references. If you add new interactive elements, add `data-testid`.

### 18. E2E Tests — Never Marshal Payloads to Maps

In `tests/e2e/core/`, **never marshal API payloads to a `Record`/`Map`/plain-object and then re-serialize**. Field ordering matters for backend validation and snapshot comparisons. Construct payloads as object literals with fields in the intended order and pass directly to Playwright's `request.post({ data })`. Avoid `Object.fromEntries()`, `JSON.parse(JSON.stringify(...))` round-trips, or destructuring into an intermediate `Record<string, unknown>` — these can silently reorder fields.

### 19. Framework Tests Need `tests/docker-compose.yml`, Not `framework/docker-compose.yml`

`make test-framework` fails ~30 tests in `framework/vectorstore` with no services running. Bring the stack up first:

```bash
docker compose -f tests/docker-compose.yml up -d
```

Two compose files define overlapping services on the **same host ports** (9000, 6379, 6334, 5081), so only one can run at a time. Use the `tests/` one:

| | `tests/docker-compose.yml` | `framework/docker-compose.yml` |
|---|---|---|
| Redis | plain 6379, **TLS 6380, cluster 7000, cluster-TLS 7100** | plain 6379 only |
| TLS certs | `redis-certs-init` writes `tests/redis-certs/` | none |
| Weaviate | 1.32.4, pins `CLUSTER_ADVERTISE_ADDR` | 1.25.0, no advertise addr |

The differences are load-bearing, not cosmetic:

- `redis_test.go` dials **6380** and **7100** for the TLS and TLS-cluster client tests, and `readTestCACert` reads `tests/redis-certs/ca.crt`. The `framework/` file provides neither, so 5 tests fail against it.
- Weaviate's memberlist aborts startup with `Failed to get final advertise address: No private IP address found` unless `CLUSTER_ADVERTISE_ADDR` is set ([weaviate#7474](https://github.com/weaviate/weaviate/issues/7474)). The `tests/` file pins a static IP; the `framework/` file does not, so its Weaviate crash-loops and 4 more tests fail.

Note that `qdrant` and `pinecone` report `(unhealthy)` in `docker compose ps` under the `framework/` file because those images have no `wget` for the healthcheck. The services themselves are fine, so ignore that specific signal and probe the port instead.

Only `framework/vectorstore` needs any of this. Every other framework package passes with nothing running.

---

## Adding a New Provider — Full Checklist

1. Create `core/providers/<name>/` with files per the pattern (see "Provider Implementation" above)
2. Add `ModelProvider` constant in `core/schemas/bifrost.go`
3. Add to `StandardProviders` list in `core/schemas/bifrost.go`
4. Register in `core/bifrost.go` — add import + case in provider init switch
5. **UI integration** (all required):
   - `ui/lib/constants/config.ts` — model placeholder + key requirement
   - `ui/lib/constants/icons.tsx` — provider icon (in `ui/public/provider-icons/`)
   - `ui/lib/constants/logs.ts` — provider display name (2 places)
   - `transports/config.schema.json` — config schema (2 locations)
6. **CI/CD**: Add env vars to `.github/workflows/pr-tests.yml` and `release-pipeline.yml` (4 jobs)
7. **Docs**:
   - Create `website/docs/providers/supported-providers/<name>.mdx`
   - Register the page in `website/sidebars.js` under the "Provider 接入" category
8. **Test**: `make test-core PROVIDER=<name>`

---

## Testing

### Bug fixes: red before green

Before writing a fix, add (or extend) a test that reproduces the bug and confirm it fails for the expected reason — a wrong assertion, not a compile error or an unrelated panic. Only then implement the fix, and confirm the same test now passes. For bugs reachable through `make run-provider-harness-test`, add the harness regression case (see `.claude/skills/harness-test-writer/SKILL.md`) alongside Go-level tests: Go tests give a fast, free red/green loop while coding; the harness case is the live end-to-end pin, expected red pre-fix and green post-fix, validated structurally (`augment-provider-harness.mjs` / `filter-collection.mjs`) without needing a live paid run during development.

### Every `core/` change ships with a provider-harness case

Any change under `core/` that a client can observe on the wire must land together with a case in `tests/e2e/api/collections/provider-harness.json` (see `.claude/skills/harness-test-writer/SKILL.md`). This covers new features and refactors, not only bug fixes — the rule in the previous section is the narrower instance of this one.

`core/` is the only layer every transport, integration and provider funnels through, so its behaviour is what the harness exists to pin. A Go unit test proves the function does what you meant; only the harness proves the bytes a real client sends still come back correct through the whole stack. The gap between those two is where regressions live: a fail-soft that fires on one request shape and silently skips a sibling shape passes every unit test it has.

Write the case so it is **red before the change and green after**, and validate it structurally while developing — no live paid run needed:

```bash
node tests/e2e/api/runners/augment-provider-harness.mjs --source tests/e2e/api/collections/provider-harness.json --out tmp/harness-augmented.json
node tests/e2e/api/runners/filter-collection.mjs --source tmp/harness-augmented.json --out tmp/filtered.json --feature "<keyword>"
```

Insert into the collection surgically (a script that splices the new object in, never a whole-file reserialize) — the file is ~50k lines and a reformat buries the actual change.

The narrow exemptions: changes with no wire-visible effect (comments, internal renames, log lines) and behaviour no HTTP request can reach. If a change is exempt, say so explicitly in the PR rather than leaving the omission unexplained.

### Always prefer `make test-core` over raw `go test` for provider-level tests

The `make test-core` target is the canonical harness for provider tests — it wires up env vars from `.env` (provider API keys), invokes the per-provider `{provider}_test.go` entrypoint in `core/providers/<provider>/`, and routes through the shared `core/internal/llmtests/` scenario suite that validates end-to-end behavior (including streaming).

Running bare `go test ./core/providers/<provider>/...` only executes unit tests and skips the llmtests scenarios — so it won't catch regressions in streaming, tool-calling, or provider-specific response shapes.

```bash
make test-core PROVIDER=anthropic TESTCASE=TestChatCompletionStream   # exact test
make test-core PROVIDER=openai PATTERN=Stream                          # substring match
make test-core PROVIDER=bedrock                                        # all scenarios for one provider
make test-core DEBUG=1 PROVIDER=gemini TESTCASE=TestResponsesStream    # attach Delve on :2345
```

`PATTERN` and `TESTCASE` are mutually exclusive. Provider name must match a directory under `core/providers/` (e.g. `anthropic`, `openai`, `bedrock`, `vertex`, `azure`, `gemini`, `cohere`, `mistral`, `groq`, etc.).

### LLM Tests (`core/internal/llmtests/`)

Scenario-based tests that run against **live provider APIs** with dual-API testing (Chat Completions + Responses API):

```go
func RunMyScenarioTest(t *testing.T, client *bifrost.Bifrost, ctx context.Context, cfg ComprehensiveTestConfig) {
    // Use validation presets: BasicChatExpectations(), ToolCallExpectations(), etc.
    // Use retry framework for flaky assertions
}
```

- Register in `tests.go` `testScenarios` slice
- Add `Scenarios.MyScenario` flag to `ComprehensiveTestConfig`
- Run: `make test-core PROVIDER=<name> TESTCASE=<TestName>`

### MCP Tests (`core/internal/mcptests/`)

Mock-based tests with `DynamicLLMMocker` and declarative setup:

```go
manager, mocker, ctx := SetupAgentTest(t, AgentTestConfig{
    InProcessTools:   []string{"echo", "calculator"},
    AutoExecuteTools: []string{"*"},
    MaxDepth:         5,
})
// Queue mock LLM responses, assert tool execution order
```

Categories: `agent_*_test.go`, `tool_*_test.go`, `connection_*_test.go`, `codemode_*_test.go`

Run: `make test-mcp TESTCASE=<TestName>`

### E2E Tests (`tests/e2e/`)

Playwright tests with page objects, data factories, fixtures:

- Page objects extend `BasePage`, use `getByTestId()` as primary selector strategy
- Data factories use `Date.now()` for unique names (prevents collision in parallel runs)
- Track created resources in arrays, clean up in `afterEach`
- Import `test`/`expect` from `../../core/fixtures/base.fixture` (never from `@playwright/test`)
- **Never marshal API payloads to a `Record`/`Map`/plain-object and then re-serialize.** Field ordering matters for snapshot comparisons and some backend validations. Construct payloads as object literals with fields in the intended order and pass directly to Playwright's `request.post({ data })`. Do NOT destructure into an intermediate `Record<string, unknown>` or use `Object.fromEntries()` / `JSON.parse(JSON.stringify(...))` round-trips, as these can reorder fields.

Run: `make run-e2e FLOW=<feature>`

---

## Claude Code Skills

Four skills are available via `/skill-name`:

### `/docs-writer <feature-name>`
Write, update, or review Docusaurus MDX documentation under `website/docs/`. Researches UI code, Go handlers, and config schema. Validates `config.json` examples against `transports/config.schema.json`. Outputs docs with Web UI / API / config.json tabs.

Variants: `/docs-writer update <doc-path>`, `/docs-writer review <doc-path>`

### `/e2e-test <feature-name>`
Create, run, debug, audit, or auto-update Playwright E2E tests.

Variants:
- `/e2e-test fix <spec>` — Debug and fix a failing test
- `/e2e-test sync` — Detect UI changes, update affected tests automatically
- `/e2e-test audit` — Scan specs for incorrect/weak assertions (P0-P6 severity scale)

### `/investigate-issue <issue-id>`
Investigate a GitHub issue from `pin-gou/celer-route`. Fetches issue details, classifies by type/area, searches codebase, traces dependencies, analyzes side effects, suggests tests (LLM/MCP/E2E), and presents an implementation plan with per-change approval gates.

### `/resolve-pr-comments <pr-number>`
Systematically address unresolved PR review comments. Uses GraphQL to get unresolved threads, presents each with FIX/REPLY/SKIP options, collects fixes locally, and only posts replies **after code is pushed** to remote.

---

## Common Workflows

### Modify chat completions across all providers
1. Change types in `core/schemas/chatcompletions.go`
2. Update converter functions in each provider's `chat.go`
3. If streaming affected, update `framework/streaming/` (accumulator, delta copy)
4. Run `make test-core` (all providers)

### Add a new field to API responses
1. Add to schema type in `core/schemas/`
2. Map in provider response converter (`ToBifrost*Response`)
3. Handle in streaming accumulator if applicable
4. Update HTTP handler if field needs special serialization
5. Update `transports/config.schema.json` if configurable

### Add a new plugin
1. Create `plugins/<name>/` with its own `go.mod`
2. Implement `LLMPlugin`, `MCPPlugin`, or `HTTPTransportPlugin` interface
3. Add to `go.work`
4. Register in transport layer or celer-route config
5. Add test targets to `Makefile`

### Modify a UI feature
1. Find workspace page: `ui/app/workspace/<feature>/`
2. Check existing `data-testid` attributes — E2E tests depend on them
3. Add `data-testid` to new interactive elements
4. Run `make run-e2e FLOW=<feature>` to verify
5. If E2E tests break, use `/e2e-test sync` to update them

---

## Key Files Quick Reference

| What | Where |
|------|-------|
| Main Bifrost struct & queuing | `core/bifrost.go` |
| Inference routing & fallbacks | `core/inference.go` |
| Provider interface (30+ methods) | `core/schemas/provider.go` |
| ModelProvider enum & context keys | `core/schemas/bifrost.go` |
| Plugin interfaces & pooled HTTP types | `core/schemas/plugin.go` |
| BifrostContext (mutable context) | `core/schemas/context.go` |
| Chat completion types | `core/schemas/chatcompletions.go` |
| Responses API types | `core/schemas/responses.go` |
| Object pool (prod + debug) | `core/pool/pool_prod.go`, `pool_debug.go` |
| Shared provider utils & SSE parsing | `core/providers/utils/utils.go` |
| Streaming accumulator | `framework/streaming/accumulator.go` |
| HTTP inference handler | `transports/celer-route-http/handlers/inference.go` |
| Governance handler | `transports/celer-route-http/handlers/governance.go` |
| Timeline waterfall (span data source) | `core/upstreamspan.go` — measures per-ATTEMPT upstream HTTP spans, written to `BifrostContextKeyUpstreamSpans`; persisted by `plugins/logging/main.go:finalTimelineEvents` into the `timeline_events` table (columns `provider/model/key_id/status`) |
| Timeline waterfall (frontend) | `ui/app/workspace/logs/timeline/views/timelineGantt.tsx` — merged single view (waterfall block on top, grouped list below) with **bidirectional hover highlight**: hovering a bar/marker highlights its list row and vice versa, cross-linked via a client-side `_tlKey` (array index). durations>0 render as bars, duration 0 as markers |
| Config schema (source of truth) | `transports/config.schema.json` |
| Pool debug profiler | `transports/celer-route-http/handlers/devpprof.go` |
| LLM test infrastructure | `core/internal/llmtests/` |
| MCP test infrastructure | `core/internal/mcptests/` |
| E2E test infrastructure | `tests/e2e/core/` |
| Docs navigation config | `website/sidebars.js` |
| CI/CD workflows | `.github/workflows/` |

---

## Code Style

- **Go**: `gofmt`/`goimports`. No custom linter config.
- **TypeScript/React**: Oxfmt. TanStack Router.
- **JSON tags**: `snake_case` matching provider API conventions.
- **Error strings**: Lowercase, no trailing punctuation (Go convention).
- **Provider types**: Prefixed with provider name in PascalCase (`AnthropicChatRequest`, `GeminiEmbeddingResponse`).
- **Converter functions**: Pure — no side effects, no logging, no HTTP.
- **Pool names**: Descriptive string passed to `pool.New()` (e.g., `"channel-message"`, `"response-stream"`).
- **Context keys**: Use `BifrostContextKey` type. Custom plugins should define their own key types to avoid collisions.
- **Go filenames**: No underscores. The only permitted underscore is the `_test.go` suffix. Examples: `pluginpipeline.go`, `pluginpipeline_test.go` — never `plugin_pipeline.go` or `plugin_pipeline_race_test.go`. Concatenate words (lowercase, no separators) for multi-word filenames.

---

## i18n (Internationalization)

Locale files live in `ui/locales/<lang>/` as flat JSON key-value files. Currently only `zh-CN/` (Simplified Chinese) and `en/` (English) exist.

### Key Conventions

- **LLM token → 词元, 不/not 令牌.** The correct Chinese translation for "token" in the LLM context (model tokens, token count, token usage) is **词元**, not 令牌. 令牌 is reserved for auth/security tokens (OAuth, API keys, session tokens).
- **Auth token → 令牌.** When translating "token" in an authentication context (OAuth token, access token, refresh token), use **令牌**.
- **Context matters when translating.** The same English word "token" maps to different Chinese terms depending on the domain. Always check the surrounding context.

### Files and Domains

| File | LLM token (词元) | Auth token (令牌) |
|------|-----------------|-------------------|
| `logs.json` | `tokens`, `totalTokens`, `totalTokensDesc`, `count_tokens` | — |
| `dashboard.json` | `tokens` (chart label) | — |
| `governance.json` | `tokens`, `maxTokens`, `tpm` | — |
| `mcp.json` | — | `OAuth 令牌` |

### Adding New Locale Entries

- Add new keys to the corresponding feature file under `ui/locales/<lang>/`.
- Always add both `en/` and `zh-CN/` entries.
- Key names follow `snake_case` matching the English locale file.
- Verify with `grep 令牌 ui/locales/zh-CN/` to catch accidental LLM→令牌 mis-translations before committing.

### The Two i18n Gates

`npm run i18n:check` runs both, and both must pass:

1. **`scripts/i18n-key-diff.mjs`** — en and zh-CN key SETS are identical. Catches a key added on one side only.
2. **`scripts/i18n-key-usage.mjs`** — every key the CODE references exists in `en`. The diff gate cannot see this: a key that both locales lack is perfectly "aligned", so `t("providerCooldown.markRateLimit")` with no such key in the namespace rendered the raw key on screen for months.

The usage gate resolves a call's namespace only when it is statically certain — `t("ns:key")`, `t(key, { ns })`, or `t` bound in the same file by `useTranslation("ns")` / `useTranslation(["a", "b"])` (a search path: a key in either namespace resolves). When `t` arrives as a prop or helper parameter, the gate checks the key against every namespace rather than guessing; those calls are counted in the report and listed in `--json`.

Known debt lives in `ui/scripts/i18n-key-usage-baseline.json` (`npm run i18n:usage:baseline` regenerates it). Burn entries down: add the missing key to `en/` + `zh-CN/`, then regenerate. Unreferenced keys are warned about, not failed — `npm run i18n:usage -- --strict` fails on them and is the way to prune dead keys before a release.


# Frontend Code Guidelines & Patterns

This document defines the standards, structure, and best practices for writing frontend code in this project.

---

## Tech Stack

- **React** (with Vite)
- **TypeScript**
- **@tanstack/react-router** (type-safe routing)
- **Tailwind CSS v4**
- **Radix UI** (primitives)
- **Local UI component library** (`ui/components/ui/`) built on Radix primitives

---

## Folder Structure

```text

/ui
├── app                # Routes & pages
├── components        # Shared components
│   └── ui            # Core design system components
├── hooks             # Custom React hooks
├── lib               # Utilities, helpers, shared logic
└── app/enterprise    # Enterprise-specific code (via symlink)

```

### Rules

- All frontend code must live inside `/ui`
- Routes and pages → `ui/app`
- Shared/reusable components → `ui/components`
- Core UI primitives → `ui/components/ui`
- Utilities and libraries → `ui/lib`
- Custom hooks → `ui/hooks`

---

## Libraries & Usage

### Core Libraries

- `react` → UI library
- `typescript` → Type safety
- `tailwindcss` → Styling
- `@tanstack/react-router` → Routing

### UI & Visualization

- `@radix-ui/react-*` → UI primitives
- `ui/components/ui/*` → Project's Radix-based component system
- `recharts` → Charts
- `monaco-editor` → Code editor

### Utilities

- `date-fns` → Date/time formatting
- `nuqs` → Query param state management

### Tooling

- `Oxfmt` → Code formatting
- `vitest` → Testing

---

## Routing Convention

For every new route:

```text

ui/app/<route-name>/
├── layout.tsx   # Route definition using createFileRoute
├── page.tsx     # Page content
└── views/       # Optional: route-specific components

```

### Rules

- Folder name must match route name
- Always use `createFileRoute` in `layout.tsx`
- `page.tsx` should only handle composition (not heavy logic)
- Route-specific components go inside `views/`

---

## Component Guidelines

### Reusability First

- Always check if similar components/functions already exist
- Prefer extending or refactoring existing code over duplication
- Only create new components if reuse is not feasible

---

### Component Placement

- Shared → `ui/components`
- Route-specific → `views/` inside route folder

---

### Entity Selectors — never hand-roll an entity picker

Any UI that lets a user pick an existing entity (virtual key, team, customer, user, business unit, …) **must** go through `ui/components/entitySelectors/`. Do not build a new `Select`/`Combobox` + `useState` + debounce + fetch stack for this — that pattern was already duplicated across surfaces and consolidated here.

**Use an existing selector** — import it and pass one of the three modes:

```tsx
import { VirtualKeySelector } from "@/components/entitySelectors/virtualKeySelector";

<VirtualKeySelector value={id} onChange={setId} fallbackOption={{ value: row.id, label: row.name }} />   // single
<VirtualKeySelector multiple value={ids} onChange={setIds} />                                            // multi (chips inside the control)
<VirtualKeySelector mode="add" onSelect={(o) => appendRow(o)} />                                         // fire-and-forget add
```

Available today: `virtualKeySelector`, `teamSelector`, `customerSelector` (OSS); `userSelector`, `businessUnitSelector` (enterprise — reached via registry, see below).

**Always pass `fallbackOption` / `fallbackOptions`** when editing an existing row. Selectors fetch nothing until the popover opens, so a preselected id renders as a raw UUID otherwise.

**Adding a selector for a new entity** — write a thin wrapper, never a new picker. Copy `customerSelector.tsx` (the simplest one) and change only what genuinely differs: the list query, the by-id label resolver, and the label/description fields. The wrapper must:

1. Call `useEntitySelectorSearch()` for open/search/debounce state, and pass `skip` to the RTK Query hook — nothing is fetched until the picker opens.
2. `useMemo` the `options` array. Multi mode feeds it to react-select as `defaultOptions`, which re-syncs on identity change and will loop if the identity churns.
3. Ship a `LabelResolver` component (`EntityLabelResolverProps`) that fetches one entity by id and calls `onResolved` — this is what keeps selected-but-unfetched ids from rendering as UUIDs.
4. Type its props as `OwnProps & EntitySelectorModeProps` and extend `EntitySelectorCommonProps`, so all three modes and the shared prop surface come for free.
5. Default `limit` to `ENTITY_SELECTOR_PAGE_SIZE`; expose a `filters` prop only if the endpoint supports server-side scoping.
6. Search is **server-side** — never fetch a page and filter it client-side.

Do not edit `entitySelector.tsx` to accommodate one surface. It only carries behaviour identical across every entity; per-entity differences belong in the wrapper, per-surface differences in props (`trigger`, `triggerClassName`, `excludeIds`, `noPortal`, `className`).

**OSS ↔ enterprise placement.** `entitySelector.tsx` and any selector whose API is OSS live in `ui/components/entitySelectors/`. A selector for an enterprise-only API lives in `celer-route-enterprise/enterprise-ui/app/components/entitySelectors/` and OSS must never import it directly — OSS reaches it through a runtime registry (`ui/lib/registries/userPicker.tsx`, `ui/lib/registries/modelLimitScopes.tsx`), with an empty fallback under `ui/app/_fallbacks/enterprise/` so OSS-only builds simply hide the option. Keep single mode prop-compatible with the registry contract (`{ value, onChange, disabled, fallbackOption }`) so the selector can be registered as-is.

---

### JSX & Rendering

- Avoid deeply nested conditional rendering
- Break complex UI into smaller components
- Keep components readable and maintainable

---

### Lists & Keys

- Always use **stable, unique keys**
- Never use array index as key (unless unavoidable)

---

## React Best Practices

- Avoid unnecessary or unstable dependencies in hooks
- Prevent infinite loops in `useEffect`
- Keep dependency arrays accurate and minimal
- Prefer derived state over duplicated state

---

## State Management

### Priority Order

1. Query Params (`nuqs`) → for persistent/shareable state
2. Local State → for UI-only state
3. Redux → only when truly necessary

---

### Query Params (`nuqs`)

- Use for state that should persist across refresh/navigation
- Use proper parsers like `parseAsString` or `parseAsInteger`
- Do NOT mix query param state with local/redux state
- Follow a single consistent pattern across the codebase

---

### Redux

- Use only when global/shared state is required
- Avoid unnecessary slices
- Prefer simpler alternatives when possible

---

### RTK Query (`@reduxjs/toolkit/query`)

- Use for API calls and caching
- Use **granular tags** for cache invalidation
- Avoid invalidating entire datasets unnecessarily
- Implement **optimistic updates** where applicable

---

## Forms

We use:

- `react-hook-form`
- `zod v4` (for schema validation)

### Rules

- Always define a Zod schema
- Include meaningful validation messages
- Prefer **inline field errors** (not toast notifications)
- Use `refine` / `superRefine` for complex validation
- Store schemas in: `ui/lib/types/schemas.ts`

---

## Tables

- Use `@tanstack/react-table` **only for large/complex datasets**
- For simple tables → build custom lightweight components
- Prioritize performance over abstraction

---

## ⚡ Performance Guidelines

- Lazy load heavy or rarely-used libraries
- Avoid unnecessary re-renders
- Split large components into smaller ones
- Keep bundle size minimal

---

## Dependency Rules

- Do NOT add new dependencies unless absolutely necessary
- Always pin exact versions (no `^` or `~`)
- Prefer existing libraries in the codebase

---

## TypeScript Guidelines

- Avoid using `any` unless absolutely unavoidable
- Prefer strict typing and inference
- Define reusable types in shared locations

---

## Code Quality & Formatting

After writing code:

```bash
cd ui && npm run format
````

Then verify build:

```bash
cd ui && npm run build
```

* Code must pass formatting and build checks
* Follow consistent naming and structure conventions

---

## Anti-Patterns to Avoid

* Duplicate components without considering reuse
* Mixing multiple state management approaches unnecessarily
* Overusing Redux
* Using unstable hook dependencies
* Adding heavy libraries for simple use cases
* Poorly structured or deeply nested JSX

---

## Summary

* Prioritize **reusability, performance, and consistency**
* Follow **strict folder structure and routing conventions**
* Use **the right tool for the right problem**
* Keep code **simple, predictable, and maintainable**

---

## Git Commit 规范

### 提交规则

1. **commit message 必须用中文编写**，简洁明了地描述本次变更的内容和原因。
2. 每次提交前，先执行 `git status`、`git diff`、`git log --oneline -10` 确认变更范围。
3. 只提交本次任务相关的文件，禁止提交密钥、敏感信息或无关文件。
4. 如果 commit hook 拒绝提交，修复问题后重新创建新 commit，不要 `--amend` 失败的 commit。
5. 禁止使用 `--force-push`、`--no-verify`、交互式 `-i` 或创建空 commit，除非明确要求。
6. 不要修改 git config。
7. **每次提交代码前，必须先在 `ui/` 目录下执行格式化命令**（oxfmt）：`cd ui && npm run format`，确保前端代码已格式化后再提交。

### 提交信息格式

```
<类型>: <简短描述（中文）>

<可选：详细说明（中文），说明为什么做这个变更>
```

### 类型

- `feat` — 新功能
- `fix` — 修复 bug
- `refactor` — 重构（不改变外部行为）
- `test` — 添加或修改测试
- `docs` — 文档变更
- `style` — 代码格式化、样式变更（非逻辑变更）
- `chore` — 构建、CI、依赖等杂项

### 示例

```
feat: 添加 OpenAI 兼容的流式响应支持

支持 SSE 分块传输，客户端可以实时接收增量回复。
```

```
fix: 修复长文本请求时 token 计数溢出问题

当输入超过 32768 token 时，整数溢出导致返回负数。
```

```
refactor: 提取 HTTP 客户端为共享工具函数

将 openai 和 anthropic 提供商的重复 HTTP 逻辑合并到 providers/utils。
```
