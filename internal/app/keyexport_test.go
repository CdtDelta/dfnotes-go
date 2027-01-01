package app

import (
	"bytes"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dfnotes-go/internal/keyfile"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/services"
)

func TestPublicKeyFileMatchesTheSigningKey(t *testing.T) {
	a, caseID := newTestApp(t)
	if _, err := a.Login(services.LoginRequest{Password: "login-password"}); err != nil {
		t.Fatalf("login: %v", err)
	}
	user := a.session.User()

	info, err := a.GetPublicKeyInfo()
	if err != nil {
		t.Fatal(err)
	}
	if info.Fingerprint != keyfile.Fingerprint(ed25519.PublicKey(user.PublicKey)) || len(info.Fingerprint) != 64 {
		t.Errorf("fingerprint %q", info.Fingerprint)
	}
	if strings.ReplaceAll(info.Display, " ", "") != info.Fingerprint {
		t.Errorf("display %q does not spell the fingerprint", info.Display)
	}

	path := filepath.Join(t.TempDir(), info.DefaultFileName)
	if err := a.writePublicKeyFile(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, pub, err := keyfile.Parse(data)
	if err != nil {
		t.Fatalf("the app's own key file does not parse: %v", err)
	}
	if !bytes.Equal(pub, user.PublicKey) {
		t.Error("key file holds a different key from the one that signs notes")
	}
	if doc.ExaminerName != "Examiner" || doc.UserID != user.UserID {
		t.Errorf("examiner fields: %+v", doc)
	}
	// Nothing secret: the file is the public key and labels only.
	if len(data) > 1024 {
		t.Errorf("key file is %d bytes, larger than a public key and its labels need", len(data))
	}

	// The export is in the audit log, against the user and not a case.
	entries, err := a.auditRepo.ListByCase(a.ctx, caseID)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action == models.AuditActionExport && strings.Contains(string(e.Details), "export_public_key") {
			t.Error("public key export was filed under a case")
		}
	}
	byUser, err := a.auditRepo.ListByUser(a.ctx, user.UserID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range byUser {
		if e.Action == models.AuditActionExport && strings.Contains(string(e.Details), info.Fingerprint) {
			found = true
		}
	}
	if !found {
		t.Error("no audit entry for the public key export")
	}
}
