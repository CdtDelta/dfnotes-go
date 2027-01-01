package export

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"dfnotes-go/internal/models"
	"dfnotes-go/internal/services"
)

const (
	testAttID  = "0a1b2c3d-1111-2222-3333-444455556666"
	testAttID2 = "0a1b2c3d-aaaa-bbbb-cccc-ddddeeeeffff"
)

func TestFindAttachmentRefs(t *testing.T) {
	blocks := []BlockContent{
		{BlockID: "b1", Content: "see ![shot](attachment:" + testAttID + ") and again ![x](attachment:" + testAttID + ")"},
		{BlockID: "b2", Content: "no images here, attachment:not-a-uuid"},
		{BlockID: "b3", Content: "![a](attachment:" + testAttID2 + ")\n![b](attachment:" + testAttID + ")"},
	}
	refs := FindAttachmentRefs(blocks)
	if len(refs) != 2 {
		t.Fatalf("want 2 attachments, got %d: %+v", len(refs), refs)
	}
	if refs[0].ID != testAttID || strings.Join(refs[0].ReferencedBy, ",") != "b1,b3" {
		t.Fatalf("first ref wrong: %+v", refs[0])
	}
	if refs[1].ID != testAttID2 || strings.Join(refs[1].ReferencedBy, ",") != "b3" {
		t.Fatalf("second ref wrong: %+v", refs[1])
	}
}

func TestAttachmentFileName(t *testing.T) {
	cases := []struct{ id, contentType, want string }{
		{testAttID, "image/png", testAttID + ".png"},
		{testAttID, "image/jpeg", testAttID + ".jpg"},
		{testAttID, "text/html", testAttID + ".bin"},
		{testAttID, "image/png/../../x", testAttID + ".bin"},
		{"../../etc/passwd", "image/png", ""},
		{testAttID + "/..", "image/png", ""},
		{strings.ToUpper(testAttID), "image/png", ""},
		{"", "image/png", ""},
	}
	for _, c := range cases {
		if got := attachmentFileName(c.id, c.contentType); got != c.want {
			t.Errorf("attachmentFileName(%q, %q) = %q, want %q", c.id, c.contentType, got, c.want)
		}
	}
}

func TestCleanStaleTempDirs(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	old := filepath.Join(root, "dfnotes-export-old")
	fresh := filepath.Join(root, "dfnotes-export-fresh")
	other := filepath.Join(root, "something-else")
	for _, d := range []string{old, fresh, other} {
		if err := os.MkdirAll(filepath.Join(d, "master_notes"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	past := now.Add(-2 * staleAfter)
	for _, d := range []string{old, other} {
		if err := os.Chtimes(d, past, past); err != nil {
			t.Fatal(err)
		}
	}
	// A plain file under the pattern name is not ours to remove.
	file := filepath.Join(root, "dfnotes-export-file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(file, past, past)

	cleanStaleTempDirs(root, now)

	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("old export folder should be removed (err=%v)", err)
	}
	for _, keep := range []string{fresh, other, file} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s should be left alone: %v", filepath.Base(keep), err)
		}
	}
}

func TestBuildAuditLogExport(t *testing.T) {
	caseID := "case-1"
	at := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	out := buildAuditLogExport([]models.AuditLog{
		{LogID: "l1", CaseID: &caseID, UserID: "u1", Action: models.AuditActionCreate, EntityType: "case", EntityID: caseID, Details: json.RawMessage(`{"action":"create_case"}`), CreatedAt: at},
		{LogID: "l2", CaseID: &caseID, UserID: "u1", Action: models.AuditActionUnlock, EntityType: "case", EntityID: caseID, CreatedAt: at.Add(time.Minute)},
		{LogID: "l3", CaseID: &caseID, UserID: "u1", Action: models.AuditActionUpdate, EntityType: "case", EntityID: caseID, Details: json.RawMessage(`not json`), CreatedAt: at.Add(2 * time.Minute)},
	}, at)

	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("audit export must always marshal: %v", err)
	}
	var back auditLogExport
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("audit export must round-trip: %v", err)
	}
	if back.Count != 3 || back.FormatVersion != auditLogFormatVersion {
		t.Fatalf("unexpected envelope: %+v", back)
	}
	if back.Entries[0].LogID != "l1" || back.Entries[2].LogID != "l3" {
		t.Fatalf("entries must keep the order given")
	}
	if string(back.Entries[1].Details) != "null" {
		t.Fatalf("empty details should be null, got %s", back.Entries[1].Details)
	}
	if string(back.Entries[2].Details) != `"not json"` {
		t.Fatalf("invalid details should be kept as a string, got %s", back.Entries[2].Details)
	}
	if back.Entries[0].CreatedAt != "2026-12-31T10:00:00Z" {
		t.Fatalf("created_at should be RFC3339 UTC, got %s", back.Entries[0].CreatedAt)
	}
}

