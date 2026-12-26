package auth

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

// RFC 6238 Appendix B test vectors (SHA1, 8 digits).
func TestHOTPCodeRFC6238Vectors(t *testing.T) {
	secretBytes := []byte("12345678901234567890")
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secretBytes)
	if secret != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" {
		t.Fatalf("unexpected base32 secret: %s", secret)
	}
	vectors := []struct {
		unix int64
		want string
	}{
		{59, "94287082"},
		{1111111109, "07081804"},
		{1111111111, "14050471"},
		{1234567890, "89005924"},
		{2000000000, "69279037"},
		{20000000000, "65353130"},
	}
	for _, v := range vectors {
		counter := uint64(v.unix / TOTPPeriod)
		got := HOTPCode(secretBytes, counter, 8)
		if got != v.want {
			t.Errorf("unix=%d: got %s want %s", v.unix, got, v.want)
		}
	}
}

func TestGenerateAndValidateTOTPWindow(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}
	now := time.Unix(1700000000, 0).UTC()
	code, err := GenerateTOTP(secret, now)
	if err != nil {
		t.Fatalf("GenerateTOTP: %v", err)
	}
	if len(code) != TOTPDigits {
		t.Fatalf("code length = %d, want %d", len(code), TOTPDigits)
	}
	if !ValidateTOTP(secret, code, now) {
		t.Fatal("current code must validate")
	}
	if !ValidateTOTP(secret, code, now.Add(-TOTPPeriod*time.Second)) {
		t.Fatal("previous step (±1 window) must validate")
	}
	if !ValidateTOTP(secret, code, now.Add(TOTPPeriod*time.Second)) {
		t.Fatal("next step (±1 window) must validate")
	}
	if ValidateTOTP(secret, code, now.Add(2*TOTPPeriod*time.Second)) {
		t.Fatal("±2 steps must be rejected")
	}
	if ValidateTOTP(secret, "000000", now) && code != "000000" {
		t.Fatal("wrong code must be rejected")
	}
	if ValidateTOTP(secret, "12ab56", now) {
		t.Fatal("non-numeric code must be rejected")
	}
	// Normalization accepts spaces/dashes.
	spaced := code[:3] + " " + code[3:]
	if !ValidateTOTP(secret, spaced, now) {
		t.Fatal("spaced code should normalize and validate")
	}
}

func TestBuildOTPAuthURI(t *testing.T) {
	uri := BuildOTPAuthURI("celer-route", "alice@example.com", "JBSWY3DPEHPK3PXP")
	if !strings.HasPrefix(uri, "otpauth://totp/") {
		t.Fatalf("unexpected uri: %s", uri)
	}
	for _, want := range []string{"secret=JBSWY3DPEHPK3PXP", "issuer=celer-route", "algorithm=SHA1", "digits=6", "period=30"} {
		if !strings.Contains(uri, want) {
			t.Errorf("uri %s missing %s", uri, want)
		}
	}
}

func TestBackupCodesOneTimeUse(t *testing.T) {
	plain, hashes, err := GenerateBackupCodes(4)
	if err != nil {
		t.Fatalf("GenerateBackupCodes: %v", err)
	}
	if len(plain) != 4 || len(hashes) != 4 {
		t.Fatalf("got %d plain / %d hashes", len(plain), len(hashes))
	}
	seen := map[string]struct{}{}
	for i, code := range plain {
		if _, dup := seen[code]; dup {
			t.Fatalf("duplicate backup code %s", code)
		}
		seen[code] = struct{}{}
		if hashes[i] == code {
			t.Fatal("hash must not equal plaintext code")
		}
	}
	remaining, ok := VerifyAndConsumeBackupCode(hashes, plain[1])
	if !ok {
		t.Fatal("backup code should verify")
	}
	if len(remaining) != 3 {
		t.Fatalf("remaining = %d, want 3", len(remaining))
	}
	if _, ok := VerifyAndConsumeBackupCode(remaining, plain[1]); ok {
		t.Fatal("consumed backup code must not verify again")
	}
	if _, ok := VerifyAndConsumeBackupCode(hashes, "deadbeef"); ok {
		t.Fatal("unknown backup code must fail")
	}
}
