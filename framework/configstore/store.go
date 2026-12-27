// Package configstore provides a persistent configuration store for Bifrost.
package configstore

import (
	"context"
	"fmt"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/objectstore"
	"github.com/pin-gou/celer-route/framework/vectorstore"
	"gorm.io/gorm"
)

// VirtualKeyQueryParams holds pagination, filtering, and search parameters for virtual key queries.
type VirtualKeyQueryParams struct {
	Limit                              int
	Offset                             int
	Search                             string
	CustomerID                         string
	TeamID                             string
	UserID                             string // Filters to VKs owned by this user (user_id column)
	ScopeTeamID                        string // Filters to VKs governed by this team (scope_team_id column)
	SortBy                             string // name, budget_spent, created_at, status (default: created_at)
	Order                              string // asc, desc (default: asc)
	Export                             bool   // When true, skip default pagination limits (caller controls limit)
	ExcludeAccessProfileManagedVirtual bool   // When true, exclude VKs managed through enterprise access profiles
	ExcludeAssignedVirtualKeys         bool   // When true, exclude VKs that already have any user assignment
	ForUserAssignment                  bool   // When true, exclude VKs assigned to any entity (team, customer, access profile, or user) — intended for user-assignment pickers
}

// NotificationListParams narrows a notification list query. Audience is
// required ("user" or "admin"). For audience="user" UserID must be non-empty
// and the RDB implementation hardcodes audience='user' AND user_id=?; for
// audience="admin" UserID is ignored and rows are filtered to
// audience='admin'. UnreadOnly restricts to read_at IS NULL.
type NotificationListParams struct {
	Audience   string
	UserID     string
	Kind       string
	TeamID     string
	UnreadOnly bool
	Limit      int
	Offset     int
}

// AuditLogQueryParams narrows the persistent audit log query. All string
// filters are exact matches; StartTime/EndTime bound created_at inclusively.
type AuditLogQueryParams struct {
	Action     string
	ActorType  string
	ActorID    string
	ActorEmail string
	TargetType string
	TargetID   string
	TeamID     string
	StartTime  *time.Time
	EndTime    *time.Time
	Limit      int
	Offset     int
}

// IdleVirtualKeyFilter narrows the idle-key report server-side. Search is a
// case-insensitive substring match against the virtual key's name or id;
// OnlyActive drops disabled VKs from the result. Both are additive over the
// original threshold+pagination query.
type IdleVirtualKeyFilter struct {
	Search     string
	OnlyActive bool
}

// ModelConfigsQueryParams holds pagination, filtering, and search parameters for model configs queries.
type ModelConfigsQueryParams struct {
	Limit    int
	Offset   int
	Search   string
	Scope    string // optional; filters to an exact scope value (e.g. "global", "virtual_key")
	ScopeID  string // optional; filters to an exact scope target (e.g. a virtual key or user ID)
	Provider string // optional; filters to an exact provider value (e.g. "openai")
}

// SkillListQueryParams holds pagination, filtering, and search parameters for skill repository queries.
type SkillListQueryParams struct {
	Limit  int
	Offset int
	Search string
	SortBy string // name, updated_at, created_at (default: created_at)
	Order  string // asc, desc (default: desc)
}

type SkillVersionListQueryParams struct {
	Limit  int
	Offset int
	SortBy string // version, created_at (default: created_at)
	Order  string // asc, desc (default: desc)
	Search string // substring match on the version string (optional)
}

// RoutingRulesQueryParams holds pagination, filtering, and search parameters for routing rules queries.
type RoutingRulesQueryParams struct {
	Limit  int
	Offset int
	Search string
}

// WebhookEndpointsQueryParams holds pagination, filtering, and search
// parameters for webhook endpoint queries.
type WebhookEndpointsQueryParams struct {
	Limit    int
	Offset   int
	Search   string   // matches name or url (case-insensitive)
	Events   []string // endpoints subscribed to any of these events, OR semantics
	Disabled *bool    // nil = no filter; true/false = filter on disabled
}

// MCPClientsQueryParams holds pagination, filtering, and search parameters for MCP client queries.
type MCPClientsQueryParams struct {
	Limit            int
	Offset           int
	Search           string   // matches name (case-insensitive)
	ClientID         string   // exact client_id match
	ConnectionTypes  []string // exact connection_type filter(s), OR semantics (http | sse | stdio)
	AuthTypes        []string // exact auth_type filter(s), OR semantics (none | headers | oauth | per_user_oauth | per_user_headers)
	IsCodeModeClient *bool    // nil = no filter; true/false = filter on is_code_mode_client
	Disabled         *bool    // nil = no filter; true/false = filter on disabled

	// Runtime connection-state filter. State is not persisted, so the caller
	// resolves the set of currently-connected client_ids from the engine and
	// passes it here. StateInclude nil = no filter; true = client_id IN set
	// (connected); false = client_id NOT IN set (disconnected).
	StateClientIDs []string
	StateInclude   *bool

	// Virtual-key access filter (OR semantics within the group). When both are
	// set, a client matches if it is open to all VKs OR explicitly assigned to
	// one of VirtualKeyIDs.
	OnlyAllVirtualKeys bool     // include clients with allow_on_all_virtual_keys=true
	VirtualKeyIDs      []string // include clients explicitly assigned to any of these VK IDs
}

// MCPLibraryQueryParams holds pagination, filtering, search, and sort
// parameters for MCP library catalog queries. All fields are optional — an
// empty struct returns the first default-sized page ordered by name.
type MCPLibraryQueryParams struct {
	Limit           int
	Offset          int
	Search          string   // matches name/description/publisher (case-insensitive)
	Categories      []string // exact category filter(s), OR semantics
	ConnectionTypes []string // exact connection_type filter(s) (http | stdio | sse)
	AuthTypes       []string // exact auth_type filter(s)
	Tags            []string // match rows carrying any of these tags
	SortBy          string   // name, category, publisher, created_at, updated_at (default: name)
	Order           string   // asc, desc (default: asc)
}

// MCPLibraryFilterData holds the distinct facet values surfaced by the filter
// sidebar on the MCP library page. Populated via GetMCPLibraryFilterData.
type MCPLibraryFilterData struct {
	Categories      []string `json:"categories"`
	ConnectionTypes []string `json:"connection_types"`
	AuthTypes       []string `json:"auth_types"`
	Tags            []string `json:"tags"`
}

// TeamsQueryParams holds pagination, filtering, and search parameters for team queries.
type TeamsQueryParams struct {
	Limit      int
	Offset     int
	Search     string
	CustomerID string
}

// CustomersQueryParams holds pagination, filtering, and search parameters for customer queries.
type CustomersQueryParams struct {
	Limit  int
	Offset int
	Search string
}

// MCPSessionsFilterParams is the filter set shared across the four
// MCP-sessions list methods (oauth tokens, pending oauth sessions,
// per-user header credentials, pending per-user header flows).
//
// Pagination is intentionally omitted: the four sources are merged and
// de-duped in the handler before the page slice, so per-table LIMIT/OFFSET
// would not compose into a correct global page. These methods are filter
// pushdown only; the handler paginates the merged result.
//
// Search is a case-insensitive substring matched against the MCP client's
// name/client_id, the row's identity columns (user_id, session_id), and
// the virtual key's id/name (joined). Empty filter slices match all
// values for that field.
type MCPSessionsFilterParams struct {
	Search        string
	Statuses      []string
	AuthModes     []string // matched against auth_mode (tokens, credentials) or flow_mode (sessions, flows)
	MCPClientIDs  []string
	VirtualKeyIDs []string // exact-match against virtual_key_id; only meaningful for vk-mode rows
	UserIDs       []string // exact-match against user_id; only meaningful for user-mode rows
	// Identity exact-matches a single resolved identity value against any of
	// the row's identity columns (user_id, virtual_key_id, session_id). Unlike
	// Search it is not a substring match — it pins the list to exactly one
	// user, virtual key, or session. Typically paired with AuthModes to scope
	// to that identity's rows for a known mode. Distinct from UserIDs above:
	// this is a single value used for deep-linking to one identity (e.g. the
	// OAuth grants table's "View sessions" action), not a multi-select facet.
	Identity string
	// MatchedUserIDs is an optional set of user_ids that should be treated
	// as a positive search hit alongside Search. Callers that maintain a
	// user directory (display names, emails) resolve the search string
	// against that directory and pass the resulting user_ids in here so
	// rows owned by those users surface even though the search columns on
	// these tables only carry the opaque user_id. When non-empty the
	// filter ORs `{table}.user_id IN (matched)` into the search WHERE.
	// Only consulted when Search is non-empty.
	MatchedUserIDs []string
}

// OAuth2SessionsQueryParams holds the filters + pagination for the OAuth2
// grants list (Connected Clients UI). Search is a case-insensitive substring
// matched against the client name/id, the bound identity (bf_sub), and the
// joined virtual key name. Modes filters on bf_mode (user/vk/session); an
// empty slice matches all. Limit/Offset paginate the filtered result in SQL.
type OAuth2SessionsQueryParams struct {
	Search string
	Modes  []string
	// VirtualKeyIDs/UserIDs exact-match bf_sub, scoped to rows of the
	// matching bf_mode (there is no separate identity column to filter on —
	// bf_sub is a single generic subject disambiguated only by bf_mode). Both
	// may be set together: a row matches if it hits either scoped set.
	VirtualKeyIDs []string
	UserIDs       []string
	Limit         int
	Offset        int
}

// AdminUserQueryParams filters and paginates admin_users rows.
type AdminUserQueryParams struct {
	Search string
	Role   string
	Status string
	Limit  int
	Offset int
}

// SessionsQueryParams filters and paginates sessions rows for the admin
// session-management surface.
type SessionsQueryParams struct {
	Kind   string
	UserID string
	Limit  int
	Offset int
}

// PricingOverrideFilters holds the filters for pricing overrides.
type PricingOverrideFilters struct {
	ScopeKind     *string
	UserID        *string
	VirtualKeyID  *string
	ProviderID    *string
	ProviderKeyID *string
}

// PricingOverridesQueryParams holds pagination, filtering, and search parameters for pricing override queries.
type PricingOverridesQueryParams struct {
	Limit         int
	Offset        int
	Search        string
	ScopeKind     *string
	UserID        *string
	VirtualKeyID  *string
	ProviderID    *string
	ProviderKeyID *string
}

// ReencryptMode selects which migration the re-encrypt command performs.
type ReencryptMode string

const (
	// ReencryptModePlaintextToEncrypted walks every sensitive table and
	// re-saves rows whose encryption_status is plain_text so their
	// sensitive columns are encrypted under the current key. Idempotent.
	ReencryptModePlaintextToEncrypted ReencryptMode = "plaintext-to-encrypted"
	// ReencryptModeRotateKey is reserved for a future key-rotation flow
	// (re-encrypt already-encrypted rows under a newly activated key).
	// Today it is a no-op that returns ErrReencryptModeUnsupported.
	ReencryptModeRotateKey ReencryptMode = "rotate-key"
)

// ReencryptOptions drives a single re-encrypt run. Defaults apply when a
// field is zero: BatchSize falls back to 100 rows/transaction; Mode falls
// back to ReencryptModePlaintextToEncrypted.
type ReencryptOptions struct {
	// Mode selects which migration to perform. Default: plaintext-to-encrypted.
	Mode ReencryptMode
	// BatchSize caps rows per transaction. Default: 100.
	BatchSize int
	// DryRun, when true, returns the counts without writing any change.
	DryRun bool
}

// PlaintextRowCounts reports how many rows still carry encryption_status='plain_text'
// per table. Zero values are elided from the rendered CLI output.
type PlaintextRowCounts map[string]int64

// ReencryptResult is the structured outcome of a re-encrypt run. The CLI
// prints the per-table counts; the server uses Encrypted > 0 to assert the
// migration actually happened.
type ReencryptResult struct {
	DryRun          bool
	Mode            ReencryptMode
	BatchSize       int
	PlaintextBefore PlaintextRowCounts
	Encrypted       PlaintextRowCounts
}

