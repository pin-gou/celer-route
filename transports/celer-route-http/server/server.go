// Package server provides the HTTP server for Bifrost.
package server

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fasthttp/router"
	"github.com/google/uuid"
	bifrost "github.com/pin-gou/celer-route/core"
	"github.com/pin-gou/celer-route/core/network"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/modelcatalog"
	"github.com/pin-gou/celer-route/framework/modelcatalog/live"
	dynamicPlugins "github.com/pin-gou/celer-route/framework/plugins"
	"github.com/pin-gou/celer-route/framework/reconciliation"
	"github.com/pin-gou/celer-route/framework/sidekiq"
	"github.com/pin-gou/celer-route/framework/sidekiq/jobs"
	"github.com/pin-gou/celer-route/framework/temptoken"
	"github.com/pin-gou/celer-route/framework/tracing"
	"github.com/pin-gou/celer-route/framework/webhooks"
	"github.com/pin-gou/celer-route/plugins/governance"
	"github.com/pin-gou/celer-route/plugins/governance/complexity"
	"github.com/pin-gou/celer-route/plugins/logging"
	"github.com/pin-gou/celer-route/plugins/otel"
	"github.com/pin-gou/celer-route/plugins/prompts"
	"github.com/pin-gou/celer-route/plugins/providercooldown"
	"github.com/pin-gou/celer-route/plugins/rtk"
	"github.com/pin-gou/celer-route/plugins/semanticcache"
	"github.com/pin-gou/celer-route/plugins/telemetry"
	"github.com/pin-gou/celer-route/transports/celer-route-http/handlers"
	"github.com/pin-gou/celer-route/transports/celer-route-http/integrations"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	bfws "github.com/pin-gou/celer-route/transports/celer-route-http/websocket"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	dto "github.com/prometheus/client_model/go"
	"github.com/valyala/fasthttp"
	"github.com/valyala/fasthttp/fasthttpadaptor"
	"gorm.io/gorm"
)

// Constants
const (
	DefaultHost           = "localhost"
	DefaultPort           = "8080"
	DefaultAppDir         = "" // Empty string means use OS-specific config directory
	DefaultLogLevel       = string(schemas.LogLevelInfo)
	DefaultLogOutputStyle = string(schemas.LoggerOutputTypeJSON)
)

// ServerCallbacks is a interface that defines the callbacks for the server.
type ServerCallbacks interface {
	// Plugins callbacks
	ReloadPlugin(ctx context.Context, name string, path *string, pluginConfig any, placement *schemas.PluginPlacement, order *int) error
	RemovePlugin(ctx context.Context, name string) error
	GetPluginStatus(ctx context.Context) map[string]schemas.PluginStatus
	GetLoadedPluginNames() []string
	NormalizePluginConfig(name string, config map[string]any) (map[string]any, error)
	ExpandPluginConfigForAPI(name string, config map[string]any) (map[string]any, error)
	// Auth related callbacks
	UpdateAuthConfig(ctx context.Context, authConfig *configstore.AuthConfig) error
	ValidateSetupToken(token string) bool
	IsSetupTokenConfigured() bool
	ReloadClientConfigFromConfigStore(ctx context.Context) error
	// Pricing related callbacks
	UpdateSyncConfig(ctx context.Context) error
	ForceReloadPricing(ctx context.Context) error
	UpsertPricingOverride(ctx context.Context, override *tables.TablePricingOverride) error
	DeletePricingOverride(ctx context.Context, id string) error
	// UpsertModelPricingAttributes writes the additional_attributes JSON on
	// pricing rows. Enterprise wraps this so that after the local DB write
	// succeeds it can broadcast a peer reload via the existing pricing
	// EntityTypeModelCatalog/ActionReloadFromDB gossip path.
	UpsertModelPricingAttributes(ctx context.Context, entries []handlers.ModelPricingAttributesEntry) error
	// Proxy related callbacks
	ReloadProxyConfig(ctx context.Context, config *tables.GlobalProxyConfig) error
	// Client config related callbacks
	ReloadHeaderFilterConfig(ctx context.Context, config *tables.GlobalHeaderFilterConfig) error
	UpdateDropExcessRequests(ctx context.Context, value bool)
	// Governance related callbacks
	GetGovernanceData(ctx context.Context) *governance.GovernanceData
	ReloadTeam(ctx context.Context, id string) (*tables.TableTeam, error)
	RemoveTeam(ctx context.Context, id string) error
	ReloadCustomer(ctx context.Context, id string) (*tables.TableCustomer, error)
	RemoveCustomer(ctx context.Context, id string) error
	// Virtual key related callbacks
	ReloadVirtualKey(ctx context.Context, id string) (*tables.TableVirtualKey, error)
	// ResetBudgetUsageInMemory clears usage for the given budgets in the governance
	// store, leaving each reset boundary untouched. owner identifies the entity that
	// owns them so enterprise can address the cluster broadcast that propagates the
	// reset to peers.
	ResetBudgetUsageInMemory(ctx context.Context, owner handlers.BudgetUsageResetOwner, budgetIDs []string) error
	// AdoptCalendarAlignmentInMemory re-anchors an owner's budgets and rate limits
	// onto their calendar boundaries after alignment was switched on, preserving
	// usage. owner identifies the entity so enterprise can address the cluster
	// broadcast, exactly as the usage reset above does.
	AdoptCalendarAlignmentInMemory(ctx context.Context, owner handlers.BudgetUsageResetOwner, budgetIDs []string, rateLimitIDs []string) error
	RemoveVirtualKey(ctx context.Context, id string) error
	// Provider related callbacks
	GetModelsForProvider(provider schemas.ModelProvider) []string
	GetUnfilteredModelsForProvider(provider schemas.ModelProvider) []string
	ReloadModelConfig(ctx context.Context, id string) (*tables.TableModelConfig, error)
	RemoveModelConfig(ctx context.Context, id string) error
	// ReloadTeamMemberQuota refreshes a team-scoped member quota in the
	// governance in-memory store (D5). See handlers.GovernanceManager.
	ReloadTeamMemberQuota(ctx context.Context, teamID, userID string) error
	ReloadProvider(ctx context.Context, provider schemas.ModelProvider) (*tables.TableProvider, error)
	RemoveProvider(ctx context.Context, provider schemas.ModelProvider) error
	OnKeyAdded(ctx context.Context, provider schemas.ModelProvider, key schemas.Key) error
	OnKeyUpdated(ctx context.Context, provider schemas.ModelProvider, key schemas.Key) error
	OnKeyDeleted(ctx context.Context, provider schemas.ModelProvider, keyID string) error
	RefreshLiveModelsForKey(ctx context.Context, provider schemas.ModelProvider, keyID string) error
	RefreshLiveModelsForAllKeys(ctx context.Context, provider schemas.ModelProvider) error
	// DeleteModelPricing removes the pricing rows keyed by (model, provider)
	// and reloads the pricing cache. Only custom (manually added) models may
	// be deleted — the handler enforces that.
	DeleteModelPricing(ctx context.Context, model string, provider schemas.ModelProvider) (int64, error)
	// RenameModelPricing renames the pricing rows keyed by (model, provider)
	// and reloads the pricing cache. Only custom (manually added) models may
	// be renamed — the handler enforces that.
	RenameModelPricing(ctx context.Context, model string, provider schemas.ModelProvider, newModel string) (int64, error)
	ReloadRoutingRule(ctx context.Context, id string) error
	RemoveRoutingRule(ctx context.Context, id string) error
	// Webhook related callbacks
	ReloadWebhookEndpoint(ctx context.Context, id string) error
	RemoveWebhookEndpoint(ctx context.Context, id string) error
	// MCP related callbacks
	AddMCPClient(ctx context.Context, clientConfig *schemas.MCPClientConfig) error
	RemoveMCPClient(ctx context.Context, id string) error
	UpdateMCPClient(ctx context.Context, id string, updatedConfig *schemas.MCPClientConfig) error
	// UpdateMCPClientCredentials reconnects an existing MCP client using updated headers
	UpdateMCPClientCredentials(ctx context.Context, id string, newConfig *schemas.MCPClientConfig) error
	UpdateMCPToolManagerConfig(ctx context.Context, maxAgentDepth int, toolExecutionTimeoutInSeconds int, codeModeBindingLevel string, disableAutoToolInject bool) error
	// VerifyPerUserOAuthConnection verifies an MCP server using a temporary token and discovers tools.
	VerifyPerUserOAuthConnection(ctx context.Context, config *schemas.MCPClientConfig, accessToken string) (map[string]schemas.ChatTool, map[string]string, error)
	// VerifyHeadersConnection verifies an MCP server using user-supplied header values and discovers tools.
	VerifyHeadersConnection(ctx context.Context, config *schemas.MCPClientConfig, userHeaders map[string]string) (map[string]schemas.ChatTool, map[string]string, error)
	// SetClientTools updates the tool map for an existing client.
	SetClientTools(clientID string, tools map[string]schemas.ChatTool, toolNameMapping map[string]string)
	// RequiresPerCallConnection reports whether config resolves to a
	// per-call connection (true) or a persistent shared one (false), taking
	// auth type, connection type, and needs_session_stickiness into account
	// together.
	RequiresPerCallConnection(config *schemas.MCPClientConfig) bool
	ReconnectMCPClient(ctx context.Context, id string) error
	// CloseAndMarkNeedsReauth closes a shared client's live upstream
	// connection and flips it to needs_reauth, without attempting a new
	// dial. Used after OAuth credential rotation.
	CloseAndMarkNeedsReauth(ctx context.Context, id string) error
	DisableMCPClient(ctx context.Context, id string) error
	EnableMCPClient(ctx context.Context, id string) error
	// EvictOauthTokenCacheByID drops the cached per-user MCP OAuth access
	// token backed by the given token row ID after a database write that
	// bypassed the OAuth provider's own write paths.
	EvictOauthTokenCacheByID(ctx context.Context, tokenID string)
	// EvictOauthTokenCacheByMCPClient drops every cached per-user MCP OAuth
	// access token bound to the given MCP client after a client-level
	// mutation that invalidates its token rows as a set (credential
	// rotation, access reconciliation, client deletion).
	EvictOauthTokenCacheByMCPClient(ctx context.Context, mcpClientID string)
	// EvictMCPHeaderCredentialCacheByID drops the cached per-user MCP header
	// credential backed by the given credential row ID after a database
	// write that bypassed the headers provider's own write paths.
	EvictMCPHeaderCredentialCacheByID(ctx context.Context, credentialID string)
	// EvictMCPHeaderCredentialCacheByMCPClient drops every cached per-user
	// MCP header credential bound to the given MCP client after a
	// client-level mutation that invalidates its credential rows as a set
	// (needs_update schema flip, access reconciliation, client deletion).
	EvictMCPHeaderCredentialCacheByMCPClient(ctx context.Context, mcpClientID string)
}

// GovernanceRouteOverridesProvider lets downstream editions replace selected OSS governance route families.
type GovernanceRouteOverridesProvider interface {
	GetGovernanceRouteOverrides(ctx context.Context) handlers.GovernanceRouteOverrides
}

// LogRedactionMappingResolverProvider is implemented by servers that can attach reveal data to log-detail responses.
type LogRedactionMappingResolverProvider interface {
	// GetLogRedactionMappingResolver returns the resolver used by the logging handler.
	GetLogRedactionMappingResolver() handlers.LogRedactionMappingResolver
}

// MCPLogRedactionMappingResolverProvider is implemented by servers that can attach reveal data to MCP log-detail responses.
type MCPLogRedactionMappingResolverProvider interface {
	// GetMCPLogRedactionMappingResolver returns the resolver used by the logging handler.
	GetMCPLogRedactionMappingResolver() handlers.MCPLogRedactionMappingResolver
}

// BifrostHTTPServer represents a HTTP server instance.
type BifrostHTTPServer struct {
	Ctx    *schemas.BifrostContext
	cancel context.CancelFunc

	Version   string
	UIContent embed.FS

	Port   string
	Host   string
	AppDir string

	LogLevel                  string
	LogOutputStyle            string
	LogsCleaner               *logstore.LogsCleaner
	AsyncJobCleaner           *logstore.AsyncJobCleaner
	DashboardBucketAggregator *logstore.DashboardAggregator

	Client *bifrost.Bifrost
	Config *lib.Config

	// KeyPoolFilter is an optional hook applied at the bifrost core layer to
	// veto keys from the available pool before weighted-random selection. It
	// is consumed both at the initial bifrost.Init call inside Bootstrap and
	// at every subsequent ReloadConfig. Set this before calling Bootstrap
	// (e.g. from main.go) to make an in-process filter participate in key
	// selection. Nil = all keys eligible (the default).
	KeyPoolFilter schemas.KeyPoolFilter

	// PerKeyFailureMarker is the symmetric cross-request key-state hook:
	// bifrost's retry loop invokes it on every transient per-key failure
	// (the same point it pushes the key into usedKeyIDs), so a plugin like
	// provider-cooldown can mark the failed key in cooldown even when a
	// later retry succeeded — PostLLMHook alone would miss the intermediate
	// 429. Wired at the same boundaries as KeyPoolFilter (Bootstrap +
	// ReloadConfig + SyncLoadedPlugin). Nil = no per-key failure accounting.
	PerKeyFailureMarker schemas.PerKeyFailureMarker

	Server *fasthttp.Server
	Router *router.Router

	// ShellRewriter lets a build rewrite the pre-hydration HTML shell before it
	// is served — the enterprise build uses it to swap in a custom logo.
	// nil on OSS, where the embedded document is served exactly as bundled. It
	// must be assigned before RegisterUIRoutes, which builds the UI handler
	// from it.
	ShellRewriter handlers.ShellRewriter

	WebSocketHandler   *handlers.WebSocketHandler
	MCPServerHandler   *handlers.MCPServerHandler
	devPprofHandler    *handlers.DevPprofHandler
	IntegrationHandler *handlers.IntegrationHandler

	AuthMiddleware       *handlers.AuthMiddleware
	MemberAuthMiddleware *handlers.MemberAuthMiddleware
	CORSMiddleware       *handlers.CorsMiddleware
	TracingMiddleware    *handlers.TracingMiddleware
	WSTicketStore        *handlers.WSTicketStore
	TempTokens           *temptoken.Service
	TempTokenSweepWorker *temptoken.SweepWorker
	OAuth2SweepWorker    *oauth2SweepWorker
	// OAuth2IdentityResolver scopes a user-mode /mcp request to the user's own
	// tools. Optional; wired at server init when user-mode identity resolution
	// is available, otherwise left nil (user-mode requests fall back to the
	// global server).
	OAuth2IdentityResolver handlers.OAuth2IdentityResolver
	// ExternalQuotaBudgetResolver supplies budgets/usage for VKs whose
	// authoritative usage is tracked outside their own budget rows (enterprise
	// access-profile-managed VKs). Optional; wired at server init when available,
	// otherwise left nil so the quota endpoint reads the VK's own budget rows.
	ExternalQuotaBudgetResolver handlers.ExternalQuotaBudgetResolver

	SidekiqRunner         *sidekiq.Runner
	SidekiqDispatcherStop func()
	// alertMetricJobOnce guards the one-time registration + periodic ticker
	// for the background spend_rate / error_rate alert metric job.
	alertMetricJobOnce sync.Once
	// externalNotificationJobOnce guards the one-time registration + periodic
	// ticker for the opt-in external notification delivery drain job.
	externalNotificationJobOnce sync.Once
	// invitationExpiryJobOnce guards the one-time registration + periodic
	// ticker for the daily team-invitation expiry reminder job.
	invitationExpiryJobOnce sync.Once
	// reconciliationScheduleJobOnce guards the one-time registration + periodic
	// ticker for the opt-in reconciliation schedule job (default disabled).
	reconciliationScheduleJobOnce sync.Once
	// auditRetentionJobOnce guards the one-time registration + periodic ticker
	// for the opt-in audit/notification retention cleanup job (default off).
	auditRetentionJobOnce sync.Once

	// Background live model catalog refresher. Guarded because the framework
	// config handler can restart it from a request goroutine while the boot
	// path or shutdown is touching it.
	liveModelRefresherMu   sync.Mutex
	liveModelRefresherStop func()

	// refreshInFlight coordinates on-demand model refreshes. Distinct keys for
	// the same provider may refresh concurrently, while an all-keys refresh is
	// exclusive with every key refresh for that provider.
	refreshInFlightMu sync.Mutex
	refreshInFlight   map[schemas.ModelProvider]*providerRefreshState

	WebhookDispatcher *webhooks.Dispatcher

	// rtkPluginMu guards rtkPlugin so the admin API can resolve the live
	// RTK instance after a reload without racing the loader goroutine.
	rtkPluginMu sync.RWMutex
	rtkPlugin   *rtk.Plugin

	wsPool *bfws.Pool
}

var logger schemas.Logger

// SetLogger sets the logger for the server.
func SetLogger(l schemas.Logger) {
	logger = l
}

// recoverServerGoroutinePanic is deferred at the top of background goroutines
// that must not crash the process on a panic. It recovers, logs the label and
// a stack trace, and never re-panics; cleanup defers registered before it still
// run. When the package logger is unset (some tests), it falls back to stderr.
func recoverServerGoroutinePanic(label string) {
	if r := recover(); r != nil {
		l := logger
		if l == nil {
			fmt.Fprintf(os.Stderr, "server goroutine panic in %s: %v\n%s\n", label, r, debug.Stack())
			return
		}
		l.Error("server goroutine panic in %s: %v\n%s", label, r, debug.Stack())
	}
}

// NewBifrostHTTPServer creates a new instance of BifrostHTTPServer.
func NewBifrostHTTPServer(version string, uiContent embed.FS) *BifrostHTTPServer {
	return &BifrostHTTPServer{
		Version:        version,
		UIContent:      uiContent,
		Port:           DefaultPort,
		Host:           DefaultHost,
		AppDir:         DefaultAppDir,
		LogLevel:       DefaultLogLevel,
		LogOutputStyle: DefaultLogOutputStyle,
	}
}

type GovernanceInMemoryStore struct {
	Config *lib.Config
}

func (s *GovernanceInMemoryStore) GetConfiguredProviders() map[schemas.ModelProvider]configstore.ProviderConfig {
	// Use read lock for thread-safe access - no need to copy on hot path
	s.Config.Mu.RLock()
	defer s.Config.Mu.RUnlock()
	return s.Config.Providers
}

func (s *GovernanceInMemoryStore) GetMCPClientsAllowingAllVirtualKeys() map[string]string {
	return s.Config.GetAllowOnAllVirtualKeysClients()
}

// AddMCPClient adds a new MCP client to the in-memory store
func (s *BifrostHTTPServer) AddMCPClient(ctx context.Context, clientConfig *schemas.MCPClientConfig) error {
	if err := s.Config.AddMCPClient(ctx, clientConfig); err != nil {
		return err
	}
	if err := s.MCPServerHandler.SyncAllMCPServers(ctx); err != nil {
		logger.Warn("failed to sync MCP servers after adding client: %v", err)
	}
	return nil
}

// ReconnectMCPClient reconnects an MCP client to the in-memory store
func (s *BifrostHTTPServer) ReconnectMCPClient(ctx context.Context, id string) error {
	// Check if client is registered in Bifrost (can be not registered if client initialization failed)
	if clients, err := s.Client.GetMCPClients(); err == nil && len(clients) > 0 {
		for _, client := range clients {
			if client.Config.ID == id {
				if err := s.Client.ReconnectMCPClient(id); err != nil {
					return err
				}
				return nil
			}
		}
	}
	// Config exists in store, but not in Bifrost (can happen if client initialization failed)
	clientConfig, err := s.Config.GetMCPClient(id)
	if err != nil {
		return err
	}
	if err := s.Client.AddMCPClient(ctx, clientConfig); err != nil {
		return err
	}
	if err := s.MCPServerHandler.SyncAllMCPServers(ctx); err != nil {
		logger.Warn("failed to sync MCP servers after adding client: %v", err)
	}
	return nil
}

// UpdateMCPClient updates an MCP client in the in-memory store
func (s *BifrostHTTPServer) UpdateMCPClient(ctx context.Context, id string, updatedConfig *schemas.MCPClientConfig) error {
	if err := s.Config.UpdateMCPClient(ctx, id, updatedConfig); err != nil {
		return err
	}
	if err := s.MCPServerHandler.SyncAllMCPServers(ctx); err != nil {
		logger.Warn("failed to sync MCP servers after editing client: %v", err)
	}
	return nil
}

// PersistMCPClientTools writes a freshly (re)discovered tool set to the DB
// via ConfigStore's targeted column update. core/mcp has no DB access of its
// own; this is registered as the MCP manager's tools-change callback so
// every discovery path — connect/reconnect, per-call discovery, and the
// periodic checker's own refresh — persists uniformly. Best-effort: a
// failure here is logged, not propagated, since this runs from a callback
// with no caller to return an error to — the next discovery event (or the
// periodic checker's own retry) tries again.
func (s *BifrostHTTPServer) PersistMCPClientTools(ctx context.Context, clientID string, tools map[string]schemas.ChatTool, toolNameMapping map[string]string) {
	if s.Config == nil || s.Config.ConfigStore == nil {
		return
	}
	if err := s.Config.ConfigStore.UpdateMCPClientTools(ctx, clientID, tools, toolNameMapping); err != nil {
		logger.Error(fmt.Sprintf("Failed to persist discovered tools for MCP client %s: %v", clientID, err))
	}
}

// SyncMCPServersAfterToolsChange re-syncs Bifrost's own hosted MCP server(s)
// so a freshly (re)discovered tool list is immediately visible via /mcp.
// SetClientTools (below) already does this for handler-driven updates
// (verify-headers, complete-oauth, admin-repair) — this is the same resync,
// reachable from the tools-change callback so periodic-checker refreshes and
// sticky reconnects get it too, not just one-time admin actions. Best-effort,
// same reasoning as PersistMCPClientTools.
func (s *BifrostHTTPServer) SyncMCPServersAfterToolsChange(ctx context.Context, clientID string) {
	if s.MCPServerHandler == nil {
		return
	}
	if err := s.MCPServerHandler.SyncAllMCPServers(ctx); err != nil {
		logger.Warn(fmt.Sprintf("Failed to sync MCP servers after tools change for client %s: %v", clientID, err))
	}
}

func (s *BifrostHTTPServer) UpdateMCPClientCredentials(ctx context.Context, id string, newConfig *schemas.MCPClientConfig) error {
	if err := s.Config.UpdateMCPClientCredentials(ctx, id, newConfig); err != nil {
		return err
	}
	if err := s.MCPServerHandler.SyncAllMCPServers(ctx); err != nil {
		logger.Warn("failed to sync MCP servers after updating client connection: %v", err)
	}
	return nil
}

// RemoveMCPClient removes an MCP client from the in-memory store
func (s *BifrostHTTPServer) RemoveMCPClient(ctx context.Context, id string) error {
	if err := s.Config.RemoveMCPClient(ctx, id); err != nil {
		return err
	}
	if err := s.MCPServerHandler.SyncAllMCPServers(ctx); err != nil {
		logger.Warn("failed to sync MCP servers after removing client: %v", err)
	}
	s.Config.OAuthProvider.EvictUserTokensByMCPClient(id)
	s.Config.MCPHeadersProvider.EvictCredentialsByMCPClient(id)
	return nil
}

