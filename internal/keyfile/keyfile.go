// Package keyfile writes and reads the examiner's public key file: the file
// an examiner hands to someone, separately from any case export, so that
// person can check exports against a key they already hold. It carries the
// public key only and nothing secret.
package keyfile

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// Format names the file type so a reader can refuse some other JSON file.
	Format = "dfnotes-public-key"
	// FormatVersion is raised when a reader built for an older version could
	// misread the file. A reader refuses versions it does not know.
	FormatVersion = 1
	Algorithm     = "Ed25519"
	// MaxSize bounds what Parse will look at. A real file is under 1 KB.
	MaxSize = 64 * 1024
)

// File is the JSON document. Only PublicKey matters for verification; the
// fingerprint is derived from it and checked on read, and the remaining
// fields describe where the file came from and are never trusted.
type File struct {
	Format        string `json:"format"`
	FormatVersion int    `json:"format_version"`
	Algorithm     string `json:"algorithm"`
	PublicKey     string `json:"public_key"`
	Fingerprint   string `json:"fingerprint_sha256"`
	ExaminerName  string `json:"examiner_name"`
	Organization  string `json:"organization"`
	UserID        string `json:"user_id"`
	ExportedAt    string `json:"exported_at"`
	AppVersion    string `json:"app_version"`
}

// Fingerprint is the SHA-256 of the raw 32-byte public key, as 64 lowercase
// hex characters. It identifies a key; it proves nothing by itself.
func Fingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])
}

// Display groups a fingerprint in fours so it can be compared by eye or read
// aloud.
func Display(fingerprint string) string {
	var b strings.Builder
	for i := 0; i < len(fingerprint); i += 4 {
		if i > 0 {
			b.WriteByte(' ')
		}
		end := i + 4
		if end > len(fingerprint) {
			end = len(fingerprint)
		}
		b.WriteString(fingerprint[i:end])
	}
	return b.String()
}

// DefaultName is the suggested file name for a key.
func DefaultName(pub ed25519.PublicKey) string {
	return "dfnotes-public-key-" + Fingerprint(pub)[:8] + ".json"
}

// New builds the document for a key.
func New(pub ed25519.PublicKey, examinerName, organization, userID, appVersion string, now time.Time) (File, error) {
	if len(pub) != ed25519.PublicKeySize {
		return File{}, fmt.Errorf("public key is %d bytes, want %d", len(pub), ed25519.PublicKeySize)
	}
	return File{
		Format:        Format,
		FormatVersion: FormatVersion,
		Algorithm:     Algorithm,
		PublicKey:     hex.EncodeToString(pub),
		Fingerprint:   Fingerprint(pub),
		ExaminerName:  examinerName,
		Organization:  organization,
		UserID:        userID,
		ExportedAt:    now.UTC().Truncate(time.Second).Format(time.RFC3339),
		AppVersion:    appVersion,
	}, nil
}

// Marshal renders the document as indented JSON with a trailing newline.
func (f File) Marshal() ([]byte, error) {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal key file: %w", err)
	}
	return append(data, '\n'), nil
}

// Parse reads a key file that may have come from anyone. It returns the
// document and the decoded key, or an error that says in plain words why the
// file cannot be used. The stated fingerprint must match the key.
func Parse(data []byte) (File, ed25519.PublicKey, error) {
	if len(data) > MaxSize {
		return File{}, nil, fmt.Errorf("the file is too large to be a key file (%d bytes)", len(data))
	}
	var f File
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&f); err != nil {
		return File{}, nil, errors.New("the file is not a dfnotes public key file (it is not valid JSON)")
	}
	if dec.More() {
		return File{}, nil, errors.New("the file is not a dfnotes public key file (extra data after the document)")
	}
	if f.Format != Format {
		return File{}, nil, errors.New("the file is not a dfnotes public key file")
	}
	if f.FormatVersion != FormatVersion {
		return File{}, nil, fmt.Errorf("the key file is format version %d, which this program does not know; get a newer version", f.FormatVersion)
	}
	if f.Algorithm != Algorithm {
		return File{}, nil, fmt.Errorf("the key file names an algorithm this program does not know")
	}
	raw, err := hex.DecodeString(f.PublicKey)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return File{}, nil, errors.New("the key file does not hold a valid Ed25519 public key")
	}
	pub := ed25519.PublicKey(raw)
	if !strings.EqualFold(f.Fingerprint, Fingerprint(pub)) {
		return File{}, nil, errors.New("the key file's fingerprint does not match its key; the file is damaged or was edited")
	}
	f.Fingerprint = Fingerprint(pub)
	return f, pub, nil
}
