// Package secrets keeps plugin credentials out of the configuration document:
// they are sealed with AES-256-GCM and stored in their own table.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// KeySize is the master key length in bytes (AES-256).
const KeySize = 32

// Cipher seals and opens secrets with AES-256-GCM.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher builds a cipher from a 32-byte master key.
func NewCipher(key []byte) (*Cipher, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("secrets: key must be %d bytes, got %d", KeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secrets: new cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secrets: new gcm: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// AAD binds a ciphertext to the row and path it belongs to, so a value cannot
// be moved to another owner or field.
func AAD(ownerType string, ownerID int64, key string) []byte {
	return []byte(ownerType + "|" + strconv.FormatInt(ownerID, 10) + "|" + key)
}

// Encrypt seals plaintext with aad and returns base64(nonce || ciphertext).
// The additional data binds a ciphertext to the row and path it belongs to,
// so a value cannot be moved to another owner or field.
func (c *Cipher) Encrypt(plaintext string, aad []byte) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("secrets: nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), aad)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt reverses Encrypt. A wrong key, a wrong aad or a tampered value all
// surface as an error rather than as a silently wrong secret.
func (c *Cipher) Decrypt(encoded string, aad []byte) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("secrets: decode: %w", err)
	}
	size := c.aead.NonceSize()
	if len(raw) < size {
		return "", errors.New("secrets: ciphertext is too short")
	}
	plaintext, err := c.aead.Open(nil, raw[:size], raw[size:], aad)
	if err != nil {
		return "", fmt.Errorf("secrets: open: %w", err)
	}
	return string(plaintext), nil
}