// CloseAndMarkNeedsReauth closes a shared MCP client's live upstream
// connection and flips it to needs_reauth, without attempting a new dial.
// Used after OAuth credential rotation.
func (s *BifrostHTTPServer) CloseAndMarkNeedsReauth(_ context.Context, id string) error {
	return s.Client.CloseAndMarkNeedsReauth(id)
}

// DisableMCPClient shuts down an MCP client's connection and workers without removing it.
func (s *BifrostHTTPServer) DisableMCPClient(ctx context.Context, id string) error {
	if err := s.Config.DisableMCPClient(ctx, id); err != nil {
		return err
	}
	if err := s.MCPServerHandler.SyncAllMCPServers(ctx); err != nil {
		logger.Warn("failed to sync MCP servers after disabling client: %v", err)
	}
	return nil
}

// EnableMCPClient reconnects a disabled MCP client and restarts its health monitor and tool syncer.
func (s *BifrostHTTPServer) EnableMCPClient(ctx context.Context, id string) error {
	if err := s.Config.EnableMCPClient(ctx, id); err != nil {
		return err
	}
	if err := s.MCPServerHandler.SyncAllMCPServers(ctx); err != nil {
		logger.Warn("failed to sync MCP servers after enabling client: %v", err)
	}
	return nil
}

// VerifyHeadersConnection delegates to the Bifrost client to verify an MCP
// server with caller-supplied header values and discover its tools.
func (s *BifrostHTTPServer) VerifyHeadersConnection(ctx context.Context, config *schemas.MCPClientConfig, userHeaders map[string]string) (map[string]schemas.ChatTool, map[string]string, error) {
	return s.Client.VerifyHeadersConnection(ctx, config, userHeaders)
}

// VerifyPerUserOAuthConnection delegates to the Bifrost client to verify an MCP
// server using a temporary access token and discover available tools.
func (s *BifrostHTTPServer) VerifyPerUserOAuthConnection(ctx context.Context, config *schemas.MCPClientConfig, accessToken string) (map[string]schemas.ChatTool, map[string]string, error) {
	return s.Client.VerifyPerUserOAuthConnection(ctx, config, accessToken)
}

// SetClientTools delegates to the Bifrost client to update tool map for an existing MCP client,
// then re-syncs the MCP server so the new tools are immediately visible via /mcp.
func (s *BifrostHTTPServer) SetClientTools(clientID string, tools map[string]schemas.ChatTool, toolNameMapping map[string]string) {
	s.Client.SetClientTools(clientID, tools, toolNameMapping)
	if err := s.MCPServerHandler.SyncAllMCPServers(context.Background()); err != nil {
		logger.Warn("failed to sync MCP servers after setting client tools: %v", err)
	}
}

// RequiresPerCallConnection delegates to the Bifrost client to report
// whether config resolves to a per-call connection or a persistent shared
// one, taking auth type, connection type, and needs_session_stickiness into
// account together.
func (s *BifrostHTTPServer) RequiresPerCallConnection(config *schemas.MCPClientConfig) bool {
	return s.Client.MCPClientRequiresPerCallConnection(config)
}

// ExecuteChatMCPTool executes an MCP tool call and returns the result as a chat message.
func (s *BifrostHTTPServer) ExecuteChatMCPTool(ctx context.Context, toolCall *schemas.ChatAssistantMessageToolCall) (*schemas.ChatMessage, *schemas.BifrostError) {
	bifrostCtx := schemas.NewBifrostContext(ctx, schemas.NoDeadline)
	return s.Client.ExecuteChatMCPTool(bifrostCtx, toolCall)
}

// ExecuteResponsesMCPTool executes an MCP tool call and returns the result as a responses message.
func (s *BifrostHTTPServer) ExecuteResponsesMCPTool(ctx context.Context, toolCall *schemas.ResponsesToolMessage) (*schemas.ResponsesMessage, *schemas.BifrostError) {
	bifrostCtx := schemas.NewBifrostContext(ctx, schemas.NoDeadline)
	return s.Client.ExecuteResponsesMCPTool(bifrostCtx, toolCall)
}

func (s *BifrostHTTPServer) GetAvailableMCPTools(ctx context.Context) []schemas.ChatTool {
	bifrostCtx := schemas.NewBifrostContext(ctx, schemas.NoDeadline)
	return s.Client.GetAvailableMCPTools(bifrostCtx)
}

// markPluginDisabled marks a plugin as disabled in the plugin status.
// When the plugin was never registered during this boot (e.g. a built-in that is
// only loaded once configured — rtk, otel, semantic-cache, maxim), it registers a
// disabled status entry so the plugin still appears in the plugins list as
// "installed but disabled" instead of silently vanishing.
func (s *BifrostHTTPServer) markPluginDisabled(name string) error {
	if err := s.Config.UpdatePluginStatus(name, schemas.PluginStatusDisabled); err == nil {
		return nil
	}
	s.Config.UpdatePluginOverallStatus(name, name, schemas.PluginStatusDisabled,
		[]string{fmt.Sprintf("%s plugin is disabled", name)}, []schemas.PluginType{})
	return nil
}

// getGovernancePluginName returns the governance plugin name from context or default
func (s *BifrostHTTPServer) getGovernancePluginName() string {
	if name, ok := s.Ctx.Value(schemas.BifrostContextKeyGovernancePluginName).(string); ok && name != "" {
		return name
	}
	return governance.PluginName
}

// getPromptsPluginName returns the prompts plugin name from context or default
func (s *BifrostHTTPServer) getPromptsPluginName() string {
	if name, ok := s.Ctx.Value(schemas.BifrostContextKeyPromptsPluginName).(string); ok && name != "" {
		return name
	}
	return prompts.PluginName
}

// getGovernancePlugin safely retrieves the governance plugin with proper locking.
// It acquires a read lock, finds the plugin, releases the lock, performs type assertion,
// and returns the BaseGovernancePlugin implementation or an error.
func (s *BifrostHTTPServer) getGovernancePlugin() (governance.BaseGovernancePlugin, error) {
	// Use type-safe finder from Config
	return lib.FindPluginAs[governance.BaseGovernancePlugin](s.Config, s.getGovernancePluginName())
}

// ReloadVirtualKey reloads a virtual key from the in-memory store
func (s *BifrostHTTPServer) ReloadVirtualKey(ctx context.Context, id string) (*tables.TableVirtualKey, error) {
	// Load relationships for response
	preloadedVk, err := s.Config.ConfigStore.RetryOnNotFound(ctx, func(ctx context.Context) (any, error) {
		preloadedVk, err := s.Config.ConfigStore.GetVirtualKey(ctx, id)
		if err != nil {
			return nil, err
		}
		return preloadedVk, nil
	}, lib.DBLookupMaxRetries, 2*lib.DBLookupDelay)
	if err != nil {
		logger.Error("failed to load virtual key: %v", err)
		return nil, err
	}
	if preloadedVk == nil {
		logger.Error("virtual key not found")
		return nil, fmt.Errorf("virtual key not found")
	}
	// Type assertion (should never happen)
	virtualKey, ok := preloadedVk.(*tables.TableVirtualKey)
	if !ok {
		logger.Error("virtual key type assertion failed")
		return nil, fmt.Errorf("virtual key type assertion failed")
	}
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return nil, err
	}
	// Fetch VK-scoped model configs up front, alongside the VK load, so that a DB
	// failure here aborts before we mutate any in-memory state. Reloading these
	// reflects governance changes made via the VK sheet (syncVKGovernanceToModelConfigs)
	// in memory immediately — both on the node that handled the update and on peers
	// that receive this reload via the cluster gossip broadcast.
	mcs, err := s.Config.ConfigStore.GetModelConfigsByScopeAndScopeIDs(
		ctx, tables.ModelConfigScopeVirtualKey, []string{id},
	)
	if err != nil {
		return virtualKey, fmt.Errorf("failed to reload VK-scoped model configs for VK %s: %w", id, err)
	}
	store := governancePlugin.GetGovernanceStore()
	if existingVK, found := store.GetVirtualKeyByID(ctx, virtualKey.ID); found && existingVK != nil && existingVK.Value.IsSet() && existingVK.Value.GetValue() != virtualKey.Value.GetValue() {
		s.MCPServerHandler.DeleteVKMCPServer(existingVK.Value.GetValue())
	}
	store.UpdateVirtualKeyInMemory(ctx, virtualKey, nil, nil, nil)
	// Snapshot in-memory VK-scoped config IDs before the upserts so we can evict
	// the ones that no longer exist in the DB (e.g. a standalone VK adopted into
	// an access profile has its VK-scoped governance model configs deleted).
	// Without this their stale budgets keep enforcing.
	staleIDs := make(map[string]bool)
	for _, mcID := range store.ScopedModelConfigIDs(tables.ModelConfigScopeVirtualKey, id) {
		staleIDs[mcID] = true
	}
	for i := range mcs {
		delete(staleIDs, mcs[i].ID)
		store.UpdateModelConfigInMemory(ctx, &mcs[i])
	}
	for mcID := range staleIDs {
		store.DeleteModelConfigInMemory(ctx, mcID)
	}
	s.MCPServerHandler.SyncVKMCPServer(virtualKey)
	s.Config.OAuthProvider.EvictUserTokensByVirtualKey(id)
	s.Config.MCPHeadersProvider.EvictCredentialsByVirtualKey(id)
	return virtualKey, nil
}

// ResetBudgetUsageInMemory clears usage for the given budgets in the governance
// store that enforces spend, leaving each reset boundary untouched.
//
// The database write happens inside the update transaction through
// UpdateBudgetUsage, but the in-memory store is what enforcement actually reads,
// and ReloadVirtualKey deliberately carries the cached usage forward on a config
// reload. Without this step the reset would be visible in the database and
// nowhere else, and the next dump tick would write the cached value back over it.
//
// Missing budgets are not an error: a budget can legitimately have been deleted
// in the same request that asked for the reset.
func (s *BifrostHTTPServer) ResetBudgetUsageInMemory(ctx context.Context, owner handlers.BudgetUsageResetOwner, budgetIDs []string) error {
	if len(budgetIDs) == 0 {
		return nil
	}
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return err
	}
	store := governancePlugin.GetGovernanceStore()
	for _, budgetID := range budgetIDs {
		if _, ok := store.ResetBudgetUsageInMemory(ctx, budgetID); !ok {
			logger.Debug("budget %s not present in the governance store; skipping usage reset", budgetID)
		}
	}
	return nil
}

// AdoptCalendarAlignmentInMemory re-anchors an owner's budgets and rate limits
// onto their calendar boundaries after alignment was switched on.
//
// Only meaningful on the false-to-true transition. The in-memory store is what
// the reset sweep reads, and a window that opened before the current boundary
// reads as already due the moment the flag flips, so without this the operator
// loses the usage they were still accumulating. Adoption moves the boundary
// forward instead, which every persistence path allows, and the next dump tick
// carries the new boundary to the database the same way an ordinary reset does.
//
// Missing entries are not an error: a budget or rate limit can legitimately have
// been deleted in the same request that turned alignment on.
func (s *BifrostHTTPServer) AdoptCalendarAlignmentInMemory(ctx context.Context, owner handlers.BudgetUsageResetOwner, budgetIDs []string, rateLimitIDs []string) error {
	if len(budgetIDs) == 0 && len(rateLimitIDs) == 0 {
		return nil
	}
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return err
	}
	store := governancePlugin.GetGovernanceStore()
	now := time.Now()
	for _, budgetID := range budgetIDs {
		if !store.AdoptCalendarAlignmentInMemory(ctx, budgetID, now) {
			logger.Debug("budget %s needed no calendar adoption (absent, unalignable, or already current)", budgetID)
		}
	}
	for _, rateLimitID := range rateLimitIDs {
		if !store.AdoptRateLimitCalendarAlignmentInMemory(ctx, rateLimitID, now) {
			logger.Debug("rate limit %s needed no calendar adoption (absent, unalignable, or already current)", rateLimitID)
		}
	}
	return nil
}

// RemoveVirtualKey removes a virtual key from the in-memory store
func (s *BifrostHTTPServer) RemoveVirtualKey(ctx context.Context, id string) error {
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return err
	}
	preloadedVk, err := s.Config.ConfigStore.GetVirtualKey(ctx, id)
	if err != nil {
		if !errors.Is(err, configstore.ErrNotFound) {
			return err
		}
	}
	if preloadedVk == nil {
		// This could be broadcast message from other server, so we will just clean up in-memory store
		governancePlugin.GetGovernanceStore().DeleteVirtualKeyInMemory(ctx, id)
		s.Config.OAuthProvider.EvictUserTokensByVirtualKey(id)
		s.Config.MCPHeadersProvider.EvictCredentialsByVirtualKey(id)
		return nil
	}
	governancePlugin.GetGovernanceStore().DeleteVirtualKeyInMemory(ctx, id)
	s.MCPServerHandler.DeleteVKMCPServer(preloadedVk.Value.GetValue())
	s.Config.OAuthProvider.EvictUserTokensByVirtualKey(id)
	s.Config.MCPHeadersProvider.EvictCredentialsByVirtualKey(id)
	return nil
}

// ReloadTeam reloads a team from the in-memory store
func (s *BifrostHTTPServer) ReloadTeam(ctx context.Context, id string) (*tables.TableTeam, error) {
	// Load relationships for response
	preloadedTeam, err := s.Config.ConfigStore.GetTeam(ctx, id)
	if err != nil {
		logger.Error("failed to load relationships for created team: %v", err)
		return nil, err
	}
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return nil, err
	}
	// Add to in-memory store
	governancePlugin.GetGovernanceStore().UpdateTeamInMemory(ctx, preloadedTeam, nil)
	return preloadedTeam, nil
}

// RemoveTeam removes a team from the in-memory store
func (s *BifrostHTTPServer) RemoveTeam(ctx context.Context, id string) error {
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return err
	}
	preloadedTeam, err := s.Config.ConfigStore.GetTeam(ctx, id)
	if err != nil {
		if !errors.Is(err, configstore.ErrNotFound) {
			return err
		}
	}
	if preloadedTeam == nil {
		// At-least deleting from in-memory store to avoid conflicts
		governancePlugin.GetGovernanceStore().DeleteTeamInMemory(ctx, id)
		return nil
	}
	governancePlugin.GetGovernanceStore().DeleteTeamInMemory(ctx, id)
	return nil
}

// ReloadCustomer reloads a customer from the in-memory store
func (s *BifrostHTTPServer) ReloadCustomer(ctx context.Context, id string) (*tables.TableCustomer, error) {
	preloadedCustomer, err := s.Config.ConfigStore.GetCustomer(ctx, id)
	if err != nil {
		return nil, err
	}
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return nil, err
	}
	// Add to in-memory store
	governancePlugin.GetGovernanceStore().UpdateCustomerInMemory(ctx, preloadedCustomer, nil)
	return preloadedCustomer, nil
}

// RemoveCustomer removes a customer from the in-memory store
func (s *BifrostHTTPServer) RemoveCustomer(ctx context.Context, id string) error {
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return err
	}
	preloadedCustomer, err := s.Config.ConfigStore.GetCustomer(ctx, id)
	if err != nil {
		if !errors.Is(err, configstore.ErrNotFound) {
			return err
		}
	}
	if preloadedCustomer == nil {
		// At-least deleting from in-memory store to avoid conflicts
		governancePlugin.GetGovernanceStore().DeleteCustomerInMemory(ctx, id)
		return nil
	}
	governancePlugin.GetGovernanceStore().DeleteCustomerInMemory(ctx, id)
	return nil
}

// ReloadModelConfig reloads a model config from the database into in-memory store
// If usage was modified (e.g., reset due to config change), syncs it back to DB
func (s *BifrostHTTPServer) ReloadModelConfig(ctx context.Context, id string) (*tables.TableModelConfig, error) {
	preloadedMC, err := s.Config.ConfigStore.GetModelConfigByID(ctx, id)
	if err != nil {
		logger.Error("failed to load model config: %v", err)
		return nil, err
	}
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return nil, err
	}
	// Update in memory and get back the potentially modified model config
	updatedMC := governancePlugin.GetGovernanceStore().UpdateModelConfigInMemory(ctx, preloadedMC)
	if updatedMC == nil {
		return preloadedMC, nil
	}

	// Sync updated budget usage values back to database if they changed (per budget ID,
	// since a model config may own multiple budgets).
	preloadedUsage := make(map[string]float64, len(preloadedMC.Budgets))
	for i := range preloadedMC.Budgets {
		preloadedUsage[preloadedMC.Budgets[i].ID] = preloadedMC.Budgets[i].CurrentUsage
	}
	for i := range updatedMC.Budgets {
		b := &updatedMC.Budgets[i]
		if old, ok := preloadedUsage[b.ID]; ok && old != b.CurrentUsage {
			if err := s.Config.ConfigStore.UpdateBudgetUsage(ctx, b.ID, b.CurrentUsage); err != nil {
				logger.Error("failed to sync budget usage to database: %v", err)
			}
		}
	}
	if updatedMC.RateLimit != nil && preloadedMC.RateLimit != nil {
		tokenUsageChanged := updatedMC.RateLimit.TokenCurrentUsage != preloadedMC.RateLimit.TokenCurrentUsage
		requestUsageChanged := updatedMC.RateLimit.RequestCurrentUsage != preloadedMC.RateLimit.RequestCurrentUsage
		if tokenUsageChanged || requestUsageChanged {
			if err := s.Config.ConfigStore.UpdateRateLimitUsage(ctx, updatedMC.RateLimit.ID, updatedMC.RateLimit.TokenCurrentUsage, updatedMC.RateLimit.RequestCurrentUsage); err != nil {
				logger.Error("failed to sync rate limit usage to database: %v", err)
			}
		}
	}

	return updatedMC, nil
}

// RemoveModelConfig removes a model config from the in-memory store
func (s *BifrostHTTPServer) RemoveModelConfig(ctx context.Context, id string) error {
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return err
	}
	governancePlugin.GetGovernanceStore().DeleteModelConfigInMemory(ctx, id)
	return nil
}

// ReloadTeamMemberQuota refreshes one team-scoped member quota (D5) in the
// governance in-memory store. The row is only installed when the team exists
// and the member's membership is active; otherwise any cached quota is evicted
// (deleted quota, removed member, deleted team, or removed membership).
func (s *BifrostHTTPServer) ReloadTeamMemberQuota(ctx context.Context, teamID, userID string) error {
	if s.Config == nil || s.Config.ConfigStore == nil {
		return fmt.Errorf("config store not found")
	}
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return err
	}
	store := governancePlugin.GetGovernanceStore()
	quota, err := s.Config.ConfigStore.GetTeamMemberQuota(ctx, teamID, userID)
	if err != nil {
		return err
	}
	membership, err := s.Config.ConfigStore.GetTeamMembership(ctx, teamID, userID)
	if err != nil {
		return err
	}
	teamExists := false
	if _, terr := s.Config.ConfigStore.GetTeam(ctx, teamID); terr == nil {
		teamExists = true
	} else if !errors.Is(terr, configstore.ErrNotFound) {
		return terr
	}
	if quota == nil || membership == nil || membership.Status != tables.TeamMemberStatusActive || !teamExists {
		store.DeleteTeamMemberQuotaInMemory(ctx, teamID, userID)
		return nil
	}
	store.UpsertTeamMemberQuotaInMemory(ctx, quota)
	return nil
}

func (s *BifrostHTTPServer) ReloadProvider(ctx context.Context, provider schemas.ModelProvider) (*tables.TableProvider, error) {
	if s.Config == nil || s.Config.ConfigStore == nil {
		return nil, fmt.Errorf("config store not found")
	}
	if s.Config.ModelCatalog == nil {
		return nil, fmt.Errorf("pricing manager not found")
	}
	if s.Client == nil {
		return nil, fmt.Errorf("bifrost client not found")
	}

	// Load provider from DB
	providerInfo, err := s.Config.ConfigStore.GetProvider(ctx, provider)
	if err != nil {
		logger.Error("failed to load provider: %v", err)
		return nil, err
	}

	// Initialize updatedProvider
	updatedProvider := providerInfo

	// Sync model level budgets in governance plugin (if governance is enabled)
	if s.Config.IsPluginLoaded(s.getGovernancePluginName()) {
		governancePlugin, err := s.getGovernancePlugin()
		if err != nil {
			logger.Warn("governance plugin found but failed to get: %v", err)
		} else {
			// Update in memory and get back the potentially modified provider
			govUpdated := governancePlugin.GetGovernanceStore().UpdateProviderInMemory(ctx, providerInfo)
			if govUpdated != nil {
				updatedProvider = govUpdated
			}

			// Sync updated usage values back to database if they changed
			if updatedProvider.Budget != nil && providerInfo.Budget != nil {
				if updatedProvider.Budget.CurrentUsage != providerInfo.Budget.CurrentUsage {
					if err := s.Config.ConfigStore.UpdateBudgetUsage(ctx, updatedProvider.Budget.ID, updatedProvider.Budget.CurrentUsage); err != nil {
						logger.Error("failed to sync budget usage to database: %v", err)
					}
				}
			}
			if updatedProvider.RateLimit != nil && providerInfo.RateLimit != nil {
				tokenUsageChanged := updatedProvider.RateLimit.TokenCurrentUsage != providerInfo.RateLimit.TokenCurrentUsage
				requestUsageChanged := updatedProvider.RateLimit.RequestCurrentUsage != providerInfo.RateLimit.RequestCurrentUsage
				if tokenUsageChanged || requestUsageChanged {
					if err := s.Config.ConfigStore.UpdateRateLimitUsage(ctx, updatedProvider.RateLimit.ID, updatedProvider.RateLimit.TokenCurrentUsage, updatedProvider.RateLimit.RequestCurrentUsage); err != nil {
						logger.Error("failed to sync rate limit usage to database: %v", err)
					}
				}
			}
		}
	}

	// In-memory store holds the latest schemas.Key slice after the most recent
	// CRUD write — read from there to avoid re-fetching + re-converting from DB.
	inMemoryKeys, err := s.Config.GetProviderKeysRaw(provider)
	if err != nil {
		return nil, fmt.Errorf("failed to read provider keys for %s: %w", provider, err)
	}
	keyless := isKeylessProvider(provider, s.Config)
	hasNoKeys := len(inMemoryKeys) == 0 && !keyless

	// Refresh keyconfig from the current key list, then reconcile the live
	// entries against it before refetching per-key.
	s.Config.ModelCatalog.SetKeyConfigForProvider(provider, inMemoryKeys)
	if hasNoKeys {
		// Nothing left to route through, and nothing will ever refresh these
		// entries, so no cached response is still meaningful.
		s.Config.ModelCatalog.InvalidateLiveProvider(provider)
		logger.Warn("model discovery skipped for provider %s: no keys configured", provider)
	} else {
		// Prune only the keys that are gone or disabled and leave the
		// survivors' entries in place for the refetch below to overwrite.
		// FetchAndStoreLiveForKey writes nothing when the upstream call fails,
		// so wiping the provider up front turned any transient list-models
		// failure (5xx, rate limit, timeout, a restarting gateway) into an
		// empty catalog for a provider that was perfectly healthy a moment
		// earlier, with no background refresher to heal it.
		//
		// The trade is deliberate: entries survive a failed refetch even when
		// this reload changed base_url or the custom provider config, so they
		// can briefly describe the previous upstream. That is strictly the
		// smaller blast radius, since an emptied catalog makes every model
		// unroutable rather than just the ones that moved.
		keep := make(map[string]struct{}, len(inMemoryKeys)+1)
		if keyless {
			// Keyless providers cache under the empty-string sentinel, which
			// is also what the OnKey* helpers write under for this provider.
			keep[""] = struct{}{}
		}
		for _, key := range inMemoryKeys {
			// Mirror RefreshLiveModelsForProvider's skip rule: a disabled key
			// is never refetched, so retaining its entries would serve models
			// for a key core rejects at routing time.
			if keyEnabled(key) {
				keep[key.ID] = struct{}{}
			}
		}
		s.Config.ModelCatalog.RetainLiveKeys(provider, keep)
		s.RefreshLiveModelsForProvider(ctx, provider, inMemoryKeys)
	}
	return updatedProvider, nil
}

