package app

import (
	"bytes"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"dfnotes-go/internal/export"
	"dfnotes-go/internal/exportcheck"
	"dfnotes-go/internal/services"
)

// writeExportTree gathers a case the way ExportCase does and writes the
// export's files into a folder, without the 7z step.
func writeExportTree(t *testing.T, a *App, caseID string) string {
	t.Helper()
	ctx := a.ctx
	caseData, err := a.caseService.GetCase(ctx, caseID)
	if err != nil {
		t.Fatal(err)
	}
	items, err := a.evidenceService.ListEvidence(ctx, caseID)
	if err != nil {
		t.Fatal(err)
	}
	master, err := a.noteService.ListNotes(ctx, caseID)
	if err != nil {
		t.Fatal(err)
	}
	byItem := map[string][]services.NoteBlockResponse{}
	for _, item := range items {
		blocks, err := a.noteService.ListEvidenceNotes(ctx, caseID, item.EvidenceItemID)
		if err != nil {
			t.Fatal(err)
		}
		byItem[item.EvidenceItemID] = blocks
	}
	raw, err := a.noteBlockRepo.ListByCaseChainOrder(ctx, caseID)
	if err != nil {
		t.Fatal(err)
	}
	user := a.session.User()
	attachments, missing := collectAttachments(ctx, a.noteService, caseID, master, items, byItem)
	chainReceipt, err := a.noteService.ReceiptFile(ctx, caseID, caseData.CaseNumber)
	if err != nil {
		t.Fatal(err)
	}
	req := export.ExportRequest{
		Receipt: chainReceipt, ReceiptCheck: a.noteService.ReceiptCheck(ctx, caseID, raw),
		CaseID: caseID, ExaminerName: user.Name, ExaminerPubKey: user.PublicKey,
		Attachments: attachments, MissingAttachments: missing,
		Decrypt: func(ct []byte) ([]byte, error) {
			s, err := a.noteService.DecryptBlockContent(caseID, ct)
			return []byte(s), err
		},
	}
	dir := t.TempDir()
	if err := export.WriteTree(dir, req, caseData, items, master, byItem, raw, nil, nil, nil, nil, func(string, int) {}); err != nil {
		t.Fatalf("write export tree: %v", err)
	}
	return dir
}

