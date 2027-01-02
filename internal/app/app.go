package app

import (
	"context"
	"errors"
	"log"
	"os"

	"dfnotes-go/internal/backup"
	"dfnotes-go/internal/config"
	"dfnotes-go/internal/database"
	"dfnotes-go/internal/export"
	"dfnotes-go/internal/ioc"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/services"
	"dfnotes-go/internal/timer"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx       context.Context
	cfg       *config.Config
	db        *database.DB
	dbMissing bool // cfg.DatabasePath set but file absent
	// dbStartupError is set when the configured database exists but could not
	// be opened at startup. CheckFirstLaunch shows it and exits.
	dbStartupError string
	// start tracks startup, which Wails runs beside the page. See startup.go.
	start           startupState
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

// startup loads the configuration and opens the configured database.
//
// Wails calls it on its own goroutine while the window loads the page, so
// the page can call bindings before it has finished, and it can take a long
// time: opening a database that needs an upgrade copies the whole database
// first. Every binding the page may call before login waits for it (see
// startup.go), and the page shows a wait screen until GetStartupStatus
// reports that it is done.
func (a *App) startup(ctx context.Context) {
	defer a.start.finish()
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
	a.start.configLoaded()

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

	a.start.setPhase(StartupOpening)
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
	if errors.Is(err, database.ErrNewerDatabase) {
		return "This database was last opened by a newer version of dfnotes-go than this one:\n" + path +
			"\n\nInstall the newer version to open it. To keep using this version, restore a backup made before the upgrade." +
			"\n\nNothing in the database was changed."
	}
	return "The database could not be opened:\n" + path + "\n\n" + err.Error()
}

func (a *App) openDatabase(path string) error {
	db, err := database.OpenNotify(path, func(from, to int) {
		log.Printf("Upgrading database at %s from schema %d to %d", path, from, to)
		a.start.setPhase(StartupUpgrading)
	})
	if err != nil {
		return err
	}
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
	// Last, so that anything that sees a database also sees its services.
	a.db = db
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
