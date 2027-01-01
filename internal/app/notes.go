package app

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"dfnotes-go/internal/database"
	"dfnotes-go/internal/services"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// CommitNote creates a new immutable note block in the chain.
func (a *App) CommitNote(req services.CommitNoteRequest) (*services.NoteBlockResponse, error) {
	resp, err := a.noteService.CommitNote(a.ctx, req)
	if err != nil {
		if database.IsBusy(err) {
			return nil, errors.New(noteNotSavedBusyMessage)
		}
		return nil, err
	}
	// Best-effort IOC detection -- failure does not fail the commit.
	if detectErr := a.iocService.DetectAndStore(
		a.ctx, req.CaseID, resp.BlockID, req.Content, resp.AuthorID,
	); detectErr != nil {
		log.Printf("ioc detection failed for block %s: %v", resp.BlockID, detectErr)
	}
	return resp, nil
}

// RecordReceiptMismatch commits the signed record that lets a case take
// notes again after Commit Note refused because the stored chain receipt
// does not match the case. See NoteService.RecordReceiptMismatch.
func (a *App) RecordReceiptMismatch(caseID, explanation string) (*services.NoteBlockResponse, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	resp, err := a.noteService.RecordReceiptMismatch(a.ctx, caseID, explanation)
	if err != nil {
		if database.IsBusy(err) {
			return nil, errors.New(noteNotSavedBusyMessage)
		}
		return nil, err
	}
	return resp, nil
}

// ListNotes returns all note blocks for a case, decrypted and verified.
func (a *App) ListNotes(caseID string) ([]services.NoteBlockResponse, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return a.noteService.ListNotes(a.ctx, caseID)
}

// ListEvidenceNotes returns all note blocks for a specific evidence item, decrypted and verified.
func (a *App) ListEvidenceNotes(caseID, evidenceItemID string) ([]services.NoteBlockResponse, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return a.noteService.ListEvidenceNotes(a.ctx, caseID, evidenceItemID)
}

// SaveAttachment saves an encrypted attachment.
func (a *App) SaveAttachment(req services.SaveAttachmentRequest) (*services.AttachmentResponse, error) {
	if err := a.requireCaseUnlocked(req.CaseID); err != nil {
		return nil, err
	}
	return a.noteService.SaveAttachment(a.ctx, req)
}

// GetAttachment retrieves and decrypts an attachment.
func (a *App) GetAttachment(caseID, attachmentID string) (*services.AttachmentResponse, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return a.noteService.GetAttachment(a.ctx, caseID, attachmentID)
}

// AttachImage opens a native file dialog for images, reads the selected file,
// encrypts it, and saves it as an attachment. Returns the attachment response.
// Returns nil (no error) if the user cancels the dialog.
func (a *App) AttachImage(caseID string) (*services.AttachmentResponse, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	release := a.holdDatabaseForDialog()
	selectedFile, err := wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Select Image",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Images", Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.bmp;*.webp;*.svg"},
		},
	})
	release()
	if err != nil {
		return nil, fmt.Errorf("file dialog: %w", err)
	}
	if selectedFile == "" {
		// User cancelled
		return nil, nil
	}

	data, err := os.ReadFile(selectedFile)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	filename := filepath.Base(selectedFile)
	ext := strings.ToLower(filepath.Ext(selectedFile))
	contentType := mime.TypeByExtension(ext)
	if contentType == "" {
		contentType = "image/png"
	}

	return a.noteService.SaveAttachment(a.ctx, services.SaveAttachmentRequest{
		CaseID:      caseID,
		Filename:    filename,
		ContentType: contentType,
		Data:        base64.StdEncoding.EncodeToString(data),
	})
}
