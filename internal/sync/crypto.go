package sync

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	sealPrefix    = "krseal:v1:"
	sealAAD       = "keyroute-sync-v1"
	verifierPlain = "keyroute-sync-verifier-v1"
)

func newSalt() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

func deriveKey(passphrase, saltB64 string) ([]byte, error) {
	salt, err := base64.StdEncoding.DecodeString(strings.TrimSpace(saltB64))
	if err != nil || len(salt) == 0 {
		return nil, errors.New("invalid sync salt")
	}
	return argon2.IDKey([]byte(passphrase), salt, 1, 64*1024, 4, 32), nil
}

func sealString(key []byte, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := gcm.Seal(nonce, nonce, []byte(plaintext), []byte(sealAAD))
	return sealPrefix + base64.StdEncoding.EncodeToString(out), nil
}

func openString(key []byte, sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	if !strings.HasPrefix(sealed, sealPrefix) {
		return "", errors.New("unsupported encrypted value format")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, sealPrefix))
	if err != nil {
		return "", errors.New("invalid encrypted value")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("invalid encrypted value")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(sealAAD))
	if err != nil {
		return "", errors.New("could not decrypt synced secret (wrong sync passphrase?)")
	}
	return string(plain), nil
}

func makeVerifier(key []byte) (string, error) {
	return sealString(key, verifierPlain)
}

func checkVerifier(key []byte, verifier string) bool {
	plain, err := openString(key, verifier)
	return err == nil && plain == verifierPlain
}

func sealErr(what string, err error) error {
	return fmt.Errorf("encrypt %s: %w", what, err)
}
