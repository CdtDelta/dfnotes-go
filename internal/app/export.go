package app

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"dfnotes-go/internal/export"
	exportpdf "dfnotes-go/internal/export/pdf"
	"dfnotes-go/internal/keyfile"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/services"
	"dfnotes-go/internal/verify"
	"dfnotes-go/internal/version"

	"github.com/google/uuid"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// handleExportCaseMenu is called from the native menu callback. It shows a
// native info dialog when no case is unlocked, otherwise signals the frontend.
func (a *App) handleExportCaseMenu() {
	if a.noteService == nil || !a.noteService.HasActiveCases() {
		wailsruntime.MessageDialog(a.ctx, wailsruntime.MessageDialogOptions{
			Type:    wailsruntime.InfoDialog,
			Title:   "Export Case",
			Message: "No case is currently open. Open and unlock a case before exporting.",
		})
		return
	}
	wailsruntime.EventsEmit(a.ctx, "menu:export-case")
}

// ChooseExportSavePath opens a native save-file dialog for the export archive.
func (a *App) ChooseExportSavePath(defaultName string) (string, error) {
	defaultDir := filepath.Dir(a.cfg.DatabasePath)
	defer a.holdDatabaseForDialog()()
	return wailsruntime.SaveFileDialog(a.ctx, wailsruntime.SaveDialogOptions{
		Title:            "Save Export Archive",
		DefaultDirectory: defaultDir,
		DefaultFilename:  safeFileName(defaultName),
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "7z Archive", Pattern: "*.7z"},
		},
	})
}

// ExportCase exports the full case to a password-protected 7z archive at archivePath.
// Runs in a background goroutine; progress is reported via Wails events:
//
//	export:progress {"stage": "...", "percent": N}
//	export:complete {"path": "..."}
//	export:error    {"message": "..."}
func (a *App) ExportCase(caseID string, archivePassword string, archivePath string) error {
	if len(archivePassword) < 8 {
		return fmt.Errorf("archive password must be at least 8 characters")
	}
	if archivePath == "" {
		return fmt.Errorf("archive path must not be empty")
	}
	if a.noteBlockRepo == nil || a.noteService == nil {
		return fmt.Errorf("database not initialized")
	}

	// Snapshot all fields accessed inside the goroutine to avoid data races
	// with concurrent MoveDatabase/PointDatabase calls on the main goroutine.
	ctx := a.ctx
	caseService := a.caseService
	evidenceService := a.evidenceService
	noteService := a.noteService
	noteBlockRepo := a.noteBlockRepo
	auditRepo := a.auditRepo
	iocService := a.iocService
	timelineService := a.timelineService
	taskService := a.taskService
	caseFactService := a.caseFactService
	identityService := a.identityService

	exportDone := a.beginBusy()
	go func() {
		defer exportDone()
		emitErr := func(msg string) {
			wailsruntime.EventsEmit(ctx, "export:error", map[string]string{"message": msg})
		}

		caseData, err := caseService.GetCase(ctx, caseID)
		if err != nil {
			emitErr(fmt.Sprintf("get case: %v", err))
			return
		}

		evidenceItems, err := evidenceService.ListEvidence(ctx, caseID)
		if err != nil {
			emitErr(fmt.Sprintf("list evidence: %v", err))
			return
		}

		masterBlocks, err := noteService.ListNotes(ctx, caseID)
		if err != nil {
			emitErr(fmt.Sprintf("list notes: %v", err))
			return
		}

		evidenceBlockMap := make(map[string][]services.NoteBlockResponse, len(evidenceItems))
		for _, item := range evidenceItems {
			blocks, err := noteService.ListEvidenceNotes(ctx, caseID, item.EvidenceItemID)
			if err != nil {
				emitErr(fmt.Sprintf("list evidence notes for %s: %v", item.EvidenceItemID, err))
				return
			}
			evidenceBlockMap[item.EvidenceItemID] = blocks
		}

		rawBlocks, err := noteBlockRepo.ListByCaseChainOrder(ctx, caseID)
		if err != nil {
			emitErr(fmt.Sprintf("list raw blocks: %v", err))
			return
		}

		indicators, err := iocService.GetCaseIndicators(ctx, caseID, true)
		if err != nil {
			emitErr(fmt.Sprintf("get IOCs: %v", err))
			return
		}

		timelineEntries, err := timelineService.GetTimelineEntries(ctx, caseID)
		if err != nil {
			emitErr(fmt.Sprintf("get timeline: %v", err))
			return
		}

		taskList, err := taskService.ListTasks(ctx, caseID)
		if err != nil {
			emitErr(fmt.Sprintf("get tasks: %v", err))
			return
		}

		caseFacts, err := caseFactService.GetFacts(ctx, caseID)
		if err != nil {
			emitErr(fmt.Sprintf("get case facts: %v", err))
			return
		}

		user, err := identityService.GetFirstUser(ctx)
		if err != nil {
			emitErr(fmt.Sprintf("get user: %v", err))
			return
		}

		attachments, missingAttachments := collectAttachments(ctx, noteService, caseID, masterBlocks, evidenceItems, evidenceBlockMap)

		auditEntries, err := auditRepo.ListByCase(ctx, caseID)
		if err != nil {
			emitErr(fmt.Sprintf("get audit log: %v", err))
			return
		}
		// The repository returns newest first; the export reads oldest first.
		for i, j := 0, len(auditEntries)-1; i < j; i, j = i+1, j-1 {
			auditEntries[i], auditEntries[j] = auditEntries[j], auditEntries[i]
		}

		chainReceipt, err := noteService.ReceiptFile(ctx, caseID, caseData.CaseNumber)
		if err != nil {
			emitErr(fmt.Sprintf("read chain receipt: %v", err))
			return
		}

		req := export.ExportRequest{
			Receipt:            chainReceipt,
			ReceiptCheck:       noteService.ReceiptCheck(ctx, caseID, rawBlocks),
			CaseID:             caseID,
			ArchivePassword:    archivePassword,
			ArchivePath:        archivePath,
			ExaminerName:       user.Name,
			ExaminerPubKey:     user.PublicKey,
			Attachments:        attachments,
			MissingAttachments: missingAttachments,
			AuditLog:           auditEntries,
			Decrypt: func(ct []byte) ([]byte, error) {
				s, err := noteService.DecryptBlockContent(caseID, ct)
				return []byte(s), err
			},
		}

		archivePath, err := export.ExportCase(
			ctx, req, caseData, evidenceItems, masterBlocks, evidenceBlockMap,
			rawBlocks, indicators, timelineEntries, taskList, caseFacts,
			func(stage string, percent int) {
				wailsruntime.EventsEmit(ctx, "export:progress", map[string]any{
					"stage":   stage,
					"percent": percent,
				})
			},
		)
		if err != nil {
			emitErr(err.Error())
			return
		}

		recordExport(ctx, auditRepo, caseID, user.UserID, map[string]string{
			"format": "7z",
			"file":   filepath.Base(archivePath),
		})

		wailsruntime.EventsEmit(ctx, "export:complete", map[string]string{"path": archivePath})
	}()

	return nil
}

