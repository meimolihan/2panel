// Package secure encrypts small secret values at rest with AES-GCM. The key is
// generated once into the data directory and never returned by any API.
package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const valuePrefix = "enc:v1:"

var (
	mu     sync.RWMutex
	aead   cipher.AEAD
	loaded bool
)

// Init loads or creates data/secret.key and prepares the AEAD. It is safe to
// call repeatedly; subsequent calls reuse the in-memory key.
func Init(dataDir string) error {
	mu.Lock()
	defer mu.Unlock()
	if loaded {
		return nil
	}
	if dataDir == "" {
		return fmt.Errorf("secure: data dir is required")
	}
	keyPath := filepath.Join(dataDir, "secret.key")
	key, err := os.ReadFile(keyPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return err
		}
		if err := os.WriteFile(keyPath, key, 0600); err != nil {
			return err
		}
	} else if len(key) != 32 {
		return fmt.Errorf("secure: invalid key length")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	aead = gcm
	loaded = true
	return nil
}

// EncryptString returns an authenticated ciphertext with a recognizable prefix.
// Empty input is returned unchanged.
func EncryptString(plain string) string {
	if plain == "" {
		return ""
	}
	if IsEncrypted(plain) {
		return plain
	}
	mu.RLock()
	defer mu.RUnlock()
	if !loaded {
		// Never silently store a secret in clear text: fail closed.
		return ""
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return ""
	}
	out := aead.Seal(nonce, nonce, []byte(plain), nil)
	return valuePrefix + base64.RawURLEncoding.EncodeToString(out)
}

// DecryptString reverses EncryptString. Clear-text and empty values pass through
// for backward compatibility with pre-existing rows.
func DecryptString(value string) string {
	if value == "" || !IsEncrypted(value) {
		return value
	}
	mu.RLock()
	defer mu.RUnlock()
	if !loaded {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(value, valuePrefix))
	if err != nil || len(raw) < aead.NonceSize() {
		return ""
	}
	nonce, payload := raw[:aead.NonceSize()], raw[aead.NonceSize():]
	plain, err := aead.Open(nil, nonce, payload, nil)
	if err != nil {
		return ""
	}
	return string(plain)
}

// IsEncrypted reports whether the value uses the secure envelope.
func IsEncrypted(value string) bool {
	return strings.HasPrefix(value, valuePrefix)
}

// EncryptMap encrypts every string value and returns a new map.
func EncryptMap(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for k, v := range values {
		out[k] = EncryptString(v)
	}
	return out
}

// DecryptMap decrypts every encrypted value; plain values are preserved.
func DecryptMap(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for k, v := range values {
		out[k] = DecryptString(v)
	}
	return out
}

// Mask returns a UI-safe representation of any secret value.
func Mask(value string) string {
	if value == "" {
		return ""
	}
	return "********"
}
