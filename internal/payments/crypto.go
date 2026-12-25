// Package payments owns online payment provider configuration, checkout charges, and webhook verification.
package payments

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"strings"

	"estetica/internal/platform/fault"
)

const keyBytes = 32

// ParseKey decodes a 64-character hex string into a 32-byte AES-256 key.
func ParseKey(hexStr string) ([]byte, error) {
	const op = "payments.parse_key"
	raw := strings.TrimSpace(hexStr)
	if raw == "" {
		return nil, fault.New(fault.CodePaymentKeyUnavailable, op, 503, nil)
	}
	key, err := hex.DecodeString(raw)
	if err != nil || len(key) != keyBytes {
		return nil, fault.New(fault.CodePaymentKeyInvalid, op, 500, nil)
	}
	return key, nil
}

// SealSecret encrypts plaintext with AES-256-GCM using a random 12-byte nonce prepended to the output.
func SealSecret(key []byte, plaintext string) ([]byte, error) {
	const op = "payments.seal_secret"
	if len(key) != keyBytes {
		return nil, fault.New(fault.CodePaymentKeyInvalid, op, 500, nil)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fault.New(fault.CodePaymentKeyInvalid, op, 500, nil)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fault.New(fault.CodePaymentKeyInvalid, op, 500, nil)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fault.New(fault.CodePaymentKeyUnavailable, op, 500, err)
	}
	// Never return plaintext in any error path.
	return gcm.Seal(nonce, nonce, []byte(plaintext), nil), nil
}

// OpenSecret decrypts an AES-256-GCM ciphertext produced by SealSecret.
func OpenSecret(key, ciphertext []byte) (string, error) {
	const op = "payments.open_secret"
	if len(key) != keyBytes {
		return "", fault.New(fault.CodePaymentKeyInvalid, op, 500, nil)
	}
	if len(ciphertext) == 0 {
		return "", nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fault.New(fault.CodePaymentKeyInvalid, op, 500, nil)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fault.New(fault.CodePaymentKeyInvalid, op, 500, nil)
	}
	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return "", fault.New(fault.CodePaymentSecretDecryptFailed, op, 500, errors.New("ciphertext too short"))
	}
	nonce, body := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plain, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return "", fault.New(fault.CodePaymentSecretDecryptFailed, op, 500, nil)
	}
	return string(plain), nil
}

