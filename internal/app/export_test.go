package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"dfnotes-go/internal/backup"
	"dfnotes-go/internal/config"
	"dfnotes-go/internal/database"
	"dfnotes-go/internal/export"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/services"
)

// newTestApp opens a real database and services the way startup does, logs
// in, and returns the app with one unlocked passwordless case.
func newTestApp(t *testing.T) (*App, string) {
	t.Helper()
	a := NewApp()
	a.ctx = context.Background()
	cfg := config.DefaultConfig()
	a.cfg = &cfg
	if err := a.openDatabase(filepath.Join(t.TempDir(), "dfnotes.db")); err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { a.shutdown(context.Background()) })

	if _, err := a.identityService.Setup(a.ctx, services.SetupRequest{Name: "Examiner", Password: "login-password"}); err != nil {
		t.Fatalf("setup identity: %v", err)
	}
	c, err := a.CreateCase(services.CreateCaseRequest{CaseNumber: "IR-2026/014", Title: "Fixture", NoCasePassword: true})
	if err != nil {
		t.Fatalf("create case: %v", err)
	}
	if err := a.noteService.UnlockCase(a.ctx, services.UnlockCaseRequest{CaseID: c.CaseID}); err != nil {
		t.Fatalf("unlock case: %v", err)
	}
	return a, c.CaseID
}

