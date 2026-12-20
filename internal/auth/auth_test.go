package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestArgon2idPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("super-secret-pass")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}

	ok, err := VerifyPassword("super-secret-pass", hash)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(correct) = (%v, %v), want (true, nil)", ok, err)
	}

	ok, err = VerifyPassword("wrong-password", hash)
	if err != nil || ok {
		t.Fatalf("VerifyPassword(wrong) = (%v, %v), want (false, nil)", ok, err)
	}

	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected error for short password")
	}
}

func TestSecretBoxEncryptDecryptAndPersistMasterKey(t *testing.T) {
	dir := t.TempDir()
	key1, err := LoadOrCreateMasterKey("", dir)
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey(1) error = %v", err)
	}
	key2, err := LoadOrCreateMasterKey("", dir)
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey(2) error = %v", err)
	}
	if string(key1) != string(key2) {
		t.Fatal("expected persisted master key to match across reloads")
	}

	box, err := NewSecretBox(key1)
	if err != nil {
		t.Fatalf("NewSecretBox() error = %v", err)
	}

	enc, err := box.Encrypt("my-totp-secret")
	if err != nil {
		t.Fatalf("Encrypt() error = %v", err)
	}
	if enc == "my-totp-secret" {
		t.Fatal("encrypted output must not equal plaintext")
	}

	dec, err := box.Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt() error = %v", err)
	}
	if dec != "my-totp-secret" {
		t.Errorf("Decrypt() = %q, want %q", dec, "my-totp-secret")
	}
}

func TestTOTPGenerateAndVerify(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret() error = %v", err)
	}

	now := time.Now().UTC()
	code, err := GenerateTOTPCode(secret, now)
	if err != nil {
		t.Fatalf("GenerateTOTPCode() error = %v", err)
	}
	if !VerifyTOTPCode(secret, code, now) {
		t.Fatalf("VerifyTOTPCode() failed for freshly generated code %q", code)
	}
	if VerifyTOTPCode(secret, "000000", now) && code != "000000" {
		t.Fatal("VerifyTOTPCode() accepted invalid code")
	}
}

func TestRBACRoleHierarchy(t *testing.T) {
	if !HasMinRole(RoleAdmin, RoleEditor) {
		t.Error("admin should satisfy editor role")
	}
	if !HasMinRole(RoleAuthor, RoleAuthor) {
		t.Error("author should satisfy author role")
	}
	if HasMinRole(RoleContributor, RoleAuthor) {
		t.Error("contributor must not satisfy author role")
	}
	if HasMinRole(RoleSubscriber, RoleAdmin) {
		t.Error("subscriber must not satisfy admin role")
	}
	if IsValidRole("superuser") {
		t.Error("superuser must not be a valid role")
	}
}

func TestRateLimiterBackoffAndReset(t *testing.T) {
	rl := NewRateLimiter(3, time.Minute, 10*time.Second, time.Minute)
	key := "login:ip:1.2.3.4"

	for i := 0; i < 3; i++ {
		if ok, _ := rl.Allow(key); !ok {
			t.Fatalf("attempt %d unexpectedly blocked", i+1)
		}
		rl.RecordFailure(key)
	}

	if ok, retry := rl.Allow(key); ok || retry <= 0 {
		t.Fatalf("expected key to be blocked after 3 failures, got ok=%v retry=%v", ok, retry)
	}

	rl.Reset(key)
	if ok, _ := rl.Allow(key); !ok {
		t.Fatal("expected key to be allowed after Reset")
	}
}

func TestClientIPTrustedProxies(t *testing.T) {
	trusted := ParseTrustedProxies([]string{"10.0.0.0/8"})

	reqTrusted := httptest.NewRequest(http.MethodGet, "/", nil)
	reqTrusted.RemoteAddr = "10.1.2.3:4567"
	reqTrusted.Header.Set("CF-Connecting-IP", "203.0.113.10")
	if got := ClientIP(reqTrusted, trusted); got != "203.0.113.10" {
		t.Errorf("trusted proxy ClientIP = %q, want 203.0.113.10", got)
	}

	reqUntrusted := httptest.NewRequest(http.MethodGet, "/", nil)
	reqUntrusted.RemoteAddr = "198.51.100.5:4567"
	reqUntrusted.Header.Set("CF-Connecting-IP", "203.0.113.10")
	if got := ClientIP(reqUntrusted, trusted); got != "198.51.100.5" {
		t.Errorf("untrusted peer ClientIP = %q, want 198.51.100.5", got)
	}
}