// What the app exports, the standalone checker must verify against the key
// file the app exports, and must fail against anything else.
func TestCheckerVerifiesTheAppsOwnExport(t *testing.T) {
	a, caseID := newTestApp(t)
	if _, err := a.Login(services.LoginRequest{Password: "login-password"}); err != nil {
		t.Fatal(err)
	}
	if err := a.noteService.UnlockCase(a.ctx, services.UnlockCaseRequest{CaseID: caseID}); err != nil {
		t.Fatal(err)
	}
	item, err := a.AddEvidence(services.AddEvidenceRequest{CaseID: caseID, Name: "Laptop / drive #1"})
	if err != nil {
		t.Fatal(err)
	}
	att, err := a.SaveAttachment(services.SaveAttachmentRequest{
		CaseID: caseID, Filename: "shot.png", ContentType: "image/png",
		Data: base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n image")),
	})
	if err != nil {
		t.Fatal(err)
	}
	notes := []services.CommitNoteRequest{
		{CaseID: caseID, Content: "Case opened.\n\n![shot](attachment:" + att.AttachmentID + ")"},
		{CaseID: caseID, EvidenceItemID: item.EvidenceItemID, Content: "Imaged the drive.\r\nSecond line with CRLF.\n\n-->\n\nLooks like a header end."},
		{CaseID: caseID, Content: "Trailing line breaks.\n\n"},
		{CaseID: caseID, EvidenceItemID: item.EvidenceItemID, Content: "Unicode: caf\u00e9 \u65e5\u672c\u8a9e"},
	}
	for _, n := range notes {
		if _, err := a.noteService.CommitNote(a.ctx, n); err != nil {
			t.Fatalf("commit: %v", err)
		}
	}

	dir := writeExportTree(t, a, caseID)
	keyPath := filepath.Join(t.TempDir(), "key.json")
	if err := a.writePublicKeyFile(keyPath); err != nil {
		t.Fatal(err)
	}

	rep, err := exportcheck.Check(exportcheck.Options{ExportDir: dir, KeyFiles: []string{keyPath}})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Verdict != exportcheck.Verified || rep.NotesTotal != len(notes) || rep.Images.Matching != 1 {
		t.Fatalf("the app's own export did not verify:\n%s", rep.Text())
	}

	// A second installation's key file must not verify it.
	b, _ := newTestApp(t)
	if _, err := b.Login(services.LoginRequest{Password: "login-password"}); err != nil {
		t.Fatal(err)
	}
	otherKey := filepath.Join(t.TempDir(), "other.json")
	if err := b.writePublicKeyFile(otherKey); err != nil {
		t.Fatal(err)
	}
	rep, err = exportcheck.Check(exportcheck.Options{ExportDir: dir, KeyFiles: []string{otherKey}})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Verdict != exportcheck.Failed {
		t.Fatalf("verified against another installation's key:\n%s", rep.Text())
	}

	// The guide in the export names this key, and its script agrees with
	// the checker.
	howTo, err := os.ReadFile(filepath.Join(dir, "HOW_TO_VERIFY.txt"))
	if err != nil {
		t.Fatal(err)
	}
	info, _ := a.GetPublicKeyInfo()
	for _, want := range []string{info.Display, info.DefaultFileName, export.ReleasesURL, "Notes in this export: 4", "IR-2026/014"} {
		if !strings.Contains(string(howTo), want) {
			t.Errorf("HOW_TO_VERIFY.txt lacks %q", want)
		}
	}
	_, script, found := strings.Cut(string(howTo), strings.Repeat("-", 72)+"\n")
	if !found || !strings.HasPrefix(script, "#!/usr/bin/env python3") {
		t.Fatal("HOW_TO_VERIFY.txt does not end with the script")
	}
	runScript := func(key string) (string, error) {
		scriptPath := filepath.Join(t.TempDir(), "verify_example.py")
		if err := os.WriteFile(scriptPath, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("python3", "-I", scriptPath, dir, key).CombinedOutput()
		return string(out), err
	}
	if exec.Command("python3", "-I", "-c", "import cryptography").Run() != nil {
		t.Log("python3 with the cryptography package is not here; the script was not run")
	} else {
		if out, err := runScript(keyPath); err != nil || !strings.Contains(out, "VERIFIED: 4 notes") {
			t.Errorf("script on a genuine export: %v\n%s", err, out)
		}
		if out, err := runScript(otherKey); err == nil || !strings.Contains(out, "different key") {
			t.Errorf("script with another key: %v\n%s", err, out)
		}
		notes, _ := filepath.Glob(filepath.Join(dir, "master_notes", "*.md"))
		original, _ := os.ReadFile(notes[0])
		os.WriteFile(notes[0], bytes.Replace(original, []byte("Case opened."), []byte("Case opened!"), 1), 0o600)
		out, err := runScript(keyPath)
		if err == nil || !strings.Contains(out, "text changed") {
			t.Errorf("script on an edited note: %v\n%s", err, out)
		}
		rep, _ := exportcheck.Check(exportcheck.Options{ExportDir: dir, KeyFiles: []string{keyPath}})
		if rep.Verdict != exportcheck.Failed || rep.NotesFailed != 1 {
			t.Errorf("checker on an edited note:\n%s", rep.Text())
		}
		os.WriteFile(notes[0], original, 0o600)
	}

	// For trying the checker by hand: keep a copy of the export and both key
	// files in the folder DFNOTES_EXPORT_OUT names.
	if out := os.Getenv("DFNOTES_EXPORT_OUT"); out != "" {
		if err := os.CopyFS(filepath.Join(out, "export"), os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
		for name, src := range map[string]string{"key.json": keyPath, "other-key.json": otherKey} {
			data, _ := os.ReadFile(src)
			if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
