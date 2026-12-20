package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SecretBox encrypts and decrypts sensitive values at rest using AES-256-GCM.
type SecretBox struct {
	aead cipher.AEAD
}

// NewSecretBox constructs a SecretBox from a 32-byte AES-256 key.
func NewSecretBox(key []byte) (*SecretBox, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secret box key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("initializing AES cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("initializing AES-GCM: %w", err)
	}
	return &SecretBox{aead: aead}, nil
}

// LoadOrCreateMasterKey resolves a 32-byte master key from envKey, or loads/persists one in dataDir.
func LoadOrCreateMasterKey(envKey, dataDir string) ([]byte, error) {
	if trimmed := strings.TrimSpace(envKey); trimmed != "" {
		sum := sha256.Sum256([]byte(trimmed))
		return sum[:], nil
	}

	if strings.TrimSpace(dataDir) != "" {
		keyPath := filepath.Join(dataDir, ".master_key")
		// #nosec G304 -- keyPath is derived solely from configured dataDir
		if raw, err := os.ReadFile(keyPath); err == nil {
			decoded, decErr := hex.DecodeString(strings.TrimSpace(string(raw)))
			if decErr == nil && len(decoded) == 32 {
				return decoded, nil
			}
		}

		if err := os.MkdirAll(dataDir, 0o750); err != nil {
			return nil, fmt.Errorf("creating data directory for master key: %w", err)
		}
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, fmt.Errorf("generating master key: %w", err)
		}
		if err := os.WriteFile(keyPath, []byte(hex.EncodeToString(key)), 0o600); err != nil {
			return nil, fmt.Errorf("persisting master key: %w", err)
		}
		return key, nil
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generating ephemeral master key: %w", err)
	}
	return key, nil
}

// Encrypt encrypts plaintext with AES-256-GCM and returns a base64url-encoded nonce+ciphertext string.
func (b *SecretBox) Encrypt(plaintext string) (string, error) {
	if b == nil || b.aead == nil {
		return "", errors.New("secret box not initialized")
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generating nonce: %w", err)
	}
	sealed := b.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

// Decrypt decrypts a base64url-encoded AES-256-GCM payload produced by Encrypt.
func (b *SecretBox) Decrypt(encoded string) (string, error) {
	if b == nil || b.aead == nil {
		return "", errors.New("secret box not initialized")
	}
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("decoding ciphertext: %w", err)
	}
	nonceSize := b.aead.NonceSize()
	if len(data) < nonceSize {
		return "", errors.New("ciphertext too short")
	}
	nonce, ciphertext := data[:nonceSize], data[nonceSize:]
	plain, err := b.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypting ciphertext: %w", err)
	}
	return string(plain), nil
}
