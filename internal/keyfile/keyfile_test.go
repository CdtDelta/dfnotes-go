package keyfile

import (
	"bytes"
	"crypto/ed25519"
	"strings"
	"testing"
	"time"
)

func testKey(seed byte) ed25519.PublicKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize)).Public().(ed25519.PublicKey)
}

func TestRoundTrip(t *testing.T) {
	pub := testKey(1)
	f, err := New(pub, "Ex Aminer", "Lab", "u-1", "0.14.8", time.Date(2026, 12, 31, 23, 0, 0, 5, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	data, err := f.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(bytes.ToLower(data), []byte("private")) {
		t.Fatal("key file mentions a private key")
	}
	got, gotPub, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if !gotPub.Equal(pub) || got != f {
		t.Fatalf("round trip changed the document: %+v", got)
	}
	if f.ExportedAt != "2026-12-31T23:00:00Z" {
		t.Errorf("exported_at = %q", f.ExportedAt)
	}
	if len(f.Fingerprint) != 64 || DefaultName(pub) != "dfnotes-public-key-"+f.Fingerprint[:8]+".json" {
		t.Errorf("fingerprint %q, name %q", f.Fingerprint, DefaultName(pub))
	}
}

func TestDisplay(t *testing.T) {
	if got := Display("0123456789abcdef"); got != "0123 4567 89ab cdef" {
		t.Errorf("Display = %q", got)
	}
}

func TestNewRefusesWrongLength(t *testing.T) {
	if _, err := New(ed25519.PublicKey{1, 2, 3}, "", "", "", "", time.Now()); err == nil {
		t.Fatal("accepted a 3-byte key")
	}
}

func TestParseRefuses(t *testing.T) {
	good, _ := New(testKey(1), "n", "o", "u", "v", time.Now())
	other, _ := New(testKey(2), "n", "o", "u", "v", time.Now())
	edit := func(change func(*File)) []byte {
		f := good
		change(&f)
		data, _ := f.Marshal()
		return data
	}
	goodData, _ := good.Marshal()
	cases := map[string][]byte{
		"not json":            []byte("hello"),
		"empty":               nil,
		"another json file":   []byte(`{"case_id":"x"}`),
		"trailing document":   append(append([]byte{}, goodData...), []byte(`{"format":"dfnotes-public-key"}`)...),
		"unknown version":     edit(func(f *File) { f.FormatVersion = 2 }),
		"unknown algorithm":   edit(func(f *File) { f.Algorithm = "RSA" }),
		"short key":           edit(func(f *File) { f.PublicKey = "abcd" }),
		"key not hex":         edit(func(f *File) { f.PublicKey = strings.Repeat("zz", 32) }),
		"key swapped":         edit(func(f *File) { f.PublicKey = other.PublicKey }),
		"fingerprint swapped": edit(func(f *File) { f.Fingerprint = other.Fingerprint }),
		"too large":           bytes.Repeat([]byte(" "), MaxSize+1),
	}
	for name, data := range cases {
		if _, _, err := Parse(data); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestParseAcceptsUppercaseFingerprint(t *testing.T) {
	f, _ := New(testKey(3), "n", "o", "u", "v", time.Now())
	want := f.Fingerprint
	f.Fingerprint = strings.ToUpper(f.Fingerprint)
	data, _ := f.Marshal()
	got, _, err := Parse(data)
	if err != nil || got.Fingerprint != want {
		t.Fatalf("err %v, fingerprint %q", err, got.Fingerprint)
	}
}
