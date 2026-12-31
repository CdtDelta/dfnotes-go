package app

import (
	"dfnotes-go/internal/database"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/timeline"
)

// GetTimelineEntries returns all timeline entries for a case, in the order set by timeline.Sort.
func (a *App) GetTimelineEntries(caseID string) ([]models.TimelineEntry, error) {
	if err := a.requireCaseUnlocked(caseID); err != nil {
		return nil, err
	}
	return a.timelineService.GetTimelineEntries(a.ctx, caseID)
}

// NormalizeTimelineTimestamp returns the canonical form of a timestamp for the
// form preview, using the current setting. It touches no data, so it does not
// require authentication.
func (a *App) NormalizeTimelineTimestamp(input string) (string, error) {
	canonical, _, err := timeline.Normalize(input, a.cfg.TimelineAllowOffsets)
	return canonical, err
}

// CreateTimelineEntry adds a new timeline entry to a case.
func (a *App) CreateTimelineEntry(req models.CreateTimelineEntryRequest) (*models.TimelineEntry, error) {
	if err := a.requireCaseUnlocked(req.CaseID); err != nil {
		return nil, err
	}
	return busy2(a.timelineService.CreateTimelineEntry(a.ctx, req))
}

// UpdateTimelineEntry updates timestamp, timezone, description, and notes on an existing entry.
func (a *App) UpdateTimelineEntry(req models.UpdateTimelineEntryRequest) (*models.TimelineEntry, error) {
	if err := a.requireRecordUnlocked(database.RecordTimelineEntry, req.EntryID); err != nil {
		return nil, err
	}
	return busy2(a.timelineService.UpdateTimelineEntry(a.ctx, req))
}

// DeleteTimelineEntry hard-deletes a timeline entry. Timeline entries are analyst
// working notes and are not part of the hash chain.
func (a *App) DeleteTimelineEntry(entryID string) error {
	if err := a.requireRecordUnlocked(database.RecordTimelineEntry, entryID); err != nil {
		return err
	}
	return busy1(a.timelineService.DeleteTimelineEntry(a.ctx, entryID))
}