// RemoveProvider removes a provider from the in-memory store
func (s *BifrostHTTPServer) RemoveProvider(ctx context.Context, provider schemas.ModelProvider) error {
	err := s.Client.RemoveProvider(provider)
	if err != nil && !strings.Contains(err.Error(), "not found") {
		logger.Error("failed to remove provider from client: %v", err)
		return err
	}
	err = s.Config.RemoveProvider(ctx, provider)
	if err != nil && !errors.Is(err, lib.ErrNotFound) {
		logger.Error("failed to remove provider from config: %v. Client and config may be out of sync, please restart bifrost", err)
		return fmt.Errorf("failed to remove provider from config: %w. Client and config may be out of sync, please restart bifrost", err)
	}
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return err
	}
	governancePlugin.GetGovernanceStore().DeleteProviderInMemory(ctx, string(provider))
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return fmt.Errorf("pricing manager not found")
	}
	s.Config.ModelCatalog.InvalidateLiveProvider(provider)
	s.Config.ModelCatalog.RemoveKeyConfigForProvider(provider)

	return nil
}

// OnKeyAdded refreshes the keyconfig snapshot and fetches list-models for the
// new key only — 2 calls instead of ReloadProvider's 2×N. Called by the key
// handler after a successful AddProviderKey write.
func (s *BifrostHTTPServer) OnKeyAdded(ctx context.Context, provider schemas.ModelProvider, key schemas.Key) error {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return fmt.Errorf("model catalog not found")
	}
	keys, err := s.Config.GetProviderKeysRaw(provider)
	if err != nil {
		return fmt.Errorf("failed to read provider keys for %s: %w", provider, err)
	}
	s.Config.ModelCatalog.SetKeyConfigForProvider(provider, keys)
	// Keyless providers: empty keyID sentinel.
	keyID := key.ID
	if isKeylessProvider(provider, s.Config) {
		keyID = ""
	}
	// Skip the fetch for a disabled key — core rejects list-models calls
	// scoped to a disabled key's ID, so it would just fail and fall back
	// onto the (usually empty, for custom providers) static datasheet.
	if !keyEnabled(key) {
		return nil
	}
	s.FetchAndStoreLiveForKey(ctx, provider, keyID)
	return nil
}

// OnKeyUpdated invalidates the affected key's live entries (the gate may have
// changed even when Value didn't), refreshes the keyconfig, then refetches
// for just that key. 2 calls regardless of N keys on the provider.
func (s *BifrostHTTPServer) OnKeyUpdated(ctx context.Context, provider schemas.ModelProvider, key schemas.Key) error {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return fmt.Errorf("model catalog not found")
	}
	keys, err := s.Config.GetProviderKeysRaw(provider)
	if err != nil {
		return fmt.Errorf("failed to read provider keys for %s: %w", provider, err)
	}
	s.Config.ModelCatalog.SetKeyConfigForProvider(provider, keys)
	keyID := key.ID
	if isKeylessProvider(provider, s.Config) {
		keyID = ""
	}
	s.Config.ModelCatalog.InvalidateLive(provider, keyID)
	// Skip the fetch for a disabled key — the invalidate above still clears
	// its stale cached entries, but re-fetching would just fail against core.
	if !keyEnabled(key) {
		return nil
	}
	s.FetchAndStoreLiveForKey(ctx, provider, keyID)
	return nil
}

// OnKeyDeleted invalidates the deleted key's live entries and refreshes the
// keyconfig. No list-models calls — the provider's remaining keys' cached
// entries stay valid.
func (s *BifrostHTTPServer) OnKeyDeleted(ctx context.Context, provider schemas.ModelProvider, keyID string) error {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return fmt.Errorf("model catalog not found")
	}
	keys, err := s.Config.GetProviderKeysRaw(provider)
	if err != nil {
		return fmt.Errorf("failed to read provider keys for %s: %w", provider, err)
	}
	s.Config.ModelCatalog.SetKeyConfigForProvider(provider, keys)
	s.Config.ModelCatalog.InvalidateLive(provider, keyID)
	return nil
}

// keyEnabled reports whether a key should be treated as active for
// scheduling model-discovery fetches. Enabled defaults to true when nil,
// matching the convention core.getAllSupportedKeys uses to filter keys for
// ListModels requests — a key discovery schedules a fetch for must be one
// core will actually accept, or the call is a guaranteed
// "no key found with id..." failure.
func keyEnabled(key schemas.Key) bool {
	return key.Enabled == nil || *key.Enabled
}

// isKeylessProvider returns true when the provider's config marks it
// keyless. Used to pick the live-cache key for OnKey* helpers: keyless
// providers cache under the empty-string sentinel.
//
// Built-in keyless providers (e.g. bare `opencode`, the free/no-auth
// OpenCode tier) are inherently keyless despite not carrying a
// CustomProviderConfig — their provider config is created without one, so
// gate on schemas.IsKeylessProvider directly.
func isKeylessProvider(provider schemas.ModelProvider, cfg *lib.Config) bool {
	if schemas.IsKeylessProvider(provider) {
		return true
	}
	if cfg == nil {
		return false
	}
	pc, err := cfg.GetProviderConfigRaw(provider)
	if err != nil || pc == nil || pc.CustomProviderConfig == nil {
		return false
	}
	return pc.CustomProviderConfig.IsKeyLess
}

// GetGovernanceData returns the governance data
func (s *BifrostHTTPServer) GetGovernanceData(ctx context.Context) *governance.GovernanceData {
	// Use type-safe finder from Config
	governancePlugin, err := lib.FindPluginAs[governance.BaseGovernancePlugin](s.Config, s.getGovernancePluginName())
	if err != nil {
		return nil
	}
	return governancePlugin.GetGovernanceStore().GetGovernanceData(ctx)
}

// ReloadComplexityAnalyzerConfig reloads the complexity analyzer config into the governance plugin.
func (s *BifrostHTTPServer) ReloadComplexityAnalyzerConfig(ctx context.Context, config *complexity.AnalyzerConfig) error {
	governancePlugin, err := s.getGovernancePlugin()
	if err != nil {
		return fmt.Errorf("governance plugin not found: %w", err)
	}
	reloader, ok := governancePlugin.(interface {
		ReloadComplexityAnalyzerConfig(config *complexity.AnalyzerConfig)
	})
	if !ok {
		return fmt.Errorf("governance plugin does not support complexity analyzer config reload")
	}
	reloader.ReloadComplexityAnalyzerConfig(config)
	return nil
}

// ReloadRoutingRule reloads a routing rule from the database into the governance store
func (s *BifrostHTTPServer) ReloadRoutingRule(ctx context.Context, id string) error {
	governancePluginName := governance.PluginName
	if name, ok := s.Ctx.Value(schemas.BifrostContextKeyGovernancePluginName).(string); ok && name != "" {
		governancePluginName = name
	}
	governancePlugin, err := lib.FindPluginAs[governance.BaseGovernancePlugin](s.Config, governancePluginName)
	if err != nil {
		return fmt.Errorf("governance plugin not found: %w", err)
	}
	// Get the governance store from the plugin
	store := governancePlugin.GetGovernanceStore()
	rule, err := s.Config.ConfigStore.GetRoutingRule(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to get routing rule from config store: %w", err)
	}
	// Update the rule in the store (this updates the in-memory cache)
	if err := store.UpdateRoutingRuleInMemory(ctx, rule); err != nil {
		return fmt.Errorf("failed to update routing rule in store: %w", err)
	}
	return nil
}

// RemoveRoutingRule removes a routing rule from the governance store
func (s *BifrostHTTPServer) RemoveRoutingRule(ctx context.Context, id string) error {
	governancePluginName := governance.PluginName
	if name, ok := s.Ctx.Value(schemas.BifrostContextKeyGovernancePluginName).(string); ok && name != "" {
		governancePluginName = name
	}
	governancePlugin, err := lib.FindPluginAs[governance.BaseGovernancePlugin](s.Config, governancePluginName)
	if err != nil {
		return fmt.Errorf("governance plugin not found: %w", err)
	}
	// Get the governance store from the plugin
	store := governancePlugin.GetGovernanceStore()
	// Delete the rule from the store (this removes from in-memory cache)
	if err := store.DeleteRoutingRuleInMemory(ctx, id); err != nil {
		return fmt.Errorf("failed to delete routing rule from store: %w", err)
	}
	return nil
}

// ReloadWebhookEndpoint refreshes a single webhook endpoint in the in-memory
// store from the database after a mutation. A clustered deployment overrides
// this to also notify peers so their in-memory copies stay current.
func (s *BifrostHTTPServer) ReloadWebhookEndpoint(ctx context.Context, id string) error {
	endpoint, err := s.Config.ConfigStore.GetWebhookEndpointByID(ctx, id)
	if err != nil {
		return err
	}
	s.Config.SetWebhookEndpoint(endpoint)
	return nil
}

// RemoveWebhookEndpoint drops a webhook endpoint from the in-memory store after
// a database delete. A clustered deployment overrides this to also notify peers.
func (s *BifrostHTTPServer) RemoveWebhookEndpoint(ctx context.Context, id string) error {
	s.Config.RemoveWebhookEndpoint(id)
	return nil
}

// EvictOauthTokenCacheByID drops the cached per-user MCP OAuth access token
// backed by the given token row ID from the in-memory cache after a database
// write. A clustered deployment overrides this to also notify peers.
func (s *BifrostHTTPServer) EvictOauthTokenCacheByID(ctx context.Context, tokenID string) {
	if s.Config == nil || s.Config.OAuthProvider == nil {
		return
	}
	s.Config.OAuthProvider.EvictUserTokenByID(tokenID)
}

// EvictOauthTokenCacheByMCPClient drops every cached per-user MCP OAuth
// access token bound to the given MCP client from the in-memory cache. A
// clustered deployment overrides this to also notify peers.
func (s *BifrostHTTPServer) EvictOauthTokenCacheByMCPClient(ctx context.Context, mcpClientID string) {
	if s.Config == nil || s.Config.OAuthProvider == nil {
		return
	}
	s.Config.OAuthProvider.EvictUserTokensByMCPClient(mcpClientID)
}

// EvictOauthTokenCacheByVirtualKey drops every cached vk-mode MCP OAuth
// access token bound to the given virtual key from the in-memory cache. A
// clustered deployment overrides this to also notify peers.
func (s *BifrostHTTPServer) EvictOauthTokenCacheByVirtualKey(ctx context.Context, virtualKeyID string) {
	if s.Config == nil || s.Config.OAuthProvider == nil {
		return
	}
	s.Config.OAuthProvider.EvictUserTokensByVirtualKey(virtualKeyID)
}

// FlushOauthTokenCache drops every cached per-user MCP OAuth access token
// from the in-memory cache. The coarse fallback for mutations whose blast
// radius cannot be scoped to one client or virtual key. A clustered
// deployment overrides this to also notify peers.
func (s *BifrostHTTPServer) FlushOauthTokenCache(ctx context.Context) {
	if s.Config == nil || s.Config.OAuthProvider == nil {
		return
	}
	s.Config.OAuthProvider.FlushUserTokenCache()
}

// EvictMCPHeaderCredentialCacheByID drops the cached per-user MCP header
// credential backed by the given credential row ID from the in-memory cache
// after a database write. A clustered deployment overrides this to also
// notify peers.
func (s *BifrostHTTPServer) EvictMCPHeaderCredentialCacheByID(ctx context.Context, credentialID string) {
	if s.Config == nil || s.Config.MCPHeadersProvider == nil {
		return
	}
	s.Config.MCPHeadersProvider.EvictCredentialByID(credentialID)
}

// EvictMCPHeaderCredentialCacheByMCPClient drops every cached per-user MCP
// header credential bound to the given MCP client from the in-memory cache.
// A clustered deployment overrides this to also notify peers.
func (s *BifrostHTTPServer) EvictMCPHeaderCredentialCacheByMCPClient(ctx context.Context, mcpClientID string) {
	if s.Config == nil || s.Config.MCPHeadersProvider == nil {
		return
	}
	s.Config.MCPHeadersProvider.EvictCredentialsByMCPClient(mcpClientID)
}

// EvictMCPHeaderCredentialCacheByVirtualKey drops every cached vk-mode MCP
// header credential bound to the given virtual key from the in-memory cache.
// A clustered deployment overrides this to also notify peers.
func (s *BifrostHTTPServer) EvictMCPHeaderCredentialCacheByVirtualKey(ctx context.Context, virtualKeyID string) {
	if s.Config == nil || s.Config.MCPHeadersProvider == nil {
		return
	}
	s.Config.MCPHeadersProvider.EvictCredentialsByVirtualKey(virtualKeyID)
}

// FlushMCPHeaderCredentialCache drops every cached per-user MCP header
// credential from the in-memory cache. The coarse fallback for mutations
// whose blast radius cannot be scoped to one client or virtual key. A
// clustered deployment overrides this to also notify peers.
func (s *BifrostHTTPServer) FlushMCPHeaderCredentialCache(ctx context.Context) {
	if s.Config == nil || s.Config.MCPHeadersProvider == nil {
		return
	}
	s.Config.MCPHeadersProvider.FlushCredentialCache()
}

// ReloadClientConfigFromConfigStore reloads the client config from config store
func (s *BifrostHTTPServer) ReloadClientConfigFromConfigStore(ctx context.Context) error {
	if s.Config == nil || s.Config.ConfigStore == nil {
		return fmt.Errorf("config store not found")
	}
	config, err := s.Config.ConfigStore.GetClientConfig(context.Background())
	if err != nil {
		return fmt.Errorf("failed to get client config: %v", err)
	}
	if config == nil {
		return fmt.Errorf("client config not found")
	}
	*s.Config.ClientConfig = *config
	// Apply persisted application log level / output style live (no restart
	// needed). Empty values keep whatever the boot-time LOG_LEVEL / -log-level /
	// -log-style flags configured.
	s.applyApplicationLogSettings()
	// Reloading whitelisted routes from the client config
	if s.AuthMiddleware != nil {
		s.AuthMiddleware.UpdateWhitelistedRoutes(config.WhitelistedRoutes)
		s.AuthMiddleware.UpdateTempTokenAuthEnabled(config.MCPEnableTempTokenAuth)
	}
	// Refresh the CORS middleware's immutable snapshot so its requests pick up the
	// new AllowedOrigins/AllowedHeaders/DumpErrorsInConsoleLogs without racing the
	// in-place ClientConfig mutation above.
	if s.CORSMiddleware != nil {
		s.CORSMiddleware.UpdateConfig(s.Config)
	}
	// Reloading config in bifrost client
	if s.Client != nil {
		account := lib.NewBaseAccount(s.Config)
		var mcpConfig *schemas.MCPConfig
		if s.Config.MCPConfig != nil {
			mcpConfig = s.Config.MCPConfig
		}
		s.Client.ReloadConfig(schemas.BifrostConfig{
			Account:            account,
			InitialPoolSize:    s.Config.ClientConfig.InitialPoolSize,
			DropExcessRequests: s.Config.ClientConfig.DropExcessRequests,
			LLMPlugins:         s.Config.GetLoadedLLMPlugins(),
			MCPPlugins:         s.Config.GetLoadedMCPPlugins(),
			MCPConfig:          mcpConfig,
			Logger:             logger,
			KeyPoolFilter:      s.KeyPoolFilter,
		})
		// Wire the per-key-failure marker symmetrically with the filter —
		// loadBuiltinPlugins stashed it on s.PerKeyFailureMarker pre-Init,
		// and we hand it to the bifrost client here now that s.Client is
		// live. Mirrors KeyPoolFilter wiring; both come from the same
		// cooldown plugin State and must be kept in sync on every reload.
		if s.PerKeyFailureMarker != nil {
			s.Client.SetPerKeyFailureMarker(s.PerKeyFailureMarker)
		}
		if err := s.Client.UpdateToolManagerConfig(
			s.Config.ClientConfig.MCPAgentDepth,
			s.Config.ClientConfig.MCPToolExecutionTimeout,
			s.Config.ClientConfig.MCPCodeModeBindingLevel,
			s.Config.ClientConfig.MCPDisableAutoToolInject,
		); err != nil {
			logger.Warn("failed to sync MCP tool manager config during client config reload: %v", err)
		}
	}
	return nil
}

// applyApplicationLogSettings applies the effective application log level and
// output style to the shared logger. The effective value is the persisted
// client_config override when set, otherwise the boot-time default carried in
// LogLevel/LogOutputStyle (set from LOG_LEVEL / -log-level / -log-style). The
// boot-time fields are never mutated, so clearing the override (empty string)
// correctly reverts to the boot defaults. Called at bootstrap (after client
// config is loaded) and on every client-config reload, so changes made through
// PUT /api/config take effect immediately without a restart.
func (s *BifrostHTTPServer) applyApplicationLogSettings() {
	if s.Config == nil || s.Config.ClientConfig == nil {
		return
	}
	level, style := s.LogLevel, s.LogOutputStyle
	if v := s.Config.ClientConfig.LogLevel; v != "" {
		level = v
	}
	if v := s.Config.ClientConfig.LogOutputStyle; v != "" {
		style = v
	}
	logger.SetLevel(schemas.LogLevel(level))
	logger.SetOutputType(schemas.LoggerOutputType(style))
}

// GetRuntimeLogSettings reports the effective application log level and output
// style: the persisted client_config override when set, otherwise the boot-time
// default carried in LogLevel/LogOutputStyle. Implemented for
// handlers.RuntimeLogSettingsProvider so GET /api/config can surface it.
func (s *BifrostHTTPServer) GetRuntimeLogSettings() (string, string) {
	level, style := s.LogLevel, s.LogOutputStyle
	if s.Config != nil && s.Config.ClientConfig != nil {
		if v := s.Config.ClientConfig.LogLevel; v != "" {
			level = v
		}
		if v := s.Config.ClientConfig.LogOutputStyle; v != "" {
			style = v
		}
	}
	return level, style
}

// UpdateAuthConfig updates auth config in the config store and updates the AuthMiddleware's in-memory config
func (s *BifrostHTTPServer) UpdateAuthConfig(ctx context.Context, authConfig *configstore.AuthConfig) error {
	if authConfig == nil {
		return fmt.Errorf("auth config is nil")
	}
	if s.Config == nil || s.Config.ConfigStore == nil {
		return fmt.Errorf("config store not found")
	}
	// Allow disabling auth without credentials, but require them when enabling
	if authConfig.IsEnabled && (authConfig.AdminUserName == nil || authConfig.AdminUserName.GetValue() == "" || authConfig.AdminPassword == nil || authConfig.AdminPassword.GetValue() == "") {
		return fmt.Errorf("username and password are required when auth is enabled")
	}
	// Update the config store
	if err := s.Config.ConfigStore.UpdateAuthConfig(ctx, authConfig); err != nil {
		return err
	}
	// Update the AuthMiddleware's in-memory config
	if s.AuthMiddleware != nil {
		// Fetch the updated config from the store to ensure we have the latest
		updatedAuthConfig, err := s.Config.ConfigStore.GetAuthConfig(ctx)
		if err != nil {
			logger.Warn("failed to get auth config from store after update: %v", err)
			// Still update with what we have
			s.AuthMiddleware.UpdateAuthConfig(authConfig)
		} else {
			s.AuthMiddleware.UpdateAuthConfig(updatedAuthConfig)
		}
		// The first admin account now exists (or already did) — permanently
		// invalidate the bootstrap setup token. No-op if already cleared.
		s.AuthMiddleware.ClearBootstrapToken()
	}
	return nil
}

// ValidateSetupToken reports whether token is a valid one-time bootstrap setup token,
// as required to create the very first admin account (see AuthMiddleware.bootstrapToken).
// Once an admin account exists, this always returns true — the gate closes permanently.
func (s *BifrostHTTPServer) ValidateSetupToken(token string) bool {
	if s.AuthMiddleware == nil {
		return true
	}
	return s.AuthMiddleware.CheckBootstrapToken(token)
}

// IsSetupTokenConfigured reports whether the operator configured a bootstrap setup
// token (config.json setup_token or the BIFROST_SETUP_TOKEN env var). Unlike
// CheckBootstrapToken this does not depend on admin-account state — the token can be
// configured even after the first admin was created (it just no longer gates
// anything). The security/onboarding UI reads it while no admin exists yet to decide
// between showing the setup-token field and pointing at the celer-route-admin CLI.
func (s *BifrostHTTPServer) IsSetupTokenConfigured() bool {
	return s.Config != nil && s.Config.SetupToken != ""
}

// UpdateDropExcessRequests updates excess requests config
func (s *BifrostHTTPServer) UpdateDropExcessRequests(ctx context.Context, value bool) {
	if s.Config == nil {
		return
	}
	s.Client.UpdateDropExcessRequests(value)
}

// UpdateMCPToolManagerConfig updates the MCP tool manager config.
// Always pass the current disableAutoToolInject value so it is never reset.
func (s *BifrostHTTPServer) UpdateMCPToolManagerConfig(ctx context.Context, maxAgentDepth int, toolExecutionTimeoutInSeconds int, codeModeBindingLevel string, disableAutoToolInject bool) error {
	if s.Config == nil {
		return fmt.Errorf("config not found")
	}
	return s.Client.UpdateToolManagerConfig(maxAgentDepth, toolExecutionTimeoutInSeconds, codeModeBindingLevel, disableAutoToolInject)
}

// reloadObservabilityPlugins reloads all observability plugins in the tracing middleware
func (s *BifrostHTTPServer) reloadObservabilityPlugins() {
	observabilityPlugins := s.CollectObservabilityPlugins()
	// Always update the tracing middleware, even with empty slice, to clear stale plugins
	s.TracingMiddleware.SetObservabilityPlugins(observabilityPlugins)
}

