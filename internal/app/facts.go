package app

import (
	"dfnotes-go/internal/database"
	"dfnotes-go/internal/models"
)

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
