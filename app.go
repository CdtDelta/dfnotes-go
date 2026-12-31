package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"dfnotes-go/internal/backup"
	"dfnotes-go/internal/config"
	"dfnotes-go/internal/database"
	"dfnotes-go/internal/export"
	exportpdf "dfnotes-go/internal/export/pdf"
	"dfnotes-go/internal/ioc"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/services"
	"dfnotes-go/internal/timeline"
	"dfnotes-go/internal/timer"
	"dfnotes-go/internal/verify"
	"dfnotes-go/internal/version"

	"github.com/google/uuid"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type DocReminderSettings struct {
	Enabled         bool `json:"enabled"`
	IntervalMinutes int  `json:"intervalMinutes"`
}

type App struct {
	ctx       context.Context
	cfg       *config.Config
	db        *database.DB
	dbMissing bool // cfg.DatabasePath set but file absent
	// dbStartupError is set when the configured database exists but could not
	// be opened at startup. CheckFirstLaunch shows it and exits.
	dbStartupError  string
	session         *services.Session
	identityService *services.IdentityService
	caseService     *services.CaseService
	noteService     *services.NoteService
	evidenceService *services.EvidenceService
	tagService      *services.TagService
	iocService      *ioc.IOCService
	timelineService *services.TimelineService
	taskService     *services.TaskService
	caseFactService *services.CaseFactService
	timerService    timer.Service
	backupScheduler *backup.Scheduler
	noteBlockRepo   models.NoteBlockRepository
	auditRepo       models.AuditLogRepository
	idle            idleLock
	// emit sends an event to the page. Set in startup; nil in tests, where
	// there is no window to send to.
	emit func(event string, data ...interface{})
	// quit asks the window to close. Set in startup; nil in tests.
	quit    func()
	closing closeState
}

func NewApp() *App {
	return &App{}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.emit = func(event string, data ...interface{}) {
		wailsruntime.EventsEmit(ctx, event, data...)
	}
	a.quit = func() { wailsruntime.Quit(ctx) }
	a.startIdleWatch(idleCheckInterval)

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}
	a.cfg = cfg

	// An export that was killed mid-run leaves decrypted case data in the
	// system temp folder.
	export.CleanStaleTempDirs()

	if cfg.DatabasePath == "" {
		// First launch: no path configured yet. Wizard calls InitializeDatabase.
		return
	}

	if _, statErr := os.Stat(cfg.DatabasePath); os.IsNotExist(statErr) {
		// Path is configured but file is gone -- not a first launch, not openable.
		// Frontend detects this via CheckFirstLaunch returning an error.
		a.dbMissing = true
		return
	}

	if err := a.openDatabase(cfg.DatabasePath); err != nil {
		// Do not exit here: no window exists yet, so the user would see the
		// app fail to start with no reason given. The frontend's first call,
		// CheckFirstLaunch, shows the message and then exits.
		log.Printf("failed to open database at %s: %v", cfg.DatabasePath, err)
		a.dbStartupError = startupDatabaseMessage(cfg.DatabasePath, err)
	}
}

// startupDatabaseMessage is what the user is shown when the database cannot
// be opened at startup.
func startupDatabaseMessage(path string, err error) string {
	if errors.Is(err, database.ErrInUse) {
		return "Another program has the database open:\n" + path +
			"\n\nClose that program (a SQLite browser, for example), then start dfnotes-go again." +
			"\n\nNothing in the database was changed."
	}
	return "The database could not be opened:\n" + path + "\n\n" + err.Error()
}

func (a *App) openDatabase(path string) error {
	db, err := database.Open(path)
	if err != nil {
		return err
	}
	a.db = db
	log.Printf("Database initialized at %s", path)

	userRepo := database.NewUserRepo(db)
	caseRepo := database.NewCaseRepo(db)
	auditRepo := database.NewAuditRepo(db)
	noteBlockRepo := database.NewNoteBlockRepo(db)
	evidenceRepo := database.NewEvidenceRepo(db)
	tagRepo := database.NewTagRepo(db)
	attachmentRepo := database.NewAttachmentRepo(db)
	indicatorRepo := database.NewIndicatorRepo(db)
	timelineRepo := database.NewTimelineRepo(db)
	taskRepo := database.NewTaskRepo(db)
	caseFactRepo := database.NewCaseFactRepo(db)

	if a.timerService != nil {
		a.timerService.Stop()
	}
	a.timerService = timer.New(a.cfg, func(minutesElapsed int) {
		wailsruntime.EventsEmit(a.ctx, "doc:reminder:fired", map[string]int{"minutesElapsed": minutesElapsed})
	})

	a.session = services.NewSession()
	a.identityService = services.NewIdentityService(userRepo, auditRepo, a.session)
	a.caseService = services.NewCaseService(caseRepo, auditRepo, a.session)
	a.noteService = services.NewNoteService(noteBlockRepo, caseRepo, auditRepo, attachmentRepo, a.session, a.timerService)
	a.noteService.SetDraftStore(database.NewDraftRepo(db))
	a.evidenceService = services.NewEvidenceService(evidenceRepo, caseRepo, auditRepo, a.session, a.timerService)
	a.tagService = services.NewTagService(tagRepo, a.session)
	a.caseFactService = services.NewCaseFactService(caseFactRepo, auditRepo, a.session)
	a.iocService = ioc.NewIOCService(indicatorRepo, a.session)
	a.timelineService = services.NewTimelineService(timelineRepo, a.session, a.timerService, func() bool { return a.cfg.TimelineAllowOffsets })
	a.taskService = services.NewTaskService(taskRepo, a.noteService, a.session)
	a.noteBlockRepo = noteBlockRepo
	a.auditRepo = auditRepo
	return nil
}

