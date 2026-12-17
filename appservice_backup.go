package main

import (
	"errors"

	"keyroute/internal/backup"
)

// backupSavePicker and backupOpenPicker are implemented in main() with native
// Wails dialogs. They return "" when the user cancels.
var backupSavePicker func(defaultName string) (string, error)
var backupOpenPicker func() (string, error)

// PickBackupExportPath opens the native save dialog and returns the chosen
// destination path (empty when cancelled).
func (s *AppService) PickBackupExportPath(defaultName string) (string, error) {
	if backupSavePicker == nil {
		return "", errors.New("file picker is not available (headless mode)")
	}
	return backupSavePicker(defaultName)
}

// PickBackupImportPath opens the native open dialog and returns the chosen
// backup file (empty when cancelled).
func (s *AppService) PickBackupImportPath() (string, error) {
	if backupOpenPicker == nil {
		return "", errors.New("file picker is not available (headless mode)")
	}
	return backupOpenPicker()
}

// ExportBackup writes an Argon2id + AES-256-GCM encrypted backup containing the
// selected sections.
func (s *AppService) ExportBackup(path, password string, sections backup.SectionSelection) (backup.ExportResult, error) {
	return s.runtime.Backup.Export(path, password, sections)
}

// PreviewBackupImport decrypts a backup and returns a dry-run plan. No database
// or secret-store changes are made. The returned token authorizes one Apply.
func (s *AppService) PreviewBackupImport(path, password string) (backup.ImportPreview, error) {
	return s.runtime.Backup.Preview(path, password)
}

// ApplyBackupImport commits a previewed import. Duplicates are always skipped.
func (s *AppService) ApplyBackupImport(token string, options backup.ImportOptions) (backup.ImportResult, error) {
	return s.runtime.Backup.Apply(token, options)
}

// CancelBackupImport discards a preview token without applying anything.
func (s *AppService) CancelBackupImport(token string) {
	s.runtime.Backup.Cancel(token)
}
