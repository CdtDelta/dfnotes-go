package app

import (
	"dfnotes-go/internal/database"
	"dfnotes-go/internal/services"
)

// AddEvidence adds a new evidence item to a case.
func (a *App) AddEvidence(req services.AddEvidenceRequest) (*services.EvidenceResponse, error) {
	if err := a.requireCaseUnlocked(req.CaseID); err != nil {
		return nil, err
	}
	return busy2(a.evidenceService.AddEvidence(a.ctx, req))
}

// ListEvidence returns all evidence items for a case.
func (a *App) ListEvidence(caseID string) ([]services.EvidenceResponse, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return a.evidenceService.ListEvidence(a.ctx, caseID)
}

// GetEvidence returns a single evidence item by ID.
func (a *App) GetEvidence(evidenceItemID string) (*services.EvidenceResponse, error) {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, evidenceItemID); err != nil {
		return nil, err
	}
	return a.evidenceService.GetEvidence(a.ctx, evidenceItemID)
}

// UpdateEvidenceStatus updates the status of an evidence item.
func (a *App) UpdateEvidenceStatus(req services.UpdateEvidenceStatusRequest) (*services.EvidenceResponse, error) {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, req.EvidenceItemID); err != nil {
		return nil, err
	}
	return busy2(a.evidenceService.UpdateEvidenceStatus(a.ctx, req))
}

// AddCustodyEntry adds a custody chain entry to an evidence item.
func (a *App) AddCustodyEntry(req services.AddCustodyEntryRequest) (*services.EvidenceResponse, error) {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, req.EvidenceItemID); err != nil {
		return nil, err
	}
	return busy2(a.evidenceService.AddCustodyEntry(a.ctx, req))
}

// UpdateEvidenceCurrentLocation updates the current location of an evidence item and
// writes a custody log entry describing the change.
func (a *App) UpdateEvidenceCurrentLocation(itemID string, oldLocation string, newLocation string) error {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, itemID); err != nil {
		return err
	}
	return busy1(a.evidenceService.UpdateCurrentLocation(a.ctx, itemID, oldLocation, newLocation))
}

// UpdateEvidenceArchiveLocation updates the archive location of an evidence item.
// No custody log entry is written; archive location is a disposition record, not a movement event.
func (a *App) UpdateEvidenceArchiveLocation(itemID string, newLocation string) error {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, itemID); err != nil {
		return err
	}
	return busy1(a.evidenceService.UpdateArchiveLocation(a.ctx, itemID, newLocation))
}
