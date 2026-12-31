package app

import (
	"dfnotes-go/internal/services"
)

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