// sevenZip returns the program the export would use, or skips the test.
func sevenZip(t *testing.T) string {
	t.Helper()
	p, err := find7z()
	if err != nil {
		t.Skip("7z not installed")
	}
	return p
}

func require7z(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("7z"); err != nil {
		t.Skip("7z not installed")
	}
}

// extract unpacks an archive with the password on the command line. That is
// fine here: this is the test checking the archive, not the app creating it.
func extract(t *testing.T, archive, password, dest string) error {
	t.Helper()
	cmd := exec.Command("7z", "x", "-y", "-p"+password, "-o"+dest, archive)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Logf("7z x output: %s", out)
	}
	return err
}

func listTree(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(root, path)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	return files
}

func exportFixture(t *testing.T, archivePath, password string) error {
	t.Helper()
	// A case number with a slash and a parent reference: neither may reach
	// the file system as a path.
	caseData := &services.CaseResponse{
		CaseID: "case-1", CaseNumber: "IR-2026/014/../x", Title: "Fixture",
		CreatedAt: "2026-12-31T09:00:00Z", UpdatedAt: "2026-12-31T09:00:00Z",
	}
	noteText := "Screenshot of the login prompt:\n\n![prompt](attachment:" + testAttID + ")\n\nMissing one: ![gone](attachment:" + testAttID2 + ")"
	master := []services.NoteBlockResponse{{
		BlockID: "block-1", CaseID: "case-1", Content: noteText,
		ContentHash: hex.EncodeToString(sha256Sum([]byte(noteText))), PrevHash: "genesis",
		AuthorID: "user-1", CreatedAt: "2026-12-31T09:05:00Z",
	}}
	caseID := "case-1"
	req := ExportRequest{
		CaseID:          "case-1",
		ArchivePassword: password,
		ArchivePath:     archivePath,
		ExaminerName:    "Examiner",
		ExaminerPubKey:  make([]byte, 32),
		Decrypt:         func(ct []byte) ([]byte, error) { return ct, nil },
		Attachments: []Attachment{{
			ID: testAttID, Filename: "../../login prompt.png", ContentType: "image/png",
			Data: []byte("\x89PNG fixture bytes"), ReferencedBy: []string{"block-1"},
		}},
		MissingAttachments: []MissingAttachment{{ID: testAttID2, ReferencedBy: []string{"block-1"}, Reason: "not found"}},
		AuditLog: []models.AuditLog{{
			LogID: "log-1", CaseID: &caseID, UserID: "user-1", Action: models.AuditActionCreate,
			EntityType: "case", EntityID: "case-1", Details: json.RawMessage(`{"action":"create_case"}`),
			CreatedAt: time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC),
		}},
	}
	_, err := ExportCase(context.Background(), req, caseData, nil, master, nil, nil, nil, nil, nil, nil,
		func(string, int) {})
	return err
}

func sha256Sum(b []byte) []byte {
	s := sha256.Sum256(b)
	return s[:]
}

