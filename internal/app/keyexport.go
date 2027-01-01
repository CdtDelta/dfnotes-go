package app

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"dfnotes-go/internal/keyfile"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/version"

	"github.com/google/uuid"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// PublicKeyInfo is what Settings shows about the signing key.
type PublicKeyInfo struct {
	// Fingerprint is the SHA-256 of the public key, 64 hex characters.
	Fingerprint string `json:"fingerprint"`
	// Display is the fingerprint grouped in fours for reading.
	Display string `json:"display"`
	// DefaultFileName is the suggested name for the exported key file.
	DefaultFileName string `json:"default_file_name"`
}

// GetPublicKeyInfo returns the fingerprint of the logged-in examiner's
// signing key.
func (a *App) GetPublicKeyInfo() (PublicKeyInfo, error) {
	if err := a.requireLogin(); err != nil {
		return PublicKeyInfo{}, err
	}
	user := a.session.User()
	if user == nil {
		return PublicKeyInfo{}, errNotAuthenticated
	}
	fp := keyfile.Fingerprint(user.PublicKey)
	return PublicKeyInfo{
		Fingerprint:     fp,
		Display:         keyfile.Display(fp),
		DefaultFileName: keyfile.DefaultName(user.PublicKey),
	}, nil
}

// ExportPublicKey asks where to save the examiner's public key file and
// writes it there. It returns the saved path, or "" when the dialog was
// cancelled. The file holds the public key only.
func (a *App) ExportPublicKey() (string, error) {
	info, err := a.GetPublicKeyInfo()
	if err != nil {
		return "", err
	}
	path, err := func() (string, error) {
		defer a.holdDatabaseForDialog()()
		return wailsruntime.SaveFileDialog(a.ctx, wailsruntime.SaveDialogOptions{
			Title:           "Save Public Key File",
			DefaultFilename: info.DefaultFileName,
			Filters: []wailsruntime.FileFilter{
				{DisplayName: "dfnotes public key", Pattern: "*.json"},
			},
		})
	}()
	if err != nil {
		return "", fmt.Errorf("choose where to save the key file: %w", err)
	}
	if path == "" {
		return "", nil
	}
	if err := a.writePublicKeyFile(path); err != nil {
		return "", err
	}
	return path, nil
}

// writePublicKeyFile writes the logged-in examiner's key file to path and
// records the export in the audit log.
func (a *App) writePublicKeyFile(path string) error {
	if err := a.requireLogin(); err != nil {
		return err
	}
	user := a.session.User()
	if user == nil {
		return errNotAuthenticated
	}
	doc, err := keyfile.New(user.PublicKey, user.Name, user.Organization, user.UserID, version.AppVersion, time.Now())
	if err != nil {
		return err
	}
	data, err := doc.Marshal()
	if err != nil {
		return err
	}
	// The key is public, so the file is readable by others on purpose.
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write the key file: %w", err)
	}

	details, _ := json.Marshal(map[string]string{
		"action":      "export_public_key",
		"fingerprint": doc.Fingerprint,
		"file":        filepath.Base(path),
	})
	entry := &models.AuditLog{
		LogID:      uuid.New().String(),
		UserID:     user.UserID,
		Action:     models.AuditActionExport,
		EntityType: "user",
		EntityID:   user.UserID,
		Details:    details,
		CreatedAt:  time.Now().UTC(),
	}
	if err := a.auditRepo.Create(a.ctx, entry); err != nil {
		// The file is already written and holds nothing secret; the export
		// stands and the missing entry is logged.
		log.Printf("AUDIT WRITE FAILED: action=%s entity=%s/%s: %v", entry.Action, entry.EntityType, entry.EntityID, err)
	}
	return nil
}
