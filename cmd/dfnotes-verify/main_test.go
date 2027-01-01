package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dfnotes-go/internal/keyfile"
)

// emptyExport writes the smallest valid export, one with no notes, and a key
// file for it. The checks themselves are tested in internal/exportcheck; this
// covers the program around them.
func emptyExport(t *testing.T) (dir, key, otherKey string) {
	t.Helper()
	pub := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{1}, 32)).Public().(ed25519.PublicKey)
	other := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{2}, 32)).Public().(ed25519.PublicKey)
	dir = t.TempDir()
	chain := fmt.Sprintf(`{"format_version":2,"case_id":"c","case_number":"IR-1","exported_at":"2026-12-31T11:00:00Z","examiner_public_key":%q,"examiner_key_fingerprint_sha256":%q,"blocks":[],"chain_intact":true,"total_blocks":0,"failed_blocks":0,"first_failure_seq":0}`,
		hex.EncodeToString(pub), keyfile.Fingerprint(pub))
	if err := os.WriteFile(filepath.Join(dir, "chain_verification.json"), []byte(chain), 0o600); err != nil {
		t.Fatal(err)
	}
	write := func(p ed25519.PublicKey) string {
		doc, _ := keyfile.New(p, "Examiner", "", "u", "test", time.Now())
		data, _ := doc.Marshal()
		path := filepath.Join(t.TempDir(), keyfile.DefaultName(p))
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	return dir, write(pub), write(other)
}

func TestRunExitCodes(t *testing.T) {
	dir, key, otherKey := emptyExport(t)
	reportPath := filepath.Join(t.TempDir(), "report.txt")
	cases := []struct {
		name string
		args []string
		code int
		out  string
	}{
		{"verified", []string{"-key", key, dir}, exitVerified, "Result: VERIFIED"},
		{"verified with report", []string{"-key", key, "-report", reportPath, dir}, exitVerified, "Result: VERIFIED"},
		{"two keys, one matches", []string{"-key", otherKey, "-key", key, dir}, exitVerified, "Result: VERIFIED"},
		{"wrong key", []string{"-key", otherKey, dir}, exitFailed, "Result: FAILED"},
		{"no key", []string{dir}, exitNotVerified, "Result: NOT VERIFIED"},
		{"not an export", []string{"-key", key, t.TempDir()}, exitUsage, "not an extracted dfnotes-go export"},
		{"report inside the export", []string{"-key", key, "-report", filepath.Join(dir, "r.txt"), dir}, exitUsage, "inside the export folder"},
		{"report inside the export, by a roundabout path", []string{"-key", key, "-report", filepath.Join(dir, "..", filepath.Base(dir), "r.txt"), dir}, exitUsage, "inside the export folder"},
		{"two folders", []string{dir, dir}, exitUsage, "Usage:"},
		{"unknown flag", []string{"-fix", dir}, exitUsage, "Usage:"},
		{"version", []string{"-version"}, exitVerified, "dfnotes-verify "},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := run(c.args, &out, &errOut)
			if code != c.code || !strings.Contains(out.String()+errOut.String(), c.out) {
				t.Fatalf("code %d, want %d; output lacks %q:\n%s%s", code, c.code, c.out, out.String(), errOut.String())
			}
		})
	}
	saved, err := os.ReadFile(reportPath)
	if err != nil || !strings.Contains(string(saved), "Result: VERIFIED") {
		t.Fatalf("report file: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("the export folder was written to: %v", entries)
	}
}
