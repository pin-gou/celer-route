package tables

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/encrypt"
	"gorm.io/gorm"
)

// TableVirtualKeyProviderConfigKey is the join table for the many2many relationship
// between TableVirtualKeyProviderConfig and TableKey
type TableVirtualKeyProviderConfigKey struct {
	TableVirtualKeyProviderConfigID uint `gorm:"primaryKey;uniqueIndex:idx_vk_provider_config_key"`
	TableKeyID                      uint `gorm:"primaryKey;uniqueIndex:idx_vk_provider_config_key"`
}

// TableName sets the table name for the join table
func (TableVirtualKeyProviderConfigKey) TableName() string {
	return "governance_virtual_key_provider_config_keys"
}

// TableVirtualKeyProviderConfig represents a provider configuration for a virtual key
type TableVirtualKeyProviderConfig struct {
	ID                uint              `gorm:"primaryKey;autoIncrement" json:"id"`
	VirtualKeyID      string            `gorm:"type:varchar(255);not null" json:"virtual_key_id"`
	Provider          string            `gorm:"type:varchar(50);not null" json:"provider"`
	Weight            *float64          `json:"weight"`
	AllowedModels     schemas.WhiteList `gorm:"type:text;serializer:json" json:"allowed_models"`     // ["*"] allows all models; empty denies all (deny-by-default)
	BlacklistedModels schemas.BlackList `gorm:"type:text;serializer:json" json:"blacklisted_models"` // ["*"] blocks all models; empty blocks none
	AllowAllKeys      bool              `gorm:"default:false" json:"allow_all_keys"`                 // True means all keys allowed; false with empty Keys means no keys allowed (deny-by-default)
	RateLimitID       *string           `gorm:"type:varchar(255);index" json:"rate_limit_id,omitempty"`

	// Relationships
	RateLimit *TableRateLimit `gorm:"foreignKey:RateLimitID;onDelete:CASCADE" json:"rate_limit,omitempty"`
	Budgets   []TableBudget   `gorm:"foreignKey:ProviderConfigID;constraint:OnDelete:CASCADE" json:"budgets,omitempty"`              // Multiple budgets with different reset intervals
	Keys      []TableKey      `gorm:"many2many:governance_virtual_key_provider_config_keys;constraint:OnDelete:CASCADE" json:"keys"` // Empty means all keys allowed for this provider
}

// TableName sets the table name for each model
func (TableVirtualKeyProviderConfig) TableName() string {
	return "governance_virtual_key_provider_configs"
}

// UnmarshalJSON custom unmarshaller to handle "key_ids" ([]string) config-file format
func (pc *TableVirtualKeyProviderConfig) UnmarshalJSON(data []byte) error {
	type Alias TableVirtualKeyProviderConfig
	type TempProviderConfig struct {
		Alias
		KeyIDs []string `json:"key_ids"` // Config file format: key identifiers (TableKey.KeyID); use ["*"] to allow all keys, empty denies all
	}

	var temp TempProviderConfig
	if err := json.Unmarshal(data, &temp); err != nil {
		return err
	}

	// Copy all standard fields
	*pc = TableVirtualKeyProviderConfig(temp.Alias)

	// If key_ids is provided, convert to Keys or set AllowAllKeys
	if len(temp.KeyIDs) > 0 && len(pc.Keys) == 0 {
		// ["*"] means allow all keys
		if len(temp.KeyIDs) == 1 && temp.KeyIDs[0] == "*" {
			pc.AllowAllKeys = true
			pc.Keys = nil
		} else {
			pc.AllowAllKeys = false
			pc.Keys = make([]TableKey, len(temp.KeyIDs))
			for i, keyID := range temp.KeyIDs {
				pc.Keys[i] = TableKey{KeyID: keyID}
			}
		}
	}

	return nil
}