// ConfigStore is the interface for the config store.
type ConfigStore interface {
	// Health check
	Ping(ctx context.Context) error

	// Encryption
	EncryptPlaintextRows(ctx context.Context) error
	// ReencryptPlaintextRows runs a one-shot plaintext→encrypted migration
	// across every sensitive table with the given batch size. When
	// DryRun is true the function returns the number of rows that WOULD be
	// migrated without writing any change. When Mode is "rotate-key" the
	// function re-encrypts already-encrypted rows under the current key
	// (no-op when the key hasn't changed; used by future key rotation).
	ReencryptPlaintextRows(ctx context.Context, opts ReencryptOptions) (ReencryptResult, error)
	// CountPlaintextRows returns how many sensitive rows are still stored
	// in plaintext. Used by the CLI re-encrypt --dry-run path and by the
	// startup encryption policy to size the migration. Cheap: SELECT COUNT(*) per table.
	CountPlaintextRows(ctx context.Context) (PlaintextRowCounts, error)

	// Client config CRUD
	UpdateClientConfig(ctx context.Context, config *ClientConfig) error
	GetClientConfig(ctx context.Context) (*ClientConfig, error)
	// Client config metadata (UI/admin preferences blob — bypasses config.json sync)
	GetClientMetadata(ctx context.Context) (map[string]any, error)
	UpdateClientMetadata(ctx context.Context, patch map[string]any) error

	// Framework config CRUD
	UpdateFrameworkConfig(ctx context.Context, config *tables.TableFrameworkConfig) error
	GetFrameworkConfig(ctx context.Context) (*tables.TableFrameworkConfig, error)

	// Feature flag overrides: list + upsert. Flags themselves are
	// code-declared (via featureflags.Register); only the toggle state
	// lives here. There is intentionally no Delete: removing a flag means
	// removing its Register() call in code.
	ListFeatureFlags(ctx context.Context) ([]tables.TableFeatureFlag, error)
	UpsertFeatureFlag(ctx context.Context, id string, enabled bool, updatedAt int64) error

	// Provider config CRUD
	UpdateProvidersConfig(ctx context.Context, providers map[schemas.ModelProvider]ProviderConfig, tx ...*gorm.DB) error
	AddProvider(ctx context.Context, provider schemas.ModelProvider, config ProviderConfig, tx ...*gorm.DB) error
	UpdateProvider(ctx context.Context, provider schemas.ModelProvider, config ProviderConfig, tx ...*gorm.DB) error
	DeleteProvider(ctx context.Context, provider schemas.ModelProvider, tx ...*gorm.DB) error
	GetProvidersConfig(ctx context.Context) (map[schemas.ModelProvider]ProviderConfig, error)
	GetProviderConfig(ctx context.Context, provider schemas.ModelProvider) (*ProviderConfig, error)
	GetProviderKeys(ctx context.Context, provider schemas.ModelProvider) ([]schemas.Key, error)
	GetProviderKey(ctx context.Context, provider schemas.ModelProvider, keyID string) (*schemas.Key, error)
	CreateProviderKey(ctx context.Context, provider schemas.ModelProvider, key schemas.Key, tx ...*gorm.DB) error
	UpdateProviderKey(ctx context.Context, provider schemas.ModelProvider, keyID string, key schemas.Key, tx ...*gorm.DB) error
	DeleteProviderKey(ctx context.Context, provider schemas.ModelProvider, keyID string, tx ...*gorm.DB) error
	GetProviders(ctx context.Context) ([]tables.TableProvider, error)
	GetProvider(ctx context.Context, provider schemas.ModelProvider) (*tables.TableProvider, error)
	UpdateStatus(ctx context.Context, provider schemas.ModelProvider, keyID string, status, errorMsg string) error

	// Model list cache CRUD — DB-first fast path for GET /v1/models. The row
	// (keyed by tables.ModelListCacheAll) holds the fully-aggregated response
	// across all configured providers, so /v1/models reads it without fanning
	// out to every provider. Any provider/key config write invalidates it.
	GetCachedModelList(ctx context.Context, provider string) (*tables.TableModelListCache, error)
	UpsertCachedModelList(ctx context.Context, entry *tables.TableModelListCache, tx ...*gorm.DB) error
	DeleteCachedModelList(ctx context.Context, provider string, tx ...*gorm.DB) error

	// MCP config CRUD
	GetMCPConfig(ctx context.Context) (*schemas.MCPConfig, error)
	GetMCPClientByID(ctx context.Context, id string) (*tables.TableMCPClient, error)
	GetMCPClientConfigByID(ctx context.Context, id string) (*schemas.MCPClientConfig, error)
	GetMCPClientByName(ctx context.Context, name string) (*tables.TableMCPClient, error)
	GetMCPClientByOauthConfigID(ctx context.Context, oauthConfigID string) (*tables.TableMCPClient, error)
	UpdateMCPClientOAuthConfigID(ctx context.Context, clientID string, oauthConfigID *string) error
	ClearMCPClientPendingOAuthConfig(ctx context.Context, clientID string) error
	GetMCPClientsPaginated(ctx context.Context, params MCPClientsQueryParams) ([]tables.TableMCPClient, int64, error)
	CreateMCPClientConfig(ctx context.Context, clientConfig *schemas.MCPClientConfig) error
	UpdateMCPClientConfig(ctx context.Context, id string, clientConfig *tables.TableMCPClient) error
	// UpdateMCPClientTools is a targeted column update for
	// discovered_tools_json/tool_name_mapping_json only — safe to call from
	// a periodic background tool-sync without racing a concurrent full
	// UpdateMCPClientConfig call over unrelated fields.
	UpdateMCPClientTools(ctx context.Context, clientID string, tools map[string]schemas.ChatTool, toolNameMapping map[string]string) error
	DeleteMCPClientConfig(ctx context.Context, id string) error

	// MCP library catalog (synced + org-custom)
	GetMCPLibraryPaginated(ctx context.Context, params MCPLibraryQueryParams) ([]tables.TableMCPLibrary, int64, error)
	GetMCPLibraryFilterData(ctx context.Context) (*MCPLibraryFilterData, error)
	UpsertMCPLibraryEntry(ctx context.Context, entry *tables.TableMCPLibrary, tx ...*gorm.DB) error
	// CreateCustomMCPLibraryEntry inserts an org-internal ("custom") library row.
	// Returns ErrAlreadyExists when the slug collides with an existing entry.
	CreateCustomMCPLibraryEntry(ctx context.Context, entry *tables.TableMCPLibrary) error
	// SoftDeleteMCPLibraryEntry tombstones a library row by ID (sets deleted_at)
	// so it is hidden from listings and never resurrected by the remote sync.
	SoftDeleteMCPLibraryEntry(ctx context.Context, id uint) error
	// DeleteMCPLibraryEntry removes a library row by ID, hard-deleting "custom"
	// rows (freeing their slug for re-add) and tombstoning "remote" rows.
	DeleteMCPLibraryEntry(ctx context.Context, id uint) error
	// GetProtectedMCPLibrarySlugs returns the slugs the remote sync must not
	// overwrite or recreate: custom rows and soft-deleted (tombstoned) rows.
	GetProtectedMCPLibrarySlugs(ctx context.Context) ([]string, error)

	// Vector store config CRUD
	UpdateVectorStoreConfig(ctx context.Context, config *vectorstore.Config) error
	GetVectorStoreConfig(ctx context.Context) (*vectorstore.Config, error)

	// Logs store config CRUD
	UpdateLogsStoreConfig(ctx context.Context, config *logstore.Config) error
	GetLogsStoreConfig(ctx context.Context) (*logstore.Config, error)

	// Config CRUD
	GetConfig(ctx context.Context, key string) (*tables.TableGovernanceConfig, error)
	UpdateConfig(ctx context.Context, config *tables.TableGovernanceConfig, tx ...*gorm.DB) error
	// GetComplexityAnalyzerConfig retrieves the persisted analyzer config, if configured.
	GetComplexityAnalyzerConfig(ctx context.Context) (*ComplexityAnalyzerConfig, error)
	// UpdateComplexityAnalyzerConfig persists the normalized analyzer config.
	UpdateComplexityAnalyzerConfig(ctx context.Context, config *ComplexityAnalyzerConfig, tx ...*gorm.DB) error

	// Plugins CRUD
	GetPlugins(ctx context.Context) ([]*tables.TablePlugin, error)
	GetPlugin(ctx context.Context, name string) (*tables.TablePlugin, error)
	CreatePlugin(ctx context.Context, plugin *tables.TablePlugin, tx ...*gorm.DB) error
	UpsertPlugin(ctx context.Context, plugin *tables.TablePlugin, tx ...*gorm.DB) error
	UpdatePlugin(ctx context.Context, plugin *tables.TablePlugin, tx ...*gorm.DB) error
	DeletePlugin(ctx context.Context, name string, tx ...*gorm.DB) error

	// Governance config CRUD
	GetVirtualKeys(ctx context.Context) ([]tables.TableVirtualKey, error)
	GetVirtualKeysPaginated(ctx context.Context, params VirtualKeyQueryParams) ([]tables.TableVirtualKey, int64, error)
	GetRedactedVirtualKeys(ctx context.Context, ids []string) ([]tables.TableVirtualKey, error) // leave ids empty to get all
	GetVirtualKey(ctx context.Context, id string) (*tables.TableVirtualKey, error)
	GetVirtualKeyByValue(ctx context.Context, value string) (*tables.TableVirtualKey, error)
	GetVirtualKeyQuotaByValue(ctx context.Context, value string) (*tables.TableVirtualKey, error)
	CreateVirtualKey(ctx context.Context, virtualKey *tables.TableVirtualKey, tx ...*gorm.DB) error
	UpdateVirtualKey(ctx context.Context, virtualKey *tables.TableVirtualKey, tx ...*gorm.DB) error
	DeleteVirtualKey(ctx context.Context, id string, tx ...*gorm.DB) error

	// Virtual key provider config CRUD
	GetVirtualKeyProviderConfigs(ctx context.Context, virtualKeyID string) ([]tables.TableVirtualKeyProviderConfig, error)
	CreateVirtualKeyProviderConfig(ctx context.Context, virtualKeyProviderConfig *tables.TableVirtualKeyProviderConfig, tx ...*gorm.DB) error
	ReplaceVirtualKeyProviderConfigs(ctx context.Context, virtualKeyID string, virtualKeyProviderConfigs []tables.TableVirtualKeyProviderConfig, tx *gorm.DB) error
	UpdateVirtualKeyProviderConfig(ctx context.Context, virtualKeyProviderConfig *tables.TableVirtualKeyProviderConfig, tx ...*gorm.DB) error
	DeleteVirtualKeyProviderConfig(ctx context.Context, id uint, tx ...*gorm.DB) error

	// Virtual key MCP config CRUD
	GetVirtualKeyMCPConfigs(ctx context.Context, virtualKeyID string) ([]tables.TableVirtualKeyMCPConfig, error)
	GetVirtualKeyMCPConfigsByMCPClientID(ctx context.Context, mcpClientID uint) ([]tables.TableVirtualKeyMCPConfig, error)
	GetVirtualKeyMCPConfigsByMCPClientIDs(ctx context.Context, mcpClientIDs []uint) ([]tables.TableVirtualKeyMCPConfig, error)
	GetVirtualKeyMCPConfigsByMCPClientStringIDs(ctx context.Context, clientIDs []string) ([]tables.TableVirtualKeyMCPConfig, error)
	CreateVirtualKeyMCPConfig(ctx context.Context, virtualKeyMCPConfig *tables.TableVirtualKeyMCPConfig, tx ...*gorm.DB) error
	UpdateVirtualKeyMCPConfig(ctx context.Context, virtualKeyMCPConfig *tables.TableVirtualKeyMCPConfig, tx ...*gorm.DB) error
	DeleteVirtualKeyMCPConfig(ctx context.Context, id uint, tx ...*gorm.DB) error

	// Team CRUD
	GetTeams(ctx context.Context, customerID string) ([]tables.TableTeam, error)
	GetTeamsPaginated(ctx context.Context, params TeamsQueryParams) ([]tables.TableTeam, int64, error)
	GetTeam(ctx context.Context, id string) (*tables.TableTeam, error)
	GetTeamByName(ctx context.Context, name string, customerID string) (*tables.TableTeam, error)
	GetTeamBySourceID(ctx context.Context, sourceID string) (*tables.TableTeam, error)
	CreateTeam(ctx context.Context, team *tables.TableTeam, tx ...*gorm.DB) error
	UpdateTeam(ctx context.Context, team *tables.TableTeam, tx ...*gorm.DB) error
	DeleteTeam(ctx context.Context, id string, tx ...*gorm.DB) error

	// Customer CRUD
	GetCustomers(ctx context.Context) ([]tables.TableCustomer, error)
	GetCustomersPaginated(ctx context.Context, params CustomersQueryParams) ([]tables.TableCustomer, int64, error)
	GetCustomer(ctx context.Context, id string) (*tables.TableCustomer, error)
	CreateCustomer(ctx context.Context, customer *tables.TableCustomer, tx ...*gorm.DB) error
	UpdateCustomer(ctx context.Context, customer *tables.TableCustomer, tx ...*gorm.DB) error
	DeleteCustomer(ctx context.Context, id string, tx ...*gorm.DB) error

	// Rate limit CRUD
	GetRateLimits(ctx context.Context) ([]tables.TableRateLimit, error)
	GetRateLimit(ctx context.Context, id string, tx ...*gorm.DB) (*tables.TableRateLimit, error)
	CreateRateLimit(ctx context.Context, rateLimit *tables.TableRateLimit, tx ...*gorm.DB) error
	UpdateRateLimit(ctx context.Context, rateLimit *tables.TableRateLimit, tx ...*gorm.DB) error
	UpdateRateLimits(ctx context.Context, rateLimits []*tables.TableRateLimit, tx ...*gorm.DB) error
	DeleteRateLimit(ctx context.Context, id string, tx ...*gorm.DB) error

	// Budget CRUD
	GetBudgets(ctx context.Context) ([]tables.TableBudget, error)
	GetBudget(ctx context.Context, id string, tx ...*gorm.DB) (*tables.TableBudget, error)
	CreateBudget(ctx context.Context, budget *tables.TableBudget, tx ...*gorm.DB) error
	UpdateBudget(ctx context.Context, budget *tables.TableBudget, tx ...*gorm.DB) error
	// UpdateBudgetOverride updates only the override state and returns the refreshed budget.
	//
	// A finite grant is anchored at the budget's current window boundary so every
	// cluster node derives the same remaining-cycle count from it. calendarAligned
	// must come from the owning entity (virtual key, team, customer or access
	// profile) because the budget row does not persist it, and getting it wrong
	// anchors the grant on the wrong lattice.
	UpdateBudgetOverride(ctx context.Context, id string, amount float64, mode tables.BudgetOverrideMode, cyclesTotal int, calendarAligned bool, tx ...*gorm.DB) (*tables.TableBudget, error)
	UpdateBudgets(ctx context.Context, budgets []*tables.TableBudget, tx ...*gorm.DB) error
	DeleteBudget(ctx context.Context, id string, tx ...*gorm.DB) error
	UpdateBudgetUsage(ctx context.Context, id string, currentUsage float64, tx ...*gorm.DB) error
	UpdateRateLimitUsage(ctx context.Context, id string, tokenCurrentUsage int64, requestCurrentUsage int64, tx ...*gorm.DB) error

	// Routing Rules CRUD
	GetRoutingRules(ctx context.Context) ([]tables.TableRoutingRule, error)
	GetRoutingRulesByScope(ctx context.Context, scope string, scopeID string) ([]tables.TableRoutingRule, error)
	GetRoutingRule(ctx context.Context, id string) (*tables.TableRoutingRule, error)
	GetRedactedRoutingRules(ctx context.Context, ids []string) ([]tables.TableRoutingRule, error) // leave ids empty to get all
	GetRoutingRulesPaginated(ctx context.Context, params RoutingRulesQueryParams) ([]tables.TableRoutingRule, int64, error)
	CreateRoutingRule(ctx context.Context, rule *tables.TableRoutingRule, tx ...*gorm.DB) error
	UpdateRoutingRule(ctx context.Context, rule *tables.TableRoutingRule, tx ...*gorm.DB) error
	// SyncRoutingRules applies a batch of creates and updates atomically, deferring the
	// unique-priority-per-scope check until all rules are written so that a valid permutation
	// (e.g. swapping two rules' priorities) succeeds despite a transient intermediate collision.
	SyncRoutingRules(ctx context.Context, toAdd []tables.TableRoutingRule, toUpdate []tables.TableRoutingRule, tx ...*gorm.DB) error
	DeleteRoutingRule(ctx context.Context, id string, tx ...*gorm.DB) error

	// Model config CRUD
	GetModelConfigs(ctx context.Context) ([]tables.TableModelConfig, error)
	GetModelConfigsByScopeAndScopeIDs(ctx context.Context, scope string, scopeIDs []string) ([]tables.TableModelConfig, error)
	GetProviderGovernanceModelConfigs(ctx context.Context) ([]tables.TableModelConfig, error)
	GetModelConfigsPaginated(ctx context.Context, params ModelConfigsQueryParams) ([]tables.TableModelConfig, int64, error)
	GetModelConfig(ctx context.Context, scope string, scopeID *string, modelName string, provider *string) (*tables.TableModelConfig, error)
	GetModelConfigByID(ctx context.Context, id string) (*tables.TableModelConfig, error)
	CreateModelConfig(ctx context.Context, modelConfig *tables.TableModelConfig, tx ...*gorm.DB) error
	UpdateModelConfig(ctx context.Context, modelConfig *tables.TableModelConfig, tx ...*gorm.DB) error
	UpdateModelConfigs(ctx context.Context, modelConfigs []*tables.TableModelConfig, tx ...*gorm.DB) error
	DeleteModelConfig(ctx context.Context, id string, tx ...*gorm.DB) error
	// DeleteModelConfigsForScope deletes all model configs (and their owned budgets/rate-limits) for a scope owner. Must run inside the owner-delete transaction.
	DeleteModelConfigsForScope(ctx context.Context, tx *gorm.DB, scope, scopeID string) error

	// Governance config CRUD
	GetGovernanceConfig(ctx context.Context) (*GovernanceConfig, error)

	// Auth config CRUD
	GetAuthConfig(ctx context.Context) (*AuthConfig, error)
	UpdateAuthConfig(ctx context.Context, config *AuthConfig) error

	// Proxy config CRUD
	GetProxyConfig(ctx context.Context) (*tables.GlobalProxyConfig, error)
	UpdateProxyConfig(ctx context.Context, config *tables.GlobalProxyConfig) error

	// Restart required config CRUD
	GetRestartRequiredConfig(ctx context.Context) (*tables.RestartRequiredConfig, error)
	SetRestartRequiredConfig(ctx context.Context, config *tables.RestartRequiredConfig) error
	ClearRestartRequiredConfig(ctx context.Context) error

	// Session CRUD
	GetSession(ctx context.Context, token string) (*tables.SessionsTable, error)
	GetSessionByID(ctx context.Context, id int) (*tables.SessionsTable, error)
	CreateSession(ctx context.Context, session *tables.SessionsTable) error
	DeleteSession(ctx context.Context, token string) error
	DeleteSessionByID(ctx context.Context, id int) (bool, error)
	// ListSessions lists admin/member sessions newest-first with optional kind
	// and user_id filters. Tokens are never returned by handlers; the store
	// returns the row so callers can mask identifiers safely.
	ListSessions(ctx context.Context, params SessionsQueryParams) ([]tables.SessionsTable, int64, error)
	// DeleteMemberSessionsByUserID revokes every member-kind session row
	// owned by userID (used by password change / sign-out-all-devices). Admin
	// sessions and legacy member rows with user_id NULL are left untouched.
	DeleteMemberSessionsByUserID(ctx context.Context, userID string) error
	// DeleteAdminSessionsByAdminUserID revokes every admin-kind session row
	// owned by an admin_users account (disable/reset-password/delete).
	DeleteAdminSessionsByAdminUserID(ctx context.Context, adminUserID string) error
	// RevokeAdminSessionsExcept deletes admin-kind sessions for the supplied
	// owner (nil = legacy config-admin rows with user_id NULL), skipping
	// keepSessionID. Used by "revoke other sessions".
	RevokeAdminSessionsExcept(ctx context.Context, adminUserID *string, keepSessionID int) (int64, error)
	FlushSessions(ctx context.Context) error

	// Admin-user CRUD (P5a — multi-admin accounts + RBAC). Legacy AuthConfig
	// single-admin credentials remain supported and are treated as
	// platform-admin; these rows back the admin_users table.
	GetAdminUserByID(ctx context.Context, id string) (*tables.TableAdminUser, error)
	GetAdminUserByUsername(ctx context.Context, username string) (*tables.TableAdminUser, error)
	ListAdminUsers(ctx context.Context, params AdminUserQueryParams) ([]tables.TableAdminUser, int64, error)
	CreateAdminUser(ctx context.Context, user *tables.TableAdminUser) error
	UpdateAdminUser(ctx context.Context, user *tables.TableAdminUser) error
	// UpdateAdminUserWithPlatformAdminGuard saves user while guaranteeing at
	// least one active platform-admin remains. Disabling an account also
	// revokes its admin sessions inside the same transaction.
	UpdateAdminUserWithPlatformAdminGuard(ctx context.Context, user *tables.TableAdminUser) error
	// DeleteAdminUser deletes the row, guarding the last active platform-admin
	// and revoking that account's admin sessions atomically.
	DeleteAdminUser(ctx context.Context, id string) error
	UpdateAdminUserLastLoginAt(ctx context.Context, id string, at time.Time) error

	// User CRUD (Phase 1 /temp/team — member-only login path).
	// Admin login continues to use AuthConfig.AdminUserName; this interface
	// exists so the member-login flow can look up users by email, fetch their
	// team memberships, and (in Phase 2) provision new users via invitations.
	// GetUserByID returns (nil, nil) when no such user exists so callers can
	// distinguish "missing" from "error" without an extra errors.Is check.
	GetUserByID(ctx context.Context, id string) (*tables.TableUser, error)
	// GetUserByEmail is the member-login lookup path; emails are stored
	// lowercased so callers must normalize before calling.
	GetUserByEmail(ctx context.Context, email string) (*tables.TableUser, error)
	// ListUsers returns users matching the optional status/role/search
	// filters, paginated. search is a case-insensitive substring match against
	// email/display_name (additive; empty disables the filter). Used by
	// GET /api/governance/users (admin-only user directory / invite picker).
	ListUsers(ctx context.Context, status, role, search string, limit, offset int) ([]tables.TableUser, int64, error)
	CreateUser(ctx context.Context, user *tables.TableUser) error
	UpdateUser(ctx context.Context, user *tables.TableUser) error
	// UpdateUserLastLoginAt is a targeted column update so the session
	// middleware doesn't need to read-modify-write the entire user row.
	UpdateUserLastLoginAt(ctx context.Context, id string, at time.Time) error
	// DisableUserAndRevokeSessions saves the supplied user row (status=disabled)
	// and deletes that user's member-kind sessions in one transaction. Used by
	// both the disable endpoint and the status=disabled update path so the
	// status flip and session revocation cannot diverge.
	DisableUserAndRevokeSessions(ctx context.Context, user *tables.TableUser) error
	DeleteUser(ctx context.Context, id string) error

	// Team-member CRUD (Phase 1).
	// GetTeamMembership returns a single (team_id, user_id) row, used by the
	// member portal to look up which team the user belongs to.
	GetTeamMembership(ctx context.Context, teamID, userID string) (*tables.TableTeamMember, error)
	// GetUserTeamMemberships returns every membership row for a user, used
	// by GET /api/member/me to render the member's team list.
	GetUserTeamMemberships(ctx context.Context, userID string) ([]tables.TableTeamMember, error)
	// ListTeamMembers returns every membership row in a team, used by
	// GET /api/governance/teams/:id/members (Phase 2).
	ListTeamMembers(ctx context.Context, teamID string) ([]tables.TableTeamMember, error)
	// CountActiveTeamOwners counts active memberships holding role_in_team=owner
	// in one team. Used inside the member role-update / removal transaction to
	// enforce the "last active owner cannot be demoted or removed" invariant.
	CountActiveTeamOwners(ctx context.Context, teamID string, tx ...*gorm.DB) (int64, error)
	CreateTeamMember(ctx context.Context, member *tables.TableTeamMember, tx ...*gorm.DB) error
	UpdateTeamMember(ctx context.Context, member *tables.TableTeamMember) error
	// RestoreTeamMemberForJoin reactivates an existing removed membership row
	// in place for an approved join_team request: status=active, role fixed to
	// member (join requests never mint owner/admin), joined_at refreshed to the
	// approval time, updated_at bumped. The historical row (and its ID) survives
	// so usage attribution is preserved. Returns ErrNotFound when no row matches.
	RestoreTeamMemberForJoin(ctx context.Context, teamID, userID string, joinedAt time.Time, tx ...*gorm.DB) error
	// UpdateTeamMemberRole changes only role_in_team on the (team_id, user_id)
	// row and bumps updated_at. Returns ErrNotFound when no row matches. The
	// role enum is validated by the caller because a targeted column update
	// bypasses TableTeamMember.BeforeSave.
	UpdateTeamMemberRole(ctx context.Context, teamID, userID, role string, tx ...*gorm.DB) error
	// UpdateTeamMemberStatus changes only status on the (team_id, user_id) row.
	// Offboarding uses status='removed' (soft delete) so historical usage keeps
	// its attribution; the row is never deleted for that flow. Returns
	// ErrNotFound when no row matches.
	UpdateTeamMemberStatus(ctx context.Context, teamID, userID, status string, tx ...*gorm.DB) error
	// DeactivateTeamMemberScopedVirtualKeys flips is_active=false for every VK
	// owned by userID whose governance scope is teamID (scope_team_id = teamID).
	// It returns the affected VK IDs. Used when a member leaves a team so their
	// keys stop consuming the team's shared quota. The member's user-scoped
	// model configs (their personal quota) are deliberately untouched.
	DeactivateTeamMemberScopedVirtualKeys(ctx context.Context, teamID, userID string, tx ...*gorm.DB) ([]string, error)
	// DeleteTeamMember hard-deletes the (team_id, user_id) row. Prefer
	// UpdateTeamMemberStatus(..., "removed") for offboarding.
	DeleteTeamMember(ctx context.Context, teamID, userID string) error

	// Invitation CRUD (Phase 2). The token is the random half of the link;
	// admin generates it, invitee accepts it. ListInvitations is
	// paginated by status so the admin UI can render "pending" separately
	// from "accepted / expired / revoked".
	CreateInvitation(ctx context.Context, inv *tables.TableInvitation) error
	GetInvitationByToken(ctx context.Context, token string) (*tables.TableInvitation, error)
	GetInvitationByID(ctx context.Context, id string) (*tables.TableInvitation, error)
	ListInvitations(ctx context.Context, teamID, status string, limit, offset int) ([]tables.TableInvitation, int64, error)
	// ListTeamInvitationsByEmail returns team_invite invitations addressed to
	// one normalized email address (the member inbox). Password-reset rows are
	// excluded even when the email matches. status uses the same effective
	// semantics as ListInvitations ("", pending, expired, accepted, declined,
	// revoked). It returns (rows, filteredTotal, pendingCount, error) where
	// pendingCount counts usable pending rows regardless of the status filter.
	ListTeamInvitationsByEmail(ctx context.Context, email, status string, limit, offset int) ([]tables.TableInvitation, int64, int64, error)
	// ListExpiringTeamInvitations pages usable pending team_invite rows whose
	// expires_at is in (now, cutoff], keyset-ordered by id ascending (id >
	// afterID). Security columns only: the token is deliberately not selected.
	// Used by the invitation expiry reminder sidekiq job.
	ListExpiringTeamInvitations(ctx context.Context, now, cutoff time.Time, afterID string, limit int) ([]tables.TableInvitation, error)
	// GetTeamInvitationCounts returns effective team_invite counts for one
	// team: usable pending, pending expiring within (now, cutoff], and
	// effective expired (persisted expired + past-expiry pending). Used by the
	// team workspace onboarding pipeline aggregate.
	GetTeamInvitationCounts(ctx context.Context, teamID string, now, cutoff time.Time) (pending, expiringSoon, expired int64, err error)
	UpdateInvitation(ctx context.Context, inv *tables.TableInvitation) error
	// AcceptInvitationTx applies one TEAM invitation acceptance atomically:
	// resolve-or-create the user, upsert the team_members row, cancel any
	// pending join_team requests for the same user/team, and burn the token in
	// a single transaction. Password-reset tokens are rejected with
	// ErrInvitationNotUsable. Existing active users are never overwritten:
	// the caller must prove ownership (ExistingAccountConfirmed) and the
	// password hash/sessions are preserved. Pending/new users follow the
	// password-setting path and revoke stale member sessions.
	//
	// Returns ErrInvitationNotFound / ErrInvitationNotUsable (both map to 410
	// Gone at the handler layer), ErrUserDisabled (409), and
	// ErrExistingAccountVerificationRequired (400) when an active account is
	// not verified. If an active membership's role would change, the
	// last-active-owner guard runs inside the same transaction (ErrLastTeamOwner).
	AcceptInvitationTx(ctx context.Context, in AcceptInvitationInput) (*AcceptInvitationOutput, error)
	// AcceptPasswordResetTx applies one password_reset token atomically:
	// update the target user's password hash, keep role/status semantics
	// (disabled rejected; pending/active become active), revoke that user's
	// member sessions, and burn the token. Team invitations can never be
	// accepted through this path and team_members is never touched.
	AcceptPasswordResetTx(ctx context.Context, in AcceptPasswordResetInput) (*AcceptPasswordResetOutput, error)
	// RotateInvitationToken re-issues a pending team invitation link atomically:
	// rotates the token, resets expires_at to now+DefaultInvitationTTL, keeps
	// status pending, supersedes any other pending team invite for the same
	// team+email, and bumps updated_at. Password-reset tokens are rejected.
	// Returns ErrInvitationNotFound (404) when the row doesn't match teamID+invID,
	// and ErrInvitationNotUsable (409) when the invitation is no longer pending.
	RotateInvitationToken(ctx context.Context, teamID, invID string, now time.Time) (*tables.TableInvitation, error)
	// DeclineInvitation marks a usable pending TEAM invitation as declined
	// inside a transaction, under a row lock. Password-reset tokens are rejected
	// with ErrInvitationNotUsable. Returns ErrInvitationNotFound or
	// ErrInvitationNotUsable (both map to 410 Gone at the handler layer).
	DeclineInvitation(ctx context.Context, token string, now time.Time) (*tables.TableInvitation, error)
	// DeclinePasswordReset marks a usable pending password_reset token as
	// declined. Team invitation tokens are rejected with ErrInvitationNotUsable.
	DeclinePasswordReset(ctx context.Context, token string, now time.Time) (*tables.TableInvitation, error)

	// KeyRequest CRUD (Phase 2). Approval happens at the handler layer
	// where admin manually creates the VK; the row here is just the audit
	// trail that names the resulting virtual_key_id.
	CreateKeyRequest(ctx context.Context, req *tables.TableKeyRequest) error
	GetKeyRequestByID(ctx context.Context, id string) (*tables.TableKeyRequest, error)
	ListKeyRequests(ctx context.Context, status, kind, userID, teamID string, limit, offset int) ([]tables.TableKeyRequest, int64, error)
	UpdateKeyRequest(ctx context.Context, req *tables.TableKeyRequest, tx ...*gorm.DB) error

	// DisableUserVKeys flips every active VK owned by the given user to
	// is_active=false (used by the offboarding flow in flows.md §4). It
	// does NOT touch provider keys — provider keys remain under admin
	// centralized control, matching the boundary in §5.1.
	DisableUserVKeys(ctx context.Context, userID string) ([]string, error)
	// ListVirtualKeysByUserID returns the (lightweight) VK summary for a
	// single user — used by GET /api/governance/users/:id so the admin
	// UI can render "VKs this user owns" without exposing VK secrets or
	// the provider key details they reference.
	ListVirtualKeysByUserID(ctx context.Context, userID string, limit, offset int) ([]tables.TableVirtualKey, int64, error)

	// TouchVirtualKeyLastUsedAt bulk-updates governance_virtual_keys.last_used_at
	// = now for the given VK ids. Powers the US24 idle-VK report: the
	// sidekiq job queries the log store for VKs touched since the last
	// sweep, then calls this to refresh the column in one round-trip.
	TouchVirtualKeyLastUsedAt(ctx context.Context, ids []string) (int64, error)

	// ListIdleVirtualKeys returns VKs whose last_used_at is NULL or older
	// than the threshold. NULL means "never used" — surfaced alongside
	// timed-out rows so a brand-new key the admin never shared still
	// shows up on the first scan. Ordered longest-idle first.
	ListIdleVirtualKeys(ctx context.Context, threshold time.Time, limit, offset int, filter IdleVirtualKeyFilter) ([]tables.TableVirtualKey, int64, error)

	// Temp token CRUD
	CreateTempToken(ctx context.Context, token *tables.TempToken, tx ...*gorm.DB) error
	GetTempTokenByHash(ctx context.Context, tokenHash string) (*tables.TempToken, error)
	// DeleteTempTokensByResourceID removes every row matching (scope, resource_id).
	// Used by lifecycle owners (e.g. OAuth provider on flow termination) to burn
	// the link as soon as the work it authorized is finished.
	DeleteTempTokensByResourceID(ctx context.Context, scope, resourceID string, tx ...*gorm.DB) (int64, error)
	DeleteExpiredTempTokens(ctx context.Context, before time.Time) (int64, error)

	// Model pricing CRUD
	GetModelPrices(ctx context.Context) ([]tables.TableModelPricing, error)
	UpsertModelPrices(ctx context.Context, pricing *tables.TableModelPricing, tx ...*gorm.DB) error
	UpsertModelPricesBatch(ctx context.Context, pricing []tables.TableModelPricing, tx ...*gorm.DB) error
	DeleteModelPrices(ctx context.Context, tx ...*gorm.DB) error

	// DeleteModelPrice deletes the pricing rows keyed by (model, provider).
	// Returns the number of rows deleted (0 = no such pricing row, which
	// callers must surface as a validation error).
	DeleteModelPrice(ctx context.Context, model, provider string, tx ...*gorm.DB) (int64, error)

	// RenameModelPrice renames every pricing row keyed by (model, provider) to
	// newModel. Callers must verify (newModel, provider) has no existing rows
	// first so the (model, provider, mode) unique index is not violated.
	// Returns the number of rows renamed.
	RenameModelPrice(ctx context.Context, model, provider, newModel string, tx ...*gorm.DB) (int64, error)

	// UpsertModelPricingAttributes writes only the additional_attributes column
	// on the pricing rows keyed by (model, provider). Returns the number of
	// rows updated; 0 means no such pricing row exists.
	UpsertModelPricingAttributes(ctx context.Context, model, provider string, attrs map[string]string, tx ...*gorm.DB) (int64, error)

	// Governance pricing overrides CRUD
	GetPricingOverrides(ctx context.Context, filters PricingOverrideFilters) ([]tables.TablePricingOverride, error)
	GetPricingOverridesPaginated(ctx context.Context, params PricingOverridesQueryParams) ([]tables.TablePricingOverride, int64, error)
	GetPricingOverrideByID(ctx context.Context, id string) (*tables.TablePricingOverride, error)
	CreatePricingOverride(ctx context.Context, override *tables.TablePricingOverride, tx ...*gorm.DB) error
	UpdatePricingOverride(ctx context.Context, override *tables.TablePricingOverride, tx ...*gorm.DB) error
	DeletePricingOverride(ctx context.Context, id string, tx ...*gorm.DB) error

	// Standard-prices (Phase 4 cost-allocation D7) — the team ledger's
	// versioned price book. Reports pick the active row per (provider,
	// model, request time); admin edits append a new effective_from row.
	ListStandardPrices(ctx context.Context, params StandardPriceQueryParams) ([]tables.TableStandardPrice, int64, error)
	GetStandardPriceByID(ctx context.Context, id string) (*tables.TableStandardPrice, error)
	GetActiveStandardPrice(ctx context.Context, provider, model string, at time.Time) (*tables.TableStandardPrice, error)
	FindStandardPriceVersion(ctx context.Context, provider, model string, effectiveFrom time.Time) (*tables.TableStandardPrice, error)
	ListActiveStandardPrices(ctx context.Context, at time.Time) ([]tables.TableStandardPrice, error)
	CreateStandardPrice(ctx context.Context, row *tables.TableStandardPrice) error
	BulkCreateStandardPrices(ctx context.Context, rows []tables.TableStandardPrice) error
	DeleteStandardPrice(ctx context.Context, id string) error

	// Team-pricing-profiles — per-team overrides (mode=standard/actual,
	// margin_multiplier). Defaults are implicit when the row is absent.
	ListTeamPricingProfiles(ctx context.Context) ([]tables.TableTeamPricingProfile, error)
	GetTeamPricingProfile(ctx context.Context, teamID string) (*tables.TableTeamPricingProfile, error)
	UpsertTeamPricingProfile(ctx context.Context, row *tables.TableTeamPricingProfile) error
	DeleteTeamPricingProfile(ctx context.Context, teamID string) error

	// Billing-reconciliations (Phase 5 cost-allocation §6) — calibration
	// batches pairing gateway Σactual against provider Σactual. The handler
	// side never reads items directly except through the parent batch id,
	// so Get/Update only need to surface the parent row. Items are written
	// in one go from the calibration job.
	ListReconciliations(ctx context.Context, params ReconciliationQueryParams) ([]tables.TableBillingReconciliation, int64, error)
	GetReconciliationByID(ctx context.Context, id string) (*tables.TableBillingReconciliation, error)
	ListReconciliationItems(ctx context.Context, reconciliationID string) ([]tables.TableBillingReconItem, error)
	CreateReconciliation(ctx context.Context, row *tables.TableBillingReconciliation, items []tables.TableBillingReconItem) error
	UpdateReconciliation(ctx context.Context, row *tables.TableBillingReconciliation) error
	FindReusableReconciliation(ctx context.Context, provider string, start, end time.Time) (*tables.TableBillingReconciliation, error)
	ReplaceReconciliationItemsTx(ctx context.Context, batch *tables.TableBillingReconciliation, items []tables.TableBillingReconItem) error
	// ApplyReconciliationTx commits a calibration batch atomically: the
	// corrected datasheet rows and the batch's `applied` status flip land in
	// one transaction, so a mid-flight failure can never leave the price book
	// half re-priced with the batch still readable as `matched` (which would
	// let a retry compound the multiplicative correction).
	//
	// Returns ErrReconciliationAlreadyApplied when the batch was already
	// applied — including when a concurrent apply won the row lock first.
	ApplyReconciliationTx(ctx context.Context, row *tables.TableBillingReconciliation, correctedRows []tables.TableModelPricing) error

	// Team-model-policies (Phase 6 / D6) — per-team allow/deny lists used as
	// the upper bound on what any of the team's VKs can call. List returns
	// every policy for the team so the admin UI can render the full table;
	// GetByTeamProvider is the resolver's hot path lookup.
	ListTeamModelPolicies(ctx context.Context, teamID string) ([]tables.TableTeamModelPolicy, error)
	GetTeamModelPolicy(ctx context.Context, teamID, provider string) (*tables.TableTeamModelPolicy, error)
	UpsertTeamModelPolicy(ctx context.Context, policy *tables.TableTeamModelPolicy) error
	DeleteTeamModelPolicy(ctx context.Context, teamID, provider string) error

	// Team-member quotas (D5): team-scoped per-member spending limits stored in
	// team_member_quotas. Usage/window state is runtime-owned by the governance
	// store; config writes here preserve current_usage/last_reset.
	GetTeamMemberQuotas(ctx context.Context) ([]tables.TableTeamMemberQuota, error)
	GetTeamMemberQuota(ctx context.Context, teamID, userID string) (*tables.TableTeamMemberQuota, error)
	ListTeamMemberQuotasByTeam(ctx context.Context, teamID string) ([]tables.TableTeamMemberQuota, error)
	ListTeamMemberQuotasByUser(ctx context.Context, userID string) ([]tables.TableTeamMemberQuota, error)
	CreateTeamMemberQuota(ctx context.Context, quota *tables.TableTeamMemberQuota, tx ...*gorm.DB) error
	UpdateTeamMemberQuota(ctx context.Context, quota *tables.TableTeamMemberQuota, tx ...*gorm.DB) error
	UpsertTeamMemberQuotaConfig(ctx context.Context, quota *tables.TableTeamMemberQuota) (*tables.TableTeamMemberQuota, error)
	UpdateTeamMemberQuotaUsage(ctx context.Context, id string, currentUsage float64, lastReset time.Time, tx ...*gorm.DB) error
	DeleteTeamMemberQuota(ctx context.Context, teamID, userID string) error

	// Persistent audit logs (append-only). Query methods never mutate rows.
	CreateAuditLog(ctx context.Context, entry *tables.TableAuditLog) error
	GetAuditLogByID(ctx context.Context, id string) (*tables.TableAuditLog, error)
	ListAuditLogs(ctx context.Context, params AuditLogQueryParams) ([]tables.TableAuditLog, int64, error)
	// DeleteAuditLogsBefore deletes at most `limit` audit rows whose
	// created_at is strictly before the cutoff. Bounded batches keep the
	// opt-in retention cleanup job lock-friendly on SQLite and PostgreSQL.
	DeleteAuditLogsBefore(ctx context.Context, before time.Time, limit int) (int64, error)

	// In-app notifications (D4). Member queries always hardcode
	// audience='user' AND user_id=<session user>; admin queries filter
	// audience='admin'. Read-state mutations only touch rows owned by the
	// caller's audience/user scope.
	CreateNotification(ctx context.Context, notification *tables.TableNotification) error
	CreateNotifications(ctx context.Context, notifications []tables.TableNotification) error
	ListNotifications(ctx context.Context, params NotificationListParams) ([]tables.TableNotification, int64, error)
	CountUnreadNotifications(ctx context.Context, audience, userID string) (int64, error)
	MarkNotificationRead(ctx context.Context, id, audience, userID string, readAt time.Time) (bool, error)
	MarkAllNotificationsRead(ctx context.Context, audience, userID string, readAt time.Time) (int64, error)
	NotificationTargetExists(ctx context.Context, kind, audience, userID, targetID string) (bool, error)
	// ListExpiringVirtualKeys pages active virtual keys whose expires_at is
	// non-null and <= cutoff, keyset-ordered by id ascending (id > afterID).
	// Used by the daily expiry-reminder sidekiq job.
	ListExpiringVirtualKeys(ctx context.Context, cutoff time.Time, afterID string, limit int) ([]tables.TableVirtualKey, error)
	// Retention helpers. Return the number of deleted rows. The *Before
	// helpers delete every matching row; the *BeforeBatch variants delete at
	// most `limit` rows per call (bounded small transactions, used by the
	// opt-in audit/notification retention cleanup job).
	DeleteNotificationsByTeamBefore(ctx context.Context, teamID string, before time.Time) (int64, error)
	DeleteNotificationsBefore(ctx context.Context, before time.Time) (int64, error)
	DeleteNotificationsBeforeBatch(ctx context.Context, before time.Time, limit int) (int64, error)

	// External notification deliveries (P4b2): durable queue/history for
	// opt-in SMTP/Slack alert channels. Rows never store credentials or URLs.
	CreateExternalNotificationDelivery(ctx context.Context, delivery *tables.TableExternalNotificationDelivery) error
	UpdateExternalNotificationDelivery(ctx context.Context, delivery *tables.TableExternalNotificationDelivery) error
	GetExternalNotificationDeliveryByID(ctx context.Context, id string) (*tables.TableExternalNotificationDelivery, error)
	ListDueExternalNotificationDeliveries(ctx context.Context, now time.Time, limit int) ([]tables.TableExternalNotificationDelivery, error)
	ListExternalNotificationDeliveries(ctx context.Context, params ExternalNotificationDeliveriesQueryParams) ([]tables.TableExternalNotificationDelivery, int64, error)
	ListExternalNotificationDeliveriesByEventIDs(ctx context.Context, eventIDs []string) (map[string][]tables.TableExternalNotificationDelivery, error)

	// Model parameters
	GetModelParameters(ctx context.Context) ([]tables.TableModelParameters, error)
	GetModelParametersByModel(ctx context.Context, model string) (*tables.TableModelParameters, error)
	UpsertModelParameters(ctx context.Context, params *tables.TableModelParameters, tx ...*gorm.DB) error
	UpsertModelParametersBatch(ctx context.Context, params []tables.TableModelParameters, tx ...*gorm.DB) error

	// Key management
	GetKeysByIDs(ctx context.Context, ids []string) ([]tables.TableKey, error)
	GetKeysByProvider(ctx context.Context, provider string) ([]tables.TableKey, error)
	GetAllRedactedKeys(ctx context.Context, ids []string) ([]schemas.Key, error) // leave ids empty to get all

	// Generic transaction manager
	ExecuteTransaction(ctx context.Context, fn func(tx *gorm.DB) error) error

	// TryAcquireLock attempts to insert a lock row. Returns true if the lock was acquired.
	// If the lock already exists and is not expired, returns false.
	TryAcquireLock(ctx context.Context, lock *tables.TableDistributedLock) (bool, error)

	// GetLock retrieves a lock by its key. Returns nil if the lock doesn't exist.
	GetLock(ctx context.Context, lockKey string) (*tables.TableDistributedLock, error)

	// UpdateLockExpiry updates the expiration time for an existing lock.
	// Only succeeds if the holder ID matches the current lock holder.
	UpdateLockExpiry(ctx context.Context, lockKey, holderID string, expiresAt time.Time) error

	// ReleaseLock deletes a lock if the holder ID matches.
	// Returns true if the lock was released, false if it wasn't held by the given holder.
	ReleaseLock(ctx context.Context, lockKey, holderID string) (bool, error)

	// CleanupExpiredLockByKey atomically deletes a specific lock only if it has expired.
	// Returns true if an expired lock was deleted, false if the lock doesn't exist or hasn't expired.
	CleanupExpiredLockByKey(ctx context.Context, lockKey string) (bool, error)

	// CleanupExpiredLocks removes all locks that have expired.
	// Returns the number of locks cleaned up.
	CleanupExpiredLocks(ctx context.Context) (int64, error)

	// OAuth config CRUD
	GetOauthConfigByID(ctx context.Context, id string) (*tables.TableOauthConfig, error)
	GetOauthConfigsByIDs(ctx context.Context, ids []string) (map[string]*tables.TableOauthConfig, error)
	CreateOauthConfig(ctx context.Context, config *tables.TableOauthConfig) error
	UpdateOauthConfig(ctx context.Context, config *tables.TableOauthConfig, tx ...*gorm.DB) error

	// OAuth token CRUD. TableMCPOauthToken now holds every holder of an MCP
	// OAuth credential (auth_mode 'shared' | 'user' | 'vk' | 'session' | 'admin'),
	// not just the shared-client credential the method names below still imply.
	//
	// GetOauthTokenByID is not filtered by auth_mode: callers always feed it
	// an ID already resolved from a trusted internal lookup (a token row just
	// loaded, or GetSharedOauthTokenByConfigID's result), never an arbitrary
	// externally-sourced ID — a primary-key lookup, already unambiguous. An
	// auth_mode filter here would be inert, unlike GetOauthUserTokenByID
	// below, which a caller does feed an arbitrary externally-sourced ID.
	GetOauthTokenByID(ctx context.Context, id string) (*tables.TableMCPOauthToken, error)
	// GetSharedOauthTokenByConfigID resolves the single shared-mode token row
	// for a config, the replacement for the retired TableOauthConfig.TokenID
	// FK shortcut. Not filtered by status — callers that only want a usable
	// credential (GetAccessToken) check token.Status themselves; RevokeToken
	// needs to reach the row regardless of status to delete it. Returns
	// (nil, nil) when no shared token exists for this config.
	GetSharedOauthTokenByConfigID(ctx context.Context, oauthConfigID string) (*tables.TableMCPOauthToken, error)
	// GetAdminOauthTokenByMCPClientID is GetSharedOauthTokenByConfigID's
	// admin-mode counterpart — resolves the retained bootstrap-verification
	// token for a per-user client's periodic tool-discovery refresh. Keyed
	// by mcp_client_id because every admin row carries it, whether or not
	// the credential has an oauth_configs template behind it. Not filtered
	// by status. Returns (nil, nil) when no admin row exists.
	GetAdminOauthTokenByMCPClientID(ctx context.Context, mcpClientID string) (*tables.TableMCPOauthToken, error)
	// GetAdminOauthTokensByMCPClientIDs is GetAdminOauthTokenByMCPClientID's
	// batch counterpart: resolves the retained admin-mode token row for each
	// of the given MCP client IDs in one query, keyed by MCPClientID. Not
	// filtered by status; clients with no admin row are absent from the map.
	GetAdminOauthTokensByMCPClientIDs(ctx context.Context, mcpClientIDs []string) (map[string]*tables.TableMCPOauthToken, error)
	// PromoteSharedOauthTokenToAdmin transactionally installs the config's
	// fresh shared-mode token as the retained admin-mode discovery credential
	// for mcpClientID: if an admin row already exists its credential fields
	// are replaced in place (preserving ID and CreatedAt) and the shared row
	// is deleted; otherwise the shared row is retagged to auth_mode='admin'.
	// Errors if the shared row is missing or not status='active'.
	PromoteSharedOauthTokenToAdmin(ctx context.Context, oauthConfigID, mcpClientID string) error
	// GetExpiringOauthTokens is filtered to authModes via `auth_mode IN
	// (...)`. Backs OAuthTokenRefreshWorker, whose AuthModes field decides which
	// holder types get proactive background refresh (defaults to shared +
	// admin — other per-user tokens otherwise refresh lazily/inline on
	// lookup via GetOauthUserTokenByMode).
	GetExpiringOauthTokens(ctx context.Context, before time.Time, authModes []string) ([]*tables.TableMCPOauthToken, error)
	// CreateOauthToken creates or replaces an MCP OAuth token row, any
	// auth_mode alike (shared/user/vk/session/admin). Upserts by looking up
	// any existing row for the same binding (mcp_client_id alone for shared
	// and admin; identity column + mcp_client_id for per-identity modes) and
	// reusing its ID, matching this table's partial unique indexes. Was two separate
	// methods (a plain-insert CreateOauthToken for the shared flow, an
	// upserting CreateOauthUserToken for per-identity) until the shared flow
	// gained its own upsert need too: reauthorizing an already-authorized
	// shared client must update its existing token row, not insert a
	// duplicate. Accepts an optional caller-supplied transaction (tx) so it
	// can participate atomically in a larger operation (e.g. CompleteOAuthFlow
	// linking the new/updated token to its oauth_config in the same
	// transaction) instead of always committing on its own.
	CreateOauthToken(ctx context.Context, token *tables.TableMCPOauthToken, tx ...*gorm.DB) error
	UpdateOauthToken(ctx context.Context, token *tables.TableMCPOauthToken) error
	// RefreshOauthTokenFieldsIfActive persists a successful refresh's new
	// access_token/refresh_token/expires_at/last_refreshed_at onto the row
	// with the given id, but ONLY while the row is still 'active' AND its
	// stored refresh_token still equals expectedPriorRefreshToken (the value
	// the caller read and redeemed upstream before this call) — a targeted,
	// compare-and-swap column update, not a full-row Save, so it can't
	// clobber either (a) a status a concurrent credential rotation
	// (RotateMCPOAuthConfig) already flipped to 'needs_reauth', or (b) a
	// newer refresh_token a different, concurrently-running refresh of this
	// same row (typically from another cluster node, since nothing today
	// prevents two nodes from independently redeeming the same refresh_token
	// upstream) already wrote, while this refresh's network round-trip was
	// in flight. Returns updated=false (no error) when either guard failed
	// to hold at write time; the caller must treat that as its own refresh
	// having lost the race rather than a successful one — its freshly
	// redeemed credentials must be discarded, not retried, since the
	// refresh_token they were redeemed against is no longer the row's live
	// one.
	RefreshOauthTokenFieldsIfActive(ctx context.Context, id string, expectedPriorRefreshToken, accessToken, refreshToken string, expiresAt *time.Time, lastRefreshedAt time.Time) (updated bool, err error)
	DeleteOauthToken(ctx context.Context, id string) error
	// DeleteSharedOauthTokensByConfigID deletes every auth_mode='shared' row
	// for oauthConfigID, not just the one GetSharedOauthTokenByConfigID would
	// pick. Used to guarantee revocation and shared-flow re-completion can't
	// leave a duplicate row behind (see GetSharedOauthTokenByConfigID's doc
	// comment for why more than one can otherwise exist).
	DeleteSharedOauthTokensByConfigID(ctx context.Context, oauthConfigID string, tx ...*gorm.DB) error

	// Flow-row CRUD (mcp_oauth_flows / TableMCPOauthFlow). Method names keep
	// their historical "OauthUserSession" naming even though the backing
	// table now also carries FlowMode='admin' rows — same convention PR1
	// used for the token-table merge (GetOauthTokenByID etc. kept their
	// names when retargeted to the unified table).
	GetOauthUserSessionByID(ctx context.Context, id string) (*tables.TableMCPOauthFlow, error)
	// GetOauthFlowByID is GetOauthUserSessionByID's admin-mode counterpart:
	// looks up a flow_mode='admin' row by its own ID. See GetOauthUserSessionByID's
	// implementation doc for why these stay separate (a per-user-facing
	// caller-supplied-ID lookup must never reach an admin-mode row).
	GetOauthFlowByID(ctx context.Context, id string) (*tables.TableMCPOauthFlow, error)
	// GetOauthUserSessionByState is a non-mutating lookup by state, any
	// status or flow_mode. Unlike ClaimOauthUserSessionByState /
	// ClaimOauthFlowByState it does not gate on status='pending' or flip it
	// to 'claiming' — used by callback-error handling, which only needs to
	// classify the flow and mark it failed, not consume it.
	GetOauthUserSessionByState(ctx context.Context, state string) (*tables.TableMCPOauthFlow, error)
	// ClaimOauthUserSessionByState atomically claims a pending per-identity
	// flow row (flow_mode IN ('user','vk','session')) by its state token.
	// Scoped away from flow_mode='admin' so it can never claim the row an
	// in-flight ClaimOauthFlowByState call is targeting on the same table.
	ClaimOauthUserSessionByState(ctx context.Context, state string) (*tables.TableMCPOauthFlow, error)
	// ClaimOauthFlowByState is ClaimOauthUserSessionByState's admin-mode
	// counterpart: atomically claims a pending flow_mode='admin' row by
	// state. The two claim methods partition the table by flow_mode, so a
	// given state can only ever be claimed by one of them.
	ClaimOauthFlowByState(ctx context.Context, state string) (*tables.TableMCPOauthFlow, error)
	// GetOauthUserSessionByModeIdentityAndMCPClient returns the canonical flow
	// row for an (identity, mcp_client) binding. Used at flow-init time as the
	// single source of truth: reauth updates this row in place rather than
	// inserting a new one. Returns (nil, nil) when no row exists.
	GetOauthUserSessionByModeIdentityAndMCPClient(ctx context.Context, mode schemas.MCPAuthMode, identity, mcpClientID string) (*tables.TableMCPOauthFlow, error)
	CreateOauthUserSession(ctx context.Context, session *tables.TableMCPOauthFlow) error
	UpdateOauthUserSession(ctx context.Context, session *tables.TableMCPOauthFlow) error

	// Per-user OAuth token CRUD. These operate on the same TableMCPOauthToken /
	// oauth_tokens rows as the shared-token methods above, scoped to
	// auth_mode IN ('user','vk','session') so a 'shared' row can never be
	// read, mutated, or deleted through a per-user code path.
	//
	// GetOauthUserTokenByMode looks up the active token row keyed by a single
	// identity dimension. Filters status='active'. identity is the user ID for
	// AuthModeUser, the VK row ID for AuthModeVK, and the session ID for
	// AuthModeSession.
	GetOauthUserTokenByMode(ctx context.Context, mode schemas.MCPAuthMode, identity, mcpClientID string) (*tables.TableMCPOauthToken, error)
	UpdateOauthUserToken(ctx context.Context, token *tables.TableMCPOauthToken) error
	DeleteOauthUserToken(ctx context.Context, id string) error
	// DeleteOauthUserSession hard-deletes a single flow row by primary key.
	// Used by CompleteUserOAuthFlow on terminal transitions so completed,
	// failed, and expired-at-completion flows don't accumulate. The UI
	// treats 404 on flow-detail as "expired or completed".
	DeleteOauthUserSession(ctx context.Context, id string) error
	// DeleteOauthUserSessionsByModeIdentityAndMCPClient hard-deletes any flow
	// rows matching the given identity column + MCP client. Used by revoke
	// across all auth modes so subsequent OAuth init starts from a clean slate.
	DeleteOauthUserSessionsByModeIdentityAndMCPClient(ctx context.Context, mode schemas.MCPAuthMode, identity, mcpClientID string) error
	// MarkOauthUserTokenNeedsReauthByID flips status to 'needs_reauth' on a
	// single token row, regardless of auth_mode ('shared' included). Called
	// by the unified refresh function when the upstream credential is
	// permanently rejected: the row stays (preserves audit + binding for
	// re-auth), but is filtered from active lookups so the next
	// inference/access triggers a fresh OAuth flow that upserts (per-identity)
	// or reauthorizes (shared) the row back to 'active'. Despite the
	// "UserToken" name (kept for historical continuity with the other
	// per-user-named methods on this merged table, see GetOauthUserTokenByMode's
	// comment), this is not scoped away from 'shared' — the tokenID handed in
	// always comes from an internal lookup already, never an arbitrary
	// caller-supplied ID.
	MarkOauthUserTokenNeedsReauthByID(ctx context.Context, tokenID string) error
	// MarkTokensNeedsReauthByConfigID flips status to 'needs_reauth' on every
	// token row bound to an OAuth config in one bulk UPDATE, with no
	// auth_mode filter — rotating an oauth_configs row's client_id/client_secret
	// invalidates every existing holder's cached credential (shared, per-user,
	// vk, session, admin alike), not just the shared one.
	MarkTokensNeedsReauthByConfigID(ctx context.Context, oauthConfigID string, tx ...*gorm.DB) error
	// MarkAdminExchangeTokenNeedsReauthByMCPClientID flips status to
	// 'needs_reauth' on a token_exchange client's retained admin bootstrap
	// credential (auth_mode='admin', mcp_client_id=<id>, oauth_config_id='' —
	// token_exchange rows have no oauth_configs template, unlike
	// per_user_oauth's admin row, so this is keyed by MCP client rather than
	// oauth_config_id the way MarkTokensNeedsReauthByConfigID is). Called
	// when an admin edits a token_exchange client's audience/client_id/
	// client_secret/scopes/authorization_server_url. Unlike OAuth rotation,
	// there is no per-user row to cascade to: end-user exchanged tokens are
	// cached in-memory only, never persisted (see GetExchangedAccessToken's
	// doc comment) — the admin row is the only persisted state a
	// token_exchange config edit can invalidate.
	MarkAdminExchangeTokenNeedsReauthByMCPClientID(ctx context.Context, mcpClientID string) error
	// RotateMCPOAuthConfig updates every field of an oauth_configs row in
	// place when ANY of them differs from what's stored (client_id,
	// client_secret, authorize_url, token_url, registration_url, resource,
	// scopes), and — only when something actually changed — cascades every
	// token bound to that config to needs_reauth in the same transaction,
	// regardless of which auth_mode holds it. Shared by the
	// update-MCP-client API handler and the config.json sync path so OAuth
	// config changes behave identically from both entry points. Returns
	// whether a rotation actually happened.
	RotateMCPOAuthConfig(ctx context.Context, existingOauthConfig *tables.TableOauthConfig, fields MCPOAuthConfigFields) (bool, error)
	// GetOauthUserTokenByID looks up a single per-user token row by primary
	// key. Returns nil, nil when not found. Unlike GetOauthTokenByID above,
	// this DOES filter to auth_mode IN ('user','vk','session'): the sessions
	// handler feeds this an ID taken directly from a URL path parameter
	// (POST /api/mcp/sessions/{id}/reauth, DELETE /api/mcp/sessions/{id})
	// and then dispatches on the returned row's AuthMode to decide how to
	// re-authenticate or revoke it — a caller-supplied ID that happened to
	// belong to a 'shared' row would otherwise be readable (and, downstream,
	// revocable) through an endpoint that's scoped to per-user credentials
	// only. Primary-key uniqueness alone isn't enough here because the
	// vulnerability isn't ambiguity, it's a per-user-only caller getting
	// handed a row it never should have matched.
	GetOauthUserTokenByID(ctx context.Context, id string) (*tables.TableMCPOauthToken, error)
	// ListOauthUserTokens returns token rows matching the supplied filters,
	// regardless of status. The sessions UI renders all three states
	// (active / orphaned / needs_reauth) with distinct affordances, so
	// hiding any of them by default would only break the user's ability
	// to act on rows that need their attention; status filtering is the
	// caller's responsibility via params.Statuses. Runtime token lookups
	// apply their own status='active' filter and don't go through this
	// method. Always excludes auth_mode='shared' so shared credentials never
	// leak into the per-identity sessions UI.
	ListOauthUserTokens(ctx context.Context, params MCPSessionsFilterParams) ([]tables.TableMCPOauthToken, error)
	// ListPendingOauthUserSessions returns pending OAuth flow rows matching
	// the supplied filters. Companion to ListOauthUserTokens for the admin
	// view. Always restricted to status='pending' AND expires_at > now, and
	// always excludes flow_mode='admin' — mirrors ListOauthUserTokens'
	// auth_mode='shared' exclusion so an admin-mode flow row never leaks
	// into the per-identity sessions UI. params.Statuses further narrows
	// within that set.
	ListPendingOauthUserSessions(ctx context.Context, params MCPSessionsFilterParams) ([]tables.TableMCPOauthFlow, error)
	// DeleteExpiredOauthUserSessions hard-deletes pending OAuth flow rows
	// whose ExpiresAt has passed. Returns the number of rows removed.
	DeleteExpiredOauthUserSessions(ctx context.Context) (int64, error)
	// DeleteOrphanedOauthUserTokens hard-deletes token rows where status='orphaned'
	// and updated_at is older than olderThan. Returns the number of rows removed.
	// Scoped to auth_mode IN ('user','vk','session') — a shared token can't
	// reach status='orphaned' today (only VK/grant reconciliation sets it),
	// but the filter is here so that stays true by construction rather than
	// by coincidence once shared tokens share this table.
	DeleteOrphanedOauthUserTokens(ctx context.Context, olderThan time.Duration) (int64, error)

	// Per-user MCP header credential CRUD. Storage analog of per-user OAuth
	// tokens for MCPAuthTypePerUserHeaders clients. The row holds an encrypted
	// JSON blob of header_name → value pairs keyed by (auth_mode, identity,
	// mcp_client_id).
	GetMCPPerUserHeaderCredentialByMode(ctx context.Context, mode schemas.MCPAuthMode, identity, mcpClientID string) (*tables.TableMCPPerUserHeaderCredential, error)
	GetMCPPerUserHeaderCredentialByID(ctx context.Context, id string) (*tables.TableMCPPerUserHeaderCredential, error)
	// GetAdminMCPPerUserHeaderCredentialsByClientIDs resolves the retained
	// admin-mode header credential for each of the given MCP client IDs in
	// one query, keyed by MCPClientID. Not filtered by status; clients with
	// no admin row are absent from the map.
	GetAdminMCPPerUserHeaderCredentialsByClientIDs(ctx context.Context, mcpClientIDs []string) (map[string]*tables.TableMCPPerUserHeaderCredential, error)
	UpsertMCPPerUserHeaderCredential(ctx context.Context, cred *tables.TableMCPPerUserHeaderCredential) error
	DeleteMCPPerUserHeaderCredential(ctx context.Context, id string) error
	// ListMCPPerUserHeaderCredentials returns credential rows matching the
	// supplied filters, regardless of status. Mirrors ListOauthUserTokens —
	// the sessions UI surfaces non-active states (needs_update / orphaned)
	// with distinct affordances, so status filtering is the caller's
	// responsibility via params.Statuses. Always excludes auth_mode='admin'
	// so the retained admin discovery credential never leaks into the
	// per-identity sessions UI.
	ListMCPPerUserHeaderCredentials(ctx context.Context, params MCPSessionsFilterParams) ([]tables.TableMCPPerUserHeaderCredential, error)
	// MarkMCPPerUserHeaderCredentialsNeedsUpdate flips status to 'needs_update'
	// for every row tied to mcpClientID. Called when the admin changes
	// PerUserHeaderKeys on the MCP client config: existing user submissions
	// stay (so the UI can prefill known values) but are excluded from runtime
	// lookups until the user re-submits.
	MarkMCPPerUserHeaderCredentialsNeedsUpdate(ctx context.Context, mcpClientID string) error
	// DeleteOrphanedMCPPerUserHeaderCredentials hard-deletes rows where
	// status='orphaned' and updated_at is older than olderThan.
	DeleteOrphanedMCPPerUserHeaderCredentials(ctx context.Context, olderThan time.Duration) (int64, error)

	// Per-user-headers submission flow CRUD. Mirrors the OAuth user-session
	// surface — the resolver creates a pending flow row when the inline-401
	// fires, the submit endpoint deletes the row on success, and the sweep
	// worker reaps expired pending rows.
	CreateMCPPerUserHeaderFlow(ctx context.Context, flow *tables.TableMCPPerUserHeaderFlow) error
	GetMCPPerUserHeaderFlowByID(ctx context.Context, id string) (*tables.TableMCPPerUserHeaderFlow, error)
	// GetMCPPerUserHeaderFlowByModeIdentityAndMCPClient returns the canonical
	// pending flow row for the (mode, identity, mcp_client) triple, if any.
	// Companion to GetOauthUserSessionByModeIdentityAndMCPClient — used by
	// InitiateUserSubmissionFlow to keep at most one pending row per binding
	// (mirrors OAuth's single-row-per-binding invariant).
	GetMCPPerUserHeaderFlowByModeIdentityAndMCPClient(ctx context.Context, mode schemas.MCPAuthMode, identity, mcpClientID string) (*tables.TableMCPPerUserHeaderFlow, error)
	// UpdateMCPPerUserHeaderFlow updates a flow row in place. Used on the
	// reauth/re-init path to rotate ExpiresAt without spawning a new row.
	UpdateMCPPerUserHeaderFlow(ctx context.Context, flow *tables.TableMCPPerUserHeaderFlow) error
	// DeleteMCPPerUserHeaderFlowsByModeIdentityAndMCPClient hard-deletes any
	// pending flow rows for a binding. Called from revoke so a credential
	// delete also clears any in-flight resubmission flow for the same
	// (mode, identity, mcp_client). Mirrors
	// DeleteOauthUserSessionsByModeIdentityAndMCPClient.
	DeleteMCPPerUserHeaderFlowsByModeIdentityAndMCPClient(ctx context.Context, mode schemas.MCPAuthMode, identity, mcpClientID string) error
	DeleteMCPPerUserHeaderFlow(ctx context.Context, id string) error
	// ListPendingMCPPerUserHeaderFlows returns non-expired pending header
	// submission flow rows matching the supplied filters. Mirrors
	// ListPendingOauthUserSessions on the OAuth side. Always restricted to
	// status='pending' AND expires_at > now; params.Statuses further
	// narrows within that set. The implementation reads via ScopedDB(ctx),
	// so a query-scope stashed on ctx (e.g. by enterprise DAC) narrows the
	// result; with no scope, every matching pending row is returned.
	ListPendingMCPPerUserHeaderFlows(ctx context.Context, params MCPSessionsFilterParams) ([]tables.TableMCPPerUserHeaderFlow, error)
	// DeleteExpiredMCPPerUserHeaderFlows hard-deletes pending flow rows whose
	// ExpiresAt has passed. Returns the number of rows removed.
	DeleteExpiredMCPPerUserHeaderFlows(ctx context.Context) (int64, error)

	// Per-user credential reconciliation.
	//
	// Called whenever a VK ↔ MCP grant might have changed (direct
	// dashboard edit, AP propagation, SCIM auto-assign). Orphans
	// vk-keyed credentials whose MCP is no longer in the VK's effective
	// allowlist (explicit per-VK row ∪ MCPs with
	// AllowOnAllVirtualKeys=true) and reactivates orphaned rows when the
	// grant returns. Pending flow rows for lost grants are hard-deleted.
	//
	// Session-keyed rows are never touched — they carry no notion of
	// "lost access".
	//
	// Handlers should invoke both surfaces (OAuth + headers) after every
	// grant-change so both stay consistent.
	ReconcileOauthAfterVKChange(ctx context.Context, vkID string) error
	ReconcileMCPHeadersAfterVKChange(ctx context.Context, vkID string) error
	// MCP-side variants: called when the change originates on the MCP
	// client (vk_configs edit OR AllowOnAllVirtualKeys toggle). Each
	// re-evaluates every VK that holds a credential for the changed MCP.
	ReconcileOauthAfterMCPChange(ctx context.Context, mcpClientID string) error
	ReconcileMCPHeadersAfterMCPChange(ctx context.Context, mcpClientID string) error

	// Not found retry wrapper
	RetryOnNotFound(ctx context.Context, fn func(ctx context.Context) (any, error), maxRetries int, retryDelay time.Duration) (any, error)

	// Prompt Repository - Folders
	GetFolders(ctx context.Context) ([]tables.TableFolder, error)
	GetFolderByID(ctx context.Context, id string) (*tables.TableFolder, error)
	CreateFolder(ctx context.Context, folder *tables.TableFolder) error
	UpdateFolder(ctx context.Context, folder *tables.TableFolder) error
	DeleteFolder(ctx context.Context, id string) error

	// Prompt Repository - Prompts
	GetPrompts(ctx context.Context, folderID *string) ([]tables.TablePrompt, error)
	GetPromptByID(ctx context.Context, id string) (*tables.TablePrompt, error)
	CreatePrompt(ctx context.Context, prompt *tables.TablePrompt, tx ...*gorm.DB) error
	UpdatePrompt(ctx context.Context, prompt *tables.TablePrompt) error
	DeletePrompt(ctx context.Context, id string) error

	// Prompt Repository - Versions
	GetAllPromptVersions(ctx context.Context) ([]tables.TablePromptVersion, error)
	GetPromptVersions(ctx context.Context, promptID string) ([]tables.TablePromptVersion, error)
	GetPromptVersionByID(ctx context.Context, id uint) (*tables.TablePromptVersion, error)
	GetLatestPromptVersion(ctx context.Context, promptID string) (*tables.TablePromptVersion, error)
	CreatePromptVersion(ctx context.Context, version *tables.TablePromptVersion) error
	DeletePromptVersion(ctx context.Context, id uint) error

	// Skills Repository
	CreateSkill(ctx context.Context, skill *tables.TableSkill, version string, objectStore objectstore.ObjectStore) error
	GetSkill(ctx context.Context, id string) (*tables.TableSkill, error)
	GetSkillLean(ctx context.Context, id string) (*tables.TableSkill, error)
	GetSkillByName(ctx context.Context, name string) (*tables.TableSkill, error)
	GetSkillVersion(ctx context.Context, skillID, version string) (*tables.TableSkillVersion, error)
	ListSkillVersions(ctx context.Context, skillID string, params SkillVersionListQueryParams) ([]tables.TableSkillVersion, int64, error)
	UpdateSkill(ctx context.Context, skill *tables.TableSkill, version string, serve bool, objectStore objectstore.ObjectStore) error
	DeleteSkill(ctx context.Context, id string, objectStore objectstore.ObjectStore) error
	ListSkills(ctx context.Context, params SkillListQueryParams) ([]tables.TableSkill, int64, error)
	ShiftSkillVersion(ctx context.Context, skillID string, targetVersion string, objectStore objectstore.ObjectStore) error
	GetAllSkillsVersion(ctx context.Context) (string, error)
	BumpAllSkillsVersion(ctx context.Context, bump string) (string, error)
	CreateSkillFileBlob(ctx context.Context, blob *tables.TableSkillFileBlob) error
	CleanupOrphanSkillFileBlobs(ctx context.Context, force bool) (int64, error)
	UpdateSkillConfigHash(ctx context.Context, skillID string, configHash string) error

	// Prompt Repository - Sessions
	GetPromptSessions(ctx context.Context, promptID string) ([]tables.TablePromptSession, error)
	GetPromptSessionByID(ctx context.Context, id uint) (*tables.TablePromptSession, error)
	CreatePromptSession(ctx context.Context, session *tables.TablePromptSession) error
	UpdatePromptSession(ctx context.Context, session *tables.TablePromptSession) error
	RenamePromptSession(ctx context.Context, id uint, name string) error
	DeletePromptSession(ctx context.Context, id uint) error

	// Sidekiq - generic durable background jobs
	CreateSidekiqJob(ctx context.Context, job *tables.TableSidekiqJob) error
	GetSidekiqJob(ctx context.Context, id string) (*tables.TableSidekiqJob, error)
	ClaimSidekiqJob(ctx context.Context, id, runnerID string, staleBefore time.Time) (bool, error)
	ClaimPartitionedSidekiqJob(ctx context.Context, id, runnerID string, staleBefore time.Time, partitioningKey string, createdAt time.Time) (bool, error)
	HeartbeatSidekiqJob(ctx context.Context, id, runnerID string) (bool, error)
	UpdateSidekiqJobProgress(ctx context.Context, id, runnerID, metadata string) error
	CompleteSidekiqJob(ctx context.Context, id, runnerID, metadata string) error
	FailSidekiqJob(ctx context.Context, id, runnerID, metadata, lastErr string) error
	CancelSidekiqJob(ctx context.Context, id string) (bool, error)
	FinalizeCancelledSidekiqJob(ctx context.Context, id, runnerID, metadata string) error
	ListClaimableSidekiqJobs(ctx context.Context, staleBefore time.Time) ([]tables.TableSidekiqJob, error)
	GetInFlightSidekiqJobByKind(ctx context.Context, kind string) (*tables.TableSidekiqJob, error)
	GetLastCompletedJobByKind(ctx context.Context, kind string) (*tables.TableSidekiqJob, error)
	MarkStaleSidekiqJobsFailed(ctx context.Context, staleBefore time.Time) (int64, error)

	// Webhook Endpoints
	GetWebhookEndpoints(ctx context.Context) ([]tables.TableWebhookEndpoint, error)
	GetWebhookEndpointsPaginated(ctx context.Context, params WebhookEndpointsQueryParams) ([]tables.TableWebhookEndpoint, int64, error)
	GetWebhookEndpointByID(ctx context.Context, id string) (*tables.TableWebhookEndpoint, error)
	GetWebhookEndpointByName(ctx context.Context, name string) (*tables.TableWebhookEndpoint, error)
	CreateWebhookEndpoint(ctx context.Context, endpoint *tables.TableWebhookEndpoint) error
	UpdateWebhookEndpoint(ctx context.Context, endpoint *tables.TableWebhookEndpoint) error
	DeleteWebhookEndpoint(ctx context.Context, id string) error
	RotateWebhookEndpointSecret(ctx context.Context, id string) (*tables.TableWebhookEndpoint, error)
	RecordWebhookEndpointSuccess(ctx context.Context, id string) error
	RecordWebhookEndpointFailure(ctx context.Context, id string) (int, error)

	// Webhook Jobs - in-flight webhook delivery work queue
	CreateWebhookJob(ctx context.Context, job *tables.TableWebhookJob) error
	ListDueWebhookJobs(ctx context.Context, limit int) ([]tables.TableWebhookJob, error)
	ClaimWebhookJob(ctx context.Context, id, runnerID string, leaseUntil time.Time) (bool, error)
	RescheduleWebhookJob(ctx context.Context, id, runnerID string, leaseUntil, nextAttemptAt time.Time) error
	DeleteWebhookJob(ctx context.Context, id, runnerID string, leaseUntil time.Time) error

	// Alert rules (Phase 3 / 02-alerting)
	CreateAlertRule(ctx context.Context, rule *tables.TableAlertRule) error
	GetAlertRuleByID(ctx context.Context, id string) (*tables.TableAlertRule, error)
	ListAlertRules(ctx context.Context, params AlertRulesQueryParams) ([]tables.TableAlertRule, int64, error)
	ListAlertRulesForScope(ctx context.Context, scopeType, scopeID string) ([]tables.TableAlertRule, error)
	ListEnabledAlertRulesByMetric(ctx context.Context, metric string) ([]tables.TableAlertRule, error)
	UpdateAlertRule(ctx context.Context, rule *tables.TableAlertRule) error
	DeleteAlertRule(ctx context.Context, id string) error

	// Alert events (Phase 3 / 02-alerting)
	CreateAlertEvent(ctx context.Context, event *tables.TableAlertEvent) error
	GetAlertEventByID(ctx context.Context, id string) (*tables.TableAlertEvent, error)
	ListAlertEvents(ctx context.Context, params AlertEventsQueryParams) ([]tables.TableAlertEvent, int64, error)
	LatestAlertEventForRule(ctx context.Context, ruleID, scopeType, scopeID string, since time.Time) (*tables.TableAlertEvent, error)
	UpdateAlertEventDeliveryStatus(ctx context.Context, id, status string) error
	AcknowledgeAlertEvent(ctx context.Context, id, byUserID, byType string, acknowledgedAt time.Time) (bool, error)
	SilenceAlertEvent(ctx context.Context, id string, silencedUntil time.Time) (bool, error)
	ActiveAlertEventSilence(ctx context.Context, ruleID, scopeType, scopeID string, now time.Time) (*time.Time, error)
	MarkAlertEventsResolved(ctx context.Context, ruleID, scopeType, scopeID string, resolvedAt time.Time) (int64, error)
	SetAlertDeliveryLookup(lookup AlertDeliveryLookupFunc)

	// Budget snapshots (Phase 3 / 02-alerting projection source)
	CreateBudgetSnapshot(ctx context.Context, snap *tables.TableBudgetSnapshot) error
	ListBudgetSnapshotsForBudget(ctx context.Context, budgetID string, limit int) ([]tables.TableBudgetSnapshot, error)
	LatestBudgetSnapshot(ctx context.Context, budgetID string) (*tables.TableBudgetSnapshot, error)
	AllBudgetIDs(ctx context.Context) ([]string, error)
	GetBudgetByID(ctx context.Context, id string) (*tables.TableBudget, error)

	// DB returns the underlying database connection.
	DB() *gorm.DB

	// ScopedDB returns the underlying DB bound to ctx with any
	// QueryScope on ctx pre-applied. Use this in read paths that
	// should respect caller-driven row visibility; use DB().WithContext(ctx)
	// for writes and internal lookups that must bypass scoping.
	ScopedDB(ctx context.Context) *gorm.DB

	// RunMigration opens a throwaway *gorm.DB against the same
	// backing database, invokes fn with it, and closes the connection. Use
	// this for DDL (typically downstream-consumer migrations) that must not
	// leave cached prepared-statement plans on the runtime pool.
	//
	// After fn returns successfully, callers should invoke
	// RefreshConnectionPool if the migration altered tables the runtime pool
	// has already queried — otherwise SQLSTATE 0A000 can surface on reads
	// whose cached plans predate the DDL.
	//
	// For SQLite backends, this is a pass-through that runs fn on the
	// existing connection (no server-side plan cache, single-writer lock).
	RunMigration(ctx context.Context, fn func(context.Context, *gorm.DB) error) error

	// RefreshConnectionPool tears down the runtime pool and opens a fresh
	// one against the same configuration. In-flight queries on the old
	// pool complete before it closes; subsequent DB() calls return the new
	// pool, whose connections carry no cached plans. SQLite is a no-op.
	RefreshConnectionPool(ctx context.Context) error

	// GetOAuth2SigningKey returns the signing key, creating and persisting one
	// on first call. Always returns a usable key — never nil on a nil error.
	GetOAuth2SigningKey(ctx context.Context) (*tables.OAuth2SigningKey, error)

	// OAuth2 clients (DCR)
	CreateOAuth2Client(ctx context.Context, client *tables.TableOAuth2Client) error
	GetOAuth2ClientByClientID(ctx context.Context, clientID string) (*tables.TableOAuth2Client, error)

	// OAuth2 authorize requests
	CreateOAuth2AuthorizeRequest(ctx context.Context, req *tables.TableOAuth2AuthorizeRequest) error
	GetOAuth2AuthorizeRequestByID(ctx context.Context, id string) (*tables.TableOAuth2AuthorizeRequest, error)
	GetOAuth2AuthorizeRequestByCodeHash(ctx context.Context, codeHash string) (*tables.TableOAuth2AuthorizeRequest, error)
	// ConsentOAuth2AuthorizeRequest atomically transitions a still-pending request
	// to consented (recording the code hash and resolved identity) — returns
	// ErrNotFound when no longer pending, so concurrent double-consent can't
	// overwrite an already-minted code.
	ConsentOAuth2AuthorizeRequest(ctx context.Context, req *tables.TableOAuth2AuthorizeRequest) error
	SweepExpiredOAuth2AuthorizeRequests(ctx context.Context) error

	// OAuth2 refresh tokens
	GetOAuth2RefreshTokenByHash(ctx context.Context, hash string) (*tables.TableOAuth2RefreshToken, error)
	// GetOAuth2RefreshTokenByHashAny returns the row including revoked tokens,
	// used to detect token reuse attacks and trigger family revocation.
	GetOAuth2RefreshTokenByHashAny(ctx context.Context, hash string) (*tables.TableOAuth2RefreshToken, error)
	// ConsumeOAuth2AuthorizeRequest atomically marks the authorize request as
	// code_issued and creates the refresh token — if either fails the client can retry.
	ConsumeOAuth2AuthorizeRequest(ctx context.Context, requestID string, rt *tables.TableOAuth2RefreshToken) error
	// RotateOAuth2RefreshToken atomically revokes the old token and creates the
	// new one — if either fails the old token stays active and the client can retry.
	RotateOAuth2RefreshToken(ctx context.Context, oldID string, newRT *tables.TableOAuth2RefreshToken) error
	// RevokeOAuth2RefreshTokensByFamilyID revokes all active tokens in a family
	// when a stolen-token reuse is detected (RFC 9700 §2.2.2).
	RevokeOAuth2RefreshTokensByFamilyID(ctx context.Context, familyID string) error
	// RevokeOAuth2RefreshTokensByMode revokes all active tokens for a given mode.
	RevokeOAuth2RefreshTokensByMode(ctx context.Context, bfMode string) error
	// SweepOAuth2RefreshTokens deletes revoked tokens older than the given duration.
	SweepOAuth2RefreshTokens(ctx context.Context, revokedOlderThan time.Duration) (int64, error)
	// SweepOrphanedOAuth2Clients deletes registered clients that back no refresh
	// token and were registered before the grace cutoff. Run after the refresh
	// token sweep so clients are not collected while their tokens are still
	// retained for reuse detection.
	SweepOrphanedOAuth2Clients(ctx context.Context, registeredOlderThan time.Duration) (int64, error)
	// ListOAuth2Sessions returns a page of active downstream grants for the
	// Connected Clients UI, plus the total count matching the filters (before
	// the limit/offset are applied). Filtering and pagination are pushed to SQL.
	ListOAuth2Sessions(ctx context.Context, params OAuth2SessionsQueryParams) ([]OAuth2SessionRow, int64, error)
	// GetOAuth2SessionByID returns a single active grant row for permission checks.
	GetOAuth2SessionByID(ctx context.Context, id string) (*tables.TableOAuth2RefreshToken, error)
	// RevokeOAuth2Session revokes a specific downstream grant by refresh token ID.
	RevokeOAuth2Session(ctx context.Context, id string) error

	// Cleanup
	Close(ctx context.Context) error
}

