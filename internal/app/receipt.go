package app

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"dfnotes-go/internal/models"
	"dfnotes-go/internal/receipt"

	"github.com/google/uuid"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// ReceiptCheckResult is what the Chain Verification tab shows after a saved
// chain receipt was compared with the case.
type ReceiptCheckResult struct {
	// Cancelled is true when the file dialog was closed without a choice.
	Cancelled bool   `json:"cancelled"`
	OK        bool   `json:"ok"`
	File      string `json:"file"`
	NoteCount int    `json:"note_count"`
	IssuedAt  string `json:"issued_at"`
	// Detail says in a sentence what was found.
	Detail string `json:"detail"`
}

// SaveChainReceipt asks where to save the case's current chain receipt and
// writes it there. It returns the saved path, or "" when the dialog was
// cancelled. The receipt is meant to be kept away from the database, so
// that a later check can show notes have not been removed.
func (a *App) SaveChainReceipt(caseID string) (string, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return "", err
	}
	doc, err := a.currentReceipt(caseID)
	if err != nil {
		return "", err
	}
	issued, _ := time.Parse(time.RFC3339, doc.IssuedAt)
	path, err := func() (string, error) {
		defer a.holdDatabaseForDialog()()
		return wailsruntime.SaveFileDialog(a.ctx, wailsruntime.SaveDialogOptions{
			Title:           "Save Chain Receipt",
			DefaultFilename: receipt.DefaultName(doc.CaseNumber, doc.NoteCount, issued),
			Filters: []wailsruntime.FileFilter{
				{DisplayName: "dfnotes chain receipt", Pattern: "*.json"},
			},
		})
	}()
	if err != nil {
		return "", fmt.Errorf("choose where to save the chain receipt: %w", err)
	}
	if path == "" {
		return "", nil
	}
	if err := a.writeChainReceipt(caseID, path); err != nil {
		return "", err
	}
	return path, nil
}

// currentReceipt returns the case's stored chain receipt, after checking it
// against the chain. A receipt is only handed out when the chain verifies
// and matches it, so a saved receipt never vouches for a damaged chain.
func (a *App) currentReceipt(caseID string) (*receipt.File, error) {
	caseData, err := a.caseService.GetCase(a.ctx, caseID)
	if err != nil {
		return nil, err
	}
	res, err := a.noteService.VerifyCaseChain(a.ctx, caseID)
	if err != nil {
		return nil, err
	}
	doc, err := a.noteService.ReceiptFile(a.ctx, caseID, caseData.CaseNumber)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, fmt.Errorf("this case has no chain receipt yet; one is written with the next note you commit")
	}
	if !res.ChainIntact {
		return nil, fmt.Errorf("the chain does not verify, so no receipt was saved; see the Chain Verification tab")
	}
	return doc, nil
}

// writeChainReceipt writes the case's current receipt to path and records
// the export in the audit log.
func (a *App) writeChainReceipt(caseID, path string) error {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return err
	}
	doc, err := a.currentReceipt(caseID)
	if err != nil {
		return err
	}
	data, err := doc.Marshal()
	if err != nil {
		return err
	}
	// A receipt holds a count, a hash and a signature, nothing secret.
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write the chain receipt: %w", err)
	}
	user := a.session.User()
	details, _ := json.Marshal(map[string]any{
		"action":     "save_chain_receipt",
		"note_count": doc.NoteCount,
		"issued_at":  doc.IssuedAt,
		"file":       filepath.Base(path),
	})
	recordAppAudit(a, &models.AuditLog{
		LogID:      uuid.New().String(),
		CaseID:     &caseID,
		UserID:     user.UserID,
		Action:     models.AuditActionExport,
		EntityType: "case",
		EntityID:   caseID,
		Details:    details,
		CreatedAt:  time.Now().UTC(),
	})
	return nil
}

// CheckChainReceipt asks for a chain receipt file saved earlier and compares
// it with the case as it is now. The check passes when the note the receipt
// names is still at the position it names; notes added since are fine.
func (a *App) CheckChainReceipt(caseID string) (ReceiptCheckResult, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return ReceiptCheckResult{}, err
	}
	path, err := func() (string, error) {
		defer a.holdDatabaseForDialog()()
		return wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
			Title: "Choose a Saved Chain Receipt",
			Filters: []wailsruntime.FileFilter{
				{DisplayName: "dfnotes chain receipt", Pattern: "*.json"},
			},
		})
	}()
	if err != nil {
		return ReceiptCheckResult{}, fmt.Errorf("choose a chain receipt: %w", err)
	}
	if path == "" {
		return ReceiptCheckResult{Cancelled: true}, nil
	}
	return a.checkChainReceiptFile(caseID, path)
}

// checkChainReceiptFile does the work of CheckChainReceipt for a given file.
func (a *App) checkChainReceiptFile(caseID, path string) (ReceiptCheckResult, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return ReceiptCheckResult{}, err
	}
	out := ReceiptCheckResult{File: filepath.Base(path)}
	f, err := os.Open(path)
	if err != nil {
		return out, fmt.Errorf("open the chain receipt: %w", err)
	}
	data := make([]byte, receipt.MaxSize+1)
	n, _ := f.Read(data)
	f.Close()
	doc, err := receipt.Parse(data[:n])
	if err != nil {
		out.Detail = err.Error()
		return out, nil
	}
	out.NoteCount, out.IssuedAt = doc.NoteCount, doc.IssuedAt
	if _, err := doc.Check(a.session.User().PublicKey); err != nil {
		out.Detail = err.Error()
		return out, nil
	}
	if doc.CaseID != caseID {
		out.Detail = "the chain receipt is for a different case"
		return out, nil
	}
	res, err := a.noteService.VerifyCaseChain(a.ctx, caseID)
	if err != nil {
		return out, err
	}
	switch {
	case res.HasRecordAt(doc.NoteCount, doc.HeadRecordHash) && doc.NoteCount == 0:
		out.OK = true
		out.Detail = "The receipt was written before the case had any notes. It says nothing about the notes added since."
	case res.HasRecordAt(doc.NoteCount, doc.HeadRecordHash):
		out.OK = true
		out.Detail = fmt.Sprintf("Note %d is still the note this receipt names, so notes 1 to %d have not been removed or replaced since %s. The case now holds %d notes.",
			doc.NoteCount, doc.NoteCount, doc.IssuedAt, res.TotalBlocks)
		if !res.ChainIntact {
			out.OK = false
			out.Detail += " The chain itself does not verify; see the results below."
		}
	case doc.NoteCount > res.TotalBlocks:
		out.Detail = fmt.Sprintf("The receipt records %d notes but the case holds only %d. Notes are missing from the end.", doc.NoteCount, res.TotalBlocks)
	default:
		out.Detail = fmt.Sprintf("Note %d in the case is not the note this receipt names. The notes were replaced.", doc.NoteCount)
	}
	return out, nil
}

// recordAppAudit writes an audit entry and logs, rather than fails, when the
// write does not succeed: the action it describes has already happened.
func recordAppAudit(a *App, entry *models.AuditLog) {
	if err := a.auditRepo.Create(a.ctx, entry); err != nil {
		log.Printf("AUDIT WRITE FAILED: action=%s entity=%s/%s: %v", entry.Action, entry.EntityType, entry.EntityID, err)
	}
}
