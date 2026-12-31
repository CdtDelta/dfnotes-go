package main

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"dfnotes-go/internal/config"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/services"
)

// The case password gate: with a case locked, the bindings that read or add
// its records by case ID must refuse, and must work again once it is unlocked.
func TestLockedCaseServesNoRecords(t *testing.T) {
	a, caseID := newTestApp(t)

	if _, err := a.AddEvidence(services.AddEvidenceRequest{CaseID: caseID, Name: "laptop"}); err != nil {
		t.Fatalf("add evidence while unlocked: %v", err)
	}
	if err := a.LockCase(caseID); err != nil {
		t.Fatalf("lock case: %v", err)
	}

	calls := map[string]func() error{
		"ListEvidence": func() error { _, err := a.ListEvidence(caseID); return err },
		"AddEvidence": func() error {
			_, err := a.AddEvidence(services.AddEvidenceRequest{CaseID: caseID, Name: "x"})
			return err
		},
		"GetCaseIndicators":  func() error { _, err := a.GetCaseIndicators(caseID, true); return err },
		"MarkManualIOC":      func() error { _, err := a.MarkManualIOC(caseID, "block", "domain", "example.com"); return err },
		"GetCaseFacts":       func() error { _, err := a.GetCaseFacts(caseID); return err },
		"CreateCaseFact":     func() error { _, err := a.CreateCaseFact(models.CreateCaseFactRequest{CaseID: caseID}); return err },
		"GetTimelineEntries": func() error { _, err := a.GetTimelineEntries(caseID); return err },
		"CreateTimelineEntry": func() error {
			_, err := a.CreateTimelineEntry(models.CreateTimelineEntryRequest{CaseID: caseID})
			return err
		},
		"ListTasks":                     func() error { _, err := a.ListTasks(caseID); return err },
		"CreateTask":                    func() error { _, err := a.CreateTask(caseID, "t", "", nil); return err },
		"ApplyTemplate":                 func() error { return a.ApplyTemplate(caseID, "none", nil, nil) },
		"UpdateCaseClassification":      func() error { return a.UpdateCaseClassification(caseID, "confidential") },
		"ToggleAttorneyClientPrivilege": func() error { return a.ToggleAttorneyClientPrivilege(caseID) },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, errCaseLocked) {
			t.Errorf("%s on a locked case: err = %v, want errCaseLocked", name, err)
		}
	}

	// The dashboard still works for a locked case.
	if _, err := a.GetCase(caseID); err != nil {
		t.Errorf("GetCase on a locked case: %v", err)
	}
	if _, err := a.ListCases(); err != nil {
		t.Errorf("ListCases with a locked case: %v", err)
	}

	if err := a.UnlockCase(services.UnlockCaseRequest{CaseID: caseID}); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	items, err := a.ListEvidence(caseID)
	if err != nil || len(items) != 1 {
		t.Errorf("ListEvidence after unlock: %d items, err=%v", len(items), err)
	}
}

func TestGuardsRequireLogin(t *testing.T) {
	a, caseID := newTestApp(t)
	a.session.Clear()

	if _, err := a.ListEvidence(caseID); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("ListEvidence when logged out: err = %v", err)
	}
	if _, err := a.CreateCaseFact(models.CreateCaseFactRequest{CaseID: caseID}); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("CreateCaseFact when logged out: err = %v (it used to panic)", err)
	}
	if err := a.MoveDatabase(t.TempDir() + "/moved.db"); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("MoveDatabase when logged out: err = %v", err)
	}
	if err := a.PointDatabase(t.TempDir() + "/other.db"); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("PointDatabase when logged out: err = %v", err)
	}
	if err := a.SaveTemplates([]config.TaskTemplate{}); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("SaveTemplates when logged out: err = %v", err)
	}
	if err := a.SaveDocReminderSettings(true, 30); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("SaveDocReminderSettings when logged out: err = %v", err)
	}
}

func TestCheckConfigChange(t *testing.T) {
	a, _ := newTestApp(t)
	a.cfg.DatabasePath = "/cases/dfnotes.db"

	// Logged in: settings may change, the database path may not.
	changed := *a.cfg
	changed.BackupDestPath = "/backups"
	if err := a.checkConfigChange(changed); err != nil {
		t.Errorf("logged in, backup path change: %v", err)
	}
	moved := *a.cfg
	moved.DatabasePath = "/elsewhere/other.db"
	if err := a.checkConfigChange(moved); err == nil {
		t.Error("a database path change through SaveConfig was accepted")
	}
	cleared := *a.cfg
	cleared.DatabasePath = ""
	if err := a.checkConfigChange(cleared); err == nil {
		t.Error("clearing the database path was accepted while the database is present")
	}
	a.dbMissing = true
	if err := a.checkConfigChange(cleared); err != nil {
		t.Errorf("clearing the path of a missing database: %v", err)
	}
	a.dbMissing = false

	// Logged out: only the theme.
	a.session.Clear()
	theme := *a.cfg
	theme.Theme = "nord"
	if err := a.checkConfigChange(theme); err != nil {
		t.Errorf("logged out, theme change: %v", err)
	}
	if err := a.checkConfigChange(changed); err == nil || !strings.Contains(err.Error(), "log in") {
		t.Errorf("logged out, backup path change: err = %v, want a log in error", err)
	}
}