// ConfigStoreOption tunes behaviour of NewConfigStore that is orthogonal to the
// connection itself. Options are applied in order.
type ConfigStoreOption func(*configStoreOptions)

type configStoreOptions struct {
	skipStartupEncryptionSync bool
}

// WithSkipStartupEncryptionSync disables the eager plaintext→encrypted pass the
// store normally runs during construction. The admin `re-encrypt` command uses
// it so `--dry-run` can count rows without mutating them and so the migration
// only runs when the operator passes `--confirm`. Every other caller should let
// the default (sync enabled) stand.
func WithSkipStartupEncryptionSync() ConfigStoreOption {
	return func(o *configStoreOptions) { o.skipStartupEncryptionSync = true }
}

// NewConfigStore creates a new config store based on the configuration
func NewConfigStore(ctx context.Context, config *Config, logger schemas.Logger, opts ...ConfigStoreOption) (ConfigStore, error) {
	if config == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}
	if !config.Enabled {
		return nil, nil
	}
	var settings configStoreOptions
	for _, opt := range opts {
		opt(&settings)
	}
	logger.Info("connecting to %s database", config.Type)
	switch config.Type {
	case ConfigStoreTypeSQLite:
		if sqliteConfig, ok := config.Config.(*SQLiteConfig); ok {
			return newSqliteConfigStore(ctx, sqliteConfig, logger, settings.skipStartupEncryptionSync)
		}
		return nil, fmt.Errorf("invalid sqlite config: %T", config.Config)
	case ConfigStoreTypePostgres:
		if postgresConfig, ok := config.Config.(*PostgresConfig); ok {
			return newPostgresConfigStore(ctx, postgresConfig, logger, settings.skipStartupEncryptionSync)
		}
		return nil, fmt.Errorf("invalid postgres config: %T", config.Config)
	}
	return nil, fmt.Errorf("unsupported config store type: %s", config.Type)
}