func (a *App) shutdown(ctx context.Context) {
	a.stopIdleWatch()
	if a.backupScheduler != nil {
		a.backupScheduler.Stop()
	}
	if a.noteService != nil {
		a.noteService.ClearAll()
	}
	if a.session != nil {
		a.session.Clear()
	}
	if a.db != nil {
		a.db.Close()
	}
}

// CheckFirstLaunch returns true if the DB is not yet initialized (no path set),
// or (false, error) if the configured DB file is missing, or false for normal auth flow.
func (a *App) CheckFirstLaunch() (bool, error) {
	if a.dbStartupError != "" {
		// The database exists but is not open. Nothing else in the app can
		// work, and falling through would offer the setup wizard over a
		// database that is already there. Say why, then exit.
		wailsruntime.MessageDialog(a.ctx, wailsruntime.MessageDialogOptions{
			Type:    wailsruntime.ErrorDialog,
			Title:   "dfnotes-go cannot open the database",
			Message: a.dbStartupError,
		})
		os.Exit(1)
	}
	if a.dbMissing {
		return false, fmt.Errorf("database file not found at %s -- the file may have been moved or deleted", a.cfg.DatabasePath)
	}
	if a.db == nil {
		return true, nil
	}
	_, err := a.identityService.GetFirstUser(a.ctx)
	if err != nil {
		if err.Error() == "not found" {
			return true, nil
		}
		return false, err
	}
	return false, nil
}

// GetUserInfo returns login screen info for the existing user.
func (a *App) GetUserInfo() (*services.LoginScreenInfo, error) {
	return a.identityService.GetLoginScreenInfo(a.ctx)
}

// SetupIdentity creates the initial user identity and starts the backup scheduler.
func (a *App) SetupIdentity(req services.SetupRequest) (*services.SetupResponse, error) {
	resp, err := a.identityService.Setup(a.ctx, req)
	if err != nil {
		return nil, err
	}
	a.touchActivity()
	a.startBackupScheduler()
	return resp, nil
}

// ConfirmTOTPSetup verifies a TOTP code during setup.
func (a *App) ConfirmTOTPSetup(code string) (bool, error) {
	return a.identityService.ConfirmTOTPSetup(a.ctx, code)
}

// Login authenticates the user and starts the backup scheduler.
func (a *App) Login(req services.LoginRequest) (*services.LoginResponse, error) {
	resp, err := a.identityService.LoginFirstUser(a.ctx, req)
	if err != nil {
		return nil, err
	}
	// The idle time counts from the login, not from input before it.
	a.touchActivity()
	a.startBackupScheduler()
	return resp, nil
}

// CreateCase creates a new forensic case.
func (a *App) CreateCase(req services.CreateCaseRequest) (*services.CaseResponse, error) {
	return a.caseService.CreateCase(a.ctx, req)
}

// ListCases returns all cases.
func (a *App) ListCases() ([]services.CaseResponse, error) {
	return a.caseService.ListCases(a.ctx)
}

// GetCase returns a single case by ID.
func (a *App) GetCase(id string) (*services.CaseResponse, error) {
	return a.caseService.GetCase(a.ctx, id)
}

// UpdateCaseClassification changes the classification level of a case.
func (a *App) UpdateCaseClassification(caseID string, newLevel string) error {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return err
	}
	return busy1(a.caseService.UpdateCaseClassification(a.ctx, caseID, newLevel))
}

// ToggleAttorneyClientPrivilege flips the attorney-client privilege flag on a case.
func (a *App) ToggleAttorneyClientPrivilege(caseID string) error {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return err
	}
	return busy1(a.caseService.ToggleAttorneyClientPrivilege(a.ctx, caseID))
}

// UnlockCase unlocks a case with the case-specific password.
func (a *App) UnlockCase(req services.UnlockCaseRequest) error {
	if err := a.noteService.UnlockCase(a.ctx, req); err != nil {
		return err
	}
	if a.timerService != nil {
		a.timerService.Start()
	}
	return nil
}

// LockCase locks a case, zeroing its key material.
func (a *App) LockCase(caseID string) error {
	if err := a.noteService.LockCase(a.ctx, caseID); err != nil {
		return err
	}
	if a.timerService != nil {
		a.timerService.Stop()
	}
	return nil
}

func (a *App) startBackupScheduler() {
	if a.backupScheduler != nil {
		a.backupScheduler.Stop()
	}
	a.backupScheduler = backup.NewScheduler(a.cfg, a.snapshotDatabase, func(err error) {
		wailsruntime.EventsEmit(a.ctx, "backup:failed", err.Error())
	})
	if a.cfg.BackupEnabled {
		a.backupScheduler.Start()
	}
}

// snapshotDatabase writes a checked copy of whichever database is open at the
// time of the call, so a backup after MoveDatabase or PointDatabase follows
// the database instead of a path remembered at login.
func (a *App) snapshotDatabase(dest string) error {
	db := a.db
	if db == nil {
		return fmt.Errorf("no database is open")
	}
	return db.SnapshotTo(dest)
}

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

