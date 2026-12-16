// Package secrets stores provider API keys in the OS credential store when
// available and falls back to a user-protected local file otherwise.
package secrets

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/zalando/go-keyring"
)

const serviceName = "KeyRoute"

// Manager resolves secrets by reference ID.
type Manager struct {
	fallbackPath string

	mu          sync.Mutex
	useFallback bool
	loaded      bool
	fallback    map[string]string
}

// NewManager creates a secret manager using fallbackPath for the local fallback.
func NewManager(fallbackPath string) *Manager {
	return &Manager{fallbackPath: fallbackPath}
}

// NewRef generates a new unique secret reference.
func NewRef() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is extremely unlikely; fall back to a fixed prefix.
		return "kr_key_fallback"
	}
	return "kr_key_" + hex.EncodeToString(b)
}

// UsingFallback reports whether the OS keychain was unavailable and the local
// fallback file is in use.
func (m *Manager) UsingFallback() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.useFallback
}

// Set stores secret under ref.
func (m *Manager) Set(ref, secret string) error {
	if ref == "" {
		return errors.New("empty secret reference")
	}
	if err := keyring.Set(serviceName, ref, secret); err == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.useFallback = true
	m.ensureLoadedLocked()
	m.fallback[ref] = secret
	return m.saveLocked()
}

// Get retrieves the secret for ref.
func (m *Manager) Get(ref string) (string, error) {
	if ref == "" {
		return "", errors.New("empty secret reference")
	}
	if secret, err := keyring.Get(serviceName, ref); err == nil && secret != "" {
		return secret, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLoadedLocked()
	secret, ok := m.fallback[ref]
	if !ok {
		return "", errors.New("secret not found")
	}
	return secret, nil
}

// Delete removes a secret from both stores.
func (m *Manager) Delete(ref string) error {
	if ref == "" {
		return nil
	}
	_ = keyring.Delete(serviceName, ref)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLoadedLocked()
	if _, ok := m.fallback[ref]; ok {
		delete(m.fallback, ref)
		return m.saveLocked()
	}
	return nil
}

func (m *Manager) ensureLoadedLocked() {
	if m.loaded {
		return
	}
	m.loaded = true
	m.fallback = map[string]string{}
	data, err := os.ReadFile(m.fallbackPath)
	if err != nil {
		return
	}
	_ = json.Unmarshal(data, &m.fallback)
}

func (m *Manager) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(m.fallbackPath), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m.fallback, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(m.fallbackPath, data, 0o600)
}