// BeforeSave validates WhiteList and BlackList fields before GORM persists the record.
//
// It also enforces team key isolation (decision 7): a provider config owned by a
// virtual key that belongs to a team must list the team's keys explicitly. An
// allow_all_keys config would fall back to the global key pool, letting a member
// spend keys the team never purchased. The parent VK is not reachable from this
// struct, so the owning row is read through tx — writes only, never loads, which
// keeps legacy rows (team-owned VK + allow_all_keys) readable.
func (pc *TableVirtualKeyProviderConfig) BeforeSave(tx *gorm.DB) error {
	if err := pc.AllowedModels.Validate(); err != nil {
		return fmt.Errorf("invalid allowed_models: %w", err)
	}
	if err := pc.BlacklistedModels.Validate(); err != nil {
		return fmt.Errorf("invalid blacklisted_models: %w", err)
	}
	if pc.AllowAllKeys && tx != nil && pc.VirtualKeyID != "" {
		var owner struct {
			TeamID      *string
			ScopeTeamID *string
		}
		err := tx.Session(&gorm.Session{NewDB: true}).
			Model(&TableVirtualKey{}).
			Select("team_id", "scope_team_id").
			Where("id = ?", pc.VirtualKeyID).
			Take(&owner).Error
		switch {
		case err == nil:
			if (owner.TeamID != nil && *owner.TeamID != "") || (owner.ScopeTeamID != nil && *owner.ScopeTeamID != "") {
				return TeamOwnedVirtualKeyAllowAllKeysError(pc.VirtualKeyID)
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
			// Parent not persisted yet (or already gone): nothing to enforce here.
		default:
			return err
		}
	}
	return nil
}

// TeamOwnedVirtualKeyAllowAllKeysError is the shared rejection returned whenever a
// team-scoped virtual key tries to allow all provider keys. Handlers surface it as
// a 400 so an operator gets a concrete message rather than a generic 500.
func TeamOwnedVirtualKeyAllowAllKeysError(vkID string) error {
	return fmt.Errorf("virtual key %s belongs to a team and cannot allow all provider keys; list the team's keys explicitly", vkID)
}

// MarshalJSON custom marshaller to ensure AllowedModels and BlacklistedModels are always arrays (never null)
func (pc TableVirtualKeyProviderConfig) MarshalJSON() ([]byte, error) {
	type Alias TableVirtualKeyProviderConfig

	// Ensure arrays are empty slices instead of nil
	allowedModels := pc.AllowedModels
	if allowedModels == nil {
		allowedModels = []string{}
	}
	blacklistedModels := pc.BlacklistedModels
	if blacklistedModels == nil {
		blacklistedModels = []string{}
	}

	return json.Marshal(&struct {
		Alias
		AllowedModels     []string `json:"allowed_models"`
		BlacklistedModels []string `json:"blacklisted_models"`
	}{
		Alias:             Alias(pc),
		AllowedModels:     allowedModels,
		BlacklistedModels: blacklistedModels,
	})
}

// AfterFind hook for TableVirtualKeyProviderConfig to clear sensitive data from associated keys
func (pc *TableVirtualKeyProviderConfig) AfterFind(tx *gorm.DB) error {
	if pc.Keys != nil {
		// Clear sensitive data from associated keys, keeping only key IDs and non-sensitive metadata
		for i := range pc.Keys {
			key := &pc.Keys[i]

			// Clear the actual API key value
			key.Value = *schemas.NewSecretVar("")

			// Clear all Azure-related sensitive fields
			key.AzureEndpoint = nil
			key.AzureClientID = nil
			key.AzureClientSecret = nil
			key.AzureTenantID = nil
			key.AzureScopesJSON = nil
			key.AzureKeyConfig = nil

			// Clear all Vertex-related sensitive fields
			key.VertexProjectID = nil
			key.VertexProjectNumber = nil
			key.VertexRegion = nil
			key.VertexAuthCredentials = nil
			key.VertexKeyConfig = nil

			// Clear all Bedrock-related sensitive fields
			key.BedrockAccessKey = nil
			key.BedrockSecretKey = nil
			key.BedrockSessionToken = nil
			key.BedrockRegion = nil
			key.BedrockARN = nil
			key.BedrockRoleARN = nil
			key.BedrockExternalID = nil
			key.BedrockRoleSessionName = nil
			key.BedrockKeyConfig = nil

			// Clear all Bedrock Mantle-related sensitive fields
			key.BedrockMantleAccessKey = nil
			key.BedrockMantleSecretKey = nil
			key.BedrockMantleSessionToken = nil
			key.BedrockMantleRegion = nil
			key.BedrockMantleRoleARN = nil
			key.BedrockMantleExternalID = nil
			key.BedrockMantleRoleSessionName = nil
			key.BedrockMantleKeyConfig = nil

			pc.Keys[i] = *key
		}
	}
	return nil
}

type TableVirtualKeyMCPConfig struct {
	ID             uint              `gorm:"primaryKey;autoIncrement" json:"id"`
	VirtualKeyID   string            `gorm:"type:varchar(255);not null;uniqueIndex:idx_vk_mcpclient" json:"virtual_key_id"`
	MCPClientID    uint              `gorm:"not null;uniqueIndex:idx_vk_mcpclient" json:"mcp_client_id"`
	MCPClient      TableMCPClient    `gorm:"foreignKey:MCPClientID" json:"mcp_client"`
	ToolsToExecute schemas.WhiteList `gorm:"type:text;serializer:json" json:"tools_to_execute"`

	// MCPClientName is used during config file parsing to resolve the MCP client by name.
	// This field is not persisted to the database - it's only used to capture
	// "mcp_client_name" from config.json and then resolve it to MCPClientID.
	MCPClientName string `gorm:"-" json:"-"`
}

// TableName sets the table name for each model
func (TableVirtualKeyMCPConfig) TableName() string {
	return "governance_virtual_key_mcp_configs"
}

// BeforeSave validates WhiteList fields before GORM persists the record.
func (mc *TableVirtualKeyMCPConfig) BeforeSave(tx *gorm.DB) error {
	if err := mc.ToolsToExecute.Validate(); err != nil {
		return fmt.Errorf("invalid tools_to_execute: %w", err)
	}
	return nil
}

// UnmarshalJSON custom unmarshaller to handle both "mcp_client_id" (database format)
// and "mcp_client_name" (config file format) for MCP client references.
func (mc *TableVirtualKeyMCPConfig) UnmarshalJSON(data []byte) error {
	// Temporary struct to capture all fields including mcp_client_name
	type Alias TableVirtualKeyMCPConfig
	type TempMCPConfig struct {
		Alias
		MCPClientName string `json:"mcp_client_name"` // Config file format: MCP client name
	}
	var temp TempMCPConfig
	if err := json.Unmarshal(data, &temp); err != nil {
		return err
	}
	// Copy all standard fields
	*mc = TableVirtualKeyMCPConfig(temp.Alias)
	// Capture mcp_client_name for later resolution to MCPClientID
	if temp.MCPClientName != "" {
		mc.MCPClientName = temp.MCPClientName
	}
	return nil
}

// TableVirtualKey represents a virtual key with budget, rate limits, and team/customer association
type TableVirtualKey struct {
	ID              string                          `gorm:"primaryKey;type:varchar(255)" json:"id"`
	Name            string                          `gorm:"uniqueIndex:idx_virtual_key_name;type:varchar(255);not null" json:"name"`
	Description     string                          `gorm:"type:text" json:"description,omitempty"`
	Value           schemas.SecretVar               `gorm:"uniqueIndex:idx_virtual_key_value;type:text;not null" json:"value"`
	IsActive        *bool                           `gorm:"default:true" json:"is_active,omitempty"`                                              // Nil means true (DB default); false means inactive
	ExpiresAt       *time.Time                      `gorm:"type:timestamp;null" json:"expires_at,omitempty"`                                      // Optional expiry; nil means never expires
	LastUsedAt      *time.Time                      `gorm:"type:timestamp;null;index:idx_virtual_key_last_used_at" json:"last_used_at,omitempty"` // Touched on every successful inference; nil until first call. Powers the idle-VK report (US24).
	ProviderConfigs []TableVirtualKeyProviderConfig `gorm:"foreignKey:VirtualKeyID;constraint:OnDelete:CASCADE" json:"provider_configs"`          // Empty means no providers allowed (deny-by-default)
	MCPConfigs      []TableVirtualKeyMCPConfig      `gorm:"foreignKey:VirtualKeyID;constraint:OnDelete:CASCADE" json:"mcp_configs"`

	// Foreign key relationships (mutually exclusive: at most one of UserID,
	// TeamID, CustomerID can be set — enforced by BeforeSave; all-nil legacy
	// "untyped" VKs remain loadable). UserID scopes a VK to a single member;
	// both the admin VK CRUD and the member self-service endpoint can set it.
	UserID     *string `gorm:"type:varchar(255);index:idx_virtual_key_user_id" json:"user_id,omitempty"`
	TeamID     *string `gorm:"type:varchar(255);index" json:"team_id,omitempty"`
	CustomerID *string `gorm:"type:varchar(255);index" json:"customer_id,omitempty"`

	// ScopeTeamID is the team whose governance (budgets, rate limits, model
	// policies) this virtual key falls under, independent of ownership. A
	// member-owned VK (UserID set) uses it to inherit its team's quota; a
	// team-owned VK (TeamID set) leaves it empty because TeamID already
	// expresses the same relation. When both are set they must be equal
	// (enforced by BeforeSave); EffectiveTeamID reports the governing team
	// with TeamID taking precedence.
	ScopeTeamID *string `gorm:"type:varchar(255);index:idx_governance_virtual_keys_scope_team_id" json:"scope_team_id,omitempty"`

	RateLimitID *string `gorm:"type:varchar(255);index" json:"rate_limit_id,omitempty"`

	CalendarAligned bool `gorm:"default:false" json:"calendar_aligned"`

	// Relationships
	Team      *TableTeam      `gorm:"foreignKey:TeamID" json:"team,omitempty"`
	Customer  *TableCustomer  `gorm:"foreignKey:CustomerID" json:"customer,omitempty"`
	ScopeTeam *TableTeam      `gorm:"foreignKey:ScopeTeamID;-:migration" json:"scope_team,omitempty"` // Exposure-only: TableTeam.VirtualKeys keeps keying on TeamID; no FK constraint (scope_team_id is added by migration)
	RateLimit *TableRateLimit `gorm:"foreignKey:RateLimitID;onDelete:CASCADE" json:"rate_limit,omitempty"`
	Budgets   []TableBudget   `gorm:"foreignKey:VirtualKeyID;constraint:OnDelete:CASCADE" json:"budgets,omitempty"` // Multiple budgets with different reset intervals

	// IsAccessProfileManaged is a read-only, computed flag (never persisted): true when
	// the VK is governed by an access profile, so the UI can lock edits and show the
	// managed-key notice without a separate, differently-gated access-profile lookup.
	// Populated on the governance read paths from the external resolver; false in OSS.
	IsAccessProfileManaged bool `gorm:"-" json:"is_access_profile_managed,omitempty"`

	// Config hash is used to detect the changes synced from config.json file
	// Every time we sync the config.json file, we will update the config hash
	ConfigHash string `gorm:"type:varchar(255);null" json:"config_hash"`

	EncryptionStatus string `gorm:"type:varchar(20);default:'plain_text'" json:"-"`
	ValueHash        string `gorm:"type:varchar(64);index:idx_virtual_key_value_hash,unique" json:"-"`

	CreatedByUserID *string `gorm:"type:varchar(255);index:idx_virtual_key_created_by" json:"created_by_user_id,omitempty"`

	CreatedAt time.Time `gorm:"index;not null" json:"created_at"`
	UpdatedAt time.Time `gorm:"index;not null" json:"updated_at"`
}

// TableName sets the table name for each model
func (TableVirtualKey) TableName() string { return "governance_virtual_keys" }

// IsActiveValue returns the effective IsActive bool, treating nil as true (DB default).
func (vk *TableVirtualKey) IsActiveValue() bool {
	if vk == nil {
		return false
	}
	if vk.IsActive == nil {
		return true
	}
	return *vk.IsActive
}

// VaultPathKey implements schemas.VaultPathKeyer so vault callbacks can compute the
// vault base path for this model automatically.
func (vk *TableVirtualKey) VaultPathKey() string { return vk.ID }

// VaultStoreSelfManaged marks TableVirtualKey as storing its own vault secrets from
// within BeforeSave, so the global vault callback skips it.
func (vk *TableVirtualKey) VaultStoreSelfManaged() {}

// MarshalJSON serializes TableVirtualKey with Value emitted as a resolved plain string,
// never as a SecretVar object. This ensures all REST API responses return "bfvk-xxx"
// rather than {"value":"bfvk-xxx","type":"plain_text"}.
func (vk TableVirtualKey) MarshalJSON() ([]byte, error) {
	type Alias TableVirtualKey
	return json.Marshal(&struct {
		Alias
		Value string `json:"value"`
	}{
		Alias: Alias(vk),
		Value: vk.Value.GetValue(),
	})
}

// IsExpiredAt reports whether the virtual key has passed its expiry.
// now == expires_at is treated as expired; nil ExpiresAt means never expires.
func (vk *TableVirtualKey) IsExpiredAt(now time.Time) bool {
	if vk == nil || vk.ExpiresAt == nil {
		return false
	}
	return !now.UTC().Before(vk.ExpiresAt.UTC())
}

// EffectiveTeamID returns the team that governs this virtual key: the owned
// team (TeamID, legacy/owner semantics) when present, otherwise the scope team.
//
// Owner and scope are deliberately separate columns:
//   - TeamID means "this key is owned by the team" and stays subject to the
//     ternary mutual exclusion with UserID / CustomerID in BeforeSave.
//   - ScopeTeamID means "this key inherits this team's governance" and is the
//     only way a member-owned key (UserID set) can be charged against a team
//     budget or filtered by a team model policy.
//
// TeamID wins when both are set. BeforeSave rejects a row where they disagree,
// so the two can never express contradictory relations; returning TeamID first
// also keeps every pre-scope_team_id row behaving exactly as before.
//
// A loaded Team relation is accepted as a stand-in for a nil TeamID. Some read
// paths populate the relation without the FK pointer (joins that project the
// team row directly); before scope_team_id existed those rows were still treated
// as team-governed, and that must not change.
func (vk *TableVirtualKey) EffectiveTeamID() *string {
	if vk == nil {
		return nil
	}
	if vk.TeamID != nil && *vk.TeamID != "" {
		return vk.TeamID
	}
	if vk.Team != nil && vk.Team.ID != "" {
		return &vk.Team.ID
	}
	if vk.ScopeTeamID != nil && *vk.ScopeTeamID != "" {
		return vk.ScopeTeamID
	}
	return nil
}

// BeforeSave is a GORM hook that enforces mutual exclusion across the three
// ownership dimensions (user / team / customer), computes a SHA-256 hash of
// the plaintext value for indexed lookups, and encrypts the virtual key
// value before writing to the database.
//
// Mutual exclusion here means "no two of {UserID, TeamID, CustomerID} may
// be set at once" — the prior binary check on (TeamID, CustomerID) is now
// generalized to the ternary set. A VK with all three dimensions nil is
// still permitted (legacy "untyped VK" rows in the database remain valid;
// the Phase 1 schema migration adds UserID as nullable, so existing rows
// keep their prior shape), but the API surface for new VK creation will
// require exactly one to be set at the handler layer.
//
// ScopeTeamID sits outside that exclusion: it is a governance relation, not
// an ownership dimension, so a member-owned VK may carry it. It is only
// contradictory when it disagrees with an owned TeamID, which is rejected
// below. Existence of the scope team in governance_teams is validated at the
// handler layer, not here — BeforeSave must not require a DB lookup.
func (vk *TableVirtualKey) BeforeSave(tx *gorm.DB) error {
	// Enforce ternary mutual exclusion: no two of UserID / TeamID /
	// CustomerID may be set. Setting all three nil is the legacy "untyped"
	// shape and is allowed for backward compatibility with rows persisted
	// before Phase 1; the create-side enforcement happens at the handler
	// layer where the user-facing requirement is "exactly one".
	if vk.UserID != nil && vk.TeamID != nil {
		return fmt.Errorf("virtual key cannot belong to both user and team")
	}
	if vk.UserID != nil && vk.CustomerID != nil {
		return fmt.Errorf("virtual key cannot belong to both user and customer")
	}
	if vk.TeamID != nil && vk.CustomerID != nil {
		return fmt.Errorf("virtual key cannot belong to both team and customer")
	}
	if vk.TeamID != nil && vk.ScopeTeamID != nil && *vk.TeamID != *vk.ScopeTeamID {
		return fmt.Errorf("virtual key cannot be owned by team %q and scoped to a different team %q", *vk.TeamID, *vk.ScopeTeamID)
	}

	// Team key isolation also covers writes that carry provider configs inline
	// (config-file sync, direct association creates). The per-provider hook
	// repeats the check for provider configs saved on their own, but this one
	// catches the nested-association path before any child row is written.
	if vk.EffectiveTeamID() != nil {
		for i := range vk.ProviderConfigs {
			if vk.ProviderConfigs[i].AllowAllKeys {
				return TeamOwnedVirtualKeyAllowAllKeysError(vk.ID)
			}
		}
	}

	// Hash must be computed before encryption (from plaintext value).
	if vk.Value.IsSet() {
		resolved := vk.Value.GetValue()
		if resolved == "" {
			return fmt.Errorf("virtual key %s: env/vault ref %q could not be resolved", vk.ID, vk.Value.GetRawRef())
		}
		vk.ValueHash = encrypt.HashSHA256(resolved)
	}
	if encrypt.IsEnabled() && vk.Value.IsSet() {
		if err := encryptSecretVar(&vk.Value); err != nil {
			return fmt.Errorf("failed to encrypt virtual key value: %w", err)
		}
		vk.EncryptionStatus = EncryptionStatusEncrypted
	}
	return nil
}

// AfterFind is a GORM hook that decrypts the virtual key value after reading
// from the database and propagates VK-level calendar_aligned down to owned
// budgets / rate_limit and to each provider config's budgets / rate_limit.
// The reset path reads the stamped value; Update*InMemory paths re-stamp on
// every VK update.
func (vk *TableVirtualKey) AfterFind(tx *gorm.DB) error {
	switch vk.EncryptionStatus {
	case EncryptionStatusEncrypted:
		if err := decryptSecretVar(&vk.Value); err != nil {
			return fmt.Errorf("failed to decrypt virtual key value: %w", err)
		}
	}
	StampCalendarAlignment(vk.CalendarAligned, vk.Budgets, vk.RateLimit)
	for i := range vk.ProviderConfigs {
		pc := &vk.ProviderConfigs[i]
		StampCalendarAlignment(vk.CalendarAligned, pc.Budgets, pc.RateLimit)
	}
	return nil
}
