package export

import (
	"encoding/json"
	"time"

	"dfnotes-go/internal/models"
)

type auditEntryExport struct {
	LogID      string          `json:"log_id"`
	CreatedAt  string          `json:"created_at"`
	Action     string          `json:"action"`
	EntityType string          `json:"entity_type"`
	EntityID   string          `json:"entity_id"`
	UserID     string          `json:"user_id"`
	Details    json.RawMessage `json:"details"`
}

const auditLogFormatVersion = 1

type auditLogExport struct {
	FormatVersion int                `json:"format_version"`
	ExportedAt    string             `json:"exported_at"`
	Count         int                `json:"count"`
	Entries       []auditEntryExport `json:"entries"`
}

// buildAuditLogExport shapes the case's audit entries for audit_log.json.
// Entries are written in the order given (the caller supplies oldest first).
// The audit log is not signed or chained, and the file says nothing to
// suggest otherwise; only note blocks carry signatures.
func buildAuditLogExport(entries []models.AuditLog, now time.Time) auditLogExport {
	out := auditLogExport{
		FormatVersion: auditLogFormatVersion,
		ExportedAt:    now.UTC().Format(time.RFC3339),
		Count:         len(entries),
		Entries:       make([]auditEntryExport, 0, len(entries)),
	}
	for _, e := range entries {
		details := e.Details
		if len(details) == 0 || !json.Valid(details) {
			// Stored details are JSON written by the app; anything else is
			// kept as a JSON string so the file always parses.
			if len(details) == 0 {
				details = json.RawMessage("null")
			} else {
				quoted, _ := json.Marshal(string(details))
				details = quoted
			}
		}
		out.Entries = append(out.Entries, auditEntryExport{
			LogID:      e.LogID,
			CreatedAt:  e.CreatedAt.UTC().Format(time.RFC3339),
			Action:     string(e.Action),
			EntityType: e.EntityType,
			EntityID:   e.EntityID,
			UserID:     e.UserID,
			Details:    details,
		})
	}
	return out
}