// ChainVerificationResult is the JSON-friendly DTO returned by VerifyChain.
type ChainVerificationResult struct {
	ChainIntact     bool               `json:"chain_intact"`
	TotalBlocks     int                `json:"total_blocks"`
	FailedBlocks    int                `json:"failed_blocks"`
	FirstFailureSeq int                `json:"first_failure_seq"`
	VerifiedAt      string             `json:"verified_at"` // RFC3339 UTC, set at binding time
	Blocks          []ChainBlockResult `json:"blocks"`
}

// ChainBlockResult is the per-block entry in ChainVerificationResult.
type ChainBlockResult struct {
	Sequence       int    `json:"sequence"`
	BlockID        string `json:"block_id"`
	Source         string `json:"source"`           // "Master" or item_number (display label)
	EvidenceItemID string `json:"evidence_item_id"` // "" for master notes; raw id otherwise
	CommittedAt    string `json:"committed_at"`
	IsAmendment    bool   `json:"is_amendment"`
	IsGenesis      bool   `json:"is_genesis"`
	Decrypted      bool   `json:"decrypted"`
	HashChecked    bool   `json:"hash_checked"`
	HashValid      bool   `json:"hash_valid"`
	SignatureValid bool   `json:"signature_valid"`
	LinkValid      bool   `json:"link_valid"`
	Verdict        string `json:"verdict"` // verified | tampered | chain_break
	Detail         string `json:"detail"`
}

// VerifyChain runs a full cryptographic verification of the case chain and
// returns a JSON-friendly result. Evidence item IDs are resolved to their
// item_number labels for display.
func (a *App) VerifyChain(caseID string) (ChainVerificationResult, error) {
	if a.noteService == nil {
		return ChainVerificationResult{}, fmt.Errorf("database not initialized")
	}

	res, err := a.noteService.VerifyCaseChain(a.ctx, caseID)
	if err != nil {
		return ChainVerificationResult{}, err
	}

	// Build EvidenceItemID -> item_number index for Source resolution.
	evidIndex := make(map[string]string)
	if a.evidenceService != nil {
		items, _ := a.evidenceService.ListEvidence(a.ctx, caseID)
		for _, item := range items {
			evidIndex[item.EvidenceItemID] = item.ItemNumber
		}
	}

	blocks := make([]ChainBlockResult, 0, len(res.Blocks))
	for _, br := range res.Blocks {
		source := "Master"
		if br.EvidenceItemID != "" {
			if label, ok := evidIndex[br.EvidenceItemID]; ok && label != "" {
				source = label
			} else {
				source = br.EvidenceItemID
			}
		}
		blocks = append(blocks, ChainBlockResult{
			Sequence:       br.Sequence,
			BlockID:        br.BlockID,
			Source:         source,
			EvidenceItemID: br.EvidenceItemID,
			CommittedAt:    br.CommittedAt,
			IsAmendment:    br.IsAmendment,
			IsGenesis:      br.IsGenesis,
			Decrypted:      br.Decrypted,
			HashChecked:    br.HashChecked,
			HashValid:      br.HashValid,
			SignatureValid: br.SignatureValid,
			LinkValid:      br.LinkValid,
			Verdict:        string(br.Verdict),
			Detail:         br.Detail,
		})
	}

	return ChainVerificationResult{
		ChainIntact:     res.ChainIntact,
		TotalBlocks:     res.TotalBlocks,
		FailedBlocks:    res.FailedBlocks,
		FirstFailureSeq: res.FirstFailureSeq,
		VerifiedAt:      time.Now().UTC().Format(time.RFC3339),
		Blocks:          blocks,
	}, nil
}

// AddEvidence adds a new evidence item to a case.
func (a *App) AddEvidence(req services.AddEvidenceRequest) (*services.EvidenceResponse, error) {
	if err := a.requireCaseUnlocked(req.CaseID); err != nil {
		return nil, err
	}
	return busy2(a.evidenceService.AddEvidence(a.ctx, req))
}

// ListEvidence returns all evidence items for a case.
func (a *App) ListEvidence(caseID string) ([]services.EvidenceResponse, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return a.evidenceService.ListEvidence(a.ctx, caseID)
}

// GetEvidence returns a single evidence item by ID.
func (a *App) GetEvidence(evidenceItemID string) (*services.EvidenceResponse, error) {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, evidenceItemID); err != nil {
		return nil, err
	}
	return a.evidenceService.GetEvidence(a.ctx, evidenceItemID)
}

// UpdateEvidenceStatus updates the status of an evidence item.
func (a *App) UpdateEvidenceStatus(req services.UpdateEvidenceStatusRequest) (*services.EvidenceResponse, error) {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, req.EvidenceItemID); err != nil {
		return nil, err
	}
	return busy2(a.evidenceService.UpdateEvidenceStatus(a.ctx, req))
}

// AddCustodyEntry adds a custody chain entry to an evidence item.
func (a *App) AddCustodyEntry(req services.AddCustodyEntryRequest) (*services.EvidenceResponse, error) {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, req.EvidenceItemID); err != nil {
		return nil, err
	}
	return busy2(a.evidenceService.AddCustodyEntry(a.ctx, req))
}

// UpdateEvidenceCurrentLocation updates the current location of an evidence item and
// writes a custody log entry describing the change.
func (a *App) UpdateEvidenceCurrentLocation(itemID string, oldLocation string, newLocation string) error {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, itemID); err != nil {
		return err
	}
	return busy1(a.evidenceService.UpdateCurrentLocation(a.ctx, itemID, oldLocation, newLocation))
}

