package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"dfnotes-go/internal/models"
	"dfnotes-go/internal/services"
)

func relogin(t *testing.T, a *App, caseID string) {
	t.Helper()
	if _, err := a.Login(services.LoginRequest{Password: "login-password"}); err != nil {
		t.Fatalf("login after lock: %v", err)
	}
	if caseID != "" {
		if err := a.UnlockCase(services.UnlockCaseRequest{CaseID: caseID}); err != nil {
			t.Fatalf("unlock case after login: %v", err)
		}
	}
}

func TestLockSessionWipesKeysAndRefusesWork(t *testing.T) {
	a, caseID := newTestApp(t)
	if _, err := a.CommitNote(services.CommitNoteRequest{CaseID: caseID, Content: "before the lock"}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	var events []string
	a.emit = func(event string, _ ...interface{}) { events = append(events, event) }

	if err := a.LockSession(); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if a.session.IsAuthenticated() || a.session.DerivedKey() != nil || a.session.PrivateKey() != nil {
		t.Error("the session still holds a user or keys after the lock")
	}
	if a.noteService.IsCaseUnlocked(caseID) || a.noteService.HasActiveCases() {
		t.Error("a case is still unlocked after the lock")
	}
	if len(events) != 1 || events[0] != "session:locked" {
		t.Errorf("events = %v, want one session:locked", events)
	}
	refused := map[string]error{
		"ListCases": func() error { _, err := a.ListCases(); return err }(),
		"ListNotes": func() error { _, err := a.ListNotes(caseID); return err }(),
		"CommitNote": func() error {
			_, err := a.CommitNote(services.CommitNoteRequest{CaseID: caseID, Content: "x"})
			return err
		}(),
		"UnlockCase":   a.UnlockCase(services.UnlockCaseRequest{CaseID: caseID}),
		"GetNoteDraft": func() error { _, err := a.GetNoteDraft(caseID, ""); return err }(),
		"LockSession":  a.LockSession(),
	}
	for name, err := range refused {
		if err == nil {
			t.Errorf("%s worked while the app was locked", name)
		}
	}

	var reason string
	err := a.db.QueryRow(`SELECT details FROM audit_logs WHERE action = ? ORDER BY rowid DESC LIMIT 1`, string(models.AuditActionLogout)).Scan(&reason)
	if err != nil || !strings.Contains(reason, `"reason":"manual"`) {
		t.Errorf("LOGOUT audit entry = %q, err=%v; want reason manual", reason, err)
	}

	relogin(t, a, caseID)
	if _, err := a.CommitNote(services.CommitNoteRequest{CaseID: caseID, Content: "after the lock"}); err != nil {
		t.Fatalf("commit after login: %v", err)
	}
	res, err := a.VerifyChain(caseID)
	if err != nil || !res.ChainIntact || res.TotalBlocks != 2 {
		t.Errorf("chain after lock and login: intact=%v blocks=%d err=%v", res.ChainIntact, res.TotalBlocks, err)
	}
}

func TestIdleLock(t *testing.T) {
	a, caseID := newTestApp(t)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	a.idle.now = func() time.Time { return now }
	a.cfg.IdleLockMinutes = 10
	a.touchActivity()

	now = now.Add(9*time.Minute + 59*time.Second)
	a.checkIdle()
	if !a.session.IsAuthenticated() {
		t.Fatal("locked before the idle time had passed")
	}
	a.ReportActivity() // input pushes it back
	now = now.Add(9 * time.Minute)
	a.checkIdle()
	if !a.session.IsAuthenticated() {
		t.Fatal("locked although input was reported 9 minutes ago")
	}

	// An export or dialog in progress holds the lock off, and the idle time
	// then counts from when it ended.
	done := a.beginBusy()
	now = now.Add(30 * time.Minute)
	a.checkIdle()
	if !a.session.IsAuthenticated() {
		t.Fatal("locked while an export or dialog was in progress")
	}
	if err := a.LockSession(); !errors.Is(err, errBusyCannotLock) {
		t.Errorf("manual lock during an export: err = %v, want errBusyCannotLock", err)
	}
	done()
	done() // calling it twice must not unbalance the count
	a.checkIdle()
	if !a.session.IsAuthenticated() {
		t.Fatal("locked the moment the export ended")
	}
	now = now.Add(10 * time.Minute)
	a.checkIdle()
	if a.session.IsAuthenticated() {
		t.Fatal("not locked after the idle time")
	}
	var details string
	if err := a.db.QueryRow(`SELECT details FROM audit_logs WHERE action = 'LOGOUT' ORDER BY rowid DESC LIMIT 1`).Scan(&details); err != nil || !strings.Contains(details, `"reason":"idle"`) {
		t.Errorf("LOGOUT audit entry = %q, err=%v; want reason idle", details, err)
	}

	// 0 means never.
	relogin(t, a, caseID)
	a.cfg.IdleLockMinutes = 0
	now = now.Add(48 * time.Hour)
	a.checkIdle()
	if !a.session.IsAuthenticated() {
		t.Fatal("locked with the idle lock set to never")
	}
}

func TestSaveIdleLockMinutes(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	a, _ := newTestApp(t)
	if a.GetIdleLockMinutes() != 15 {
		t.Errorf("default idle lock = %d minutes, want 15", a.GetIdleLockMinutes())
	}
	for _, bad := range []int{-1, 24*60 + 1} {
		if err := a.SaveIdleLockMinutes(bad); err == nil {
			t.Errorf("SaveIdleLockMinutes(%d) was accepted", bad)
		}
	}
	if err := a.SaveIdleLockMinutes(0); err != nil || a.GetIdleLockMinutes() != 0 {
		t.Errorf("SaveIdleLockMinutes(0): err=%v, now %d", err, a.GetIdleLockMinutes())
	}
	// The Settings form does not own this field and must not put it back.
	stale := a.GetConfig()
	if err := a.SaveIdleLockMinutes(30); err != nil {
		t.Fatalf("save 30: %v", err)
	}
	if err := a.SaveConfig(stale); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if a.GetIdleLockMinutes() != 30 {
		t.Errorf("SaveConfig reset the idle lock to %d", a.GetIdleLockMinutes())
	}
	if err := a.LockSession(); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if err := a.SaveIdleLockMinutes(0); err == nil {
		t.Error("the idle lock could be switched off while the app was locked")
	}
}

// A lock that arrives while notes are being committed must leave a chain
// that verifies: every commit is either stored whole or refused.
func TestLockDuringCommitsKeepsChainIntact(t *testing.T) {
	a, caseID := newTestApp(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	stored := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				if _, err := a.noteService.CommitNote(a.ctx, services.CommitNoteRequest{CaseID: caseID, Content: "racing the lock"}); err == nil {
					mu.Lock()
					stored++
					mu.Unlock()
				}
			}
		}()
	}
	time.Sleep(20 * time.Millisecond)
	if err := a.LockSession(); err != nil {
		t.Fatalf("lock: %v", err)
	}
	wg.Wait()

	relogin(t, a, caseID)
	res, err := a.VerifyChain(caseID)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !res.ChainIntact || res.FailedBlocks != 0 {
		t.Errorf("chain broken by a lock during commits: %d of %d blocks failed", res.FailedBlocks, res.TotalBlocks)
	}
	if res.TotalBlocks != stored {
		t.Errorf("%d commits reported success but %d blocks are stored", stored, res.TotalBlocks)
	}
	notes, err := a.ListNotes(caseID)
	if err != nil {
		t.Fatalf("list notes: %v", err)
	}
	for _, n := range notes {
		if n.Content != "racing the lock" {
			t.Fatalf("a stored note does not decrypt to its text: %q", n.Content)
		}
	}
}