func TestSafeFileName(t *testing.T) {
	cases := map[string]string{
		"dfnotes-go_export_IR-2026/014_20261231T100000Z.7z": "dfnotes-go_export_IR-2026_014_20261231T100000Z.7z",
		"../../etc/passwd":         "_.._etc_passwd",
		`C:\cases\a b.pdf`:         "C_cases_a_b.pdf",
		"..":                       "export",
		"":                         "export",
		"2026-001_case_export.pdf": "2026-001_case_export.pdf",
	}
	for in, want := range cases {
		got := safeFileName(in)
		if got != want {
			t.Errorf("safeFileName(%q) = %q, want %q", in, got, want)
		}
		if strings.ContainsAny(got, `/\`) || strings.HasPrefix(got, ".") {
			t.Errorf("safeFileName(%q) = %q still looks like a path", in, got)
		}
	}
}

// End to end through the real services: a committed note that references an
// attached image must come out of collectAttachments decrypted, and a
// reference to an image that does not exist must be reported, not dropped.
func TestCollectAttachments(t *testing.T) {
	a, caseID := newTestApp(t)

	image := []byte("\x89PNG\r\n\x1a\n fixture image bytes")
	att, err := a.SaveAttachment(services.SaveAttachmentRequest{
		CaseID: caseID, Filename: "screenshot.png", ContentType: "image/png",
		Data: base64.StdEncoding.EncodeToString(image),
	})
	if err != nil {
		t.Fatalf("save attachment: %v", err)
	}
	// A note can only be committed with images the case holds, so the lost
	// image is attached, committed, and then removed behind the app's back.
	lost, err := a.SaveAttachment(services.SaveAttachmentRequest{
		CaseID: caseID, Filename: "lost.png", ContentType: "image/png",
		Data: base64.StdEncoding.EncodeToString([]byte("\x89PNG lost image")),
	})
	if err != nil {
		t.Fatalf("save second attachment: %v", err)
	}
	ghost := lost.AttachmentID
	note, err := a.noteService.CommitNote(a.ctx, services.CommitNoteRequest{
		CaseID:  caseID,
		Content: "Login prompt: ![shot](attachment:" + att.AttachmentID + ")\n\nLost: ![gone](attachment:" + ghost + ")",
	})
	if err != nil {
		t.Fatalf("commit note: %v", err)
	}
	if _, err := a.db.Exec(`DELETE FROM attachments WHERE attachment_id = ?`, ghost); err != nil {
		t.Fatalf("remove attachment: %v", err)
	}

	master, err := a.noteService.ListNotes(a.ctx, caseID)
	if err != nil {
		t.Fatalf("list notes: %v", err)
	}
	found, missing := collectAttachments(a.ctx, a.noteService, caseID, master, nil, nil)

	if len(found) != 1 || found[0].ID != att.AttachmentID {
		t.Fatalf("want the one attached image, got %+v", found)
	}
	if string(found[0].Data) != string(image) {
		t.Fatalf("attachment bytes do not match what was attached")
	}
	if found[0].Filename != "screenshot.png" || found[0].ContentType != "image/png" {
		t.Fatalf("attachment metadata wrong: %+v", found[0])
	}
	if len(found[0].ReferencedBy) != 1 || found[0].ReferencedBy[0] != note.BlockID {
		t.Fatalf("referenced_by should be the committing block, got %v", found[0].ReferencedBy)
	}
	if len(missing) != 1 || missing[0].ID != ghost || missing[0].Reason == "" {
		t.Fatalf("the unresolvable reference should be reported as missing, got %+v", missing)
	}
}

func TestRecordExportWritesAuditEntry(t *testing.T) {
	a, caseID := newTestApp(t)
	userID := a.session.User().UserID

	recordExport(a.ctx, a.auditRepo, caseID, userID, map[string]string{"format": "7z", "file": "case.7z"})

	entries, err := a.auditRepo.ListByCase(a.ctx, caseID)
	if err != nil {
		t.Fatalf("list audit entries: %v", err)
	}
	var exports []models.AuditLog
	for _, e := range entries {
		if e.Action == models.AuditActionExport {
			exports = append(exports, e)
		}
	}
	if len(exports) != 1 {
		t.Fatalf("want one EXPORT audit entry, got %d", len(exports))
	}
	var details map[string]string
	if err := json.Unmarshal(exports[0].Details, &details); err != nil {
		t.Fatalf("parse details: %v", err)
	}
	if details["format"] != "7z" || details["file"] != "case.7z" || exports[0].EntityID != caseID || exports[0].UserID != userID {
		t.Fatalf("unexpected audit entry: %+v details=%v", exports[0], details)
	}
}

// The whole export path against a real database: the archive must hold the
// note, its image and the audit log, and must not hold the database or any
// trace of a second case that lives in the same database.
func TestExportArchiveHoldsOnlyThisCase(t *testing.T) {
	if _, err := exec.LookPath("7z"); err != nil {
		t.Skip("7z not installed")
	}
	a, caseID := newTestApp(t)

	other, err := a.CreateCase(services.CreateCaseRequest{CaseNumber: "OTHER-SECRET-CASE", Title: "Unrelated privileged matter", NoCasePassword: true})
	if err != nil {
		t.Fatalf("create second case: %v", err)
	}
	// Through the service: the second case stays locked, and the binding now
	// refuses to add to a locked case.
	if _, err := a.evidenceService.AddEvidence(a.ctx, services.AddEvidenceRequest{CaseID: other.CaseID, Name: "other-case-laptop"}); err != nil {
		t.Fatalf("add evidence to second case: %v", err)
	}

	image := []byte("fixture image bytes")
	att, err := a.SaveAttachment(services.SaveAttachmentRequest{
		CaseID: caseID, Filename: "shot.png", ContentType: "image/png",
		Data: base64.StdEncoding.EncodeToString(image),
	})
	if err != nil {
		t.Fatalf("save attachment: %v", err)
	}
	if _, err := a.noteService.CommitNote(a.ctx, services.CommitNoteRequest{
		CaseID: caseID, Content: "Imaging started. ![shot](attachment:" + att.AttachmentID + ")",
	}); err != nil {
		t.Fatalf("commit note: %v", err)
	}

	caseData, _ := a.GetCase(caseID)
	master, _ := a.noteService.ListNotes(a.ctx, caseID)
	raw, _ := a.noteBlockRepo.ListByCaseChainOrder(a.ctx, caseID)
	user, _ := a.identityService.GetFirstUser(a.ctx)
	attachments, missing := collectAttachments(a.ctx, a.noteService, caseID, master, nil, nil)
	audit, err := a.auditRepo.ListByCase(a.ctx, caseID)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}

	dir := t.TempDir()
	archive := filepath.Join(dir, "case.7z")
	const password = "archive password 1"
	_, err = export.ExportCase(a.ctx, export.ExportRequest{
		CaseID: caseID, ArchivePassword: password, ArchivePath: archive,
		ExaminerName: user.Name, ExaminerPubKey: user.PublicKey,
		Decrypt: func(ct []byte) ([]byte, error) {
			s, err := a.noteService.DecryptBlockContent(caseID, ct)
			return []byte(s), err
		},
		Attachments: attachments, MissingAttachments: missing, AuditLog: audit,
	}, caseData, nil, master, nil, raw, nil, nil, nil, nil, func(string, int) {})
	if err != nil {
		t.Fatalf("ExportCase: %v", err)
	}

	out := filepath.Join(dir, "out")
	if msg, err := exec.Command("7z", "x", "-y", "-p"+password, "-o"+out, archive).CombinedOutput(); err != nil {
		t.Fatalf("extract: %v %s", err, msg)
	}

	var sawImage, sawAudit, sawChain bool
	filepath.Walk(out, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(out, path)
		rel = filepath.ToSlash(rel)
		if strings.HasSuffix(rel, ".db") {
			t.Errorf("archive contains a database file: %s", rel)
		}
		data, _ := os.ReadFile(path)
		for _, leak := range []string{"OTHER-SECRET-CASE", "Unrelated privileged matter", "other-case-laptop", other.CaseID} {
			if strings.Contains(string(data), leak) {
				t.Errorf("%s leaks the other case (%q)", rel, leak)
			}
		}
		switch rel {
		case "attachments/" + att.AttachmentID + ".png":
			sawImage = string(data) == string(image)
		case "audit_log.json":
			sawAudit = strings.Contains(string(data), `"UNLOCK"`) && strings.Contains(string(data), `"SIGN"`)
		case "chain_verification.json":
			sawChain = strings.Contains(string(data), `"chain_intact": true`)
		}
		return nil
	})
	if !sawImage {
		t.Error("the note's image is not in the archive, or its bytes changed")
	}
	if !sawAudit {
		t.Error("audit_log.json is missing or lacks the case's UNLOCK and SIGN entries")
	}
	if !sawChain {
		t.Error("chain_verification.json should report an intact chain")
	}
}

// The scheduler's snapshot function must follow the open database and produce
// a backup that contains a note committed just before it ran.
func TestBackupThroughAppIncludesLatestCommit(t *testing.T) {
	a, caseID := newTestApp(t)
	note, err := a.noteService.CommitNote(a.ctx, services.CommitNoteRequest{CaseID: caseID, Content: "committed right before the backup"})
	if err != nil {
		t.Fatalf("commit note: %v", err)
	}

	backupPath, err := backup.PerformBackup(a.snapshotDatabase, t.TempDir())
	if err != nil {
		t.Fatalf("PerformBackup: %v", err)
	}

	restored, err := database.Open(backupPath)
	if err != nil {
		t.Fatalf("open backup: %v", err)
	}
	defer restored.Close()
	if _, err := database.NewNoteBlockRepo(restored).GetByID(context.Background(), note.BlockID); err != nil {
		t.Fatalf("the backup is missing the note committed before it ran: %v", err)
	}
}