var reUnsafeFileNameChar = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// safeFileName makes a suggested file name safe to hand to a save dialog or
// join onto a directory. Case numbers are free text and often contain slashes
// (IR-2026/014), which would otherwise be read as path separators.
func safeFileName(name string) string {
	name = reUnsafeFileNameChar.ReplaceAllString(name, "_")
	name = strings.TrimLeft(name, ".")
	if name == "" {
		return "export"
	}
	return name
}

// collectAttachments loads and decrypts every image the case's notes
// reference, in order of first appearance (master notes, then each evidence
// item in list order). A reference that cannot be loaded or decrypted is
// returned as missing rather than failing the export.
func collectAttachments(
	ctx context.Context,
	noteService *services.NoteService,
	caseID string,
	masterBlocks []services.NoteBlockResponse,
	evidenceItems []services.EvidenceResponse,
	evidenceBlockMap map[string][]services.NoteBlockResponse,
) ([]export.Attachment, []export.MissingAttachment) {
	contents := make([]export.BlockContent, 0, len(masterBlocks))
	for _, b := range masterBlocks {
		contents = append(contents, export.BlockContent{BlockID: b.BlockID, Content: b.Content})
	}
	for _, item := range evidenceItems {
		for _, b := range evidenceBlockMap[item.EvidenceItemID] {
			contents = append(contents, export.BlockContent{BlockID: b.BlockID, Content: b.Content})
		}
	}

	var found []export.Attachment
	var missing []export.MissingAttachment
	for _, ref := range export.FindAttachmentRefs(contents) {
		resp, err := noteService.GetAttachment(ctx, caseID, ref.ID)
		if err != nil {
			log.Printf("export: get attachment %s: %v", ref.ID, err)
			missing = append(missing, export.MissingAttachment{ID: ref.ID, ReferencedBy: ref.ReferencedBy, Reason: err.Error()})
			continue
		}
		data, err := base64.StdEncoding.DecodeString(resp.Data)
		if err != nil {
			log.Printf("export: decode attachment %s: %v", ref.ID, err)
			missing = append(missing, export.MissingAttachment{ID: ref.ID, ReferencedBy: ref.ReferencedBy, Reason: "stored data could not be decoded"})
			continue
		}
		found = append(found, export.Attachment{
			ID:           ref.ID,
			Filename:     resp.Filename,
			ContentType:  resp.ContentType,
			Data:         data,
			ReferencedBy: ref.ReferencedBy,
		})
	}
	return found, missing
}

