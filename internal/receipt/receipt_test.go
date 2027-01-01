package receipt

import (
	"bytes"
	"crypto/ed25519"
	"strings"
	"testing"
	"time"
)

const testCase = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

func testKey(seed byte) (ed25519.PublicKey, ed25519.PrivateKey) {
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, 32))
	return priv.Public().(ed25519.PublicKey), priv
}

func TestSignParseCheck(t *testing.T) {
	pub, priv := testKey(1)
	head := strings.Repeat("ab", 32)
	at := time.Date(2027, 1, 1, 9, 0, 0, 123, time.UTC)
	sig, err := Sign(priv, testCase, 12, head, at)
	if err != nil {
		t.Fatal(err)
	}
	if !Verify(pub, testCase, 12, head, at, sig) {
		t.Fatal("own signature does not verify")
	}
	data, err := New(pub, testCase, "IR-1", 12, head, at, sig, "0.15.0").Marshal()
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(data)
	if err != nil {
		t.Fatalf("parse own file: %v", err)
	}
	issued, err := f.Check(pub)
	if err != nil || !issued.Equal(at.Truncate(time.Second)) {
		t.Fatalf("check own file: %v %v", issued, err)
	}

	other, _ := testKey(2)
	if _, err := f.Check(other); err == nil {
		t.Error("checked out against another key")
	}
	// Every signed field matters; the two labels do not.
	for name, edit := range map[string]func(*File){
		"count":       func(f *File) { f.NoteCount = 11 },
		"head":        func(f *File) { f.HeadRecordHash = strings.Repeat("cd", 32) },
		"case":        func(f *File) { f.CaseID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb" },
		"time":        func(f *File) { f.IssuedAt = "2027-01-01T09:00:01Z" },
		"time form":   func(f *File) { f.IssuedAt = "2027-01-01 09:00:00" },
		"signature":   func(f *File) { f.Signature = strings.Repeat("00", 64) },
		"short sig":   func(f *File) { f.Signature = "00" },
		"fingerprint": func(f *File) { f.KeyFingerprint = strings.Repeat("00", 32) },
	} {
		g := f
		edit(&g)
		if _, err := g.Check(pub); err == nil {
			t.Errorf("receipt with an edited %s checked out", name)
		}
	}
	g := f
	g.CaseNumber, g.AppVersion = "OTHER", "9.9.9"
	if _, err := g.Check(pub); err != nil {
		t.Errorf("unsigned labels changed the result: %v", err)
	}
}

func TestPayloadForm(t *testing.T) {
	pub, _ := testKey(1)
	_ = pub
	head := strings.Repeat("ab", 32)
	fp := strings.Repeat("cd", 32)
	at := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	p, ok := Payload(testCase, 3, head, at, fp)
	want := strings.Join([]string{"dfnotes-chain-receipt-v1", testCase, "3", head, "2027-01-01T09:00:00Z", fp}, "\x1f")
	if !ok || string(p) != want {
		t.Fatalf("payload = %q", p)
	}
	if _, ok := Payload(testCase, 0, "genesis", at, fp); !ok {
		t.Error("an empty case's receipt was refused")
	}
	for name, bad := range map[string]func() bool{
		"case id":          func() bool { _, ok := Payload("not-a-uuid", 3, head, at, fp); return ok },
		"negative count":   func() bool { _, ok := Payload(testCase, -1, head, at, fp); return ok },
		"genesis with 3":   func() bool { _, ok := Payload(testCase, 3, "genesis", at, fp); return ok },
		"hash with 0":      func() bool { _, ok := Payload(testCase, 0, head, at, fp); return ok },
		"uppercase head":   func() bool { _, ok := Payload(testCase, 3, strings.ToUpper(head), at, fp); return ok },
		"separator inside": func() bool { _, ok := Payload(testCase, 3, head[:62]+"\x1fa", at, fp); return ok },
		"fingerprint":      func() bool { _, ok := Payload(testCase, 3, head, at, "x"); return ok },
	} {
		if bad() {
			t.Errorf("payload accepted a bad %s", name)
		}
	}
}

func TestParseIsStrict(t *testing.T) {
	good := `{"format":"dfnotes-chain-receipt","format_version":1,"case_id":"c","case_number":"n","note_count":1,"head_record_hash":"h","issued_at":"t","examiner_key_fingerprint_sha256":"f","app_version":"v","signature":"s"}`
	if _, err := Parse([]byte(good)); err != nil {
		t.Fatalf("well-formed file refused: %v", err)
	}
	for name, doc := range map[string]string{
		"empty":           ``,
		"not json":        `receipt`,
		"other format":    strings.Replace(good, "dfnotes-chain-receipt", "dfnotes-public-key", 1),
		"newer version":   strings.Replace(good, `"format_version":1`, `"format_version":2`, 1),
		"unknown field":   strings.Replace(good, `"app_version"`, `"extra":1,"app_version"`, 1),
		"trailing data":   good + `{}`,
		"count as string": strings.Replace(good, `"note_count":1`, `"note_count":"1"`, 1),
		"too large":       good + strings.Repeat(" ", MaxSize),
	} {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDefaultName(t *testing.T) {
	at := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	if got := DefaultName("IR 2027/01", 12, at); got != "dfnotes-chain-receipt-IR_2027_01-12-notes-20270101T090000Z.json" {
		t.Errorf("name = %q", got)
	}
	if got := DefaultName("", 0, at); !strings.HasPrefix(got, "dfnotes-chain-receipt-case-0-notes-") {
		t.Errorf("name for an empty case number = %q", got)
	}
}
