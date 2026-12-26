package tables

import (
	"errors"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/framework/encrypt"
	"gorm.io/gorm"
)

// AdminRole enumerates the dashboard administrator roles introduced in P5a.
// Roles are additive: the legacy single-admin AuthConfig credentials always
// behave as platform-admin.
const (
	AdminRolePlatformAdmin = "platform-admin"
	AdminRoleOperator      = "operator"
	AdminRoleFinance       = "finance"
	AdminRoleAuditor       = "auditor"
)

// Admin status lifecycle.
const (
	AdminStatusActive   = "active"
	AdminStatusDisabled = "disabled"
)

// TableAdminUser is a dashboard administrator account stored in the
// admin_users table. It is intentionally separate from TableUser (member
// accounts) because admin authentication, roles and TOTP semantics are
// distinct from the member portal login path.
type TableAdminUser struct {
	ID           string     `gorm:"primaryKey;type:varchar(255)" json:"id"`
	Username     string     `gorm:"type:varchar(320);uniqueIndex:idx_admin_users_username_unique;not null" json:"username"`
	DisplayName  string     `gorm:"type:varchar(255)" json:"display_name"`
	PasswordHash string     `gorm:"type:text;not null" json:"-"`
	Role         string     `gorm:"type:varchar(32);index;not null;default:'operator'" json:"role"`
	Status       string     `gorm:"type:varchar(20);index;not null;default:'active'" json:"status"`
	// TOTPSecret stores the RFC 6238 shared secret. It is encrypted at rest
	// via the BeforeSave/AfterFind hooks when storage encryption is enabled;
	// the column name keeps the encrypted-at-rest contract explicit.
	TOTPSecret           string     `gorm:"column:totp_secret_encrypted;type:text" json:"-"`
	TOTPEnabled          bool       `gorm:"not null;default:false" json:"totp_enabled"`
	TOTPBackupCodesHash  string     `gorm:"column:totp_backup_codes_hash;type:text" json:"-"`
	EncryptionStatus     string     `gorm:"type:varchar(20);default:'plain_text'" json:"-"`
	LastLoginAt          *time.Time `gorm:"type:timestamp;null" json:"last_login_at,omitempty"`
	CreatedAt            time.Time  `gorm:"index;not null" json:"created_at"`
	UpdatedAt            time.Time  `gorm:"index;not null" json:"updated_at"`
}

// TableName sets the table name.
func (TableAdminUser) TableName() string { return "admin_users" }

var (
	errEmptyAdminUsername  = errors.New("admin username is required")
	errInvalidAdminUsername = errors.New("admin username must not contain whitespace")
	errInvalidAdminRole    = errors.New("admin role must be one of platform-admin/operator/finance/auditor")
	errInvalidAdminStatus  = errors.New("admin status must be one of active/disabled")
)

// AdminRoleValid reports whether role is a known admin role.
func AdminRoleValid(role string) bool {
	switch role {
	case AdminRolePlatformAdmin, AdminRoleOperator, AdminRoleFinance, AdminRoleAuditor:
		return true
	default:
		return false
	}
}

// AdminStatusValid reports whether status is a known admin status.
func AdminStatusValid(status string) bool {
	return status == AdminStatusActive || status == AdminStatusDisabled
}

// NormalizeAdminUsername lowercases and trims an admin username/email for
// unique lookup. All read/write paths must apply this before querying.
func NormalizeAdminUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// BeforeSave normalizes fields, validates enums and encrypts the TOTP secret
// when storage encryption is enabled.
func (u *TableAdminUser) BeforeSave(tx *gorm.DB) error {
	u.Username = NormalizeAdminUsername(u.Username)
	u.DisplayName = strings.TrimSpace(u.DisplayName)
	if u.Username == "" {
		return errEmptyAdminUsername
	}
	if strings.ContainsAny(u.Username, " \t\r\n") {
		return errInvalidAdminUsername
	}
	if u.Status == "" {
		u.Status = AdminStatusActive
	}
	if u.Role == "" {
		u.Role = AdminRoleOperator
	}
	if !AdminRoleValid(u.Role) {
		return errInvalidAdminRole
	}
	if !AdminStatusValid(u.Status) {
		return errInvalidAdminStatus
	}
	if encrypt.IsEnabled() && u.TOTPSecret != "" {
		if err := encryptString(&u.TOTPSecret); err != nil {
			return err
		}
		u.EncryptionStatus = EncryptionStatusEncrypted
	}
	return nil
}

// AfterFind decrypts the TOTP secret when it is stored encrypted.
func (u *TableAdminUser) AfterFind(tx *gorm.DB) error {
	if u.EncryptionStatus == EncryptionStatusEncrypted && u.TOTPSecret != "" {
		if err := decryptString(&u.TOTPSecret); err != nil {
			return err
		}
	}
	return nil
}

// IsActive reports whether this admin account may authenticate.
func (u *TableAdminUser) IsActive() bool {
	return u != nil && u.Status == AdminStatusActive
}

// IsPlatformAdmin reports whether the account currently has the highest role.
func (u *TableAdminUser) IsPlatformAdmin() bool {
	return u != nil && u.Role == AdminRolePlatformAdmin
}

// SetPassword hashes plaintext with bcrypt and stores the digest.
func (u *TableAdminUser) SetPassword(plaintext string) error {
	if plaintext == "" {
		return errors.New("admin password is required")
	}
	hashed, err := encrypt.Hash(plaintext)
	if err != nil {
		return err
	}
	u.PasswordHash = hashed
	return nil
}

// VerifyPassword checks the supplied plaintext against the stored bcrypt hash.
func (u *TableAdminUser) VerifyPassword(plaintext string) (bool, error) {
	if u == nil || u.PasswordHash == "" || plaintext == "" {
		return false, nil
	}
	return encrypt.CompareHash(u.PasswordHash, plaintext)
}