func TestDraftsAreEncryptedAndSurviveALock(t *testing.T) {
	a, caseID := newTestApp(t)
	ev, err := a.AddEvidence(services.AddEvidenceRequest{CaseID: caseID, Name: "laptop"})
	if err != nil {
		t.Fatalf("add evidence: %v", err)
	}
	const master = "DRAFT-PLAINTEXT-MASTER contact at evil.example.com"
	const evidence = "DRAFT-PLAINTEXT-EVIDENCE imaging started"
	if err := a.SaveNoteDraft(caseID, "", master); err != nil {
		t.Fatalf("save master draft: %v", err)
	}
	if err := a.SaveNoteDraft(caseID, ev.EvidenceItemID, evidence); err != nil {
		t.Fatalf("save evidence draft: %v", err)
	}

	var seq int
	var name, dbPath string
	if err := a.db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &dbPath); err != nil {
		t.Fatalf("database path: %v", err)
	}
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read database file: %v", err)
	}
	if bytes.Contains(raw, []byte("DRAFT-PLAINTEXT")) {
		t.Error("draft text is readable in the database file")
	}

	// A draft is not a note, anywhere.
	if notes, err := a.ListNotes(caseID); err != nil || len(notes) != 0 {
		t.Errorf("drafts show up as notes: %d, err=%v", len(notes), err)
	}
	if res, err := a.VerifyChain(caseID); err != nil || res.TotalBlocks != 0 {
		t.Errorf("drafts show up in chain verification: %d blocks, err=%v", res.TotalBlocks, err)
	}
	if inds, err := a.GetCaseIndicators(caseID, true); err != nil || len(inds) != 0 {
		t.Errorf("a draft produced indicators: %d, err=%v", len(inds), err)
	}
	var audited int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE details LIKE '%draft%'`).Scan(&audited); err != nil || audited != 0 {
		t.Errorf("draft saves were audited: %d, err=%v", audited, err)
	}

	if err := a.LockSession(); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := a.GetNoteDraft(caseID, ""); err == nil {
		t.Error("a draft was served while the app was locked")
	}
	relogin(t, a, "")
	if _, err := a.GetNoteDraft(caseID, ""); !errors.Is(err, errCaseLocked) {
		t.Errorf("draft of a locked case: err = %v, want errCaseLocked", err)
	}
	if err := a.SaveNoteDraft(caseID, "", "x"); !errors.Is(err, errCaseLocked) {
		t.Errorf("saving a draft to a locked case: err = %v, want errCaseLocked", err)
	}
	if err := a.UnlockCase(services.UnlockCaseRequest{CaseID: caseID}); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	if d, err := a.GetNoteDraft(caseID, ""); err != nil || d.Content != master || d.UpdatedAt == "" {
		t.Errorf("master draft after lock = %+v, err=%v", d, err)
	}
	if d, err := a.GetNoteDraft(caseID, ev.EvidenceItemID); err != nil || d.Content != evidence {
		t.Errorf("evidence draft after lock = %+v, err=%v", d, err)
	}

	// Committing removes that editor's draft and no other.
	if _, err := a.CommitNote(services.CommitNoteRequest{CaseID: caseID, Content: master}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if d, err := a.GetNoteDraft(caseID, ""); err != nil || d.Content != "" || d.UpdatedAt != "" {
		t.Errorf("master draft after commit = %+v, err=%v; want none", d, err)
	}
	if d, _ := a.GetNoteDraft(caseID, ev.EvidenceItemID); d.Content != evidence {
		t.Errorf("committing Master Notes touched the evidence draft: %+v", d)
	}
	// Whitespace only removes the draft; Discard removes it.
	if err := a.SaveNoteDraft(caseID, "", "kept"); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := a.SaveNoteDraft(caseID, "", "  \n"); err != nil {
		t.Fatalf("save empty: %v", err)
	}
	if d, _ := a.GetNoteDraft(caseID, ""); d.Content != "" {
		t.Errorf("an emptied editor left a draft: %+v", d)
	}
	if err := a.DiscardNoteDraft(caseID, ev.EvidenceItemID); err != nil {
		t.Fatalf("discard: %v", err)
	}
	if d, _ := a.GetNoteDraft(caseID, ev.EvidenceItemID); d.Content != "" {
		t.Errorf("a discarded draft is still there: %+v", d)
	}
}

// A draft cannot be filed under an evidence item of another case, and a
// commit that fails keeps the draft.
func TestDraftScopeAndFailedCommit(t *testing.T) {
	a, caseID := newTestApp(t)
	other, err := a.CreateCase(services.CreateCaseRequest{CaseNumber: "IR-2026/015", Title: "Other", NoCasePassword: true})
	if err != nil {
		t.Fatalf("create second case: %v", err)
	}
	if err := a.UnlockCase(services.UnlockCaseRequest{CaseID: other.CaseID}); err != nil {
		t.Fatalf("unlock second case: %v", err)
	}
	ev, err := a.AddEvidence(services.AddEvidenceRequest{CaseID: other.CaseID, Name: "phone"})
	if err != nil {
		t.Fatalf("add evidence: %v", err)
	}
	if err := a.SaveNoteDraft(caseID, ev.EvidenceItemID, "wrong case"); !errors.Is(err, models.ErrNotFound) {
		t.Errorf("draft under another case's evidence item: err = %v, want not found", err)
	}
	if err := a.SaveNoteDraft(caseID, "no-such-item", "x"); !errors.Is(err, models.ErrNotFound) {
		t.Errorf("draft under an unknown evidence item: err = %v, want not found", err)
	}

	if err := a.SaveNoteDraft(caseID, "", "still here"); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := a.CommitNote(services.CommitNoteRequest{CaseID: caseID, Content: ""}); err == nil {
		t.Fatal("an empty commit was accepted")
	}
	if d, _ := a.GetNoteDraft(caseID, ""); d.Content != "still here" {
		t.Errorf("a refused commit lost the draft: %+v", d)
	}
}

// The idle time counts from the login: input from before a lock must not
// lock the app again the moment the user is back, and a login with no input
// after it must still lead to a lock.
func TestLoginRestartsIdleClock(t *testing.T) {
	a, _ := newTestApp(t)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	a.idle.now = func() time.Time { return now }
	a.cfg.IdleLockMinutes = 1
	a.touchActivity()
	now = now.Add(2 * time.Minute)
	a.checkIdle()
	if a.session.IsAuthenticated() {
		t.Fatal("not locked after the idle time")
	}

	now = now.Add(10 * time.Minute)
	relogin(t, a, "")
	a.checkIdle()
	if !a.session.IsAuthenticated() {
		t.Fatal("locked again straight after login, on idle time from before it")
	}
	now = now.Add(61 * time.Second)
	a.checkIdle()
	if a.session.IsAuthenticated() {
		t.Fatal("a login with no input after it never led to a lock")
	}
}

// Time asleep counts, and a clock set back locks.
func TestIdleUsesTheWallClock(t *testing.T) {
	a, _ := newTestApp(t)
	a.cfg.IdleLockMinutes = 10
	start := time.Now() // carries a monotonic reading
	now := start
	a.idle.now = func() time.Time { return now }
	a.touchActivity()
	// Asleep for an hour: the wall clock moves, the monotonic reading does
	// not. time.Date values have no monotonic reading, like a clock read
	// after a suspend that the monotonic clock did not see.
	now = time.Unix(start.Unix()+3600, 0)
	if got := a.idle.clock().Sub(a.idle.last); got < 59*time.Minute {
		t.Fatalf("elapsed across a sleep = %v, want about an hour", got)
	}
	a.checkIdle()
	if a.session.IsAuthenticated() {
		t.Fatal("not locked after an hour asleep")
	}

	relogin(t, a, "")
	now = now.Add(-2 * time.Hour) // clock set back
	a.checkIdle()
	if a.session.IsAuthenticated() {
		t.Fatal("not locked after the clock was set back")
	}
}

func TestCloseWaitsForThePageOnce(t *testing.T) {
	a, _ := newTestApp(t)
	var events []string
	quits := 0
	a.emit = func(event string, _ ...interface{}) { events = append(events, event) }
	a.quit = func() { quits++ }

	if !a.beforeClose() {
		t.Fatal("the first close request went through without asking the page to save")
	}
	if !a.beforeClose() || len(events) != 1 || events[0] != "app:before-close" {
		t.Fatalf("a second close request: events = %v, want the page asked once", events)
	}
	a.CloseAfterFlush()
	if quits != 1 {
		t.Fatalf("quit asked %d times, want 1", quits)
	}
	if a.beforeClose() {
		t.Fatal("the close was held back again after the page had saved")
	}
}

func TestCloseIsNotHeldBackWhenLockedOrCancelled(t *testing.T) {
	a, _ := newTestApp(t)
	a.emit = func(string, ...interface{}) {}
	quits := 0
	a.quit = func() { quits++ }

	// Cancelled by the page: nothing quits by itself afterwards.
	if !a.beforeClose() {
		t.Fatal("close not held back")
	}
	a.CancelClose()
	a.closing.mu.Lock()
	pending := a.closing.timer != nil
	a.closing.mu.Unlock()
	if pending || quits != 0 {
		t.Fatalf("after CancelClose: timer pending=%v quits=%d", pending, quits)
	}

	// Locked: there is nothing unsaved the page could hold.
	if err := a.LockSession(); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if a.beforeClose() {
		t.Fatal("a close was held back while the app was locked")
	}
}