// UpdateEvidenceArchiveLocation updates the archive location of an evidence item.
// No custody log entry is written; archive location is a disposition record, not a movement event.
func (a *App) UpdateEvidenceArchiveLocation(itemID string, newLocation string) error {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, itemID); err != nil {
		return err
	}
	return busy1(a.evidenceService.UpdateArchiveLocation(a.ctx, itemID, newLocation))
}

// ListTags returns all available tags.
func (a *App) ListTags() ([]services.TagResponse, error) {
	return a.tagService.ListTags(a.ctx)
}

// CreateTag creates a new custom tag.
func (a *App) CreateTag(req services.CreateTagRequest) (*services.TagResponse, error) {
	return a.tagService.CreateTag(a.ctx, req)
}

// DeleteTag deletes a tag.
func (a *App) DeleteTag(tagID string) error {
	return a.tagService.DeleteTag(a.ctx, tagID)
}

// TagBlock attaches a tag to a note block.
func (a *App) TagBlock(req services.TagBlockRequest) error {
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, req.BlockID); err != nil {
		return err
	}
	return a.tagService.TagBlock(a.ctx, req)
}

// UntagBlock detaches a tag from a note block.
func (a *App) UntagBlock(req services.TagBlockRequest) error {
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, req.BlockID); err != nil {
		return err
	}
	return a.tagService.UntagBlock(a.ctx, req)
}

// TagEvidence attaches a tag to an evidence item.
func (a *App) TagEvidence(req services.TagEvidenceRequest) error {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, req.EvidenceItemID); err != nil {
		return err
	}
	return a.tagService.TagEvidence(a.ctx, req)
}

// UntagEvidence detaches a tag from an evidence item.
func (a *App) UntagEvidence(req services.TagEvidenceRequest) error {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, req.EvidenceItemID); err != nil {
		return err
	}
	return a.tagService.UntagEvidence(a.ctx, req)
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

// GetCaseIndicators returns the case-wide indicators with their occurrences.
// False positives are excluded unless includeFalsePositives is true.
func (a *App) GetCaseIndicators(caseID string, includeFalsePositives bool) ([]ioc.Indicator, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return a.iocService.GetCaseIndicators(a.ctx, caseID, includeFalsePositives)
}

// GetBlockIndicators returns every IOC occurrence in a committed block.
func (a *App) GetBlockIndicators(blockID string) ([]ioc.BlockIOC, error) {
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, blockID); err != nil {
		return nil, err
	}
	return a.iocService.GetBlockIndicators(a.ctx, blockID)
}

// UpdateIndicatorStatus sets an indicator to detected, confirmed or false_positive.
func (a *App) UpdateIndicatorStatus(indicatorID, status string) error {
	if err := a.requireRecordUnlocked(database.RecordIndicator, indicatorID); err != nil {
		return err
	}
	return busy1(a.iocService.UpdateIndicatorStatus(a.ctx, indicatorID, status))
}

// UpdateIndicatorType changes an indicator's type. A collision with an existing
// indicator is reported first and merged only when confirmMerge is true.
func (a *App) UpdateIndicatorType(indicatorID, iocType string, confirmMerge bool) (ioc.TypeChangeResult, error) {
	if err := a.requireRecordUnlocked(database.RecordIndicator, indicatorID); err != nil {
		return ioc.TypeChangeResult{}, err
	}
	return busy2(a.iocService.UpdateIndicatorType(a.ctx, indicatorID, iocType, confirmMerge))
}

// MarkManualIOC records a user-selected value in a block as a confirmed IOC.
func (a *App) MarkManualIOC(caseID, blockID, iocType, value string) (ioc.UpsertResult, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return ioc.UpsertResult{}, err
	}
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, blockID); err != nil {
		return ioc.UpsertResult{}, err
	}
	return busy2(a.iocService.MarkManualIOC(a.ctx, caseID, blockID, iocType, value))
}

// PromoteIndicatorToFact creates a case fact from an indicator and marks it promoted.
func (a *App) PromoteIndicatorToFact(indicatorID string, req models.CreateCaseFactRequest) (models.CaseFact, error) {
	if err := a.requireRecordUnlocked(database.RecordIndicator, indicatorID); err != nil {
		return models.CaseFact{}, err
	}
	// The request names a case too. It must be unlocked as well, so a fact
	// cannot be written into a locked case from an indicator in another one.
	if req.CaseID != "" {
		if err := a.requireCaseUnlocked(req.CaseID); err != nil {
			return models.CaseFact{}, err
		}
	}
	return busy2(a.iocService.PromoteIndicator(a.ctx, indicatorID, req))
}

// RestorePromotedIndicator deletes the indicator's linked case facts and returns
// it to detected. Returns the deleted fact ids.
func (a *App) RestorePromotedIndicator(indicatorID string) ([]string, error) {
	if err := a.requireRecordUnlocked(database.RecordIndicator, indicatorID); err != nil {
		return nil, err
	}
	return busy2(a.iocService.RestoreIndicator(a.ctx, indicatorID))
}

// GetIndicatorLinkedFacts returns the case facts that reference an indicator.
func (a *App) GetIndicatorLinkedFacts(indicatorID string) ([]models.CaseFact, error) {
	if err := a.requireRecordUnlocked(database.RecordIndicator, indicatorID); err != nil {
		return nil, err
	}
	return a.iocService.GetLinkedFacts(a.ctx, indicatorID)
}