func TestBusyMessages(t *testing.T) {
	plain := errors.New("something else")
	if got := busy1(plain); got != plain {
		t.Errorf("busy1 changed an unrelated error: %v", got)
	}
	if got := busy1(nil); got != nil {
		t.Errorf("busy1(nil) = %v", got)
	}
	v, err := busy2("value", plain)
	if v != "value" || err != plain {
		t.Errorf("busy2 did not pass its result through: %q, %v", v, err)
	}
}

func TestSetupRefusesSecondIdentityAndShortPasswords(t *testing.T) {
	a, _ := newTestApp(t)

	_, err := a.identityService.Setup(a.ctx, services.SetupRequest{Name: "Second", Password: "another-password"})
	if err == nil || !strings.Contains(err.Error(), "already has an identity") {
		t.Errorf("second Setup: err = %v, want a refusal", err)
	}

	if _, err := a.CreateCase(services.CreateCaseRequest{CaseNumber: "C-1", Title: "Short", CasePassword: "short"}); err == nil {
		t.Error("a 5 character case password was accepted")
	}
	if _, err := a.CreateCase(services.CreateCaseRequest{CaseNumber: "C-2", Title: "Fine", CasePassword: "long-enough"}); err != nil {
		t.Errorf("an 11 character case password was rejected: %v", err)
	}

	// A fresh database: a short login password is refused before anything is
	// written.
	b := NewApp()
	b.ctx = a.ctx
	cfg := config.DefaultConfig()
	b.cfg = &cfg
	if err := b.openDatabase(t.TempDir() + "/fresh.db"); err != nil {
		t.Fatal(err)
	}
	defer b.shutdown(b.ctx)
	if _, err := b.identityService.Setup(b.ctx, services.SetupRequest{Name: "Examiner", Password: "short"}); err == nil {
		t.Error("a 5 character login password was accepted")
	}
	if _, err := b.identityService.GetFirstUser(b.ctx); !errors.Is(err, models.ErrNotFound) {
		t.Errorf("a refused Setup left a user behind: err = %v", err)
	}
}

func TestSoleActiveCaseID(t *testing.T) {
	a, caseID := newTestApp(t)

	if got, err := a.noteService.SoleActiveCaseID(); err != nil || got != caseID {
		t.Errorf("one unlocked case: got %q, err=%v", got, err)
	}

	other, err := a.CreateCase(services.CreateCaseRequest{CaseNumber: "C-9", Title: "Other", NoCasePassword: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.UnlockCase(services.UnlockCaseRequest{CaseID: other.CaseID}); err != nil {
		t.Fatal(err)
	}
	if got, err := a.noteService.SoleActiveCaseID(); err == nil {
		t.Errorf("two unlocked cases: got %q with no error", got)
	}

	if err := a.LockCase(other.CaseID); err != nil {
		t.Fatal(err)
	}
	if err := a.LockCase(caseID); err != nil {
		t.Fatal(err)
	}
	if got, err := a.noteService.SoleActiveCaseID(); err != nil || got != "" {
		t.Errorf("no unlocked case: got %q, err=%v", got, err)
	}
}

// Commits running at the same time must each link to a different previous
// block. Before the commit lock, two could read the same "last block" and the
// chain would show a break on an unaltered case.
func TestConcurrentCommitsKeepChainIntact(t *testing.T) {
	a, caseID := newTestApp(t)

	const n = 12
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := a.noteService.CommitNote(a.ctx, services.CommitNoteRequest{CaseID: caseID, Content: fmt.Sprintf("note %d", i)})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("commit: %v", err)
		}
	}

	res, err := a.VerifyChain(caseID)
	if err != nil {
		t.Fatalf("verify chain: %v", err)
	}
	if !res.ChainIntact || res.TotalBlocks != n || res.FailedBlocks != 0 {
		t.Errorf("chain after %d concurrent commits: intact=%v total=%d failed=%d", n, res.ChainIntact, res.TotalBlocks, res.FailedBlocks)
	}
}
