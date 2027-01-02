package app

import (
	"fmt"
	"os"

	"dfnotes-go/internal/services"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// CheckFirstLaunch returns true if the DB is not yet initialized (no path set),
// or (false, error) if the configured DB file is missing, or false for normal auth flow.
//
// It waits for startup to finish. Startup opens the database beside the page
// and can take a long time when the database needs an upgrade; answering
// before that would report "no database" and offer the setup wizard to a
// user who has one.
func (a *App) CheckFirstLaunch() (bool, error) {
	a.start.wait()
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
	if a.db == nil || a.identityService == nil {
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
	a.start.wait()
	if a.db == nil || a.identityService == nil {
		return nil, errNotReady
	}
	return a.identityService.GetLoginScreenInfo(a.ctx)
}

// SetupIdentity creates the initial user identity and starts the backup scheduler.
func (a *App) SetupIdentity(req services.SetupRequest) (*services.SetupResponse, error) {
	a.start.wait()
	if a.db == nil || a.identityService == nil {
		return nil, errNotReady
	}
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
	a.start.wait()
	if a.db == nil || a.identityService == nil {
		return nil, errNotReady
	}
	resp, err := a.identityService.LoginFirstUser(a.ctx, req)
	if err != nil {
		return nil, err
	}
	// The idle time counts from the login, not from input before it.
	a.touchActivity()
	a.startBackupScheduler()
	return resp, nil
}