// CreateCaseFact adds a new case fact to the case.
func (a *App) CreateCaseFact(req models.CreateCaseFactRequest) (models.CaseFact, error) {
	if err := a.requireCaseUnlocked(req.CaseID); err != nil {
		return models.CaseFact{}, err
	}
	// requireCaseUnlocked has checked the login, so the user is set.
	userID := a.session.User().UserID
	return busy2(a.caseFactService.CreateFact(a.ctx, userID, req))
}

// GetCaseFacts returns all case facts for a case, ordered by creation time.
func (a *App) GetCaseFacts(caseID string) ([]models.CaseFact, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return a.caseFactService.GetFacts(a.ctx, caseID)
}

// UpdateCaseFact updates a case fact's fields (type, label, value, notes, evidence item, source block).
func (a *App) UpdateCaseFact(factID string, req models.UpdateCaseFactRequest) (models.CaseFact, error) {
	if err := a.requireRecordUnlocked(database.RecordCaseFact, factID); err != nil {
		return models.CaseFact{}, err
	}
	return busy2(a.caseFactService.UpdateFact(a.ctx, factID, req))
}

// DeleteCaseFact permanently removes a case fact.
func (a *App) DeleteCaseFact(factID string) error {
	if err := a.requireRecordUnlocked(database.RecordCaseFact, factID); err != nil {
		return err
	}
	return busy1(a.caseFactService.DeleteFact(a.ctx, factID))
}

// GetFactTypes returns the predefined case fact type list.
func (a *App) GetFactTypes() []string {
	return models.PredefinedFactTypes
}

// GetTimelineEntries returns all timeline entries for a case, in the order set by timeline.Sort.
func (a *App) GetTimelineEntries(caseID string) ([]models.TimelineEntry, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return a.timelineService.GetTimelineEntries(a.ctx, caseID)
}

// NormalizeTimelineTimestamp returns the canonical form of a timestamp for the
// form preview, using the current setting. It touches no data, so it does not
// require authentication.
func (a *App) NormalizeTimelineTimestamp(input string) (string, error) {
	canonical, _, err := timeline.Normalize(input, a.cfg.TimelineAllowOffsets)
	return canonical, err
}

// CreateTimelineEntry adds a new timeline entry to a case.
func (a *App) CreateTimelineEntry(req models.CreateTimelineEntryRequest) (*models.TimelineEntry, error) {
	if err := a.requireCaseUnlocked(req.CaseID); err != nil {
		return nil, err
	}
	return busy2(a.timelineService.CreateTimelineEntry(a.ctx, req))
}

// UpdateTimelineEntry updates timestamp, timezone, description, and notes on an existing entry.
func (a *App) UpdateTimelineEntry(req models.UpdateTimelineEntryRequest) (*models.TimelineEntry, error) {
	if err := a.requireRecordUnlocked(database.RecordTimelineEntry, req.EntryID); err != nil {
		return nil, err
	}
	return busy2(a.timelineService.UpdateTimelineEntry(a.ctx, req))
}

// DeleteTimelineEntry hard-deletes a timeline entry. Timeline entries are analyst
// working notes and are not part of the hash chain.
func (a *App) DeleteTimelineEntry(entryID string) error {
	if err := a.requireRecordUnlocked(database.RecordTimelineEntry, entryID); err != nil {
		return err
	}
	return busy1(a.timelineService.DeleteTimelineEntry(a.ctx, entryID))
}

// GetDefaultDBPath returns the OS-appropriate default database path.
func (a *App) GetDefaultDBPath() string {
	return database.DefaultDBPath()
}

// ChooseDBSavePath opens a native save-file dialog filtered to .db files.
func (a *App) ChooseDBSavePath() (string, error) {
	defer a.holdDatabaseForDialog()()
	return wailsruntime.SaveFileDialog(a.ctx, wailsruntime.SaveDialogOptions{
		Title:           "Choose Database Location",
		DefaultFilename: "dfnotes.db",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "SQLite Database", Pattern: "*.db"},
		},
	})
}

// InitializeDatabase creates a new database at path, saves the path to config,
// and initializes all services. Returns a "FILE_EXISTS:..." error if a file already
// exists at path so the wizard can offer to open it instead.
func (a *App) InitializeDatabase(path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("FILE_EXISTS: a database file already exists at %s", path)
	}
	if err := a.openDatabase(path); err != nil {
		return fmt.Errorf("initialize database: %w", err)
	}
	a.cfg.DatabasePath = path
	return config.Save(a.cfg)
}

// MoveDatabase copies the current database to newPath, verifies integrity via
// SHA-256, updates config, and removes the original. The case must be locked.
func (a *App) MoveDatabase(newPath string) error {
	if err := a.requireLogin(); err != nil {
		return err
	}
	if a.noteService != nil && a.noteService.HasActiveCases() {
		return fmt.Errorf("lock the active case before moving the database")
	}
	if a.db == nil {
		return fmt.Errorf("no database is open")
	}
	currentPath := a.cfg.DatabasePath
	if currentPath == "" {
		currentPath = database.DefaultDBPath()
	}

	// Close before copy, so nothing is mid-write and the file is complete.
	a.db.Close()
	a.db = nil

	if err := database.CopyAndVerify(currentPath, newPath); err != nil {
		log.Printf("Recovery: re-opening original database at %s", currentPath)
		if reopenErr := a.openDatabase(currentPath); reopenErr != nil {
			log.Printf("critical: failed to reopen original database after failed move: %v", reopenErr)
		}
		return fmt.Errorf("copy database: %w", err)
	}

	if err := os.Remove(currentPath); err != nil {
		log.Printf("warning: could not remove original database at %s: %v", currentPath, err)
	}

	a.cfg.DatabasePath = newPath
	if err := config.Save(a.cfg); err != nil {
		log.Printf("critical: config save failed after move to %s: %v", newPath, err)
	}

	if err := a.openDatabase(newPath); err != nil {
		return fmt.Errorf("open database at new path: %w", err)
	}
	a.dbMissing = false
	return nil
}