// ReloadPricingManager reloads the pricing manager
func (s *BifrostHTTPServer) UpdateSyncConfig(ctx context.Context) error {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return fmt.Errorf("pricing manager not found")
	}
	// Snapshot the pricing pointer and release the read lock before restarting
	// the refresher: that path takes Config.Mu.RLock again through
	// LiveModelsSyncInterval, and sync.RWMutex read locks are not reentrant.
	// Safe to use after unlocking because the config update path publishes a
	// whole new FrameworkConfig rather than mutating this struct in place.
	s.Config.Mu.RLock()
	var pricing *modelcatalog.Config
	if s.Config.FrameworkConfig != nil {
		pricing = s.Config.FrameworkConfig.Pricing
	}
	s.Config.Mu.RUnlock()
	if pricing == nil {
		return fmt.Errorf("framework config not found")
	}
	// The live model refresher reads its interval from the same framework
	// config block, so pick up a changed (or newly disabled) value here rather
	// than waiting for a restart.
	s.RestartLiveModelRefresher(s.backgroundCtx())
	return s.Config.ModelCatalog.UpdateSyncConfig(ctx, pricing)
}

// backgroundCtx returns the server-lifetime context background workers should
// hang off. Falls back to context.Background() before Bootstrap has set s.Ctx.
func (s *BifrostHTTPServer) backgroundCtx() context.Context {
	if s.Ctx != nil {
		return s.Ctx
	}
	return context.Background()
}

// liveRefreshProviderConcurrency bounds how many providers a single
// RefreshAllLiveModels pass fetches at once. The bootstrap seed could fan out
// across every provider unbounded because nothing else was in flight yet; the
// background pass runs alongside live inference traffic, and each provider it
// picks up itself fans out to (enabled keys x 2) upstream calls.
const liveRefreshProviderConcurrency = 4

// RefreshAllLiveModels runs a full per-provider live model refresh.
//
// Safe to call while providers are being edited, unlike the bootstrap seed it
// replaced: the provider set and each provider's keys are read through the
// Config accessors, which take Config.Mu.RLock and hand back copies, rather
// than ranging Config.Providers directly.
//
// Deliberately does not invalidate anything first. Key and provider removals
// already prune the cache through the CRUD handlers, and
// FetchAndStoreLiveForKey writes nothing when a fetch fails, so leaving
// entries in place keeps last-known-good models routable across a transient
// upstream error instead of emptying a catalog that was healthy a moment ago.
func (s *BifrostHTTPServer) RefreshAllLiveModels(ctx context.Context) {
	if s.Config == nil || s.Config.ModelCatalog == nil || s.Client == nil {
		return
	}

	providers, err := s.Config.GetAllProviders()
	if err != nil {
		logger.Warn("live model refresh skipped: failed to list providers: %v", err)
		return
	}

	sem := make(chan struct{}, liveRefreshProviderConcurrency)
	var wg sync.WaitGroup
	for _, provider := range providers {
		keys, err := s.Config.GetProviderKeysRaw(provider)
		if err != nil {
			// Removed between GetAllProviders and this read. OnProviderRemoved
			// has already dropped its live entries, so there is nothing to do.
			continue
		}
		wg.Add(1)
		go func(p schemas.ModelProvider, k []schemas.Key) {
			defer wg.Done()
			defer recoverServerGoroutinePanic("live model refresh provider " + string(p))
			sem <- struct{}{}
			defer func() { <-sem }()
			s.RefreshLiveModelsForProvider(ctx, p, k)
		}(provider, keys)
	}
	wg.Wait()
}

// liveRefreshJitterFraction spreads each refresh cycle over
// interval * [1-f, 1+f]. Pods in a deployment start within seconds of each
// other, so an exact interval would have every replica fan out to every
// upstream at the same instant, on every cycle, forever.
const liveRefreshJitterFraction = 0.1

// jitteredInterval scales d by a uniform random factor around 1.
func jitteredInterval(d time.Duration) time.Duration {
	factor := 1 - liveRefreshJitterFraction + 2*liveRefreshJitterFraction*rand.Float64()
	return time.Duration(float64(d) * factor)
}

// LiveModelsSyncInterval returns the configured background refresh interval.
// A non-positive result means the refresher is disabled.
func (s *BifrostHTTPServer) LiveModelsSyncInterval() time.Duration {
	if s.Config == nil {
		return modelcatalog.DefaultLiveModelsSyncInterval
	}
	// FrameworkConfig is swapped wholesale by the config update handler, so the
	// pointer read needs Config.Mu like every other accessor on this struct.
	s.Config.Mu.RLock()
	defer s.Config.Mu.RUnlock()
	if s.Config.FrameworkConfig == nil || s.Config.FrameworkConfig.Pricing == nil {
		return modelcatalog.DefaultLiveModelsSyncInterval
	}
	configured := s.Config.FrameworkConfig.Pricing.LiveModelsSyncInterval
	if configured == nil {
		return modelcatalog.DefaultLiveModelsSyncInterval
	}
	return time.Duration(*configured) * time.Second
}

// startLiveModelRefresher runs RefreshAllLiveModels on a jittered interval and
// returns a func that stops it. A non-positive interval disables the refresher
// and returns a no-op, which is the documented opt-out.
//
// Deliberately takes no distributed lock, unlike the pricing sync worker: the
// live model cache is per-process in-memory, so every node has to refresh its
// own copy. Electing a single refresher would leave every other node serving
// its boot-time snapshot indefinitely.
func (s *BifrostHTTPServer) startLiveModelRefresher(ctx context.Context, interval time.Duration) func() {
	if interval <= 0 {
		logger.Info("background live model refresh is disabled")
		return func() {}
	}
	logger.Info("background live model refresh every %v (jittered +/-%d%%)", interval, int(liveRefreshJitterFraction*100))

	ctx, cancel := context.WithCancel(ctx)
	go func() {
		// A timer rather than a ticker: the delay is resampled every cycle, so
		// replicas that happen to align on one cycle drift apart on the next.
		timer := time.NewTimer(jitteredInterval(interval))
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				s.RefreshAllLiveModels(ctx)
				timer.Reset(jitteredInterval(interval))
			}
		}
	}()
	return cancel
}

// RestartLiveModelRefresher stops any running refresher and starts a new one
// at the currently configured interval. Called at boot and again whenever the
// framework config changes, so a disabled-to-enabled edit (or vice versa)
// takes effect without a restart. Exported so servers that replace the boot
// path can start the refresher with its stop handle registered for the shared
// cleanup and config-change restarts.
func (s *BifrostHTTPServer) RestartLiveModelRefresher(ctx context.Context) {
	s.liveModelRefresherMu.Lock()
	defer s.liveModelRefresherMu.Unlock()
	if s.liveModelRefresherStop != nil {
		s.liveModelRefresherStop()
	}
	s.liveModelRefresherStop = s.startLiveModelRefresher(ctx, s.LiveModelsSyncInterval())
}

// stopLiveModelRefresher halts the background refresher if one is running.
func (s *BifrostHTTPServer) stopLiveModelRefresher() {
	s.liveModelRefresherMu.Lock()
	defer s.liveModelRefresherMu.Unlock()
	if s.liveModelRefresherStop != nil {
		s.liveModelRefresherStop()
		s.liveModelRefresherStop = nil
	}
}

type providerRefreshState struct {
	allKeys bool
	keys    map[string]struct{}
}

// beginKeyRefresh claims an on-demand refresh slot for one provider key.
// Refreshes for distinct keys may run concurrently, but the same key is
// deduplicated and no key refresh may overlap an all-keys refresh.
func (s *BifrostHTTPServer) beginKeyRefresh(provider schemas.ModelProvider, keyID string) (release func(), ok bool) {
	s.refreshInFlightMu.Lock()
	defer s.refreshInFlightMu.Unlock()

	if s.refreshInFlight == nil {
		s.refreshInFlight = make(map[schemas.ModelProvider]*providerRefreshState)
	}
	state := s.refreshInFlight[provider]
	if state == nil {
		state = &providerRefreshState{keys: make(map[string]struct{})}
		s.refreshInFlight[provider] = state
	}
	if state.allKeys {
		return nil, false
	}
	if _, exists := state.keys[keyID]; exists {
		return nil, false
	}
	state.keys[keyID] = struct{}{}

	return func() {
		s.refreshInFlightMu.Lock()
		defer s.refreshInFlightMu.Unlock()
		current := s.refreshInFlight[provider]
		if current != state {
			return
		}
		delete(state.keys, keyID)
		if len(state.keys) == 0 {
			delete(s.refreshInFlight, provider)
		}
	}, true
}

// beginAllKeysRefresh claims an exclusive on-demand refresh slot for a
// provider. It conflicts with both another all-keys refresh and any active
// per-key refresh for that provider.
func (s *BifrostHTTPServer) beginAllKeysRefresh(provider schemas.ModelProvider) (release func(), ok bool) {
	s.refreshInFlightMu.Lock()
	defer s.refreshInFlightMu.Unlock()

	if s.refreshInFlight == nil {
		s.refreshInFlight = make(map[schemas.ModelProvider]*providerRefreshState)
	}
	if _, exists := s.refreshInFlight[provider]; exists {
		return nil, false
	}
	state := &providerRefreshState{allKeys: true}
	s.refreshInFlight[provider] = state

	return func() {
		s.refreshInFlightMu.Lock()
		defer s.refreshInFlightMu.Unlock()
		if s.refreshInFlight[provider] == state {
			delete(s.refreshInFlight, provider)
		}
	}, true
}

// RefreshLiveModelsForKey re-fetches list-models for one key on demand. It is
// the ModelsManager entrypoint behind the per-key refresh button.
func (s *BifrostHTTPServer) RefreshLiveModelsForKey(ctx context.Context, provider schemas.ModelProvider, keyID string) error {
	if s.Config == nil || s.Config.ModelCatalog == nil || s.Client == nil {
		return fmt.Errorf("model catalog is not initialized")
	}
	release, ok := s.beginKeyRefresh(provider, keyID)
	if !ok {
		return handlers.ErrRefreshInProgress
	}
	defer release()

	s.FetchAndStoreLiveForKey(ctx, provider, keyID)
	return nil
}

// liveRefreshResults accumulates which (keyID, unfiltered) fetches committed
// during one provider-level sync pass, plus the union of fresh unfiltered model
// IDs, so the Sync endpoint can drop stale live entries and reconcile the
// datasheet view down to exactly the latest results.
type liveRefreshResults struct {
	mu        sync.Mutex
	succeeded map[live.Key]struct{}
	latest    map[string]struct{}
}

func newLiveRefreshResults() *liveRefreshResults {
	return &liveRefreshResults{
		succeeded: make(map[live.Key]struct{}),
		latest:    make(map[string]struct{}),
	}
}

// record marks one (keyID, unfiltered) fetch as committed with a fresh
// response; for unfiltered fetches, models are folded into the latest set.
// nil receiver is a no-op so callers that don't care can pass nil.
func (r *liveRefreshResults) record(keyID string, unfiltered bool, models []string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.succeeded[live.Key{KeyID: keyID, Unfiltered: unfiltered}] = struct{}{}
	if unfiltered {
		for _, m := range models {
			r.latest[m] = struct{}{}
		}
	}
	r.mu.Unlock()
}

// anyUnfiltered reports whether at least one unfiltered fetch succeeded in the
// pass. Reconciliation is gated on this so a fully failed pass never prunes.
func (r *liveRefreshResults) anyUnfiltered() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range r.succeeded {
		if k.Unfiltered {
			return true
		}
	}
	return false
}

// latestModels returns the deduplicated, sorted union of unfiltered model IDs
// from this pass's successful responses — the authoritative "latest results".
func (r *liveRefreshResults) latestModels() []string {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.latest))
	for m := range r.latest {
		out = append(out, m)
	}
	slices.Sort(out)
	return out
}

// retained returns the set of (keyID, unfiltered) pairs that succeeded, with
// Provider filled, ready for live.Retain.
func (r *liveRefreshResults) retained(provider schemas.ModelProvider) map[live.Key]struct{} {
	out := make(map[live.Key]struct{}, len(r.succeeded))
	for k := range r.succeeded {
		k.Provider = provider
		out[k] = struct{}{}
	}
	return out
}

// RefreshLiveModelsForAllKeys re-fetches list-models across every enabled key
// of the provider on demand. It is the ModelsManager entrypoint behind the
// provider-level refresh button. After the pass it reconciles the provider's
// auto-synced entries down to exactly the fresh results: stale live entries
// whose key/mode failed this pass are dropped, and non-custom pricing rows for
// models the provider no longer lists are deleted (see
// reconcileLiveModelsAfterSync).
func (s *BifrostHTTPServer) RefreshLiveModelsForAllKeys(ctx context.Context, provider schemas.ModelProvider) error {
	if s.Config == nil || s.Config.ModelCatalog == nil || s.Client == nil {
		return fmt.Errorf("model catalog is not initialized")
	}
	keys, err := s.Config.GetProviderKeysRaw(provider)
	if err != nil {
		return err
	}
	release, ok := s.beginAllKeysRefresh(provider)
	if !ok {
		return handlers.ErrRefreshInProgress
	}
	defer release()

	results := newLiveRefreshResults()
	s.RefreshLiveModelsForProvider(ctx, provider, keys, results)
	s.reconcileLiveModelsAfterSync(ctx, provider, results)
	return nil
}

// reconcileLiveModelsAfterSync converges the provider's auto-synced entries
// onto the latest reality after a Sync pass, in two independent layers:
//
//  1. Orphan cleanup (runs even when every key fetch failed): non-custom
//     pricing rows absent from the canonical datasheet are stale by definition
//     (e.g. a model registered long ago that the datasheet never contained),
//     so they are pruned regardless of list-models outcome.
//  2. Live reconciliation (only when the pass obtained fresh unfiltered
//     results): stale live entries whose key/mode failed this pass are dropped,
//     and non-custom pricing rows for models the provider no longer lists are
//     deleted (custom rows always survive). A fully failed pass, or one whose
//     responses carried no models, leaves live + datasheet rows untouched
//     (last-known-good semantics).
func (s *BifrostHTTPServer) reconcileLiveModelsAfterSync(ctx context.Context, provider schemas.ModelProvider, results *liveRefreshResults) {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return
	}

	// 1. Orphan cleanup — independent of the key fetch outcome.
	if deleted, err := s.Config.ModelCatalog.PruneOrphanPricingForProvider(ctx, provider); err != nil {
		logger.Warn("failed to prune orphan pricing rows for provider %s after sync: %v", provider, err)
	} else if deleted > 0 {
		logger.Info("synced provider %s: removed %d orphan pricing rows not in the datasheet", provider, deleted)
	}

	if results == nil || !results.anyUnfiltered() {
		return
	}

	// 2. Live reconciliation. latest is the union of this pass's successful
	// unfiltered responses — the authoritative "latest results". When it is
	// empty (a provider that serves nothing, or an empty upstream response)
	// keep last-known-good rather than wiping a catalog that was healthy a
	// moment ago.
	latest := results.latestModels()
	if len(latest) == 0 {
		return
	}

	// Drop live entries for keys/modes that failed this pass so the provider's
	// live union equals exactly the fresh results.
	s.Config.ModelCatalog.RetainLive(provider, results.retained(provider))

	// ReconcileProviderPricing skips partial-list providers (datasheet
	// authoritative) and keeps custom rows.
	if deleted, err := s.Config.ModelCatalog.ReconcileProviderPricing(ctx, provider, latest); err != nil {
		logger.Warn("failed to reconcile pricing rows for provider %s after sync: %v", provider, err)
	} else if deleted > 0 {
		logger.Info("synced provider %s: pruned %d stale auto-synced pricing rows", provider, deleted)
	}
}

// RefreshLiveModelsForProvider runs filtered + unfiltered list-models for the
// provider, fanning out per key in parallel so the live cache ends up with
// per-(provider, keyID) entries. Keyless providers cache under the "" sentinel.
//
// Callers are responsible for invalidating stale entries first when keys
// have been removed from the provider's set.
//
// results, when non-nil, records which (keyID, unfiltered) fetches committed,
// so the Sync endpoint can prune the provider's auto-synced entries down to
// exactly the fresh results afterwards.
func (s *BifrostHTTPServer) RefreshLiveModelsForProvider(ctx context.Context, provider schemas.ModelProvider, keys []schemas.Key, results ...*liveRefreshResults) {
	if len(keys) == 0 {
		// Empty key slice + non-keyless provider would write under the "" sentinel
		// reserved for keyless providers — colliding with the keyless namespace and
		// triggering an unauthenticated fetch for a provider that requires a key.
		if !isKeylessProvider(provider, s.Config) {
			logger.Warn("model discovery skipped for provider %s: no keys configured", provider)
			return
		}
		s.FetchAndStoreLiveForKey(ctx, provider, "", results...)
		return
	}
	var wg sync.WaitGroup
	enabledCount := 0
	for _, key := range keys {
		// Skip disabled keys — core rejects list-models calls scoped to a
		// disabled key's ID ("no key found with id..."), so fetching for one
		// is guaranteed to fail and only adds "falling back onto the static
		// datasheet" log noise per disabled key.
		if !keyEnabled(key) {
			continue
		}
		enabledCount++
		wg.Add(1)
		go func(keyID string) {
			defer wg.Done()
			defer recoverServerGoroutinePanic(fmt.Sprintf("live model refresh provider %s key %s", provider, keyID))
			s.FetchAndStoreLiveForKey(ctx, provider, keyID, results...)
		}(key.ID)
	}
	if enabledCount == 0 {
		logger.Warn("model discovery skipped for provider %s: no enabled keys configured", provider)
		return
	}
	wg.Wait()
}

// FetchAndStoreLiveForKey issues the filtered and unfiltered list-models
// calls for one (provider, keyID) in parallel and writes the results into
// the catalog. Errors are logged and surfaced via updateKeyStatus when the
// provider returns per-key statuses, but they do not abort the other call.
// keyID="" scopes to "no specific key" — used for keyless providers and as
// the legacy sentinel. Always validates keys for the providers that opt into
// the check (today: OpenRouter, whose /v1/models is unauthenticated) so the
// routing graph is the same at boot, after a key add, and after a reload —
// stale-but-routable behavior would diverge otherwise.
//
// results, when non-nil, records which (keyID, unfiltered) fetches committed
// with a fresh response, so the Sync endpoint can prune stale entries.
func (s *BifrostHTTPServer) FetchAndStoreLiveForKey(ctx context.Context, provider schemas.ModelProvider, keyID string, results ...*liveRefreshResults) {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return
	}
	// Skip the fetch entirely when the provider has disabled list_models via
	// allowed_requests — every per-(provider,keyID) call would just bounce with
	// "operation not allowed", wasting two goroutines and one bfCtx per attempt.
	if pc, err := s.Config.GetProviderConfigRaw(provider); err == nil && pc != nil &&
		pc.CustomProviderConfig != nil &&
		!pc.CustomProviderConfig.IsOperationAllowed(schemas.ListModelsRequest) {
		return
	}
	// Captured before the upstream calls go out, and checked again by the
	// catalog when each response commits. list-models can take seconds; a key
	// deleted or disabled in that window has already had its entries dropped by
	// the CRUD handler, and no later refresh pass fetches or prunes a key that
	// is no longer configured — so an unguarded commit here would re-add that
	// key's models and advertise them until the process restarted.
	gen := s.Config.ModelCatalog.LiveGeneration(provider)
	// One BifrostContext per goroutine. BifrostContext.SetValue mutates state
	// in place, so the request-scoped metadata core sets during a routing pass
	// (RequestID, FallbackIndex, span IDs, ...) would otherwise bleed between
	// the filtered and unfiltered calls and conflate them in logs/billing.
	newListModelsCtx := func() *schemas.BifrostContext {
		c := schemas.NewBifrostContext(ctx, time.Now().Add(15*time.Second))
		c.SetValue(schemas.BifrostContextKeySkipPluginPipeline, true)
		c.SetValue(schemas.BifrostContextKeyValidateKeys, true)
		return c
	}

	var keyIDPtr *string
	if keyID != "" {
		keyIDPtr = &keyID
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		defer recoverServerGoroutinePanic(fmt.Sprintf("filtered list-models provider %s key %s", provider, keyID))
		bfCtx := newListModelsCtx()
		defer bfCtx.Cancel()
		resp, bfErr := s.Client.ListModelsRequest(bfCtx, &schemas.BifrostListModelsRequest{
			Provider: provider,
			KeyID:    keyIDPtr,
		})
		if bfErr != nil {
			logger.Warn("filtered list-models failed for provider %s key %s: %v: falling back onto the static datasheet", provider, keyID, bifrost.GetErrorMessage(bfErr))
			if len(bfErr.ExtraFields.KeyStatuses) > 0 && s.Config.ConfigStore != nil {
				s.updateKeyStatus(ctx, bfErr.ExtraFields.KeyStatuses)
			}
			return
		}
		if resp == nil {
			return
		}
		if !s.Config.ModelCatalog.UpsertLiveFromResponseIfCurrent(provider, keyID, false, resp, gen) {
			// The key or provider changed while this call was in flight, so the
			// result describes a configuration that no longer exists. Dropping
			// the key statuses with it is deliberate: they are keyed by the same
			// key ID and would write validity back onto a row that was just
			// deleted or replaced.
			logger.Debug("discarding stale filtered list-models result for provider %s key %s: the provider's keys changed while the fetch was in flight", provider, keyID)
			return
		}
		if len(results) > 0 {
			results[0].record(keyID, false, nil)
		}
		if len(resp.KeyStatuses) > 0 && s.Config.ConfigStore != nil {
			s.updateKeyStatus(ctx, resp.KeyStatuses)
		}
	}()
	go func() {
		defer wg.Done()
		defer recoverServerGoroutinePanic(fmt.Sprintf("unfiltered list-models provider %s key %s", provider, keyID))
		bfCtx := newListModelsCtx()
		defer bfCtx.Cancel()
		resp, bfErr := s.Client.ListModelsRequest(bfCtx, &schemas.BifrostListModelsRequest{
			Provider:   provider,
			KeyID:      keyIDPtr,
			Unfiltered: true,
		})
		if bfErr != nil {
			logger.Warn("unfiltered list-models failed for provider %s key %s: %v: falling back onto the static datasheet", provider, keyID, bifrost.GetErrorMessage(bfErr))
			return
		}
		if resp == nil {
			return
		}
		if !s.Config.ModelCatalog.UpsertLiveFromResponseIfCurrent(provider, keyID, true, resp, gen) {
			logger.Debug("discarding stale unfiltered list-models result for provider %s key %s: the provider's keys changed while the fetch was in flight", provider, keyID)
			return
		}
		if len(results) > 0 {
			results[0].record(keyID, true, extractLiveModelIDs(resp, provider))
		}
	}()
	wg.Wait()
}

// extractLiveModelIDs flattens an unfiltered list-models response into bare
// model identifiers for this provider, dropping other-provider prefixed IDs
// and duplicates. Mirrors modelcatalog.extractModelIDs.
func extractLiveModelIDs(resp *schemas.BifrostListModelsResponse, provider schemas.ModelProvider) []string {
	if resp == nil {
		return nil
	}
	seen := make(map[string]struct{}, len(resp.Data))
	out := make([]string, 0, len(resp.Data))
	for _, m := range resp.Data {
		parsedProvider, parsedModel := schemas.ParseModelString(m.ID, "")
		if parsedProvider != "" && parsedProvider != provider {
			continue
		}
		if _, ok := seen[parsedModel]; ok {
			continue
		}
		seen[parsedModel] = struct{}{}
		out = append(out, parsedModel)
	}
	return out
}

