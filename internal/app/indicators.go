package app

import (
	"dfnotes-go/internal/database"
	"dfnotes-go/internal/ioc"
	"dfnotes-go/internal/models"
)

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
