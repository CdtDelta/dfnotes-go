package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"dfnotes-go/internal/config"
	"dfnotes-go/internal/database"
	"dfnotes-go/internal/services"
)

func TestStartupDatabaseMessage(t *testing.T) {
	inUse := startupDatabaseMessage("/cases/dfnotes.db", fmt.Errorf("%w: switching: database is locked", database.ErrInUse))
	for _, want := range []string{"Another program has the database open", "/cases/dfnotes.db", "start dfnotes-go again"} {
		if !strings.Contains(inUse, want) {
			t.Errorf("in-use message is missing %q:\n%s", want, inUse)
		}
	}
	if strings.Contains(inUse, "database is locked") {
		t.Errorf("in-use message shows the raw SQLite error:\n%s", inUse)
	}

	newer := startupDatabaseMessage("/cases/dfnotes.db", fmt.Errorf("migrate: %w (database is at schema 25)", database.ErrNewerDatabase))
	if !strings.Contains(newer, "newer version of dfnotes-go") || !strings.Contains(newer, "restore a backup") || strings.Contains(newer, "schema 25") {
		t.Errorf("newer-database message = %q", newer)
	}
	other := startupDatabaseMessage("/cases/dfnotes.db", errors.New("migrate: boom"))
	if !strings.Contains(other, "migrate: boom") || !strings.Contains(other, "/cases/dfnotes.db") {
		t.Errorf("other failures must show the path and the reason:\n%s", other)
	}
}

// startWithConfig points the settings folder at a fresh directory whose
// config.json names dbPath, and returns an App that expects startup to run,
// as Run builds it.
func startWithConfig(t *testing.T, dbPath string) *App {
	t.Helper()
	cfgDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cfgDir, "dfnotes-go"), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]string{"database_path": dbPath})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "dfnotes-go", "config.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	// os.UserConfigDir reads one of these, depending on the system.
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("AppData", cfgDir)
	t.Setenv("HOME", cfgDir)
	a := NewApp()
	a.start.expect()
	return a
}

// existingDatabase creates a database with an identity and closes it.
func existingDatabase(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dfnotes.db")
	a := NewApp()
	a.ctx = context.Background()
	cfg := config.DefaultConfig()
	a.cfg = &cfg
	if err := a.openDatabase(path); err != nil {
		t.Fatalf("open database: %v", err)
	}
	if _, err := a.identityService.Setup(a.ctx, services.SetupRequest{Name: "Examiner", Password: "login-password"}); err != nil {
		t.Fatalf("setup identity: %v", err)
	}
	a.shutdown(context.Background())
	return path
}

// Wails runs startup beside the page, so the page's first calls can arrive
// before the database is open. They must wait for it. Answering early is how
// a user with a database was shown the setup wizard during an upgrade.
func TestBindingsWaitForStartup(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("the settings folder cannot be redirected on macOS")
	}
	dbPath := existingDatabase(t)
	a := startWithConfig(t, dbPath)
	defer a.shutdown(context.Background())

	if got := a.GetStartupStatus(); got != StartupStarting {
		t.Errorf("status before startup = %q, want %q", got, StartupStarting)
	}

	type answer struct {
		first bool
		err   error
	}
	firstLaunch := make(chan answer, 1)
	go func() {
		first, err := a.CheckFirstLaunch()
		firstLaunch <- answer{first, err}
	}()
	theme := make(chan string, 1)
	go func() { theme <- a.GetConfig().DatabasePath }()
	newDB := make(chan error, 1)
	newPath := filepath.Join(t.TempDir(), "new.db")
	go func() { newDB <- a.InitializeDatabase(newPath) }()

	select {
	case got := <-firstLaunch:
		t.Fatalf("CheckFirstLaunch answered before startup ran: first=%v err=%v", got.first, got.err)
	case got := <-theme:
		t.Fatalf("GetConfig answered before the settings were read: %q", got)
	case err := <-newDB:
		t.Fatalf("InitializeDatabase ran before startup: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	a.startup(context.Background())

	select {
	case got := <-firstLaunch:
		if got.err != nil || got.first {
			t.Errorf("CheckFirstLaunch after startup: first=%v err=%v, want the login page", got.first, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("CheckFirstLaunch did not answer after startup finished")
	}
	if got := <-theme; got != dbPath {
		t.Errorf("GetConfig().DatabasePath = %q, want %q", got, dbPath)
	}
	if err := <-newDB; err == nil || !strings.Contains(err.Error(), "already open") {
		t.Errorf("InitializeDatabase with a database open: err = %v, want a refusal", err)
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Errorf("the refused InitializeDatabase created %s", newPath)
	}
	if got := a.GetStartupStatus(); got != StartupReady {
		t.Errorf("status after startup = %q, want %q", got, StartupReady)
	}
	if got := a.GetDBPath(); got != dbPath {
		t.Errorf("the settings now point at %q, want %q", got, dbPath)
	}
}

func TestStartupPhases(t *testing.T) {
	// An App that startup will never run on, as most tests build it: nothing
	// to wait for.
	var idle startupState
	idle.wait()
	idle.waitConfig()
	idle.setPhase(StartupUpgrading)
	if got := idle.current(); got != StartupReady {
		t.Errorf("status with no startup expected = %q, want %q", got, StartupReady)
	}

	var s startupState
	s.expect()
	if got := s.current(); got != StartupStarting {
		t.Errorf("after expect: %q", got)
	}
	s.configLoaded()
	s.waitConfig() // must not block any more
	s.setPhase(StartupOpening)
	s.setPhase(StartupUpgrading)
	if got := s.current(); got != StartupUpgrading {
		t.Errorf("during an upgrade: %q", got)
	}
	s.finish()
	s.finish() // a second call must not panic
	s.wait()
	// Opening another database later must not bring the wait screen back.
	s.setPhase(StartupUpgrading)
	if got := s.current(); got != StartupReady {
		t.Errorf("after startup, a later open changed the status to %q", got)
	}
}

// With no database configured, startup ends at the setup wizard, and the
// wizard's own call creates the database.
func TestFirstLaunchStillReachesTheWizard(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("the settings folder cannot be redirected on macOS")
	}
	a := startWithConfig(t, "")
	defer a.shutdown(context.Background())
	a.startup(context.Background())
	if first, err := a.CheckFirstLaunch(); err != nil || !first {
		t.Fatalf("CheckFirstLaunch with no database: first=%v err=%v", first, err)
	}
	path := filepath.Join(t.TempDir(), "dfnotes.db")
	if err := a.InitializeDatabase(path); err != nil {
		t.Fatalf("InitializeDatabase: %v", err)
	}
	// A second path before any identity exists replaces the first choice.
	other := filepath.Join(t.TempDir(), "other.db")
	if err := a.InitializeDatabase(other); err != nil {
		t.Fatalf("InitializeDatabase with another path before setup finished: %v", err)
	}
	if got := a.GetDBPath(); got != other {
		t.Errorf("settings point at %q, want %q", got, other)
	}
	if _, err := a.SetupIdentity(services.SetupRequest{Name: "Examiner", Password: "login-password"}); err != nil {
		t.Fatalf("SetupIdentity: %v", err)
	}
	if err := a.InitializeDatabase(filepath.Join(t.TempDir(), "third.db")); err == nil {
		t.Error("InitializeDatabase was accepted with an identity in the open database")
	}
	if got := a.GetDBPath(); got != other {
		t.Errorf("after the refusal the settings point at %q, want %q", got, other)
	}
}