// ForceReloadPricing triggers an immediate pricing sync and resets the sync
// timer. No longer triggers a list-models refresh — pricing reload is now
// pricing-only.
func (s *BifrostHTTPServer) ForceReloadPricing(ctx context.Context) error {
	if s.Config == nil {
		return fmt.Errorf("server config not initialized")
	}
	if s.Config.ModelCatalog != nil {
		if err := s.Config.ModelCatalog.ForceReloadPricing(ctx); err != nil {
			return fmt.Errorf("failed to force reload pricing: %w", err)
		}
	}
	return nil
}

// ReloadPricingFromDBAndPopulateModelPool reloads the pricing from DB. The
// list-models refresh that used to follow is gone — pricing reload is now
// pricing-only.
func (s *BifrostHTTPServer) ReloadPricingFromDBAndPopulateModelPool(ctx context.Context) error {
	if s.Config == nil {
		return fmt.Errorf("server config not initialized")
	}
	if s.Config.ModelCatalog != nil {
		if err := s.Config.ModelCatalog.ReloadFromDB(ctx); err != nil {
			return fmt.Errorf("failed to reload pricing from DB: %w", err)
		}
	}
	return nil
}

// UpsertPricingOverride inserts or updates a pricing override in the in-memory model catalog.
func (s *BifrostHTTPServer) UpsertPricingOverride(ctx context.Context, override *tables.TablePricingOverride) error {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return fmt.Errorf("pricing manager not found")
	}
	return s.Config.ModelCatalog.UpsertPricingOverrides(override)
}

// DeletePricingOverride removes a pricing override from the in-memory model catalog.
func (s *BifrostHTTPServer) DeletePricingOverride(ctx context.Context, id string) error {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return fmt.Errorf("pricing manager not found")
	}
	s.Config.ModelCatalog.DeletePricingOverride(id)
	return nil
}

// UpsertModelPricingAttributes writes the additional_attributes JSON for the
// pricing rows keyed by (model, provider) for every entry in the batch. The
// whole batch is wrapped in a single transaction so a missing pricing row
// rolls back the lot. After a successful commit the in-memory pricing cache
// is reloaded once. Enterprise overrides this method to broadcast a peer
// reload after commit.
//
// An entry with a non-empty Mode seeds a missing pricing row (INSERT ON
// CONFLICT on (model, provider, mode), so the datasheet sync's
// additional_attributes exclusion still applies afterward) before writing the
// attributes — that is how a model that was never discovered by a provider key
// gets registered. When Mode is empty and the row is missing, the batch is
// rejected like before.
func (s *BifrostHTTPServer) UpsertModelPricingAttributes(ctx context.Context, entries []handlers.ModelPricingAttributesEntry) error {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return fmt.Errorf("model catalog not initialized")
	}
	if s.Config.ConfigStore == nil {
		return fmt.Errorf("model catalog requires a config store")
	}
	var missing []string
	err := s.Config.ConfigStore.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
		for _, e := range entries {
			rows, err := s.Config.ConfigStore.UpsertModelPricingAttributes(ctx, e.Model, e.Provider, e.AdditionalAttributes, tx)
			if err != nil {
				return err
			}
			if rows > 0 {
				continue
			}
			// No pricing row for (model, provider). Seed one only when an
			// explicit mode was given — that signals a deliberate custom-model
			// registration rather than a typo in a provider/model pair.
			if strings.TrimSpace(e.Mode) == "" {
				missing = append(missing, fmt.Sprintf("%s/%s", e.Provider, e.Model))
				continue
			}
			if err := s.Config.ConfigStore.UpsertModelPrices(ctx, &tables.TableModelPricing{
				Model:        e.Model,
				Provider:     e.Provider,
				Mode:         strings.TrimSpace(e.Mode),
				IsDeprecated: false,
				// A row seeded through the management API is a manual model
				// registration: mark it so the provider detail Models tab can
				// label it "manual" and offer rename/delete.
				IsCustom: true,
			}, tx); err != nil {
				return err
			}
			if _, err := s.Config.ConfigStore.UpsertModelPricingAttributes(ctx, e.Model, e.Provider, e.AdditionalAttributes, tx); err != nil {
				return err
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("no pricing row for one or more (model, provider) entries: %s", strings.Join(missing, ", "))
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.Config.ModelCatalog.ReloadPricing(ctx); err != nil {
		return fmt.Errorf("failed to reload pricing cache after attribute write: %w", err)
	}
	return nil
}

// DeleteModelPricing removes the pricing rows keyed by (model, provider) and
// reloads the in-memory pricing cache so the model drops out of list-models.
// Enterprise overrides this method to broadcast a peer reload after commit.
func (s *BifrostHTTPServer) DeleteModelPricing(ctx context.Context, model string, provider schemas.ModelProvider) (int64, error) {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return 0, fmt.Errorf("model catalog not initialized")
	}
	return s.Config.ModelCatalog.DeleteModelPricing(ctx, model, provider)
}

// RenameModelPricing renames every pricing row keyed by (model, provider) to
// newModel and reloads the in-memory pricing cache. Enterprise overrides this
// method to broadcast a peer reload after commit.
func (s *BifrostHTTPServer) RenameModelPricing(ctx context.Context, model string, provider schemas.ModelProvider, newModel string) (int64, error) {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return 0, fmt.Errorf("model catalog not initialized")
	}
	return s.Config.ModelCatalog.RenameModelPricing(ctx, model, provider, newModel)
}

// ReloadProxyConfig reloads the proxy configuration
func (s *BifrostHTTPServer) ReloadProxyConfig(ctx context.Context, config *tables.GlobalProxyConfig) error {
	if s.Config == nil {
		return fmt.Errorf("config not found")
	}
	// Store the proxy config in memory for use by components that need it
	s.Config.ProxyConfig = config
	logger.Info("proxy configuration reloaded: enabled=%t, type=%s", config.Enabled, config.Type)
	return nil
}

// ReloadHeaderFilterConfig reloads the header filter configuration
func (s *BifrostHTTPServer) ReloadHeaderFilterConfig(ctx context.Context, config *tables.GlobalHeaderFilterConfig) error {
	if s.Config == nil {
		return fmt.Errorf("config not found")
	}
	// Store the raw header filter config in ClientConfig
	s.Config.ClientConfig.HeaderFilterConfig = config
	// Compile into optimized matcher for O(1) per-request lookups
	s.Config.SetHeaderMatcher(lib.NewHeaderMatcher(config))
	allowlistLen := 0
	denylistLen := 0
	if config != nil {
		allowlistLen = len(config.Allowlist)
		denylistLen = len(config.Denylist)
	}
	logger.Info("header filter configuration reloaded: allowlist=%d, denylist=%d", allowlistLen, denylistLen)
	return nil
}

// GetModelsForProvider returns all models for a specific provider from the model catalog
func (s *BifrostHTTPServer) GetModelsForProvider(provider schemas.ModelProvider) []string {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return []string{}
	}
	return s.Config.ModelCatalog.GetModelsForProvider(provider)
}

// GetUnfilteredModelsForProvider returns all unfiltered models for a specific provider from the model catalog
func (s *BifrostHTTPServer) GetUnfilteredModelsForProvider(provider schemas.ModelProvider) []string {
	if s.Config == nil || s.Config.ModelCatalog == nil {
		return []string{}
	}
	return s.Config.ModelCatalog.GetUnfilteredModelsForProvider(provider)
}

// GetPluginStatus returns the status of all plugins
// Delegates to Config for centralized plugin status management
func (s *BifrostHTTPServer) GetPluginStatus(ctx context.Context) map[string]schemas.PluginStatus {
	return s.Config.GetPluginStatus()
}

// GetLoadedPluginNames returns the sanitized names of all currently loaded plugins,
// matching the names embedded in their trace span names.
func (s *BifrostHTTPServer) GetLoadedPluginNames() []string {
	if s.Config == nil {
		return []string{}
	}
	return s.Config.GetLoadedPluginNames()
}

// NormalizePluginConfig implements handlers.PluginsLoader. It looks up the plugin
// by name in the ConfigMarshallers cache and calls MarshalConfigForStorage if found.
// Returns nil, nil when the plugin is not loaded or does not implement ConfigMarshallerPlugin.
func (s *BifrostHTTPServer) NormalizePluginConfig(name string, config map[string]any) (map[string]any, error) {
	if m := s.Config.ConfigMarshallers.Load(); m != nil {
		if cm, ok := (*m)[name]; ok {
			return cm.MarshalConfigForStorage(config)
		}
	}
	return nil, nil
}

// ExpandPluginConfigForAPI implements handlers.PluginsLoader. It looks up the plugin
// by name in the ConfigMarshallers cache and calls RedactConfig if found.
// Returns nil, nil when the plugin is not loaded or does not implement ConfigMarshallerPlugin.
func (s *BifrostHTTPServer) ExpandPluginConfigForAPI(name string, config map[string]any) (map[string]any, error) {
	if m := s.Config.ConfigMarshallers.Load(); m != nil {
		if cm, ok := (*m)[name]; ok {
			return cm.RedactConfig(config)
		}
	}
	return nil, nil
}

// Helper to update error status
// Uses UpdatePluginOverallStatus to create the status entry if it doesn't exist,
// ensuring plugins that were never loaded can still have their error status tracked.
// Always returns the original error so the actual failure reason is surfaced to the user.
func (s *BifrostHTTPServer) updatePluginErrorStatus(name, step string, originalErr error) error {
	logs := []string{fmt.Sprintf("error %s plugin %s: %v", step, name, originalErr)}
	s.Config.UpdatePluginOverallStatus(name, name, schemas.PluginStatusError, logs, []schemas.PluginType{})
	return originalErr
}

// SyncLoadedPlugin syncs a loaded plugin to the Bifrost client and updates the plugin status
func (s *BifrostHTTPServer) SyncLoadedPlugin(ctx context.Context, name string, plugin schemas.BasePlugin, placement *schemas.PluginPlacement, order *int) error {
	// 2. Register (replaces old version atomically)
	if err := s.Config.ReloadPlugin(plugin); err != nil {
		return s.updatePluginErrorStatus(plugin.GetName(), "registering", err)
	}
	// 2b. Set order info and re-sort
	s.Config.SetPluginOrderInfo(plugin.GetName(), placement, order)
	s.Config.SortAndRebuildPlugins()
	// 3. Update Bifrost client
	if err := s.Client.ReloadPlugin(plugin, InferPluginTypes(plugin)); err != nil {
		return s.updatePluginErrorStatus(plugin.GetName(), "reloading bifrost config for", err)
	}
	// 3b. Sync plugin execution order from config to core
	s.Client.ReorderPlugins(s.Config.GetPluginOrder())
	// 3c. Special-case: provider-cooldown rewires its KeyPoolFilter through the
	// bifrost core so the new plugin instance's State is what the filter
	// closure captures. Without this, after a plugin reload the filter would
	// still point at the old (now-orphaned) State and new Mark() calls would
	// never reach it — the cooldown would silently stop working.
	//
	// The PerKeyFailureMarker is wired the same way: bifrost's retry loop
	// invokes it on every per-key failure, and the marker must capture the
	// live State (not the orphaned one) so cross-request cooldown bookkeeping
	// keeps working after a reload.
	if cp, ok := plugin.(*providercooldown.CooldownPlugin); ok && cp.State != nil {
		f := cp.State.AsFilter(logger)
		m := cp.State.AsMarker(logger)
		s.KeyPoolFilter = f
		s.Client.SetKeyPoolFilter(f)
		s.Client.SetPerKeyFailureMarker(m)
		logger.Info("provider-cooldown: filter+marker rewired after plugin reload")
	}
	// 3d. Special-case: rtk caches a typed pointer so the admin API can
	// resolve the live plugin instance after a reload. The pointer is
	// updated atomically under rtkPluginMu so /api/context/rtk/* handlers
	// never observe a half-initialised plugin.
	if rp, ok := plugin.(*rtk.Plugin); ok && rp != nil {
		s.rtkPluginMu.Lock()
		s.rtkPlugin = rp
		s.rtkPluginMu.Unlock()
	}
	// 4. Special handling for observability plugins
	if _, ok := plugin.(schemas.ObservabilityPlugin); ok {
		s.reloadObservabilityPlugins()
	}
	// 5. Update plugin status
	s.Config.UpdatePluginOverallStatus(plugin.GetName(), name, schemas.PluginStatusActive,
		[]string{fmt.Sprintf("plugin %s reloaded successfully", name)}, InferPluginTypes(plugin))
	return nil
}

// ReloadPlugin reloads a plugin with new instance and updates Bifrost core.
// The plugin is checked for LLM and MCP interfaces independently and registered
// to the appropriate arrays based on which interfaces it implements.
func (s *BifrostHTTPServer) ReloadPlugin(ctx context.Context, name string, path *string, pluginConfig any, placement *schemas.PluginPlacement, order *int) error {
	logger.Debug("reloading plugin %s", name)
	// 1. Instantiate new version
	plugin, err := InstantiatePlugin(ctx, name, path, pluginConfig, s.Config)
	if err != nil {
		return s.updatePluginErrorStatus(name, "loading", err)
	}
	// Wire the embedding executor on the new instance before syncing.
	if semanticCachePlugin, ok := plugin.(*semanticcache.Plugin); ok {
		semanticCachePlugin.SetEmbeddingRequestExecutor(s.Client.EmbeddingRequest)
	}
	return s.SyncLoadedPlugin(ctx, name, plugin, placement, order)
}

// rtkAccessor is the bridge between BifrostHTTPServer and the handlers
// package's RtkPluginResolver / RtkReloader interfaces. It is returned by
// ResolveRtkPlugin so the RTK admin handler can call GetFilterCatalog /
// RunTest / PreviewCompression / ReadRawOutput on the live plugin.
//
// The wrapper is intentionally tiny: it does not copy any plugin state,
// it just forwards the calls. The handlers never mutate the plugin
// directly — they go through ReloadRtkPlugin which in turn goes through
// the regular ReloadPlugin pipeline.
type rtkAccessor struct {
	p *rtk.Plugin
}

func (a *rtkAccessor) GetFilterCatalog() rtk.FilterCatalog { return a.p.GetFilterCatalog() }
func (a *rtkAccessor) GetCavemanRuleCatalog() rtk.CavemanRuleCatalog {
	return a.p.GetCavemanRuleCatalog()
}
func (a *rtkAccessor) GetRendererCatalog() rtk.RendererCatalog {
	return a.p.GetRendererCatalog()
}
func (a *rtkAccessor) RunTest(payload rtk.TestPayload) rtk.TestResult {
	return a.p.RunTest(payload)
}
func (a *rtkAccessor) PreviewCompression(req rtk.PreviewRequest) rtk.PreviewResponse {
	return a.p.PreviewCompression(req)
}
func (a *rtkAccessor) ReadRawOutput(id string) (string, bool) {
	// Prefer the operator-configured raw_output_dir when set; fall back to
	// the appDir-derived default. ReadRtkRawOutputByIDInDir will additionally
	// try the in-memory registry and a CWD glob as last-ditch fallbacks, so
	// a misconfigured handler can still serve files persisted before the
	// reload.
	return rtk.ReadRtkRawOutputByIDInDir(id, a.p.GetAppDir(), a.p.RawOutputDir())
}
func (a *rtkAccessor) Stats() rtk.MetricsSnapshot { return a.p.Stats() }
func (a *rtkAccessor) Histogram(start, end, bucketSize int64) []rtk.RtkHistogramBucket {
	return a.p.Histogram(start, end, bucketSize)
}

// cacheStatsProviderFunc adapts the semanticcache plugin's process-lifetime
// snapshot to the handler-local shape. A func-typed adapter keeps the
// handlers package free of a dependency on the plugin package while still
// letting the resolver below hand back a live provider.
type cacheStatsProviderFunc func() handlers.CacheStatsSnapshotShape

func (f cacheStatsProviderFunc) Stats() handlers.CacheStatsSnapshotShape { return f() }

// resolveCacheStats returns a live view over the semantic_cache plugin's
// counters, or nil when the plugin isn't loaded. Resolved per call for the
// same reload-safety reason as the cache-clear resolver: /api/plugins can
// swap the plugin out without a restart.
func (s *BifrostHTTPServer) resolveCacheStats() handlers.CacheStatsProvider {
	p, err := lib.FindPluginAs[*semanticcache.Plugin](s.Config, semanticcache.PluginName)
	if err != nil || p == nil {
		return nil
	}
	return cacheStatsProviderFunc(func() handlers.CacheStatsSnapshotShape {
		snap := p.Stats()
		return handlers.CacheStatsSnapshotShape{
			Hits:             snap.Hits,
			Misses:           snap.Misses,
			HitRate:          snap.HitRate,
			SavedInputTokens: snap.SavedInputTokens,
			SavedCost:        snap.SavedCost,
		}
	})
}

// ResolveRtkPlugin returns an RtkPluginAccessor over the live RTK plugin
// when it is loaded, or (nil, false) when it is not. It is safe to call
// from any goroutine — the underlying pointer is replaced atomically when
// the plugin is reloaded.
func (s *BifrostHTTPServer) ResolveRtkPlugin() (handlers.RtkPluginAccessor, bool) {
	s.rtkPluginMu.RLock()
	p := s.rtkPlugin
	s.rtkPluginMu.RUnlock()
	if p == nil {
		return nil, false
	}
	return &rtkAccessor{p: p}, true
}

// ReloadRtkPlugin is the RtkReloader implementation that the RTK handler
// invokes when PUT /api/context/rtk/config persists a new config. The
// path mirrors the generic /api/plugins/rtk PUT path: re-instantiate the
// plugin with the new config and re-sync into the Bifrost client.
func (s *BifrostHTTPServer) ReloadRtkPlugin(_ *fasthttp.RequestCtx, name string, config map[string]any) error {
	if name != rtk.PluginName {
		return fmt.Errorf("server: unexpected reload target %q for rtk admin endpoint", name)
	}
	if err := s.ReloadPlugin(context.Background(), name, nil, config, nil, nil); err != nil {
		return err
	}
	return nil
}

// RemovePlugin removes a plugin from the server.
// The plugin is removed from both LLM and MCP arrays independently if it exists in them.
func (s *BifrostHTTPServer) RemovePlugin(ctx context.Context, displayName string) error {
	// Get the actual plugin name from the display name
	name, ok := s.Config.GetPluginNameByDisplayName(displayName)
	if !ok {
		return dynamicPlugins.ErrPluginNotFound
	}

	// Check if plugin implements ObservabilityPlugin before removal
	var isObservability bool
	var err error
	var plugin schemas.BasePlugin
	if plugin, err = s.Config.FindPluginByName(name); err == nil {
		_, isObservability = plugin.(schemas.ObservabilityPlugin)
	}

	// 1. Unregister from config
	if err := s.Config.UnregisterPlugin(name); err != nil {
		return err
	}

	// 2. Update Bifrost client
	if err := s.Client.RemovePlugin(name, InferPluginTypes(plugin)); err != nil {
		logger.Warn("failed to reload bifrost config after plugin removal: %v", err)
	}

	// 3. Reload observability plugins if necessary
	if isObservability {
		s.reloadObservabilityPlugins()
	}

	// 4. Update status and marshaller
	if isDisabled, _ := ctx.Value(handlers.PluginDisabledKey).(bool); isDisabled {
		s.markPluginDisabled(name)
	} else {
		s.Config.DeletePluginOverallStatus(name)
		// Plugin is being permanently deleted: remove its config marshaller too.
		s.Config.RemoveConfigMarshaller(name)
	}

	return nil
}

// StartOAuth2SweepWorker creates and starts the janitor for the OAuth2
// issuance tables (expired authorize requests, aged-out revoked refresh
// tokens, orphaned dynamically-registered clients). Call it once from
// single-threaded bootstrap wiring, like the other worker fields on this
// struct — the nil-check makes double-wiring a no-op, it is not a concurrency
// guard. It is also a no-op when no config store is configured. The Start()
// shutdown path stops the worker.
//
// shouldSweep, when non-nil, is consulted before each pass; returning false
// skips that pass. Deployments running several instances against one config
// store can use it to restrict sweeping to a single instance. nil means
// always sweep.
func (s *BifrostHTTPServer) StartOAuth2SweepWorker(ctx context.Context, shouldSweep func() bool) {
	if s.OAuth2SweepWorker != nil || s.Config == nil || s.Config.ConfigStore == nil {
		return
	}
	s.OAuth2SweepWorker = newOAuth2SweepWorker(s.Config.ConfigStore, shouldSweep)
	s.OAuth2SweepWorker.start(ctx)
}

// RegisterInferenceRoutes initializes the routes for the inference handler
func (s *BifrostHTTPServer) RegisterInferenceRoutes(ctx context.Context, middlewares ...schemas.BifrostHTTPMiddleware) error {
	// Initialize WebSocket pool and handler before integrations so it can be wired through
	s.wsPool = bfws.NewPool(s.Config.WebSocketConfig.Pool)
	wsResponsesHandler := handlers.NewWSResponsesHandler(s.Client, s.Config, s.wsPool)
	wsRealtimeHandler := handlers.NewWSRealtimeHandler(s.Client, s.Config, s.wsPool)
	webrtcRealtimeHandler := handlers.NewWebRTCRealtimeHandler(s.Client, s.Config)
	realtimeClientSecretsHandler := handlers.NewRealtimeClientSecretsHandler(s.Client, s.Config)

	inferenceHandler := handlers.NewInferenceHandler(s.Client, s.Config)
	s.IntegrationHandler = handlers.NewIntegrationHandler(s.Client, s.Config, wsResponsesHandler, wsRealtimeHandler, webrtcRealtimeHandler, realtimeClientSecretsHandler)
	mcpInferenceHandler := handlers.NewMCPInferenceHandler(s.Client, s.Config)
	// Serve by-ID virtual key lookups on the /mcp JWT auth path from the
	// governance in-memory store (avoiding a per-request DB read). Best-effort:
	// any store that exposes GetVirtualKeyByID qualifies; otherwise the handler
	// falls back to the config store.
	var vkCache handlers.VirtualKeyCache
	if gp, gerr := s.getGovernancePlugin(); gerr == nil && gp != nil {
		if c, ok := gp.GetGovernanceStore().(handlers.VirtualKeyCache); ok {
			vkCache = c
		}
	}
	mcpServerHandler, err := handlers.NewMCPServerHandler(ctx, s.Config, s, s.OAuth2IdentityResolver, vkCache)
	if err != nil {
		return fmt.Errorf("failed to initialize mcp server handler: %v", err)
	}
	s.MCPServerHandler = mcpServerHandler
	asyncHandler := handlers.NewAsyncHandler(s.Client, s.Config)
	s.IntegrationHandler.RegisterRoutes(s.Router, middlewares...)
	inferenceHandler.RegisterRoutes(s.Router, middlewares...)
	asyncHandler.RegisterRoutes(s.Router, middlewares...)
	mcpInferenceHandler.RegisterRoutes(s.Router, middlewares...)
	s.MCPServerHandler.RegisterRoutes(s.Router, middlewares...)
	return nil
}

