package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- RFC 6238 TOTP standard mandates HMAC-SHA1
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpPeriodSeconds = 30
	totpDigits        = 6
)

var totpBase32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateTOTPSecret generates a 160-bit Base32-encoded TOTP secret.
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generating TOTP secret: %w", err)
	}
	return totpBase32.EncodeToString(buf), nil
}

// BuildTOTPURI creates an otpauth:// provisioning URI compatible with authenticator apps.
func BuildTOTPURI(issuer, account, secret string) string {
	if strings.TrimSpace(issuer) == "" {
		issuer = "ZeroBlocks"
	}
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return fmt.Sprintf("otpauth://totp/%s?%s", label, q.Encode())
}

// GenerateTOTPCode computes the 6-digit RFC 6238 TOTP code for secret at timestamp at.
func GenerateTOTPCode(secret string, at time.Time) (string, error) {
	normalized := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	key, err := totpBase32.DecodeString(normalized)
	if err != nil {
		return "", fmt.Errorf("decoding TOTP secret: %w", err)
	}

	counter := uint64(at.UTC().Unix() / totpPeriodSeconds) // #nosec G115 -- Unix timestamp is positive
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)

	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	codeInt := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])

	mod := codeInt % 1_000_000
	return fmt.Sprintf("%0*d", totpDigits, mod), nil
}

// VerifyTOTPCode validates a 6-digit TOTP code allowing +/- 1 time step of clock skew.
func VerifyTOTPCode(secret, code string, at time.Time) bool {
	cleaned := strings.TrimSpace(code)
	if len(cleaned) != totpDigits {
		return false
	}
	for _, delta := range []time.Duration{-totpPeriodSeconds * time.Second, 0, totpPeriodSeconds * time.Second} {
		expected, err := GenerateTOTPCode(secret, at.Add(delta))
		if err != nil {
			return false
		}
		if subtle.ConstantTimeCompare([]byte(cleaned), []byte(expected)) == 1 {
			return true
		}
	}
	return false
}