// PointDatabase validates that newPath is a dfnotes-go database and updates
// config to use it. The case must be locked.
func (a *App) PointDatabase(newPath string) error {
	// Switching away from a database that has an identity needs a login.
	// With no database open, or one the setup wizard has just created and
	// not finished, there is nobody to log in as, and this is how the user
	// picks an existing database instead.
	if a.identityExists() {
		if err := a.requireLogin(); err != nil {
			return err
		}
	}
	if a.noteService != nil && a.noteService.HasActiveCases() {
		return fmt.Errorf("lock the active case before changing the database")
	}
	if err := database.ValidateSchema(newPath); err != nil {
		return fmt.Errorf("invalid database: %w", err)
	}
	if a.db != nil {
		a.db.Close()
		a.db = nil
	}
	if err := a.openDatabase(newPath); err != nil {
		return fmt.Errorf("open database at new path: %w", err)
	}
	a.dbMissing = false
	a.cfg.DatabasePath = newPath
	return config.Save(a.cfg)
}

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

// ChooseDBOpenPath opens a native file picker filtered to .db files.
func (a *App) ChooseDBOpenPath() (string, error) {
	defer a.holdDatabaseForDialog()()
	return wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Select Database File",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "SQLite Database", Pattern: "*.db"},
		},
	})
}

// GetBackupStatus returns the current backup status, reading last-run info
// from config (persisted) so the values survive app restarts.
func (a *App) GetBackupStatus() backup.Status {
	st := backup.Status{LastBackupStatus: "never"}
	if a.cfg != nil && a.cfg.LastBackupStatus != "" {
		st.LastBackupTime = a.cfg.LastBackupAt
		st.LastBackupStatus = a.cfg.LastBackupStatus
	}
	if a.backupScheduler != nil {
		st.IsRunning = a.backupScheduler.Status().IsRunning
	}
	return st
}

// TriggerBackupNow runs a backup immediately.
func (a *App) TriggerBackupNow() error {
	log.Printf("TriggerBackupNow called")
	if a.backupScheduler == nil {
		return fmt.Errorf("backup scheduler not initialized")
	}
	return a.backupScheduler.RunNow()
}

// GetVersion returns the application version string.
func (a *App) GetVersion() string {
	return version.AppVersion
}

// GetConfig returns the current application configuration.
func (a *App) GetConfig() config.Config {
	return *a.cfg
}

// GetDBPath returns the path of the currently open database file.
func (a *App) GetDBPath() string {
	if a.cfg.DatabasePath != "" {
		return a.cfg.DatabasePath
	}
	return database.DefaultDBPath()
}

// ChooseDirectory opens a native directory picker and returns the selected path.
func (a *App) ChooseDirectory() (string, error) {
	defer a.holdDatabaseForDialog()()
	return wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Select Directory",
	})
}

// SaveConfig persists the updated configuration to disk.
func (a *App) SaveConfig(cfg config.Config) error {
	if err := a.checkConfigChange(cfg); err != nil {
		return err
	}
	log.Printf("Config saved: backup_dest_path=%q", cfg.BackupDestPath)
	// Preserve the fields this form does not own. The frontend sends back the
	// config it loaded when Settings opened, so anything saved since through
	// another binding would otherwise be put back to its old value: the
	// scheduler's backup status, the documentation reminder settings,
	// which are saved by SaveDocReminderSettings, and the idle lock time,
	// which is saved by SaveIdleLockMinutes.
	cfg.LastBackupAt = a.cfg.LastBackupAt
	cfg.LastBackupStatus = a.cfg.LastBackupStatus
	cfg.DocReminderEnabled = a.cfg.DocReminderEnabled
	cfg.DocReminderIntervalMinutes = a.cfg.DocReminderIntervalMinutes
	cfg.IdleLockMinutes = a.cfg.IdleLockMinutes
	if err := config.Save(&cfg); err != nil {
		return err
	}
	*a.cfg = cfg
	if cfg.DatabasePath == "" {
		// The path of a missing database was cleared (checkConfigChange
		// allows nothing else to empty it). The app is back at first launch,
		// so CheckFirstLaunch must offer the setup wizard, not report the
		// file missing again.
		a.dbMissing = false
	}
	return nil
}