// RegisterAPIRoutes initializes the routes for the Bifrost HTTP server.
func (s *BifrostHTTPServer) RegisterAPIRoutes(ctx context.Context, callbacks ServerCallbacks, middlewares ...schemas.BifrostHTTPMiddleware) error {
	var err error
	// Initializing plugin specific handlers
	var loggingHandler *handlers.LoggingHandler
	loggerPlugin, _ := lib.FindPluginAs[*logging.LoggerPlugin](s.Config, logging.PluginName)
	var govLogManager logging.LogManager
	if loggerPlugin != nil {
		loggingHandler = handlers.NewLoggingHandler(loggerPlugin.GetPluginLogManager(), s, s.Config)
		if resolverProvider, ok := callbacks.(LogRedactionMappingResolverProvider); ok {
			loggingHandler.SetLogRedactionMappingResolver(resolverProvider.GetLogRedactionMappingResolver())
		}
		if resolverProvider, ok := callbacks.(MCPLogRedactionMappingResolverProvider); ok {
			loggingHandler.SetMCPLogRedactionMappingResolver(resolverProvider.GetMCPLogRedactionMappingResolver())
		}
		// Wire the sidekiq runner so cost recalculation runs as a durable background
		// job. Registering the handler here (before RecoverIncomplete) lets a job
		// interrupted by a restart resume on boot.
		if s.SidekiqRunner != nil && s.Config != nil && s.Config.ConfigStore != nil {
			loggingHandler.SetSidekiqBackend(s.SidekiqRunner, s.Config.ConfigStore)
		}
		// Wire the underlying log store so the manual-cleanup endpoints
		// (storage stats / by-filter preview / cleanup job) can read row counts
		// and start batched deletes.
		loggingHandler.SetLogStore(loggerPlugin.GetLogStore())
		govLogManager = loggerPlugin.GetPluginLogManager()
	}
	var governanceHandler *handlers.GovernanceHandler
	governancePluginName := governance.PluginName
	if name, ok := ctx.Value(schemas.BifrostContextKeyGovernancePluginName).(string); ok && name != "" {
		governancePluginName = name
	}
	governancePlugin, _ := lib.FindPluginAs[schemas.LLMPlugin](s.Config, governancePluginName)
	if governancePlugin != nil {
		governanceHandler, err = handlers.NewGovernanceHandler(callbacks, s.Config.ConfigStore, govLogManager, s.ExternalQuotaBudgetResolver)
		if err != nil {
			return fmt.Errorf("failed to initialize governance handler: %v", err)
		}
	}
	// Resolve the semantic_cache plugin per request so plugin reloads via
	// /api/plugins are honored — the previous boot-time capture left stale
	// references and (worse) skipped route registration entirely when the
	// plugin wasn't in config.json at startup, causing 405 on all cache-clear
	// endpoints for the process lifetime.
	cacheHandler := handlers.NewCacheHandler(func() handlers.CacheClearer {
		p, err := lib.FindPluginAs[*semanticcache.Plugin](s.Config, semanticcache.PluginName)
		if err != nil || p == nil {
			return nil
		}
		return p
	})
	// Resolve provider-cooldown per request so plugin reloads via /api/plugins
	// are honored — same pattern as the cache handler above. The resolver
	// returns nil when the plugin is not loaded, and the handler returns 400
	// with a clear message in that case rather than the route being absent.
	cooldownHandler := handlers.NewCooldownHandler(func() *providercooldown.CooldownPlugin {
		p, err := lib.FindPluginAs[*providercooldown.CooldownPlugin](s.Config, providercooldown.PluginName)
		if err != nil || p == nil {
			return nil
		}
		return p
	}, func(provider schemas.ModelProvider, keyID string) string {
		keys, err := s.Config.GetProviderKeysRedacted(provider)
		if err != nil {
			return ""
		}
		for _, k := range keys {
			if k.ID == keyID {
				return k.Name
			}
		}
		return ""
	})
	var promptsReloader handlers.PromptCacheReloader
	if promptsPlugin, err := lib.FindPluginAs[handlers.PromptCacheReloader](s.Config, s.getPromptsPluginName()); err == nil && promptsPlugin != nil {
		promptsReloader = promptsPlugin
	}
	// Websocket handler needs to go below UI handler
	logger.Debug("initializing websocket server")
	if s.WebSocketHandler == nil {
		s.WebSocketHandler = handlers.NewWebSocketHandler(s.Ctx, s.Config.ClientConfig.AllowedOrigins)
	}
	// Start WebSocket heartbeat
	s.WebSocketHandler.StartHeartbeat()
	// Adding telemetry middleware
	// Chaining all middlewares
	// lib.ChainMiddlewares chains multiple middlewares together
	healthHandler := handlers.NewHealthHandler(s.Config)
	catalogHandler := handlers.NewCatalogHandler(s.Config)
	providerHandler := handlers.NewProviderHandler(callbacks, s.Config, s.Client)
	oauthHandler := handlers.NewOAuthHandler(s.Config.OAuthProvider, s.Client, s.Config)
	mcpHandler := handlers.NewMCPHandler(callbacks, callbacks, s.Client, s.Config, oauthHandler, callbacks)
	mcpPerUserHeadersHandler := handlers.NewMCPPerUserHeadersHandler(callbacks, s.Config, s.TempTokens)
	mcpSessionsHandler := handlers.NewMCPSessionsHandler(s.Config, callbacks)
	configHandler := handlers.NewConfigHandler(callbacks, s.Config)
	pluginsHandler := handlers.NewPluginsHandler(callbacks, s.Config.ConfigStore)
	sessionHandler := handlers.NewSessionHandler(s.Config.ConfigStore, s.WSTicketStore)
	rtkHandler := handlers.NewRtkHandler(s.Config.ConfigStore, s)
	promptsHandler := handlers.NewPromptsHandler(s.Config.ConfigStore, promptsReloader)
	featureFlagsHandler := handlers.NewFeatureFlagsHandler(s.Config.FeatureFlags, s.Config.ConfigStore)
	// Going ahead with API handlers
	oauth2DiscoveryHandler := handlers.NewOAuth2DiscoveryHandler(s.Config)
	oauth2IssuanceHandler := handlers.NewOAuth2IssuanceHandler(s.Config, s.TempTokens, s.OAuth2IdentityResolver)
	oauth2SessionsHandler := handlers.NewOAuth2SessionsHandler(s.Config)
	oauth2ConsentHandler := handlers.NewOAuth2ConsentHandler(s.Config, s.TempTokens, s.OAuth2IdentityResolver)

	oauth2DiscoveryHandler.RegisterRoutes(s.Router, middlewares...)
	// No middleware needed for mcp issuance routes, they should be open
	oauth2IssuanceHandler.RegisterRoutes(s.Router)
	oauth2SessionsHandler.RegisterRoutes(s.Router, middlewares...)
	oauth2ConsentHandler.RegisterRoutes(s.Router, middlewares...)
	healthHandler.RegisterRoutes(s.Router, middlewares...)
	// Remote catalog proxy (free-tier recommendations). The refresher
	// goroutine is spawned when a remote_catalog source is configured;
	// url_template falls back to DefaultRemoteCatalogURLTemplate when unset
	// (StartCatalogRefresher no-ops only for a nil RemoteCatalog).
	catalogHandler.RegisterRoutes(s.Router, middlewares...)
	catalogHandler.StartCatalogRefresher(ctx)
	providerHandler.RegisterRoutes(s.Router, middlewares...)
	mcpHandler.RegisterRoutes(s.Router, middlewares...)
	mcpPerUserHeadersHandler.RegisterRoutes(s.Router, middlewares...)
	mcpSessionsHandler.RegisterRoutes(s.Router, middlewares...)
	configHandler.RegisterRoutes(s.Router, middlewares...)
	oauthHandler.RegisterRoutes(s.Router, middlewares...)
	if pluginsHandler != nil {
		pluginsHandler.RegisterRoutes(s.Router, middlewares...)
	}
	if rtkHandler != nil {
		rtkHandler.RegisterRoutes(s.Router, middlewares...)
	}
	if sessionHandler != nil {
		sessionHandler.RegisterRoutes(s.Router, middlewares...)
	}
	// Multi-admin account management (platform-admin only via RBAC) and
	// session listing/revocation (platform-admin all; other roles self-only).
	adminUsersHandler := handlers.NewAdminUsersHandler(s.Config.ConfigStore)
	adminUsersHandler.RegisterRoutes(s.Router, middlewares...)
	sessionsHandler := handlers.NewSessionsHandler(s.Config.ConfigStore)
	sessionsHandler.RegisterRoutes(s.Router, middlewares...)
	// External notification channels (P4b2/J2): SMTP/Slack are opt-in and
	// default disabled. Construct the service early so invitation / password
	// reset handlers can queue transactional email rows; the service never
	// performs network I/O on the request path.
	extNotifyService := extnotify.NewService(s.Config.ConfigStore, s.Config.Notifications, logger)
	if s.MemberAuthMiddleware != nil {
		// Member routes share no middleware with the admin path. Login +
		// auth-status are public; logout + me are guarded by the member
		// middleware alone (admin AuthMiddleware is intentionally NOT
		// chained so a valid admin cookie does not satisfy a member-only
		// route and vice versa).
		memberSessionHandler := handlers.NewMemberSessionHandler(s.Config.ConfigStore)
		memberSessionHandler.RegisterRoutes(s.Router, s.MemberAuthMiddleware.APIMiddleware())

		// Member self-service account: profile display name, password change,
		// and sign-out-all-devices. Member middleware only, like the other
		// member routes.
		memberAccountHandler := handlers.NewMemberAccountHandler(s.Config.ConfigStore)
		memberAccountHandler.RegisterRoutes(s.Router, s.MemberAuthMiddleware.APIMiddleware())

		// Phase 2 — invitations (admin CRUD + public accept), key
		// requests (member submit + admin decide), user management
		// (admin CRUD + offboarding), member portal (member self-
		// service). All four share the same config store but land on
		// different middleware chains so a member cookie cannot satisfy
		// an admin route.
		// Pass the governance manager (when the plugin is enabled) so
		// offboarding evicts a removed member's deactivated VKs from the
		// in-memory governance snapshot immediately.
		var memberGovernanceManager handlers.GovernanceManager
		if governanceHandler != nil {
			memberGovernanceManager = callbacks
		}
		invitationHandler := handlers.NewInvitationHandler(s.Config.ConfigStore, memberGovernanceManager)
		invitationHandler.SetNotificationService(extNotifyService)
		invitationHandler.RegisterRoutes(s.Router, middlewares...)
		// Member invitation inbox (J4): authenticated member sees team
		// invitations for their own email and can accept/decline without a
		// password (reuses the shared AcceptTeamInvitation service).
		invitationHandler.RegisterMemberRoutes(s.Router, s.MemberAuthMiddleware.APIMiddleware())

		// Public password-reset token surface (/api/password-resets/{token}),
		// disjoint from team invitations via the invitations.purpose column.
		passwordResetHandler := handlers.NewPasswordResetHandler(s.Config.ConfigStore)
		passwordResetHandler.RegisterRoutes(s.Router)

		// The same manager lets an approved quota grant be reloaded into the
		// in-memory store instead of waiting for the next boot.
		var keyRequestGovernanceManager handlers.GovernanceManager
		if governanceHandler != nil {
			keyRequestGovernanceManager = callbacks
		}
		keyRequestHandler := handlers.NewKeyRequestHandler(s.Config.ConfigStore, keyRequestGovernanceManager)
		keyRequestHandler.RegisterRoutes(s.Router, middlewares, s.MemberAuthMiddleware.APIMiddleware())

		userManagementHandler := handlers.NewUserManagementHandler(s.Config.ConfigStore)
		userManagementHandler.SetNotificationService(extNotifyService)
		userManagementHandler.RegisterRoutes(s.Router, middlewares...)

		memberPortalHandler := handlers.NewMemberPortalHandler(s.Config.ConfigStore, s.Config.LogsStore)
		memberPortalHandler.SetModelCatalog(s.Config.ModelCatalog)
		memberPortalHandler.RegisterRoutes(s.Router, s.MemberAuthMiddleware.APIMiddleware())

		// Member self-service VK creation. Needs the governance manager to push
		// the new key into the in-memory store immediately; when the plugin is
		// absent the handler still creates the row and skips the reload.
		var memberVKGovernanceManager handlers.GovernanceManager
		if governanceHandler != nil {
			memberVKGovernanceManager = callbacks
		}
		memberVKHandler := handlers.NewMemberVirtualKeyHandler(s.Config.ConfigStore, memberVKGovernanceManager)
		memberVKHandler.SetTempTokenService(s.TempTokens)
		memberVKHandler.RegisterRoutes(s.Router, s.MemberAuthMiddleware.APIMiddleware())

		// Member team self-service: list joinable teams for the join_team
		// request picker + leave a team (soft delete + disable team-scoped VKs).
		// Same governance manager so leaving a team evicts deactivated VKs from
		// the in-memory snapshot immediately.
		memberTeamsHandler := handlers.NewMemberTeamsHandler(s.Config.ConfigStore, memberGovernanceManager)
		memberTeamsHandler.SetTempTokenService(s.TempTokens)
		memberTeamsHandler.RegisterRoutes(s.Router, s.MemberAuthMiddleware.APIMiddleware())

		// Member/team self-service log metadata projection (P3 / D6).
		memberLogsHandler := handlers.NewMemberLogsHandler(s.Config.ConfigStore, s.Config.LogsStore)
		memberLogsHandler.RegisterRoutes(s.Router, s.MemberAuthMiddleware.APIMiddleware())

		// Member key self-test (P3 / D7): short-lived single-use member_self_test
		// temp token minted by session, executed against the gateway pipeline.
		memberSelfTestHandler := handlers.NewMemberSelfTestHandler(s.Config.ConfigStore, s.TempTokens, s.Client, s.Config.ModelCatalog)
		memberSelfTestHandler.RegisterRoutes(s.Router, s.MemberAuthMiddleware.APIMiddleware())

		// Team owner/admin workspace (P1): team-scoped member management,
		// invitations, key-request approvals and model policies. Identity is
		// derived solely from the member session; non-members fold to 404.
		teamWorkspaceHandler := handlers.NewTeamWorkspaceHandler(s.Config.ConfigStore, memberGovernanceManager)
		teamWorkspaceHandler.SetLogStore(s.Config.LogsStore)
		teamWorkspaceHandler.SetTempTokenService(s.TempTokens)
		teamWorkspaceHandler.SetNotificationService(extNotifyService)
		teamWorkspaceHandler.RegisterRoutes(s.Router, s.MemberAuthMiddleware.APIMiddleware())

		// Member in-app notifications (P2b): same store, member-session only.
		notificationsHandler := handlers.NewNotificationsHandler(s.Config.ConfigStore)
		notificationsHandler.RegisterMemberRoutes(s.Router, s.MemberAuthMiddleware.APIMiddleware())
	}
	// Persistent audit query surface (admin-only, read-only). Registered
	// outside the member-auth block because it is an admin route.
	auditLogsHandler := handlers.NewAuditLogsHandler(s.Config.ConfigStore)
	auditLogsHandler.RegisterRoutes(s.Router, middlewares...)
	// Admin in-app notifications (P2b): admin middleware only, audience='admin'.
	adminNotificationsHandler := handlers.NewNotificationsHandler(s.Config.ConfigStore)
	adminNotificationsHandler.RegisterAdminRoutes(s.Router, middlewares...)

	// Queued deliveries (alert + transactional email) are drained by a
	// partitioned sidekiq job; only register the job/ticker when a channel is
	// enabled (default disabled adds no background work).
	if extNotifyService.Config().Enabled() && s.SidekiqRunner != nil && s.Config.ConfigStore != nil {
		extNotifyService.SetEnqueuer(s.SidekiqRunner)
		s.externalNotificationJobOnce.Do(func() {
			extJob := jobs.NewExternalNotificationDeliveryJob(extNotifyService, logger)
			s.SidekiqRunner.Register(extJob.Kind(), extJob.Handle)
			tickerCtx := ctx
			if tickerCtx == nil {
				tickerCtx = context.Background()
			}
			go func() {
				defer recoverServerGoroutinePanic("external-notification-delivery")
				ticker := time.NewTicker(jobs.ExternalNotificationDeliveryInterval)
				defer ticker.Stop()
				for {
					select {
					case <-tickerCtx.Done():
						return
					case <-ticker.C:
						if _, err := jobs.EnqueueExternalNotificationDeliveryNow(tickerCtx, s.SidekiqRunner); err != nil {
							if logger != nil {
								logger.Warn("failed to enqueue periodic external notification delivery job: %v", err)
							}
						}
					}
				}
			}()
		})
	}
	// Daily team-invitation expiry reminder (J3): scans usable pending
	// team_invite rows expiring within 48h, writes deduped in-app
	// notifications for matching active users, and queues deduped
	// invitation.reminder emails only when transactional email is enabled
	// (SMTP disabled => zero delivery rows/network). First tick fires after
	// 24h; cadence/window are code constants.
	if s.SidekiqRunner != nil && s.Config.ConfigStore != nil {
		s.invitationExpiryJobOnce.Do(func() {
			invExpiryJob := jobs.NewInvitationExpiryJob(s.Config.ConfigStore, extNotifyService, logger)
			s.SidekiqRunner.Register(invExpiryJob.Kind(), invExpiryJob.Handle)
			tickerCtx := ctx
			if tickerCtx == nil {
				tickerCtx = context.Background()
			}
			go func() {
				defer recoverServerGoroutinePanic("invitation-expiry-reminder")
				ticker := time.NewTicker(jobs.InvitationExpiryJobInterval)
				defer ticker.Stop()
				for {
					select {
					case <-tickerCtx.Done():
						return
					case <-ticker.C:
						if _, err := jobs.EnqueueInvitationExpiryNow(tickerCtx, s.SidekiqRunner, invExpiryJob, time.Now().UTC()); err != nil {
							if logger != nil {
								logger.Warn("failed to enqueue periodic invitation expiry reminder: %v", err)
							}
						}
					}
				}
			}()
		})
	}
	notificationChannelsHandler := handlers.NewNotificationChannelsHandler(s.Config.ConfigStore, extNotifyService)
	notificationChannelsHandler.RegisterRoutes(s.Router, middlewares...)
	if promptsHandler != nil {
		promptsHandler.RegisterRoutes(s.Router, middlewares...)
	}
	skillsHandler := handlers.NewSkillsHandler(s.Config.ConfigStore, s.Config.ObjectStore)
	if skillsHandler != nil {
		skillsHandler.RegisterRoutes(s.Router, middlewares...)
	}
	webhookHandler := handlers.NewWebhookHandler(callbacks, s.Config, s.WebhookDispatcher)
	webhookHandler.RegisterRoutes(s.Router, middlewares...)
	// Phase 3 (02-alerting): alert-rule CRUD + alert-event queries +
	// budget projection. The handler is safe to construct even when the
	// sidekiq runner or dispatcher is nil — it just downgrades the
	// "snapshot-now" and "test rule" endpoints to 503. The rule cache is
	// wired below (G6/C-4) so writes to alert_rules invalidate the in-
	// process cache the hot path reads.
	alertingHandler := handlers.NewAlertingHandler(s.Config.ConfigStore, s.WebhookDispatcher, s.SidekiqRunner)
	if s.Config.LogsStore != nil {
		alertingHandler.SetLogsStore(s.Config.LogsStore)
	}
	if gov, gpErr := s.getGovernancePlugin(); gpErr == nil && gov != nil {
		if gp, ok := gov.(*governance.GovernancePlugin); ok {
			// Share the evaluator's cache with the handler: both are
			// constructed here, so the same instance can be flipped into
			// both without any extra plumbing. Without this seam a freshly
			// created rule wouldn't fire until the cache TTL elapsed.
			evaluator := governance.NewAlertEvaluator(s.Config.ConfigStore, logger, s.WebhookDispatcher)
			if extNotifyService.Config().Enabled() {
				evaluator.SetExternalNotifier(extNotifyService)
			}
			gp.SetAlertEvaluator(evaluator)
			alertingHandler.SetRulesCache(evaluator.Rules())
			// Phase 7: background spend_rate / error_rate evaluation. The
			// metric job reuses the same evaluator (cooldown/event/delivery
			// chain) and runs on the existing sidekiq runner with a code
			// constant cadence — no config field or env var.
			if s.SidekiqRunner != nil && s.Config.ConfigStore != nil {
				s.alertMetricJobOnce.Do(func() {
					var metricLogs jobs.ErrorRateLogStore
					if s.Config.LogsStore != nil {
						metricLogs = s.Config.LogsStore
					}
					metricJob := jobs.NewAlertMetricJob(s.Config.ConfigStore, metricLogs, evaluator, logger)
					s.SidekiqRunner.Register(metricJob.Kind(), metricJob.Handle)
					tickerCtx := ctx
					if tickerCtx == nil {
						tickerCtx = context.Background()
					}
					go func() {
						ticker := time.NewTicker(jobs.AlertMetricJobInterval)
						defer ticker.Stop()
						for {
							select {
							case <-tickerCtx.Done():
								return
							case <-ticker.C:
								if _, err := jobs.EnqueueAlertMetricNow(s.SidekiqRunner, metricJob); err != nil {
									if logger != nil {
										logger.Warn("failed to enqueue periodic alert metric job: %v", err)
									}
								}
							}
						}
					}()
				})
			}
		}
	}
	alertingHandler.RegisterRoutes(s.Router, middlewares...)
	// Phase 4 (03-cost-allocation): standard_prices + team_pricing_profiles
	// admin surface, plus the cost-allocation reports (summary / trend /
	// details / forecast / cost-by-member / cost-by-vk). Both handlers are
	// safe to construct when the underlying stores are nil — read paths
	// degrade to empty rows with a clear error rather than 500.
	var reportsLogStore logstore.LogStore
	if s.Config.LogsStore != nil {
		reportsLogStore = s.Config.LogsStore
	}
	standardPriceHandler := handlers.NewStandardPriceHandler(s.Config.ConfigStore, reportsLogStore)
	standardPriceHandler.RegisterRoutes(s.Router, middlewares...)
	reportsCostHandler := handlers.NewReportsCostHandler(s.Config.ConfigStore, reportsLogStore)
	reportsCostHandler.RegisterRoutes(s.Router, middlewares...)
	// Phase 5 (03-cost-allocation §7 + 04-security cache-observability):
	// the admin-only financial surface — gateway delta (Σactual − Σstandard,
	// by provider and by provider+model) and billing reconciliation
	// (usage-API calibration + invoice CSV fallback) — plus the cache
	// observability pair (/api/cache/stats and /api/reports/cache/savings).
	//
	// All four are constructed unconditionally: every store dependency is
	// optional and the handlers degrade to empty/annotated responses with a
	// clear note rather than 500ing when one is missing.
	gatewayDeltaHandler := handlers.NewReportsGatewayDeltaHandler(s.Config.ConfigStore, reportsLogStore)
	gatewayDeltaHandler.RegisterRoutes(s.Router, middlewares...)

	// The reconciliation handler's store dependencies are the config store
	// split into two narrow interfaces; a store that doesn't implement them
	// (a read-only / nil store) leaves the handler mounted but degrading.
	reconciliationStore, _ := s.Config.ConfigStore.(handlers.ReconciliationStore)
	reconciliationDatasheet, _ := s.Config.ConfigStore.(handlers.ReconciliationDatasheetStore)
	var pricingReloader handlers.PricingReloader
	if s.Config != nil && s.Config.ModelCatalog != nil {
		pricingReloader = s.Config.ModelCatalog
	}
	reconciliationClient := reconciliation.NewClient(s.Config.Reconciliation, logger)
	reconciliationHandler := handlers.NewReportsReconciliationHandler(
		reconciliationStore,
		reportsLogStore,
		reconciliationDatasheet,
		nil, // legacy usage client seam; the P4c rich client is wired via SetUsageClient
		pricingReloader,
	)
	reconciliationHandler.SetUsageClient(reconciliationClient)
	reconciliationHandler.RegisterRoutes(s.Router, middlewares...)

	// Opt-in periodic reconciliation (P4c). Default disabled: no job
	// registration and no ticker goroutine unless reconciliation.schedule.enabled
	// is true with at least one usable provider client. The first tick fires
	// after the configured interval (never on the startup sync path).
	if reconciliationClient.HasEnabledProviders() &&
		s.Config.Reconciliation != nil && s.Config.Reconciliation.ScheduleEnabled() &&
		s.SidekiqRunner != nil && s.Config.ConfigStore != nil &&
		reconciliationStore != nil && reportsLogStore != nil {
		s.reconciliationScheduleJobOnce.Do(func() {
			scheduleJob := jobs.NewReconciliationScheduleJob(
				reconciliationStore,
				reportsLogStore,
				reconciliationClient,
				*s.Config.Reconciliation.Schedule,
				logger,
			)
			s.SidekiqRunner.Register(scheduleJob.Kind(), scheduleJob.Handle)
			tickerCtx := ctx
			if tickerCtx == nil {
				tickerCtx = context.Background()
			}
			interval := reconciliationClient.Config().ScheduleInterval()
			go func() {
				defer recoverServerGoroutinePanic("reconciliation-schedule")
				ticker := time.NewTicker(interval)
				defer ticker.Stop()
				lastPeriod := ""
				for {
					select {
					case <-tickerCtx.Done():
						return
					case <-ticker.C:
						start, end := jobs.PreviousMonthPeriod(time.Now().UTC())
						periodKey := start.Format("2006-01")
						if periodKey == lastPeriod {
							continue
						}
						lastPeriod = periodKey
						if _, err := jobs.EnqueueReconciliationScheduleNow(tickerCtx, s.SidekiqRunner, scheduleJob, start, end); err != nil {
							if logger != nil {
								logger.Warn("failed to enqueue periodic reconciliation schedule for %s: %v", periodKey, err)
							}
						}
					}
				}
			}()
		})
	}

	cacheStatsHandler := handlers.NewCacheStatsHandler(s.resolveCacheStats)
	cacheStatsHandler.RegisterRoutes(s.Router, middlewares...)
	reportsCacheHandler := handlers.NewReportsCacheHandler(reportsLogStore, s.resolveCacheStats)
	reportsCacheHandler.RegisterRoutes(s.Router, middlewares...)
	// US24 idle-VK report. Admin-only endpoint that lists VKs whose
	// last_used_at is NULL or older than the requested threshold; the
	// underlying column is kept fresh by the sidekiq job registered
	// alongside the budget snapshot job above.
	idleKeysHandler := handlers.NewIdleKeysHandler(s.Config.ConfigStore)
	idleKeysHandler.RegisterRoutes(s.Router, middlewares...)
	skillsServingHandler := handlers.NewSkillsServingHandler(s.Config.ConfigStore, s.Config.ObjectStore)
	if skillsServingHandler != nil {
		skillsServingHandler.RegisterRoutes(s.Router, middlewares...)
	}
	cacheHandler.RegisterRoutes(s.Router, middlewares...)
	cooldownHandler.RegisterRoutes(s.Router, middlewares...)
	errorCatalogHandler := handlers.NewErrorCatalogHandler()
	errorCatalogHandler.RegisterRoutes(s.Router, middlewares...)
	if featureFlagsHandler != nil {
		featureFlagsHandler.RegisterRoutes(s.Router, middlewares...)
	}
	if governanceHandler != nil {
		var overrides handlers.GovernanceRouteOverrides
		if provider, ok := callbacks.(GovernanceRouteOverridesProvider); ok {
			overrides = provider.GetGovernanceRouteOverrides(ctx)
		}
		governanceHandler.RegisterRoutesWithOverrides(s.Router, overrides, middlewares...)
	}
	if loggingHandler != nil {
		// Back GET /api/logs/recent-routing-rules with the logs database
		// when it exposes a gorm handle (sqlite/postgres RDBLogStore).
		// ClickHouse-backed stores (no gorm handle) leave the store nil and
		// the endpoint degrades to LOGS_QUERY_FAILED.
		if dbProvider, ok := s.Config.LogsStore.(interface{ DB() *gorm.DB }); ok && dbProvider.DB() != nil {
			loggingHandler.SetRecentRoutingRulesStore(handlers.NewRecentRoutingRulesGormStore(dbProvider.DB()))
		}
		loggingHandler.RegisterRoutes(s.Router, middlewares...)
	}
	if s.WebSocketHandler != nil {
		s.WebSocketHandler.RegisterRoutes(s.Router, middlewares...)
	}
	// Register dev pprof handler only in dev mode
	if handlers.IsDevMode() {
		logger.Info("dev mode enabled, registering pprof endpoints")
		s.devPprofHandler = handlers.NewDevPprofHandler()
		s.devPprofHandler.RegisterRoutes(s.Router, middlewares...)
	}
	metricsGatherer := prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
		plugin, err := lib.FindPluginAs[*telemetry.PrometheusPlugin](s.Config, telemetry.PluginName)
		if err != nil || plugin == nil {
			return nil, nil
		}
		return plugin.GetMetricsGatherer().Gather()
	})
	metricsAdapter := fasthttpadaptor.NewFastHTTPHandler(promhttp.HandlerFor(metricsGatherer, promhttp.HandlerOpts{}))
	metricsHandler := func(ctx *fasthttp.RequestCtx) {
		plugin, err := lib.FindPluginAs[*telemetry.PrometheusPlugin](s.Config, telemetry.PluginName)
		if err != nil || plugin == nil || !plugin.IsMetricsEnabled() {
			handlers.SendError(ctx, fasthttp.StatusNotFound, "Route not found: "+string(ctx.Path()))
			return
		}
		metricsAdapter(ctx)
	}
	s.Router.GET("/metrics", lib.ChainMiddlewares(metricsHandler, middlewares...))
	// 404 handler
	s.Router.NotFound = func(ctx *fasthttp.RequestCtx) {
		handlers.SendError(ctx, fasthttp.StatusNotFound, "Route not found: "+string(ctx.Path()))
	}
	return nil
}

