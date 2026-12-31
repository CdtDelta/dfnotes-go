package app

import (
	"context"
	"errors"
	"log"
	"time"

	"dfnotes-go/internal/database"
)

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