// recordExport writes an EXPORT audit entry after case data has left the app
// as a 7z archive or a PDF. The export has already succeeded, so a failure to
// write the entry is logged rather than reported as an export error.
func recordExport(ctx context.Context, auditRepo models.AuditLogRepository, caseID, userID string, details map[string]string) {
	raw, _ := json.Marshal(details)
	cid := caseID
	if err := auditRepo.Create(ctx, &models.AuditLog{
		LogID:      uuid.New().String(),
		CaseID:     &cid,
		UserID:     userID,
		Action:     models.AuditActionExport,
		EntityType: "case",
		EntityID:   caseID,
		Details:    raw,
		CreatedAt:  time.Now().UTC(),
	}); err != nil {
		log.Printf("export: write audit entry for case %s: %v", caseID, err)
	}
}

// handleExportPDFMenu is called from the native menu callback.
func (a *App) handleExportPDFMenu() {
	if a.noteService == nil || !a.noteService.HasActiveCases() {
		wailsruntime.MessageDialog(a.ctx, wailsruntime.MessageDialogOptions{
			Type:    wailsruntime.InfoDialog,
			Title:   "Export PDF",
			Message: "No case is currently open. Open and unlock a case before exporting.",
		})
		return
	}
	go a.runExportCasePDF()
}

// ExportCasePDF generates a PDF of the currently unlocked case, shows a save dialog,
// writes the file, and writes a SHA-256 sidecar.
func (a *App) ExportCasePDF() error {
	if a.noteService == nil || !a.noteService.HasActiveCases() {
		return fmt.Errorf("no case is currently unlocked")
	}
	go a.runExportCasePDF()
	return nil
}