// RegisterUIRoutes registers the UI handler with the specified router
func (s *BifrostHTTPServer) RegisterUIRoutes(middlewares ...schemas.BifrostHTTPMiddleware) {
	// WARNING: This UI handler needs to be registered after all the other handlers
	handlers.NewUIHandler(s.UIContent, s.ShellRewriter).RegisterRoutes(s.Router, middlewares...)
}

// GetAllRedactedKeys gets all redacted keys from the config store
func (s *BifrostHTTPServer) GetAllRedactedKeys(ctx context.Context, ids []string) []schemas.Key {
	if s.Config == nil || s.Config.ConfigStore == nil {
		return nil
	}
	redactedKeys, err := s.Config.ConfigStore.GetAllRedactedKeys(ctx, ids)
	if err != nil {
		logger.Error("failed to get all redacted keys: %v", err)
		return nil
	}
	return redactedKeys
}

// GetAllRedactedVirtualKeys gets all redacted virtual keys from the config store
func (s *BifrostHTTPServer) GetAllRedactedVirtualKeys(ctx context.Context, ids []string) []tables.TableVirtualKey {
	if s.Config == nil || s.Config.ConfigStore == nil {
		return nil
	}
	virtualKeys, err := s.Config.ConfigStore.GetRedactedVirtualKeys(ctx, ids)
	if err != nil {
		logger.Error("failed to get all redacted virtual keys: %v", err)
		return nil
	}
	return virtualKeys
}

// GetAllRedactedRoutingRules gets all redacted routing rules from the config store
func (s *BifrostHTTPServer) GetAllRedactedRoutingRules(ctx context.Context, ids []string) []tables.TableRoutingRule {
	if s.Config == nil || s.Config.ConfigStore == nil {
		return nil
	}
	routingRules, err := s.Config.ConfigStore.GetRedactedRoutingRules(ctx, ids)
	if err != nil {
		logger.Error("failed to get all redacted routing rules: %v", err)
		return nil
	}
	return routingRules
}

// PrepareCommonMiddlewares gets the common middlewares for the Bifrost HTTP server
func (s *BifrostHTTPServer) PrepareCommonMiddlewares() []schemas.BifrostHTTPMiddleware {
	commonMiddlewares := []schemas.BifrostHTTPMiddleware{}
	// Copy the matched route template saved by the router (SaveMatchedRoutePath) into a
	// stable, router-agnostic user value so metrics middlewares below can label by route
	// template instead of the raw URL path.
	commonMiddlewares = append(commonMiddlewares, func(next fasthttp.RequestHandler) fasthttp.RequestHandler {
		return func(ctx *fasthttp.RequestCtx) {
			if route, ok := ctx.UserValue(router.MatchedRoutePathParam).(string); ok && route != "" {
				ctx.SetUserValue(string(schemas.BifrostContextKeyHTTPRoute), route)
				// Drop the router's randomized key so it doesn't leak into request PathParams.
				ctx.RemoveUserValue(router.MatchedRoutePathParam)
			}
			next(ctx)
		}
	})
	// Preparing middlewares
	// Initializing prometheus plugin
	prometheusPlugin, err := lib.FindPluginAs[*telemetry.PrometheusPlugin](s.Config, telemetry.PluginName)
	if err == nil {
		commonMiddlewares = append(commonMiddlewares, prometheusPlugin.HTTPMiddleware)
	} else {
		logger.Warn("prometheus plugin not found, skipping telemetry middleware")
	}
	// OTel HTTP metrics (http_requests_total etc., pushed via OTLP). The otel plugin is
	// resolved per request rather than captured here: a config reload swaps in a freshly
	// constructed plugin instance, and a pointer captured at startup would keep recording
	// against exporters whose meter provider has been shut down.
	commonMiddlewares = append(commonMiddlewares, func(next fasthttp.RequestHandler) fasthttp.RequestHandler {
		return func(ctx *fasthttp.RequestCtx) {
			start := time.Now()
			reqSize := float64(ctx.Request.Header.ContentLength())
			next(ctx)
			otelPlugin, err := lib.FindPluginAs[*otel.OtelPlugin](s.Config, otel.PluginName)
			if err != nil {
				return
			}
			// Label by the matched route template when available (set by the middleware
			// above) so path params (model names, batch/file IDs) don't explode cardinality.
			path := string(ctx.Path())
			if route, ok := ctx.UserValue(string(schemas.BifrostContextKeyHTTPRoute)).(string); ok && route != "" {
				path = route
			}
			otelPlugin.RecordHTTPMetrics(ctx,
				path,
				string(ctx.Method()),
				strconv.Itoa(ctx.Response.StatusCode()),
				time.Since(start).Seconds(),
				reqSize,
				float64(ctx.Response.Header.ContentLength()),
			)
		}
	})
	return commonMiddlewares
}

// shouldRun, when non-nil, is consulted once before the sweep starts;
// returning false skips it entirely. Deployments running several instances
// against one config store can use it to restrict the sweep to a single
// instance. nil means always run.
func startSkillsOrphanCleanupWorker(ctx context.Context, config *lib.Config, shouldRun func() bool) {
	if config == nil || config.ConfigStore == nil {
		return
	}
	if shouldRun != nil && !shouldRun() {
		return
	}

	// Run once on startup asynchronously with a 10-minute timeout so a stalled
	// DB or object-store call does not leave the goroutine hanging indefinitely.
	go func() {
		cleanupCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		result, err := handlers.CleanupOrphanSkillFiles(cleanupCtx, config.ConfigStore, config.ObjectStore, false)
		if err != nil {
			logger.Warn("skills orphan cleanup failed during startup: %v", err)
		} else {
			logger.Info("skills orphan cleanup completed during startup: deleted_db_blobs=%d deleted_storage_objects=%d", result.DeletedDBBlobs, result.DeletedStorageObjects)
		}
	}()
}

