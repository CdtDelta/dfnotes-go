package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"dfnotes-go/internal/config"
	"dfnotes-go/internal/database"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/services"

	"github.com/google/uuid"
)

// Session lock: the keys are wiped and the app goes back to the login page
// without quitting. LockSession does it on request, the idle watch does it
// after cfg.IdleLockMinutes with no input.
//
// What a lock does and does not do: it zeroes the master key, the signing key
// and every case key that the app holds, and from then on every binding that
// needs a login is refused. It protects an unattended screen. It cannot
// promise that no copy of a key or of displayed text is left in the process's
// memory, which Go and the WebView manage themselves.

const (
	lockReasonManual = "manual"
	lockReasonIdle   = "idle"

	// idleCheckInterval is how often the watch compares the clock with the
	// last reported input.
	idleCheckInterval = 5 * time.Second

	// maxIdleLockMinutes bounds the setting: one day.
	maxIdleLockMinutes = 24 * 60
)

var errBusyCannotLock = errors.New("an export or file dialog is still open; lock the app when it has finished")

// idleLock is the state of the idle watch.
type idleLock struct {
	mu   sync.Mutex
	last time.Time // last input reported by the page, or the login
	busy int       // exports and native dialogs in progress
	stop chan struct{}
	// now is the clock. Replaced in tests.
	now func() time.Time
}

// clock returns the wall-clock time. Round(0) drops Go's monotonic reading:
// that one can stand still while the computer sleeps, and time spent asleep
// must count as idle, or a laptop would wake up unlocked.
func (l *idleLock) clock() time.Time {
	if l.now != nil {
		return l.now().Round(0)
	}
	return time.Now().Round(0)
}

// touchActivity records input now.
func (a *App) touchActivity() {
	a.idle.mu.Lock()
	a.idle.last = a.idle.clock()
	a.idle.mu.Unlock()
}

// ReportActivity is called by the page, at most about once a minute, while
// there is keyboard or mouse input in the window. It pushes the idle lock
// back. Before login it does nothing.
func (a *App) ReportActivity() {
	if a.requireLogin() != nil {
		return
	}
	a.touchActivity()
}

// beginBusy marks an export or a native dialog as in progress. The idle lock
// waits until the returned func has been called, and then counts the idle
// time from that moment: the user was there to finish it.
func (a *App) beginBusy() func() {
	a.idle.mu.Lock()
	a.idle.busy++
	a.idle.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			a.idle.mu.Lock()
			a.idle.busy--
			a.idle.last = a.idle.clock()
			a.idle.mu.Unlock()
		})
	}
}

// idleLockDue reports whether the idle lock should fire now.
func (a *App) idleLockDue() bool {
	if a.cfg == nil || a.cfg.IdleLockMinutes <= 0 {
		return false
	}
	if a.requireLogin() != nil {
		return false
	}
	a.idle.mu.Lock()
	defer a.idle.mu.Unlock()
	if a.idle.busy > 0 || a.idle.last.IsZero() {
		return false
	}
	elapsed := a.idle.clock().Sub(a.idle.last)
	// A wall clock that was set back while the app was unlocked makes the
	// elapsed time negative, and the idle time can no longer be measured.
	// Lock: the cost is one extra login, and the other choice is an app
	// that stays open for as long as the clock was moved.
	return elapsed < 0 || elapsed >= time.Duration(a.cfg.IdleLockMinutes)*time.Minute
}

// checkIdle locks the session if the idle time has passed. It is the body of
// the watch, separate so that tests can call it with their own clock.
func (a *App) checkIdle() {
	if !a.idleLockDue() {
		return
	}
	if err := a.lockSession(lockReasonIdle); err != nil {
		// Not fatal: the next check tries again.
		return
	}
}

// startIdleWatch runs checkIdle every interval until stopIdleWatch. The
// timer is in the backend so that a frozen or hidden page is still locked.
func (a *App) startIdleWatch(interval time.Duration) {
	a.idle.mu.Lock()
	if a.idle.stop != nil {
		a.idle.mu.Unlock()
		return
	}
	stop := make(chan struct{})
	a.idle.stop = stop
	a.idle.mu.Unlock()
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				a.checkIdle()
			}
		}
	}()
}

func (a *App) stopIdleWatch() {
	a.idle.mu.Lock()
	if a.idle.stop != nil {
		close(a.idle.stop)
		a.idle.stop = nil
	}
	a.idle.mu.Unlock()
}

// LockSession locks the app on request: File > Lock App.
func (a *App) LockSession() error {
	if err := a.requireLogin(); err != nil {
		return err
	}
	a.idle.mu.Lock()
	busy := a.idle.busy
	a.idle.mu.Unlock()
	if busy > 0 {
		return errBusyCannotLock
	}
	return a.lockSession(lockReasonManual)
}

// lockSession wipes the keys and tells the page to show the login page.
//
// Order matters. The audit entry is written first, while there is still a
// user to attribute it to. Then the note service drops the case keys and
// clears the session under the commit lock, so a commit that is under way
// finishes whole and the next one is refused.
func (a *App) lockSession(reason string) error {
	if err := a.requireLogin(); err != nil {
		return err
	}
	user := a.session.User()
	if user == nil {
		return errNotAuthenticated
	}
	details, _ := json.Marshal(map[string]string{
		"action": "lock_session",
		"reason": reason,
	})
	entry := &models.AuditLog{
		LogID:      uuid.New().String(),
		UserID:     user.UserID,
		Action:     models.AuditActionLogout,
		EntityType: "user",
		EntityID:   user.UserID,
		Details:    details,
		CreatedAt:  time.Now().UTC(),
	}
	if err := a.auditRepo.Create(a.ctx, entry); err != nil {
		// The lock goes ahead: leaving the keys in memory because the audit
		// log could not be written would be the worse failure.
		log.Printf("AUDIT WRITE FAILED: action=%s entity=%s/%s: %v", entry.Action, entry.EntityType, entry.EntityID, err)
	}

	a.noteService.LockAll(a.session.Clear)
	if a.timerService != nil {
		a.timerService.Stop()
	}
	if a.emit != nil {
		a.emit("session:locked", map[string]string{"reason": reason})
	}
	return nil
}