// checkConfigChange decides whether SaveConfig may apply cfg.
//
// The database path is not a setting to edit here: MoveDatabase and
// PointDatabase change it, with their own checks. The one exception is
// clearing it when the configured file is missing, which sends the app back
// to the setup wizard.
//
// Before login, with a database that has an identity, only the theme may
// change. Everything else waits for a login.
func (a *App) checkConfigChange(cfg config.Config) error {
	if cfg.DatabasePath != a.cfg.DatabasePath {
		if !(cfg.DatabasePath == "" && a.dbMissing) {
			return errors.New("the database location cannot be changed here; use Change Location in Settings")
		}
	}
	if !a.identityExists() || a.session.IsAuthenticated() {
		return nil
	}
	themeOnly := *a.cfg
	themeOnly.Theme = cfg.Theme
	themeOnly.DatabasePath = cfg.DatabasePath
	// These are overwritten by SaveConfig anyway.
	cfg.LastBackupAt = a.cfg.LastBackupAt
	cfg.LastBackupStatus = a.cfg.LastBackupStatus
	cfg.DocReminderEnabled = a.cfg.DocReminderEnabled
	cfg.DocReminderIntervalMinutes = a.cfg.DocReminderIntervalMinutes
	cfg.IdleLockMinutes = a.cfg.IdleLockMinutes
	// Compared as JSON, the form both travel in, so an empty list and a
	// missing one do not count as a difference.
	want, err := json.Marshal(themeOnly)
	if err != nil {
		return err
	}
	got, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if !bytes.Equal(want, got) {
		return errors.New("log in to change settings")
	}
	return nil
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

		req := export.ExportRequest{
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

// CreateTask creates a new task in a case.
func (a *App) CreateTask(caseID string, title string, description string, evidenceItemID *string) (*models.Task, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return busy2(a.taskService.CreateTask(a.ctx, caseID, title, description, evidenceItemID))
}

// ListTasks returns all tasks for a case with linked block previews.
func (a *App) ListTasks(caseID string) ([]models.Task, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return a.taskService.ListTasks(a.ctx, caseID)
}

// UpdateTaskStatus changes the status of a task and manages completed_at accordingly.
func (a *App) UpdateTaskStatus(taskID string, status string) error {
	if err := a.requireRecordUnlocked(database.RecordTask, taskID); err != nil {
		return err
	}
	return busy1(a.taskService.UpdateTaskStatus(a.ctx, taskID, status))
}

// UpdateTask updates the title, description, and evidence item assignment of a task.
func (a *App) UpdateTask(taskID string, title string, description string, evidenceItemID *string) error {
	if err := a.requireRecordUnlocked(database.RecordTask, taskID); err != nil {
		return err
	}
	return busy1(a.taskService.UpdateTask(a.ctx, taskID, title, description, evidenceItemID))
}

// DeleteTask permanently removes a task and its note links.
func (a *App) DeleteTask(taskID string) error {
	if err := a.requireRecordUnlocked(database.RecordTask, taskID); err != nil {
		return err
	}
	return busy1(a.taskService.DeleteTask(a.ctx, taskID))
}

// LinkNoteToTask creates a link between a task and a committed note block.
func (a *App) LinkNoteToTask(taskID string, blockID string) error {
	if err := a.requireRecordUnlocked(database.RecordTask, taskID); err != nil {
		return err
	}
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, blockID); err != nil {
		return err
	}
	return busy1(a.taskService.LinkNoteToTask(a.ctx, taskID, blockID))
}

// UnlinkNoteFromTask removes a link between a task and a note block.
func (a *App) UnlinkNoteFromTask(taskID string, blockID string) error {
	if err := a.requireRecordUnlocked(database.RecordTask, taskID); err != nil {
		return err
	}
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, blockID); err != nil {
		return err
	}
	return busy1(a.taskService.UnlinkNoteFromTask(a.ctx, taskID, blockID))
}

// GetLinkedTasks returns all tasks linked to a given note block.
func (a *App) GetLinkedTasks(blockID string) ([]models.Task, error) {
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, blockID); err != nil {
		return nil, err
	}
	return a.taskService.GetLinkedTasks(a.ctx, blockID)
}

// LoadTemplates returns all task templates from the templates config file.
func (a *App) LoadTemplates() ([]config.TaskTemplate, error) {
	tf, err := config.LoadTemplates()
	if err != nil {
		return nil, err
	}
	return tf.Templates, nil
}

// SaveTemplates overwrites the task templates config file with the provided list.
func (a *App) SaveTemplates(templates []config.TaskTemplate) error {
	if err := a.requireLogin(); err != nil {
		return err
	}
	return config.SaveTemplates(&config.TemplatesFile{Templates: templates})
}

// GetTemplatePlaceholders returns the {{NAME}} placeholders the named template
// uses, in order of first appearance, so the apply dialog can ask for values.
func (a *App) GetTemplatePlaceholders(templateName string) ([]string, error) {
	tf, err := config.LoadTemplates()
	if err != nil {
		return nil, err
	}
	t, err := tf.Find(templateName)
	if err != nil {
		return nil, err
	}
	return config.ExtractPlaceholders(*t)
}

// ApplyTemplate instantiates all tasks from the named template into the case,
// substituting placeholder values. All tasks are created or none are.
func (a *App) ApplyTemplate(caseID string, templateName string, evidenceItemID *string, values map[string]string) error {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return err
	}
	return busy1(a.taskService.ApplyTemplate(a.ctx, caseID, templateName, evidenceItemID, values))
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

var reUnsafeFileNameChar = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// noteNotSavedBusyMessage replaces SQLite's "database is locked" when a commit
// gives up because another program is using the database. The commit has
// already waited out the busy timeout by then.
const noteNotSavedBusyMessage = "The note was not saved: another program is using the database. " +
	"Your text is still in the editor. Close the other program, then commit again."

// changeNotSavedBusyMessage is the same idea for every other save.
const changeNotSavedBusyMessage = "The change was not saved: another program is using the database. " +
	"Close the other program, then try again."

