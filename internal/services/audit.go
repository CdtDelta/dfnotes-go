package services

import (
	"context"
	"log"

	"dfnotes-go/internal/models"
)

// recordAudit writes an audit entry for a change that has already been saved.
// The change cannot be undone here, so a failure is logged rather than
// returned; before this helper the error was dropped without a trace. The
// audit entry is still a separate write from the change it records.
func recordAudit(ctx context.Context, repo models.AuditLogRepository, entry *models.AuditLog) {
	if err := repo.Create(ctx, entry); err != nil {
		log.Printf("AUDIT WRITE FAILED: action=%s entity=%s/%s: %v", entry.Action, entry.EntityType, entry.EntityID, err)
	}
}