func (a *App) runExportCasePDF() {
	defer a.beginBusy()()
	ctx := a.ctx

	caseID, err := a.noteService.SoleActiveCaseID()
	if err != nil {
		showPDFError(ctx, err.Error())
		return
	}
	if caseID == "" {
		wailsruntime.MessageDialog(ctx, wailsruntime.MessageDialogOptions{
			Type:    wailsruntime.ErrorDialog,
			Title:   "Export PDF",
			Message: "No case is currently unlocked.",
		})
		return
	}

	// Collect all data (same pattern as ExportCase)
	caseData, err := a.caseService.GetCase(ctx, caseID)
	if err != nil {
		showPDFError(ctx, "get case: "+err.Error())
		return
	}

	defaultName := safeFileName(caseData.CaseNumber + "_case_export.pdf")
	defaultDir := filepath.Dir(a.cfg.DatabasePath)

	release := a.holdDatabaseForDialog()
	destPath, err := wailsruntime.SaveFileDialog(ctx, wailsruntime.SaveDialogOptions{
		Title:            "Save PDF Export",
		DefaultDirectory: defaultDir,
		DefaultFilename:  defaultName,
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "PDF Document", Pattern: "*.pdf"},
		},
	})
	release()
	if err != nil || destPath == "" {
		return
	}

	evidenceItems, err := a.evidenceService.ListEvidence(ctx, caseID)
	if err != nil {
		showPDFError(ctx, "list evidence: "+err.Error())
		return
	}

	masterBlocks, err := a.noteService.ListNotes(ctx, caseID)
	if err != nil {
		showPDFError(ctx, "list notes: "+err.Error())
		return
	}

	evidenceBlockMap := make(map[string][]services.NoteBlockResponse, len(evidenceItems))
	for _, item := range evidenceItems {
		blocks, err := a.noteService.ListEvidenceNotes(ctx, caseID, item.EvidenceItemID)
		if err != nil {
			showPDFError(ctx, "list evidence notes: "+err.Error())
			return
		}
		evidenceBlockMap[item.EvidenceItemID] = blocks
	}

	rawBlocks, err := a.noteBlockRepo.ListByCaseChainOrder(ctx, caseID)
	if err != nil {
		showPDFError(ctx, "list raw blocks: "+err.Error())
		return
	}

	indicators, err := a.iocService.GetCaseIndicators(ctx, caseID, true)
	if err != nil {
		showPDFError(ctx, "get IOCs: "+err.Error())
		return
	}

	timelineEntries, err := a.timelineService.GetTimelineEntries(ctx, caseID)
	if err != nil {
		showPDFError(ctx, "get timeline: "+err.Error())
		return
	}

	taskList, err := a.taskService.ListTasks(ctx, caseID)
	if err != nil {
		showPDFError(ctx, "get tasks: "+err.Error())
		return
	}

	caseFacts, err := a.caseFactService.GetFacts(ctx, caseID)
	if err != nil {
		showPDFError(ctx, "get case facts: "+err.Error())
		return
	}

	user, err := a.identityService.GetFirstUser(ctx)
	if err != nil {
		showPDFError(ctx, "get user: "+err.Error())
		return
	}

	// Pre-fetch all attachment images referenced in note content
	attachments := make(map[string]*exportpdf.AttachmentInfo)
	found, _ := collectAttachments(ctx, a.noteService, caseID, masterBlocks, evidenceItems, evidenceBlockMap)
	for _, att := range found {
		attachments[att.ID] = &exportpdf.AttachmentInfo{
			Data:        att.Data,
			ContentType: att.ContentType,
			Filename:    att.Filename,
		}
	}

	// Compute chain verification once (mirrors 7z export; does not write a VERIFY audit entry).
	pdfDecrypt := func(ct []byte) ([]byte, error) {
		s, err := a.noteService.DecryptBlockContent(caseID, ct)
		return []byte(s), err
	}
	pdfImages, err := a.noteService.ImageHasher(ctx, caseID)
	if err != nil {
		showPDFError(ctx, "read images: "+err.Error())
		return
	}
	pdfVerifyResult := verify.ChainWithImages(rawBlocks, ed25519.PublicKey(user.PublicKey), pdfDecrypt, pdfImages)
	pdfVerifyResult.ApplyReceipt(a.noteService.ReceiptCheck(ctx, caseID, rawBlocks)(pdfVerifyResult))

	req := exportpdf.PDFRequest{
		CaseData:         caseData,
		ExaminerName:     user.Name,
		EvidenceItems:    evidenceItems,
		MasterBlocks:     masterBlocks,
		EvidenceBlockMap: evidenceBlockMap,
		RawBlocks:        rawBlocks,
		Indicators:       indicators,
		TimelineEntries:  timelineEntries,
		Tasks:            taskList,
		CaseFacts:        caseFacts,
		Attachments:      attachments,
		AppVersion:       version.AppVersion,
		VerifyResult:     pdfVerifyResult,
		KeyFingerprint:   keyfile.Display(keyfile.Fingerprint(ed25519.PublicKey(user.PublicKey))),
	}

	pdfBytes, err := exportpdf.GenerateCasePDF(req)
	if err != nil {
		showPDFError(ctx, "generate PDF: "+err.Error())
		return
	}

	if err := os.WriteFile(destPath, pdfBytes, 0o600); err != nil {
		showPDFError(ctx, "write PDF: "+err.Error())
		return
	}

	// Write SHA-256 sidecar
	sum := sha256.Sum256(pdfBytes)
	sidecarContent := hex.EncodeToString(sum[:]) + "  " + filepath.Base(destPath) + "\n"
	sidecarPath := destPath + ".sha256"
	if err := os.WriteFile(sidecarPath, []byte(sidecarContent), 0o600); err != nil {
		log.Printf("PDF export: write sidecar: %v", err)
	}

	recordExport(ctx, a.auditRepo, caseID, user.UserID, map[string]string{
		"format": "pdf",
		"file":   filepath.Base(destPath),
		"sha256": hex.EncodeToString(sum[:]),
	})

	wailsruntime.MessageDialog(ctx, wailsruntime.MessageDialogOptions{
		Type:    wailsruntime.InfoDialog,
		Title:   "Export PDF",
		Message: "PDF exported to: " + destPath,
	})
}

func showPDFError(ctx context.Context, msg string) {
	wailsruntime.MessageDialog(ctx, wailsruntime.MessageDialogOptions{
		Type:    wailsruntime.ErrorDialog,
		Title:   "Export PDF Failed",
		Message: msg,
	})
}