// busy1 and busy2 pass a service call's result through, replacing SQLite's
// "database is locked" with changeNotSavedBusyMessage.
func busy1(err error) error {
	if database.IsBusy(err) {
		return errors.New(changeNotSavedBusyMessage)
	}
	return err
}

func busy2[T any](v T, err error) (T, error) {
	return v, busy1(err)
}

var (
	errNotReady         = errors.New("the database is not open")
	errNotAuthenticated = errors.New("not authenticated")
	errCaseLocked       = errors.New("case is locked")
)

// requireLogin is the backend's own check that a user is logged in. The
// frontend only offers these actions after login, but the backend must not
// depend on that.
func (a *App) requireLogin() error {
	if a.db == nil || a.session == nil || a.noteService == nil {
		return errNotReady
	}
	if !a.session.IsAuthenticated() {
		return errNotAuthenticated
	}
	return nil
}

// identityExists reports whether a database is open and already has its
// identity, which is when a login is possible and so can be required.
func (a *App) identityExists() bool {
	if a.db == nil || a.identityService == nil {
		return false
	}
	_, err := a.identityService.GetFirstUser(a.ctx)
	return err == nil
}

// requireCaseUnlocked is the case password gate. Every binding that reads or
// adds a case's records by case ID goes through it, so a locked case serves
// only what the dashboard shows (GetCase, ListCases), not its evidence,
// timeline, tasks, facts or indicators.
func (a *App) requireCaseUnlocked(caseID string) error {
	if err := a.requireLogin(); err != nil {
		return err
	}
	if !a.noteService.IsCaseUnlocked(caseID) {
		return errCaseLocked
	}
	return nil
}

// requireRecordUnlocked is the same gate for a binding that is given a
// record's own ID instead of a case ID: it looks up the record's case and
// requires that case to be unlocked. A record that does not exist is reported
// as not found, the same answer the service would give.
func (a *App) requireRecordUnlocked(kind database.RecordKind, id string) error {
	if err := a.requireLogin(); err != nil {
		return err
	}
	caseID, err := a.db.CaseIDOf(a.ctx, kind, id)
	if err != nil {
		return err
	}
	if !a.noteService.IsCaseUnlocked(caseID) {
		return errCaseLocked
	}
	return nil
}

// dialogHoldTimeout is how long a file dialog waits for the database to go
// idle before it opens anyway.
const dialogHoldTimeout = 5 * time.Second

// holdDatabaseForDialog keeps the database idle while a native file dialog is
// open and returns the function that lets it go again. Every native file or
// directory dialog must be wrapped with it.
//
// A file dialog can open and close files in the folder it shows, from inside
// this process. On Linux and macOS that drops the locks SQLite holds on the
// database file (see database.Hold), so nothing may read or write the database
// while a dialog is up. Message dialogs do not browse files and need no hold.
//
// The caller must not touch the database between this call and the release.
// If the database is busy for longer than dialogHoldTimeout the dialog opens
// without the hold, so the interface never hangs on it.
func (a *App) holdDatabaseForDialog() func() {
	db := a.db
	if db == nil {
		return func() {}
	}
	ctx, cancel := context.WithTimeout(context.Background(), dialogHoldTimeout)
	defer cancel()
	// A native dialog is open until the returned func runs. The idle lock
	// waits for it: the app must not lock underneath a dialog.
	notBusy := a.beginBusy()
	release, err := db.Hold(ctx)
	if err != nil {
		log.Printf("file dialog opened without holding the database: %v", err)
		return notBusy
	}
	return func() {
		release()
		notBusy()
	}
}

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
	pdfVerifyResult := verify.Chain(rawBlocks, ed25519.PublicKey(user.PublicKey), pdfDecrypt)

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

// SnoozeDockReminder snoozes the documentation reminder for the given number of minutes.
func (a *App) SnoozeDockReminder(minutes int) {
	if a.timerService != nil {
		a.timerService.Snooze(minutes)
	}
}

// PauseDocReminder pauses documentation reminders for the current session.
func (a *App) PauseDocReminder() {
	if a.timerService != nil {
		a.timerService.Pause()
	}
}

// ResumeDocReminder resumes documentation reminders after a pause.
func (a *App) ResumeDocReminder() {
	if a.timerService != nil {
		a.timerService.Resume()
	}
}

// IsDocReminderPaused returns whether documentation reminders are currently paused.
func (a *App) IsDocReminderPaused() bool {
	if a.timerService != nil {
		return a.timerService.IsPaused()
	}
	return false
}

// SaveDocReminderSettings validates, saves, and applies new reminder settings.
func (a *App) SaveDocReminderSettings(enabled bool, intervalMinutes int) error {
	if intervalMinutes < 1 {
		return fmt.Errorf("reminder interval must be at least 1 minute")
	}
	if a.identityExists() {
		if err := a.requireLogin(); err != nil {
			return err
		}
	}
	a.cfg.DocReminderEnabled = enabled
	a.cfg.DocReminderIntervalMinutes = intervalMinutes
	if err := config.Save(a.cfg); err != nil {
		return err
	}
	if a.timerService != nil && a.noteService != nil && a.noteService.HasActiveCases() {
		a.timerService.Stop()
		a.timerService.Start()
	}
	return nil
}

// GetDocReminderSettings returns the current documentation reminder settings.
func (a *App) GetDocReminderSettings() DocReminderSettings {
	return DocReminderSettings{
		Enabled:         a.cfg.DocReminderEnabled,
		IntervalMinutes: a.cfg.DocReminderIntervalMinutes,
	}
}