// Bootstrap initializes the Bifrost HTTP server with all necessary components.
// It:
// 1. Initializes Prometheus collectors for monitoring
// 2. Reads and parses configuration from the specified config file
// 3. Initializes the Bifrost client with the configuration
// 4. Sets up HTTP routes for text and chat completions
//
// The server exposes the following endpoints:
//   - POST /v1/text/completions: For text completion requests
//   - POST /v1/chat/completions: For chat completion requests
//   - GET /metrics: For Prometheus metrics
func (s *BifrostHTTPServer) Bootstrap(ctx context.Context) error {
	var err error
	s.Ctx, s.cancel = schemas.NewBifrostContextWithCancel(ctx)
	handlers.SetVersion(s.Version)
	configDir := GetDefaultConfigDir(s.AppDir)
	// Ensure app directory exists
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return fmt.Errorf("failed to create app directory %s: %v", configDir, err)
	}
	// Initialize high-performance configuration store with dedicated database
	s.Config, err = lib.LoadConfig(ctx, configDir)
	if err != nil {
		return fmt.Errorf("failed to load config %v", err)
	}
	// D9 (Phase 6): refuse to serve traffic when no encryption key is configured
	// and the operator has not explicitly opted in to plaintext storage. This is
	// a deployment-level decision, kept out of LoadConfig so config-parsing tests
	// and the admin CLI remain unaffected.
	if err := s.Config.EnforceEncryptionStartupPolicy(ctx); err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}
	// Propagate the app data directory to the config so built-in plugins that
	// default their on-disk roots to <appDir>/<subdir> (e.g. RTK raw-output)
	// resolve them inside the app dir rather than the process CWD — in
	// container deployments APP_DIR (-app-dir) is /app/data while CWD stays
	// /app, so without this the raw-output files would land in the ephemeral
	// container layer instead of the mounted volume.
	s.Config.AppDir = s.AppDir
	if s.Config.KVStore != nil {
		integrations.RegisterKVDecoders(s.Config.KVStore)
	}
	// Apply the persisted application log level / output style (client_config
	// overrides the boot-time LOG_LEVEL / -log-level / -log-style values). This
	// must run before the logging plugin initializes so the bootstrap logs below
	// already use the configured verbosity.
	s.applyApplicationLogSettings()
	// Initialize WebSocket handler early so plugins can wire event broadcasters during Init.
	// Log callbacks are registered later in RegisterAPIRoutes when logging plugin is available.
	s.WebSocketHandler = handlers.NewWebSocketHandler(s.Ctx, s.Config.ClientConfig.AllowedOrigins)
	s.Config.EventBroadcaster = s.WebSocketHandler.BroadcastEvent
	// Initializing plugin loader. Allowlist entries are validated now - a malformed entry
	// fails server startup rather than silently no-oping, since this is security-relaxing
	// config for SSRF protection on custom plugin downloads.
	var pluginDownloadAllowlist *network.Allowlist
	if s.Config.ServerConfig != nil && len(s.Config.ServerConfig.PluginDownloadPrivateAllowlist) > 0 {
		pluginDownloadAllowlist, err = network.NewAllowlist(s.Config.ServerConfig.PluginDownloadPrivateAllowlist)
		if err != nil {
			return fmt.Errorf("invalid server.plugin_download_private_allowlist: %w", err)
		}
	}
	s.Config.PluginLoader = dynamicPlugins.NewSharedObjectPluginLoader(pluginDownloadAllowlist)
	// Initialize log retention cleaner if log store is configured
	if s.Config.LogsStore != nil {
		// If log retention days remains 0, then we wont be initializing the log retention cleaner
		logRetentionDays := 0
		payloadRetentionDays := 0
		if s.Config.ConfigStore != nil {
			// Get logs store config from config store
			clientConfig, err := s.Config.ConfigStore.GetClientConfig(ctx)
			if err != nil {
				logger.Warn("failed to get logs store config: %v", err)
				// So we wont be initializing the log retention cleaner
			}
			if clientConfig != nil {
				logRetentionDays = clientConfig.LogRetentionDays
				payloadRetentionDays = clientConfig.PayloadRetentionDays
			}
		} else {
			// We will check if the config file has the log retention days set
			logRetentionDays = s.Config.ClientConfig.LogRetentionDays
			payloadRetentionDays = s.Config.ClientConfig.PayloadRetentionDays
		}
		logger.Info("log retention days: %d, payload retention days: %d", logRetentionDays, payloadRetentionDays)
		if logRetentionDays > 0 {
			// Type assert to get RDBLogStore (which implements LogRetentionManager)
			if rdbStore, ok := s.Config.LogsStore.(logstore.LogRetentionManager); ok {
				cleanerConfig := logstore.CleanerConfig{
					RetentionDays:        logRetentionDays,
					PayloadRetentionDays: payloadRetentionDays,
				}
				s.LogsCleaner = logstore.NewLogsCleaner(rdbStore, cleanerConfig, logger)
				s.LogsCleaner.StartCleanupRoutine()
				logger.Info("log retention cleaner initialized with %d days retention, %d days payload retention",
					logRetentionDays, payloadRetentionDays)
			}
		}

		// Spin up the dashboard bucket aggregator. It rolls logs into the
		// dashboard_bucket_metrics pre-aggregate so dashboard reads on the
		// SQLite backend don't have to scan the wide logs table on every page
		// load. Falls back to the raw logs path when filters don't fit the
		// pre-aggregate, so leaving it disabled is safe.
		if rdbStore, ok := s.Config.LogsStore.(*logstore.RDBLogStore); ok {
			s.DashboardBucketAggregator = logstore.NewDashboardAggregator(rdbStore.DB(), logstore.DashboardAggregatorConfig{
				Interval:        1 * time.Minute,
				BucketSeconds:   300,
				LookbackBuckets: 6,
				Logger:          logger,
			})
			reader := logstore.NewDashboardBucketReader(rdbStore.DB(), logstore.DashboardBucketReaderConfig{
				AggregatorBucketSeconds: s.DashboardBucketAggregator.BucketSeconds(),
				FreshnessMaxAge:         5 * time.Minute,
				IsFresh:                 func() bool { return s.DashboardBucketAggregator.IsFresh(5 * time.Minute) },
			})
			rdbStore.SetBucketReader(reader)
			// The per-tick Refresh only covers the trailing lookback window, so
			// pre-existing log history is invisible to the dashboard until every
			// historical bucket rotates through — on first deployment that is
			// effectively never for a wide range. Sync the pre-aggregate up to
			// "now" on startup: backfill the whole 30-day window when the table
			// is empty, otherwise continue from the newest aggregated bucket so
			// a restart with stale/partial coverage closes the gap. The upserts
			// are idempotent and the aggregation query is index-backed.
			var maxBucketStart *time.Time
			rdbStore.DB().WithContext(context.Background()).
				Model(&logstore.DashboardBucketMetric{}).
				Select("MAX(bucket_start) AS max_bucket_start").
				Scan(&maxBucketStart)
			if maxBucketStart == nil || maxBucketStart.IsZero() {
				if err := s.DashboardBucketAggregator.Backfill(context.Background(), time.Now().Add(-30*24*time.Hour)); err != nil {
					logger.Warn("[dashboard-aggregator] backfill failed (non-fatal): %v", err)
				}
			} else if since := maxBucketStart.UTC().Truncate(time.Minute); since.Before(time.Now().Add(-5 * time.Minute)) {
				if err := s.DashboardBucketAggregator.Backfill(context.Background(), since); err != nil {
					logger.Warn("[dashboard-aggregator] incremental backfill failed (non-fatal): %v", err)
				}
			}
			s.DashboardBucketAggregator.Start()
			logger.Info("dashboard bucket aggregator initialized (interval=%s, bucket=%ds)",
				time.Minute, 300)
		}
	}
	// Initialize async job cleaner if log store is configured
	if s.Config.LogsStore != nil {
		s.AsyncJobCleaner = logstore.NewAsyncJobCleaner(s.Config.LogsStore, logger)
		s.AsyncJobCleaner.StartCleanupRoutine()
	}
	// Load all plugins
	if err := s.LoadPlugins(ctx); err != nil {
		return fmt.Errorf("failed to instantiate plugins: %v", err)
	}

	// Initialize the webhook delivery dispatcher (requires both stores; the
	// in-memory endpoint store on Config serves endpoint lookups).
	if s.Config.LogsStore != nil && s.Config.ConfigStore != nil {
		s.WebhookDispatcher = webhooks.NewDispatcher(ctx, "", s.Config.ClientConfig.WebhookConfig.DeliveryHistoryRetention(), s.Config.ConfigStore, s.Config.LogsStore, s.Config, logger)
		s.WebhookDispatcher.Start()
		logger.Info("webhook dispatcher initialized")
	}

	// Initialize async job executor (requires LogsStore + governance plugin)
	if s.Config.LogsStore != nil {
		governancePlugin, govErr := lib.FindPluginAs[governance.BaseGovernancePlugin](s.Config, s.getGovernancePluginName())
		if govErr == nil {
			// The dispatcher interface value must stay nil when no dispatcher
			// exists — a typed-nil pointer would defeat the executor's nil check.
			var jobDispatcher logstore.WebhookDispatcher
			if s.WebhookDispatcher != nil {
				jobDispatcher = s.WebhookDispatcher
			}
			s.Config.AsyncJobExecutor = logstore.NewAsyncJobExecutor(s.Config.LogsStore, governancePlugin.GetGovernanceStore(), jobDispatcher, s.Config, logger)
			logger.Info("async job executor initialized")
		}
	}

	tableMCPConfig := s.Config.MCPConfig
	var mcpConfig *schemas.MCPConfig
	if tableMCPConfig != nil {
		mcpConfig = s.Config.MCPConfig
		if mcpConfig != nil {
			mcpConfig.FetchNewRequestIDFunc = func(ctx *schemas.BifrostContext) string {
				return uuid.New().String()
			}
		}
	}
	// Initialize bifrost client
	// Create account backed by the high-performance store (all processing is done in LoadFromDatabase)
	// The account interface now benefits from ultra-fast config access times via in-memory storage
	account := lib.NewBaseAccount(s.Config)
	s.Client, err = bifrost.Init(ctx, schemas.BifrostConfig{
		Account:            account,
		InitialPoolSize:    s.Config.ClientConfig.InitialPoolSize,
		DropExcessRequests: s.Config.ClientConfig.DropExcessRequests,
		LLMPlugins:         s.Config.GetLoadedLLMPlugins(),
		MCPPlugins:         s.Config.GetLoadedMCPPlugins(),
		MCPConfig:          mcpConfig,
		OAuth2Provider:     s.Config.OAuthProvider,
		MCPHeadersProvider: s.Config.MCPHeadersProvider,
		Logger:             logger,
		KVStore:            s.Config.KVStore,
		ModelCatalog:       s.Config.ModelCatalog,
		KeyPoolFilter:      s.KeyPoolFilter,
	})
	if err != nil {
		return fmt.Errorf("failed to initialize bifrost: %v", err)
	}
	logger.Info("bifrost client initialized")
	// Wire the per-key-failure marker now that s.Client is live. s.Client
	// was nil during loadBuiltinPlugins, so we stashed the marker on
	// s.PerKeyFailureMarker then and consume it here — same lifecycle as
	// KeyPoolFilter, same source (cooldown plugin State).
	if s.PerKeyFailureMarker != nil {
		s.Client.SetPerKeyFailureMarker(s.PerKeyFailureMarker)
	}
	// Sync plugin execution order from config to core (defensive — Init receives sorted list,
	// but this ensures order consistency if the loading path changes in the future)
	s.Client.ReorderPlugins(s.Config.GetPluginOrder())
	// Seed the catalog: push the initial keyconfig snapshot and fetch per-key
	// live models for every provider concurrently.
	logger.Info("listing all models and adding to model catalog")
	if s.Config.ModelCatalog != nil {
		snapshot := make(map[schemas.ModelProvider][]schemas.Key, len(s.Config.Providers))
		for provider, providerConfig := range s.Config.Providers {
			snapshot[provider] = providerConfig.Keys
		}
		s.Config.ModelCatalog.ReplaceKeyConfig(snapshot)

		s.RefreshAllLiveModels(ctx)
	}
	logger.Info("models added to catalog")
	s.Config.SetBifrostClient(s.Client)
	// Initialize routes
	s.Router = router.New()
	// Save the matched route template on each request
	// so metrics can use it as the `path` label instead of the raw URL path.
	s.Router.SaveMatchedRoutePath = true
	// Initialize CORS middleware
	s.CORSMiddleware = handlers.NewCorsMiddleware(s.Config)
	commonMiddlewares := s.PrepareCommonMiddlewares()
	apiMiddlewares := commonMiddlewares
	inferenceMiddlewares := commonMiddlewares
	if s.Config.ConfigStore == nil {
		logger.Error("auth middleware requires config store, skipping auth middleware initialization")
	} else {
		// Use a signed (stateless) ticket store when an encryption key is configured
		// so tickets are verifiable across nodes; otherwise fall back to in-memory.
		// NewSignedWSTicketStore handles empty key by degrading to in-memory mode.
		s.WSTicketStore = handlers.NewSignedWSTicketStore(encrypt.Key())
		// Initialize the temp-token service and register all scopes owned by the
		// handlers package. The service is the seam every "scoped, anonymous,
		// browser-only" workflow plugs into (currently just the MCP per-user OAuth
		// auth page
		s.TempTokens = temptoken.NewService(s.Config.ConfigStore, temptoken.NewRegistry())
		if regErr := handlers.RegisterTempTokenScopes(s.TempTokens); regErr != nil {
			s.WSTicketStore.Stop()
			s.WSTicketStore = nil
			return fmt.Errorf("failed to register temp token scopes: %v", regErr)
		}
		// Centralized janitor that reaps expired temp_tokens rows. Independent
		// of the per-user OAuth sweep so any future scope (not just mcp_auth)
		// benefits from the same cleanup loop without piggybacking on OAuth.
		s.TempTokenSweepWorker = temptoken.NewSweepWorker(s.TempTokens, logger)
		if s.TempTokenSweepWorker != nil {
			s.TempTokenSweepWorker.Start(s.Ctx)
		}
		s.StartOAuth2SweepWorker(s.Ctx, nil)
		// Hand the service to the OAuth provider so InitiateUserOAuthFlow mints
		// a mcp_auth token and embeds it as a URL fragment on the auth-page link.
		if s.Config.OAuthProvider != nil {
			s.Config.OAuthProvider.SetTempTokenService(s.TempTokens)
		}
		// Same wiring for the per-user-headers provider — mints
		// mcp_headers_auth tokens on the headers submission URL.
		if s.Config.MCPHeadersProvider != nil {
			s.Config.MCPHeadersProvider.SetTempTokenService(s.TempTokens)
		}
		s.AuthMiddleware, err = handlers.InitAuthMiddleware(s.Config.ConfigStore, s.WSTicketStore, s.TempTokens, s.Config.SetupToken)
		if err != nil {
			s.WSTicketStore.Stop()
			s.WSTicketStore = nil
			if s.TempTokenSweepWorker != nil {
				s.TempTokenSweepWorker.Stop()
				s.TempTokenSweepWorker = nil
			}
			if s.OAuth2SweepWorker != nil {
				s.OAuth2SweepWorker.stop()
				s.OAuth2SweepWorker = nil
			}
			return fmt.Errorf("failed to initialize auth middleware: %v", err)
		}
		if ctx.Value(schemas.BifrostContextKeyIsEnterprise) == nil {
			apiMiddlewares = append(apiMiddlewares, s.AuthMiddleware.APIMiddleware())
		}
		// Phase 1 /temp/team: the member-only login path runs alongside the
		// admin AuthMiddleware. It uses a separate cookie (bf_member_session)
		// so admin and member sessions can coexist on the same browser; it
		// never sets IsLocalAdminContextKey so downstream RBAC retains its
		// existing meaning.
		s.MemberAuthMiddleware, err = handlers.InitMemberAuthMiddleware(s.Config.ConfigStore)
		if err != nil {
			return fmt.Errorf("failed to initialize member auth middleware: %v", err)
		}
	}
	// Add semantic cache plugin embedding request executor if it exists
	semanticCachePlugin, err := lib.FindPluginAs[*semanticcache.Plugin](s.Config, semanticcache.PluginName)
	if err == nil && semanticCachePlugin != nil {
		semanticCachePlugin.SetEmbeddingRequestExecutor(s.Client.EmbeddingRequest)
	}

	// Initialize Sidekiq runner for background jobs
	if s.Config != nil && s.Config.ConfigStore != nil {
		s.SidekiqRunner = sidekiq.New(s.Config.ConfigStore, logger, 4, "")
	}

	// G6/C-4: AlertEvaluator is wired in RegisterAPIRoutes (along with the
	// rules-cache invalidation channel into the alerting handler). The HTTP
	// build is the only build that ever uses alert rules today — SDK-only
	// deployments have no admin surface to mutate rules and so neither
	// require the evaluator nor the cache invalidation. Re-introduce an
	// unconditional SetAlertEvaluator here when an SDK-only alert path lands.

	// Register the background jobs on the sidekiq runner. The budget snapshot
	// job is the source of the projection endpoint's data. Hard-threshold
	// budget.exceeded notifications stay on the inline AlertEvaluator path
	// (deduped per budget cooldown); there is no sidekiq alert_notification job.
	if s.SidekiqRunner != nil && s.Config != nil && s.Config.ConfigStore != nil {
		// budget_snapshot: register the handler so any enqueue is claimable.
		snapJob := jobs.NewBudgetSnapshotJob(s.Config.ConfigStore)
		s.SidekiqRunner.Register(snapJob.Kind(), snapJob.Handle)
		// idle_vk_sweep (US24): bulk-refresh governance_virtual_keys.last_used_at
		// by walking the log store. Wired when the log store is available;
		// without a log store the job no-ops (it advances its cursor so the
		// next tick after the log store comes back doesn't replay a huge
		// window).
		if s.Config.LogsStore != nil {
			idleJob := jobs.NewIdleVKJob(s.Config.LogsStore, s.Config.ConfigStore, 30*time.Minute)
			s.SidekiqRunner.Register(idleJob.Kind(), idleJob.Handle)
			go func() {
				ticker := time.NewTicker(30 * time.Minute)
				defer ticker.Stop()
				for {
					select {
					case <-s.Ctx.Done():
						return
					case <-ticker.C:
						if err := jobs.EnqueueIdleVKSweep(s.SidekiqRunner, idleJob); err != nil {
							logger.Warn("failed to enqueue periodic idle-vk sweep: %v", err)
						}
					}
				}
			}()
		}
		// Periodic ticker: enqueue one budget_snapshot job every hour. We
		// use a fresh job id per tick so retries don't dedupe against a
		// healthy job that already ran.
		go func() {
			ticker := time.NewTicker(1 * time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-s.Ctx.Done():
					return
				case <-ticker.C:
					if _, err := jobs.EnqueueBudgetSnapshotNow(s.SidekiqRunner, s.Config.ConfigStore); err != nil {
						logger.Warn("failed to enqueue periodic budget snapshot: %v", err)
					}
				}
			}
		}()
		// Daily virtual-key expiry reminder: scan active VKs expiring within 7
		// days (or already expired) and write deduped in-app notifications to
		// the owning member or team active owner/admin. Cadence and window are
		// code constants (no config change); first tick fires after 24h.
		expiryJob := jobs.NewVirtualKeyExpiryJob(s.Config.ConfigStore, logger)
		s.SidekiqRunner.Register(expiryJob.Kind(), expiryJob.Handle)
		go func() {
			ticker := time.NewTicker(jobs.VirtualKeyExpiryJobInterval)
			defer ticker.Stop()
			for {
				select {
				case <-s.Ctx.Done():
					return
				case <-ticker.C:
					if _, err := jobs.EnqueueVirtualKeyExpiryNow(s.SidekiqRunner, expiryJob); err != nil {
						logger.Warn("failed to enqueue periodic virtual key expiry reminder: %v", err)
					}
				}
			}
		}()
		// Opt-in retention cleanup (P5b): registered only when audit.retention_days
		// or notifications.retention_days is explicitly > 0. Default 0 means no
		// handler registration, no ticker goroutine and zero deletion side effects.
		auditDays := s.Config.AuditRetentionDays()
		notifDays := s.Config.NotificationRetentionDays()
		if auditDays > 0 || notifDays > 0 {
			retentionStore, ok := any(s.Config.ConfigStore).(jobs.AuditRetentionStore)
			if ok && retentionStore != nil {
				s.auditRetentionJobOnce.Do(func() {
					retentionJob := jobs.NewAuditRetentionJob(retentionStore, logger, auditDays, notifDays)
					if !retentionJob.Enabled() {
						return
					}
					s.SidekiqRunner.Register(retentionJob.Kind(), retentionJob.Handle)
					tickerCtx := ctx
					if tickerCtx == nil {
						tickerCtx = context.Background()
					}
					go func() {
						defer recoverServerGoroutinePanic("audit-retention-cleanup")
						ticker := time.NewTicker(jobs.AuditRetentionJobInterval)
						defer ticker.Stop()
						for {
							select {
							case <-tickerCtx.Done():
								return
							case <-ticker.C:
								if _, err := jobs.EnqueueAuditRetentionCleanupNow(s.SidekiqRunner, retentionJob); err != nil {
									if logger != nil {
										logger.Warn("failed to enqueue periodic audit retention cleanup: %v", err)
									}
								}
							}
						}
					}()
				})
			}
		}
	}

	// Register routes
	err = s.RegisterAPIRoutes(s.Ctx, s, apiMiddlewares...)
	if err != nil {
		if s.WSTicketStore != nil {
			s.WSTicketStore.Stop()
			s.WSTicketStore = nil
		}
		if s.TempTokenSweepWorker != nil {
			s.TempTokenSweepWorker.Stop()
			s.TempTokenSweepWorker = nil
		}
		if s.OAuth2SweepWorker != nil {
			s.OAuth2SweepWorker.stop()
			s.OAuth2SweepWorker = nil
		}
		return fmt.Errorf("failed to initialize routes: %v", err)
	}
	// Registering inference routes
	if ctx.Value(schemas.BifrostContextKeyIsEnterprise) == nil && s.AuthMiddleware != nil {
		inferenceMiddlewares = append(inferenceMiddlewares, s.AuthMiddleware.InferenceMiddleware())
	}
	// Once auth is done we will first add the Tracing middleware
	// Always add tracing middleware when tracer is enabled - it creates traces and sets traceID in context
	// The observability plugins are optional (can be empty if only logging is enabled)
	// Curating observability plugins
	observabilityPlugins := s.CollectObservabilityPlugins()
	// This enables the central streaming accumulator for both use cases
	// Initializing tracer with embedded streaming accumulator
	traceStore := tracing.NewTraceStore(60*time.Minute, logger)
	tracer := tracing.NewTracer(traceStore, s.Config.ModelCatalog, logger)
	tracer.SetObservabilityPlugins(observabilityPlugins)
	s.Client.SetTracer(tracer)
	s.TracingMiddleware = handlers.NewTracingMiddleware(tracer)
	// TransportInterceptor must be inside TracingMiddleware so that the tracing defer
	// runs AFTER transport post-hooks (capturing HTTPTransportPostHook plugin logs).
	// Order: Tracing.pre → TransportInterceptor.pre → handler → TransportInterceptor.post → Tracing.defer
	inferenceMiddlewares = append([]schemas.BifrostHTTPMiddleware{handlers.TransportInterceptorMiddleware(s.Config)}, inferenceMiddlewares...)
	inferenceMiddlewares = append([]schemas.BifrostHTTPMiddleware{s.TracingMiddleware.Middleware()}, inferenceMiddlewares...)

	err = s.RegisterInferenceRoutes(s.Ctx, inferenceMiddlewares...)
	if err != nil {
		if s.WSTicketStore != nil {
			s.WSTicketStore.Stop()
			s.WSTicketStore = nil
		}
		if s.TempTokenSweepWorker != nil {
			s.TempTokenSweepWorker.Stop()
			s.TempTokenSweepWorker = nil
		}
		if s.OAuth2SweepWorker != nil {
			s.OAuth2SweepWorker.stop()
			s.OAuth2SweepWorker = nil
		}
		return fmt.Errorf("failed to initialize inference routes: %v", err)
	}
	// Registered before ConnectConfiguredMCPClients so even the very first
	// boot dial's discovered tools get persisted, not just later reconnects.
	s.Client.SetMCPToolsChangeCallback(func(clientID, name string, tools map[string]schemas.ChatTool, toolNameMapping map[string]string) {
		go s.PersistMCPClientTools(s.Ctx, clientID, tools, toolNameMapping)
		go s.SyncMCPServersAfterToolsChange(s.Ctx, clientID)
	})
	// Dial configured MCP clients now that every plugin is registered in the core.
	// Construction (bifrost.Init) no longer connects MCP, so connecting here ensures
	// each client's PreMCPConnectionHook runs against the full plugin set rather than
	// the point-in-time snapshot captured at Init (which would skip plugins — e.g.
	// enterprise ones — registered after that snapshot, causing the client to fail
	// and only recover on a later health-monitor reconnect).
	s.Client.ConnectConfiguredMCPClients(s.Ctx)
	// A proactively refreshed shared OAuth token leaves the live MCP connection
	// still holding the old bearer (the credential is baked into the transport
	// at connect time), so recycle the connection as soon as the refresh worker
	// lands a fresh token instead of waiting for a call to fail. Installed only
	// after the boot dial above so the worker's first sweep cannot race client
	// construction. In-flight calls on the old connection may fail once during
	// the recycle; the reactive auth-failure retry covers them. Per-user
	// (non-shared) tokens have no persistent connection, so they are skipped.
	if s.Config.OAuthTokenRefreshWorker != nil {
		s.Config.OAuthTokenRefreshWorker.SetOnTokenRefreshed(func(mcpClientID, authMode string) {
			if authMode != "shared" {
				return
			}
			// Run in a goroutine: a reconnect can take minutes worst-case and
			// must not block the worker's sequential refresh loop. Expected
			// no-op outcomes (a reconnect already in progress, or a client
			// type reconnect does not apply to) surface here as errors and
			// are deliberately logged at Debug only.
			go func() {
				if err := s.ReconnectMCPClient(s.Ctx, mcpClientID); err != nil {
					logger.Debug("MCP client %s was not reconnected after a proactive token refresh: %v", mcpClientID, err)
					return
				}
				logger.Debug("recycled shared MCP connection for client %s after a proactive token refresh", mcpClientID)
			}()
		})
		// Started here, not at construction (lib/config.go): Start's first
		// refresh sweep runs immediately, synchronously with launching its
		// goroutine. Starting any earlier — before the callback above is
		// wired up and before the boot dial above has run — would let a
		// refresh land with nothing to trigger the affected client's
		// reconnect, leaving a live connection on the old bearer until the
		// next scheduled sweep or a call happens to fail.
		s.Config.OAuthTokenRefreshWorker.Start(s.Ctx)
	}
	// Serve a minimal robots.txt so crawlers/CLI tools (e.g. Claude Code) don't
	// trigger 404 warnings when probing the host before marketplace fetches.
	s.Router.GET("/robots.txt", func(ctx *fasthttp.RequestCtx) {
		ctx.SetContentType("text/plain; charset=utf-8")
		ctx.SetBodyString("User-agent: *\nAllow: /\n")
	})
	// Register UI handler
	s.RegisterUIRoutes()

	// Start the Sidekiq dispatcher: on every node it periodically claims pending and
	// stale (orphaned) jobs, with an atomic claim guaranteeing exactly one node runs
	// each job. Subsumes startup recovery of jobs left behind by a crash or restart.
	if s.SidekiqRunner != nil {
		s.SidekiqDispatcherStop = s.SidekiqRunner.StartDispatcher(sidekiq.DispatchInterval, sidekiq.StaleAfter)
	}

	// Checking if config has server config and use it to set read buffer size
	logger.Debug("server read buffer size: %d", s.Config.ServerConfig.ReadBufferSize)
	// Create fasthttp server instance.
	//
	// RecoverMiddleware is the outermost wrapper: fasthttp does NOT recover
	// panics itself (any unhandled panic in a request handler kills the whole
	// server), so this is the net that turns a handler panic into a 500
	// response and a server-side error log instead of a process crash.
	s.Server = &fasthttp.Server{
		Handler:            handlers.RecoverMiddleware()(handlers.SecurityHeadersMiddleware()(s.CORSMiddleware.Middleware()(handlers.RequestDecompressionMiddleware(s.Config)(s.Router.Handler)))),
		MaxRequestBodySize: s.Config.ClientConfig.MaxRequestBodySizeMB * 1024 * 1024,
		ReadBufferSize:     s.Config.ServerConfig.ReadBufferSize,
	}
	startSkillsOrphanCleanupWorker(s.Ctx, s.Config, nil)
	// Keep the live model catalog current after boot. Without this, a model an
	// upstream starts serving mid-uptime stays invisible until a restart or a
	// key edit, since nothing else re-fetches list-models.
	s.RestartLiveModelRefresher(s.Ctx)
	return nil
}

// Start starts the HTTP server at the specified host and port
// Also watches signals and errors
func (s *BifrostHTTPServer) Start() error {
	// Printing plugin status in a table
	for _, pluginStatus := range s.Config.GetPluginStatus() {
		logger.Info("plugin status: %s - %s", pluginStatus.Name, pluginStatus.Status)
	}
	// Create channels for signal and error handling
	sigChan := make(chan os.Signal, 1)
	errChan := make(chan error, 1)
	// Watching for signals
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	// Start server in a goroutine
	serverAddr := net.JoinHostPort(s.Host, s.Port)
	ln, err := net.Listen("tcp", serverAddr)
	if err != nil {
		return fmt.Errorf("failed to create listener on %s: %v", serverAddr, err)
	}
	go func() {
		logger.Info("successfully started celer-route, serving UI on http://%s", serverAddr)
		if err := s.Server.Serve(ln); err != nil {
			errChan <- err
		}
	}()
	// Wait for either termination signal or server error
	select {
	case sig := <-sigChan:
		logger.Info("received signal %v, initiating graceful shutdown...", sig)
		if s.IntegrationHandler != nil {
			logger.Info("closing realtime transport sessions...")
			s.IntegrationHandler.Close()
		}
		// Create shutdown context with timeout
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// Perform graceful shutdown
		if err := s.Server.Shutdown(); err != nil {
			logger.Error("error during graceful shutdown: %v", err)
		} else {
			logger.Info("server gracefully shutdown")
		}
		// Cancelling main context
		if s.cancel != nil {
			s.cancel()
		}
		// Wait for shutdown to complete or timeout
		done := make(chan struct{})
		go func() {
			defer close(done)
			logger.Info("shutting down bifrost client...")
			s.Client.Shutdown()
			logger.Info("bifrost client shutdown completed")
			logger.Info("cleaning up storage engines...")
			// Cleanup server-specific components
			if s.LogsCleaner != nil {
				logger.Info("stopping log retention cleaner...")
				s.LogsCleaner.StopCleanupRoutine()
			}
			if s.AsyncJobCleaner != nil {
				logger.Info("stopping async job cleaner...")
				s.AsyncJobCleaner.StopCleanupRoutine()
			}
			if s.DashboardBucketAggregator != nil {
				logger.Info("stopping dashboard bucket aggregator...")
				s.DashboardBucketAggregator.Stop()
			}
			if s.WebhookDispatcher != nil {
				logger.Info("stopping webhook dispatcher...")
				s.WebhookDispatcher.Stop()
			}
			if s.WSTicketStore != nil {
				logger.Info("stopping ws ticket store...")
				s.WSTicketStore.Stop()
			}
			if s.TempTokenSweepWorker != nil {
				logger.Info("stopping temp-token sweep worker...")
				s.TempTokenSweepWorker.Stop()
			}
			if s.OAuth2SweepWorker != nil {
				logger.Info("stopping oauth2 sweep worker...")
				s.OAuth2SweepWorker.stop()
				s.OAuth2SweepWorker = nil
			}
			if s.SidekiqDispatcherStop != nil {
				logger.Info("stopping sidekiq dispatcher...")
				s.SidekiqDispatcherStop()
			}
			logger.Info("stopping live model refresher...")
			s.stopLiveModelRefresher()
			if s.SidekiqRunner != nil {
				logger.Info("stopping sidekiq runner...")
				s.SidekiqRunner.Shutdown()
			}
			if s.devPprofHandler != nil {
				logger.Info("stopping dev pprof handler...")
				s.devPprofHandler.Cleanup()
			}
			if s.wsPool != nil {
				logger.Info("closing websocket connection pool...")
				s.wsPool.Close()
			}
			// Stop RTK's background workers (currently just the raw-output
			// janitor) so they do not outlive the HTTP server. The plugin's
			// own Cleanup drains its per-request state store at the same
			// time, so doing this before Config.Close keeps the shutdown
			// trace compact.
			s.rtkPluginMu.Lock()
			rp := s.rtkPlugin
			s.rtkPlugin = nil
			s.rtkPluginMu.Unlock()
			if rp != nil {
				if err := rp.Cleanup(); err != nil {
					logger.Warn("rtk: plugin cleanup returned error: %v", err)
				}
			}
			// Cleanup Config and all its background components
			if s.Config != nil {
				s.Config.Close(shutdownCtx)
			}
			logger.Info("storage engines cleanup completed")
		}()
		select {
		case <-done:
			logger.Info("cleanup completed")
		case <-shutdownCtx.Done():
			logger.Warn("cleanup timed out after 30 seconds")
		}

	case err := <-errChan:
		if s.IntegrationHandler != nil {
			s.IntegrationHandler.Close()
		}
		if s.wsPool != nil {
			s.wsPool.Close()
		}
		return err
	}
	return nil
}
