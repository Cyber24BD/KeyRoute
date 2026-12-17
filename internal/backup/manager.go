package backup

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"keyroute/internal/store"
)

// SecretStore is the subset of secrets.Manager the backup system needs. It is
// an interface so tests can use an in-memory store instead of the OS keychain.
type SecretStore interface {
	Get(ref string) (string, error)
	Set(ref, secret string) error
	Delete(ref string) error
}

const previewTTL = 10 * time.Minute

type previewEntry struct {
	payload   *Payload
	fileSize  int64
	createdAt time.Time
}

// Manager owns encrypted exports and the short-lived decrypted import previews.
type Manager struct {
	store      *store.Store
	secrets    SecretStore
	appVersion string

	mu       sync.Mutex
	previews map[string]*previewEntry
}

// NewManager creates a backup manager.
func NewManager(st *store.Store, sec SecretStore, appVersion string) *Manager {
	return &Manager{
		store:      st,
		secrets:    sec,
		appVersion: appVersion,
		previews:   map[string]*previewEntry{},
	}
}

// Export gathers the selected sections, encrypts them with password and writes
// the backup atomically to path.
func (m *Manager) Export(path, password string, sections SectionSelection) (ExportResult, error) {
	if err := ValidatePassword(password); err != nil {
		return ExportResult{}, err
	}
	if !sections.Any() {
		return ExportResult{}, errors.New("select at least one section to export")
	}
	if err := sections.ValidateDependencies(); err != nil {
		return ExportResult{}, err
	}
	path = expandPath(path)
	if path == "" {
		return ExportResult{}, errors.New("choose where to save the backup")
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return ExportResult{}, errors.New("backup path is a directory")
	}
	if filepath.Ext(path) == "" {
		path += FileExtension
	}

	payload, counts, warnings, err := m.buildPayload(sections)
	if err != nil {
		return ExportResult{}, err
	}
	data, err := encryptPayload(payload, password)
	if err != nil {
		return ExportResult{}, err
	}
	if err := writeFileAtomic(path, data); err != nil {
		return ExportResult{}, err
	}
	if warnings == nil {
		warnings = []string{}
	}
	return ExportResult{
		Path:     path,
		Bytes:    int64(len(data)),
		Counts:   counts,
		Sections: sections.Keys(),
		Warnings: warnings,
	}, nil
}

// Preview decrypts a backup, verifies the password and computes what an import
// would add or skip. It never writes to the database or secret store. The
// decrypted payload is kept in memory under a short-lived token so Apply does
// not need the password again.
func (m *Manager) Preview(path, password string) (ImportPreview, error) {
	path = expandPath(path)
	if path == "" {
		return ImportPreview{}, errors.New("choose a backup file to import")
	}
	payload, fileSize, err := decryptFile(path, password)
	if err != nil {
		return ImportPreview{}, err
	}
	if payload == nil {
		return ImportPreview{}, ErrNotBackup
	}

	opts := ImportOptions{Sections: payload.Sections.WithoutSettings(), ModelPlacement: "append"}
	preview, _, err := m.run(payload, opts, true)
	if err != nil {
		return ImportPreview{}, err
	}
	token, err := randomToken()
	if err != nil {
		return ImportPreview{}, err
	}
	preview.Token = token
	preview.FileSize = fileSize
	preview.Metadata = Metadata{
		AppVersion:    payload.AppVersion,
		SchemaVersion: payload.SchemaVersion,
		CreatedAt:     payload.CreatedAt,
		FormatVersion: payload.FormatVersion,
	}
	preview.ModelPlacementDefault = "append"
	if payload.Sections.Settings && len(payload.Settings) > 0 {
		preview.SettingsPresent = true
		preview.SettingsNote = "Settings are included in the file for reference, but import keeps this machine's current settings (port, theme, auto mode)."
	}

	m.mu.Lock()
	m.cleanupLocked()
	m.previews[token] = &previewEntry{payload: payload, fileSize: fileSize, createdAt: time.Now()}
	m.mu.Unlock()
	return preview, nil
}

// Apply commits a previously previewed import. The preview token is consumed
// whether the import succeeds or fails.
func (m *Manager) Apply(token string, opts ImportOptions) (ImportResult, error) {
	m.mu.Lock()
	m.cleanupLocked()
	entry, ok := m.previews[token]
	if ok {
		delete(m.previews, token)
	}
	m.mu.Unlock()
	if !ok || entry == nil {
		return ImportResult{}, errors.New("import preview expired or was already used; choose the file and preview again")
	}
	payload := entry.payload

	if opts.ModelPlacement == "" {
		opts.ModelPlacement = "append"
	}
	if opts.ModelPlacement != "append" && opts.ModelPlacement != "top" {
		return ImportResult{}, errors.New("model placement must be append or top")
	}
	opts.Sections = opts.Sections.intersect(payload.Sections).WithoutSettings()
	if !opts.Sections.Any() {
		return ImportResult{}, errors.New("select at least one section to import")
	}

	_, result, err := m.run(payload, opts, false)
	return result, err
}

// Cancel discards a pending preview token and its decrypted payload.
func (m *Manager) Cancel(token string) {
	m.mu.Lock()
	if entry, ok := m.previews[token]; ok {
		if entry != nil {
			entry.payload = nil
		}
		delete(m.previews, token)
	}
	m.mu.Unlock()
}

func (m *Manager) cleanupLocked() {
	cutoff := time.Now().Add(-previewTTL)
	for token, entry := range m.previews {
		if entry == nil || entry.createdAt.Before(cutoff) {
			if entry != nil {
				entry.payload = nil
			}
			delete(m.previews, token)
		}
	}
}

// run executes the import planner against a transaction. When dry is true all
// writes are skipped and the transaction is rolled back.
func (m *Manager) run(payload *Payload, opts ImportOptions, dry bool) (ImportPreview, ImportResult, error) {
	tx, err := m.store.DB().Begin()
	if err != nil {
		return ImportPreview{}, ImportResult{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	im := newImporter(tx, m.secrets, payload, opts, dry)
	if err := im.loadLocalIndexes(); err != nil {
		return ImportPreview{}, ImportResult{}, err
	}
	if err := im.run(); err != nil {
		im.cleanupSecrets()
		return ImportPreview{}, ImportResult{}, err
	}
	if !dry {
		if err := tx.Commit(); err != nil {
			im.cleanupSecrets()
			return ImportPreview{}, ImportResult{}, err
		}
		committed = true
	}

	preview := im.preview()
	result := im.result()
	return preview, result, nil
}
