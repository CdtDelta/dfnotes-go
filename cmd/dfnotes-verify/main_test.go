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
	"dfnotes-go/internal/receipt"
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

// A receipt given with -receipt is checked, and the file picker's mixed
// selection is sorted into key files and receipts by what each file says it
// is.
func TestReceiptFlagAndPickedFiles(t *testing.T) {
	const caseID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{1}, 32))
	pub := priv.Public().(ed25519.PublicKey)
	dir, key, otherKey := emptyExport(t)
	chainPath := filepath.Join(dir, "chain_verification.json")
	data, _ := os.ReadFile(chainPath)
	if err := os.WriteFile(chainPath, bytes.Replace(data, []byte(`"case_id":"c"`), []byte(`"case_id":"`+caseID+`"`), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	writeReceipt := func(name, id string, count int, head string) string {
		at := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
		sig, err := receipt.Sign(priv, id, count, head, at)
		if err != nil {
			t.Fatal(err)
		}
		doc, _ := receipt.New(pub, id, "IR-1", count, head, at, sig, "test").Marshal()
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, doc, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	empty := writeReceipt("empty.json", caseID, 0, "genesis")
	later := writeReceipt("later.json", caseID, 2, strings.Repeat("ab", 32))
	foreign := writeReceipt("foreign.json", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", 0, "genesis")

	cases := []struct {
		name string
		args []string
		code int
	}{
		{"receipt for the empty case", []string{"-key", key, "-receipt", empty, dir}, exitVerified},
		{"receipt that records notes the export lacks", []string{"-key", key, "-receipt", later, dir}, exitFailed},
		{"one good and one unmet receipt", []string{"-key", key, "-receipt", empty, "-receipt", later, dir}, exitFailed},
		{"receipt for another case", []string{"-key", key, "-receipt", foreign, dir}, exitFailed},
		{"a key file given as a receipt", []string{"-key", key, "-receipt", key, dir}, exitFailed},
		{"a missing receipt file", []string{"-key", key, "-receipt", filepath.Join(t.TempDir(), "none.json"), dir}, exitFailed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := run(c.args, &out, &errOut); code != c.code {
				t.Fatalf("code %d, want %d:\n%s%s", code, c.code, out.String(), errOut.String())
			}
		})
	}

	notJSON := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(notJSON, []byte("hello"), 0o600)
	keys, receipts := splitPicked([]string{later, key, notJSON, otherKey, empty})
	if strings.Join(receipts, "|") != later+"|"+empty {
		t.Errorf("receipts = %v", receipts)
	}
	// Anything that is not a receipt is treated as a key file, so that a
	// wrong file is reported by the key check and never silently dropped.
	if strings.Join(keys, "|") != key+"|"+notJSON+"|"+otherKey {
		t.Errorf("keys = %v", keys)
	}
}