func TestExportCaseArchiveContents(t *testing.T) {
	require7z(t)
	dir := t.TempDir()
	archive := filepath.Join(dir, "case.7z")
	// Spaces, quotes, a leading dash and non-ASCII: everything a command line
	// would mangle and standard input must carry intact.
	password := `-pässw0rd "with" spaces & $HOME`

	if err := exportFixture(t, archive, password); err != nil {
		t.Fatalf("ExportCase: %v", err)
	}

	if err := extract(t, archive, "wrong password", filepath.Join(dir, "wrong")); err == nil {
		t.Fatal("archive opened with the wrong password")
	}
	out := filepath.Join(dir, "out")
	if err := extract(t, archive, password, out); err != nil {
		t.Fatalf("archive did not open with the export password: %v", err)
	}

	files := listTree(t, out)
	for _, f := range files {
		if strings.HasSuffix(f, ".db") || strings.Contains(f, ".db-") {
			t.Errorf("archive must not contain a database file, found %s", f)
		}
	}
	want := []string{
		"README.txt", "HOW_TO_VERIFY.txt", "case_metadata.json", "chain_verification.json", "ioc_summary.json",
		"timeline.json", "tasks.json", "case_facts.json", "audit_log.json",
		"attachments/index.json", "attachments/" + testAttID + ".png",
		"master_notes/block_001_20261231T090500Z.md",
	}
	have := make(map[string]bool, len(files))
	for _, f := range files {
		have[f] = true
	}
	for _, w := range want {
		if !have[w] {
			t.Errorf("archive is missing %s (has %v)", w, files)
		}
	}
	if len(files) != len(want) {
		t.Errorf("archive has %d files, want %d: %v", len(files), len(want), files)
	}

	// The image is byte for byte what was attached and the index describes it.
	img, err := os.ReadFile(filepath.Join(out, "attachments", testAttID+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if string(img) != "\x89PNG fixture bytes" {
		t.Errorf("attachment bytes changed: %q", img)
	}
	var idx attachmentIndex
	raw, _ := os.ReadFile(filepath.Join(out, "attachments", "index.json"))
	if err := json.Unmarshal(raw, &idx); err != nil {
		t.Fatalf("parse index.json: %v", err)
	}
	if idx.Count != 1 || len(idx.Attachments) != 1 || len(idx.Missing) != 1 {
		t.Fatalf("unexpected index: %+v", idx)
	}
	rec := idx.Attachments[0]
	if rec.File != testAttID+".png" || rec.OriginalFilename != "../../login prompt.png" ||
		rec.SHA256 != hex.EncodeToString(sha256Sum(img)) || rec.SizeBytes != len(img) ||
		strings.Join(rec.ReferencedBy, ",") != "block-1" {
		t.Errorf("index record wrong: %+v", rec)
	}
	if idx.Missing[0].AttachmentID != testAttID2 {
		t.Errorf("missing attachment not recorded: %+v", idx.Missing)
	}

	// The note file still carries the original reference, unmodified, so its
	// content hash keeps matching.
	note, _ := os.ReadFile(filepath.Join(out, "master_notes", "block_001_20261231T090500Z.md"))
	if !strings.Contains(string(note), "![prompt](attachment:"+testAttID+")") {
		t.Errorf("note text was rewritten:\n%s", note)
	}

	readme, _ := os.ReadFile(filepath.Join(out, "README.txt"))
	if strings.Contains(string(readme), ".db ") {
		t.Errorf("README.txt still lists a database file")
	}
}

// 7z "a" appends to an existing archive. Exporting over a file the user chose
// to replace must not keep anything from the old one.
func TestExportCaseReplacesExistingArchive(t *testing.T) {
	require7z(t)
	dir := t.TempDir()
	archive := filepath.Join(dir, "case.7z")

	stale := filepath.Join(dir, "stale")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "old_case_secret.txt"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := run7z(sevenZip(t), stale, "pw-one", "-t7z", archive, "."); err != nil {
		t.Fatalf("create stale archive: %v %s", err, out)
	}

	if err := exportFixture(t, archive, "pw-two"); err != nil {
		t.Fatalf("ExportCase over existing archive: %v", err)
	}
	out := filepath.Join(dir, "out")
	if err := extract(t, archive, "pw-two", out); err != nil {
		t.Fatalf("extract: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "old_case_secret.txt")); !os.IsNotExist(err) {
		t.Fatal("old archive contents survived the export")
	}
}

func TestRun7zRejectsLineBreakInPassword(t *testing.T) {
	if _, err := run7z("7z", t.TempDir(), "two\nlines", "-t7z", "x.7z", "."); err == nil {
		t.Fatal("a password with a line break must be rejected")
	}
}

// An export that fails must leave an archive already at the destination
// untouched, and must not leave its own half-written file behind.
func TestCreate7zFailureKeepsExistingArchive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as a stand-in for 7z")
	}
	dir := t.TempDir()
	archive := filepath.Join(dir, "case.7z")
	if err := os.WriteFile(archive, []byte("previous export"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o700); err != nil {
		t.Fatal(err)
	}

	check := func(t *testing.T) {
		t.Helper()
		if err := create7z(archive, src, "pw"); err == nil {
			t.Fatal("create7z succeeded, expected a failure")
		}
		got, err := os.ReadFile(archive)
		if err != nil || string(got) != "previous export" {
			t.Fatalf("existing archive was not preserved: %q, err=%v", got, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() != "case.7z" && e.Name() != "src" {
				t.Errorf("leftover file after failed export: %s", e.Name())
			}
		}
	}

	t.Run("7z not installed", func(t *testing.T) {
		locate7z = func() (string, error) { return find7zOn("linux", func(string) bool { return false }, exec.LookPath) }
		t.Cleanup(func() { locate7z = find7z })
		t.Setenv("PATH", t.TempDir())
		check(t)
	})

	t.Run("7z fails part way", func(t *testing.T) {
		// A stand-in 7z that writes part of the archive, then fails. The
		// archive path is the second to last argument.
		bin := t.TempDir()
		script := "#!/bin/sh\nfor a; do prev=$last; last=$a; done\necho partial > \"$prev\"\nexit 2\n"
		if err := os.WriteFile(filepath.Join(bin, "7z"), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		locate7z = func() (string, error) { return filepath.Join(bin, "7z"), nil }
		t.Cleanup(func() { locate7z = find7z })
		check(t)
	})
}
