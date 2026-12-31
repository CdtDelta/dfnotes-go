package app

import (
	"dfnotes-go/internal/database"
	"dfnotes-go/internal/services"
)

// ListTags returns all available tags.
func (a *App) ListTags() ([]services.TagResponse, error) {
	return a.tagService.ListTags(a.ctx)
}

// CreateTag creates a new custom tag.
func (a *App) CreateTag(req services.CreateTagRequest) (*services.TagResponse, error) {
	return a.tagService.CreateTag(a.ctx, req)
}

// DeleteTag deletes a tag.
func (a *App) DeleteTag(tagID string) error {
	return a.tagService.DeleteTag(a.ctx, tagID)
}

// TagBlock attaches a tag to a note block.
func (a *App) TagBlock(req services.TagBlockRequest) error {
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, req.BlockID); err != nil {
		return err
	}
	return a.tagService.TagBlock(a.ctx, req)
}

// UntagBlock detaches a tag from a note block.
func (a *App) UntagBlock(req services.TagBlockRequest) error {
	if err := a.requireRecordUnlocked(database.RecordNoteBlock, req.BlockID); err != nil {
		return err
	}
	return a.tagService.UntagBlock(a.ctx, req)
}

// TagEvidence attaches a tag to an evidence item.
func (a *App) TagEvidence(req services.TagEvidenceRequest) error {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, req.EvidenceItemID); err != nil {
		return err
	}
	return a.tagService.TagEvidence(a.ctx, req)
}

// UntagEvidence detaches a tag from an evidence item.
func (a *App) UntagEvidence(req services.TagEvidenceRequest) error {
	if err := a.requireRecordUnlocked(database.RecordEvidenceItem, req.EvidenceItemID); err != nil {
		return err
	}
	return a.tagService.UntagEvidence(a.ctx, req)
}