// GetIdleLockMinutes returns the idle lock setting. 0 means never.
func (a *App) GetIdleLockMinutes() int {
	return a.cfg.IdleLockMinutes
}

// SaveIdleLockMinutes validates and saves the idle lock setting.
func (a *App) SaveIdleLockMinutes(minutes int) error {
	if minutes < 0 || minutes > maxIdleLockMinutes {
		return fmt.Errorf("idle lock time must be between 0 (never) and %d minutes", maxIdleLockMinutes)
	}
	if a.identityExists() {
		if err := a.requireLogin(); err != nil {
			return err
		}
	}
	a.cfg.IdleLockMinutes = minutes
	if err := config.Save(a.cfg); err != nil {
		return err
	}
	a.touchActivity()
	return nil
}

// Drafts: unsaved note text, saved encrypted so that a lock does not lose it.
// A draft stays a draft until CommitNote; nothing here makes a note.

// draftScope checks that the case is unlocked and, when an evidence item is
// named, that it belongs to that case.
func (a *App) draftScope(caseID, evidenceItemID string) error {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return err
	}
	if evidenceItemID == "" {
		return nil
	}
	owner, err := a.db.CaseIDOf(a.ctx, database.RecordEvidenceItem, evidenceItemID)
	if err != nil {
		return err
	}
	if owner != caseID {
		return models.ErrNotFound
	}
	return nil
}

// SaveNoteDraft stores the unsaved text of one note editor. evidenceItemID
// is empty for Master Notes. Empty content removes the draft.
func (a *App) SaveNoteDraft(caseID, evidenceItemID, content string) error {
	if err := a.draftScope(caseID, evidenceItemID); err != nil {
		return err
	}
	return busy1(a.noteService.SaveDraft(a.ctx, caseID, evidenceItemID, content))
}

// GetNoteDraft returns the unsaved text of one note editor, if any.
func (a *App) GetNoteDraft(caseID, evidenceItemID string) (services.NoteDraft, error) {
	if err := a.draftScope(caseID, evidenceItemID); err != nil {
		return services.NoteDraft{}, err
	}
	return a.noteService.GetDraft(a.ctx, caseID, evidenceItemID)
}

// DiscardNoteDraft removes the unsaved text of one note editor.
func (a *App) DiscardNoteDraft(caseID, evidenceItemID string) error {
	if err := a.draftScope(caseID, evidenceItemID); err != nil {
		return err
	}
	return busy1(a.noteService.DiscardDraft(a.ctx, caseID, evidenceItemID))
}

// Amendment drafts: the reason and text typed in the Amend dialog, kept the
// same way and for the same reason. blockID is the note being amended.

// SaveAmendDraft stores an unfinished amendment. Both fields empty removes it.
func (a *App) SaveAmendDraft(caseID, blockID, reason, content string) error {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return err
	}
	return busy1(a.noteService.SaveAmendDraft(a.ctx, caseID, blockID, reason, content))
}

// GetAmendDraft returns the unfinished amendment of a note, if any.
func (a *App) GetAmendDraft(caseID, blockID string) (services.AmendDraft, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return services.AmendDraft{}, err
	}
	return a.noteService.GetAmendDraft(a.ctx, caseID, blockID)
}

// DiscardAmendDraft removes the unfinished amendment of a note.
func (a *App) DiscardAmendDraft(caseID, blockID string) error {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return err
	}
	return busy1(a.noteService.DiscardAmendDraft(a.ctx, caseID, blockID))
}

// Closing the window or File > Quit. The page may hold note text typed in
// the last few seconds that is not yet saved as a draft, so the first close
// request is held back while the page saves it.

// closeFlushTimeout is how long a close waits for the page. A page that
// does not answer must not keep the app open.
const closeFlushTimeout = 3 * time.Second

type closeState struct {
	mu      sync.Mutex
	allowed bool        // the next close request goes through
	timer   *time.Timer // quits if the page never answers
}

// beforeClose is the window's OnBeforeClose. It returns true to hold the
// close back.
func (a *App) beforeClose() bool {
	a.closing.mu.Lock()
	defer a.closing.mu.Unlock()
	if a.closing.allowed || a.emit == nil || a.requireLogin() != nil {
		return false
	}
	if a.closing.timer == nil {
		a.closing.timer = time.AfterFunc(closeFlushTimeout, a.finishClose)
		a.emit("app:before-close")
	}
	return true
}

// finishClose lets the close through and asks for it again.
func (a *App) finishClose() {
	a.closing.mu.Lock()
	a.closing.allowed = true
	if a.closing.timer != nil {
		a.closing.timer.Stop()
		a.closing.timer = nil
	}
	quit := a.quit
	a.closing.mu.Unlock()
	if quit != nil {
		quit()
	}
}

// CloseAfterFlush is called by the page once drafts are saved, or once the
// user has chosen to quit although a draft could not be saved.
func (a *App) CloseAfterFlush() {
	a.finishClose()
}

// CancelClose is called by the page when a draft could not be saved, before
// it asks the user whether to quit anyway. It stops the timeout.
func (a *App) CancelClose() {
	a.closing.mu.Lock()
	if a.closing.timer != nil {
		a.closing.timer.Stop()
		a.closing.timer = nil
	}
	a.closing.mu.Unlock()
}
