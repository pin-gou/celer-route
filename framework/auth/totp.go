package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// RFC 6238 TOTP parameters used by the admin 2FA flow.
const (
	TOTPPeriod = 30
	TOTPDigits = 6
	TOTPSkew   = 1 // allow one step before/after (total ±30s)
	TOTPIssuer = "celer-route"
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateTOTPSecret returns a fresh base32-encoded 160-bit secret.
func GenerateTOTPSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate totp secret: %w", err)
	}
	return base32NoPad.EncodeToString(raw), nil
}

// normalizeTOTPSecret accepts secrets with/without spaces and padding and
// returns uppercase base32 without padding.
func normalizeTOTPSecret(secret string) string {
	cleaned := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	cleaned = strings.TrimRight(cleaned, "=")
	return cleaned
}

func decodeTOTPSecret(secret string) ([]byte, error) {
	norm := normalizeTOTPSecret(secret)
	if norm == "" {
		return nil, fmt.Errorf("totp secret is empty")
	}
	raw, err := base32NoPad.DecodeString(norm)
	if err != nil {
		// Retry with standard padded decoder for leniency.
		raw, err = base32.StdEncoding.DecodeString(norm + strings.Repeat("=", (8-len(norm)%8)%8))
		if err != nil {
			return nil, fmt.Errorf("decode totp secret: %w", err)
		}
	}
	return raw, nil
}

// HOTPCode computes the RFC 4226 HMAC-SHA1 dynamic truncation code for the
// supplied counter and digit length (used directly by RFC test vectors and by
// TOTP below).
func HOTPCode(secret []byte, counter uint64, digits int) string {
	if digits <= 0 || digits > 10 {
		digits = TOTPDigits
	}
	mac := hmac.New(sha1.New, secret)
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	binaryCode := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	mod := uint32(1)
	for i := 0; i < digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, binaryCode%mod)
}

// GenerateTOTP returns the current TOTP code for a base32 secret at time t.
func GenerateTOTP(secret string, t time.Time) (string, error) {
	raw, err := decodeTOTPSecret(secret)
	if err != nil {
		return "", err
	}
	counter := uint64(t.UTC().Unix() / TOTPPeriod)
	return HOTPCode(raw, counter, TOTPDigits), nil
}

// NormalizeTOTPCode strips whitespace/dashes from a user-supplied code.
func NormalizeTOTPCode(code string) string {
	replacer := strings.NewReplacer(" ", "", "-", "", "\t", "")
	return replacer.Replace(strings.TrimSpace(code))
}

// ValidateTOTP verifies a 6-digit code against the secret, accepting ±TOTPSkew
// time steps. Comparison is constant-time.
func ValidateTOTP(secret, code string, t time.Time) bool {
	code = NormalizeTOTPCode(code)
	if len(code) != TOTPDigits {
		return false
	}
	raw, err := decodeTOTPSecret(secret)
	if err != nil {
		return false
	}
	step := t.UTC().Unix() / TOTPPeriod
	matched := false
	for offset := -TOTPSkew; offset <= TOTPSkew; offset++ {
		candidateStep := step + int64(offset)
		if candidateStep < 0 {
			continue
		}
		candidate := HOTPCode(raw, uint64(candidateStep), TOTPDigits)
		if subtle.ConstantTimeCompare([]byte(candidate), []byte(code)) == 1 {
			matched = true
		}
	}
	return matched
}

// BuildOTPAuthURI formats a standard otpauth:// URI for authenticator apps.
func BuildOTPAuthURI(issuer, account, secret string) string {
	if issuer == "" {
		issuer = TOTPIssuer
	}
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	q := url.Values{}
	q.Set("secret", normalizeTOTPSecret(secret))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprintf("%d", TOTPDigits))
	q.Set("period", fmt.Sprintf("%d", TOTPPeriod))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// GenerateBackupCodes creates random one-time recovery codes and their SHA-256
// hashes. Plain codes are returned for one-time display only; only hashes are
// persisted.
func GenerateBackupCodes(count int) (plain []string, hashes []string, err error) {
	if count <= 0 {
		count = 8
	}
	plain = make([]string, 0, count)
	hashes = make([]string, 0, count)
	seen := make(map[string]struct{}, count)
	for len(plain) < count {
		raw := make([]byte, 5)
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, fmt.Errorf("generate backup code: %w", err)
		}
		code := strings.ToLower(hex.EncodeToString(raw))
		formatted := code[:4] + "-" + code[4:]
		if _, dup := seen[formatted]; dup {
			continue
		}
		seen[formatted] = struct{}{}
		plain = append(plain, formatted)
		hashes = append(hashes, HashBackupCode(formatted))
	}
	return plain, hashes, nil
}

// HashBackupCode normalizes a backup code and returns its SHA-256 hex digest.
func HashBackupCode(code string) string {
	normalized := strings.ToLower(NormalizeTOTPCode(code))
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

// VerifyAndConsumeBackupCode checks code against the stored hashes. When a
// match is found it returns the remaining hashes (excluding the consumed one)
// and ok=true. Comparison is constant-time.
func VerifyAndConsumeBackupCode(hashes []string, code string) (remaining []string, ok bool) {
	if len(hashes) == 0 || strings.TrimSpace(code) == "" {
		return hashes, false
	}
	candidate := HashBackupCode(code)
	for i, h := range hashes {
		if subtle.ConstantTimeCompare([]byte(candidate), []byte(strings.ToLower(strings.TrimSpace(h)))) == 1 {
			remaining = append([]string{}, hashes[:i]...)
			remaining = append(remaining, hashes[i+1:]...)
			return remaining, true
		}
	}
	return hashes, false
}
