// Package receipt builds, signs and checks chain receipts. A chain receipt
// is a small signed statement by the examiner's key: at this time, this case
// had this many notes and the last one was this record. It lets a later
// check prove that notes have not been removed from the end of a chain,
// which the notes themselves cannot show.
package receipt

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"dfnotes-go/internal/keyfile"
)

const (
	// Format names the file type so a reader can refuse some other JSON file.
	Format        = "dfnotes-chain-receipt"
	FormatVersion = 1
	// Tag is the first field of the signed payload. No note payload starts
	// with it, so a receipt signature can never stand in for a note
	// signature or the other way round.
	Tag = "dfnotes-chain-receipt-v1"
	// MaxSize bounds what Parse will look at. A real file is under 1 KB.
	MaxSize = 64 * 1024

	sep = "\x1f"
)

var (
	reHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// File is the JSON document. The signature covers case_id, note_count,
// head_record_hash, issued_at and the key fingerprint. case_number and
// app_version describe the file and are not signed.
type File struct {
	Format         string `json:"format"`
	FormatVersion  int    `json:"format_version"`
	CaseID         string `json:"case_id"`
	CaseNumber     string `json:"case_number"`
	NoteCount      int    `json:"note_count"`
	HeadRecordHash string `json:"head_record_hash"`
	IssuedAt       string `json:"issued_at"`
	KeyFingerprint string `json:"examiner_key_fingerprint_sha256"`
	AppVersion     string `json:"app_version"`
	Signature      string `json:"signature"`
}

// Payload is the byte sequence a receipt signature covers. ok is false when
// a field is not in its fixed form.
func Payload(caseID string, count int, head string, issuedAt time.Time, fingerprint string) (payload []byte, ok bool) {
	if !reUUID.MatchString(caseID) || count < 0 || !reHash.MatchString(fingerprint) {
		return nil, false
	}
	if count == 0 && head != "genesis" || count > 0 && !reHash.MatchString(head) {
		return nil, false
	}
	ts := issuedAt.UTC().Truncate(time.Second).Format(time.RFC3339)
	return []byte(strings.Join([]string{Tag, caseID, strconv.Itoa(count), head, ts, fingerprint}, sep)), true
}

// Sign returns the signature for a receipt, or an error when a field is not
// in its fixed form.
func Sign(priv ed25519.PrivateKey, caseID string, count int, head string, issuedAt time.Time) ([]byte, error) {
	pub, _ := priv.Public().(ed25519.PublicKey)
	payload, ok := Payload(caseID, count, head, issuedAt, keyfile.Fingerprint(pub))
	if !ok {
		return nil, errors.New("chain receipt fields are not in the expected form")
	}
	return ed25519.Sign(priv, payload), nil
}

// Verify reports whether sig is pub's signature over the receipt fields.
func Verify(pub ed25519.PublicKey, caseID string, count int, head string, issuedAt time.Time, sig []byte) bool {
	if len(pub) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize {
		return false
	}
	payload, ok := Payload(caseID, count, head, issuedAt, keyfile.Fingerprint(pub))
	return ok && ed25519.Verify(pub, payload, sig)
}

// New builds the document for a signed receipt.
func New(pub ed25519.PublicKey, caseID, caseNumber string, count int, head string, issuedAt time.Time, sig []byte, appVersion string) File {
	return File{
		Format:         Format,
		FormatVersion:  FormatVersion,
		CaseID:         caseID,
		CaseNumber:     caseNumber,
		NoteCount:      count,
		HeadRecordHash: head,
		IssuedAt:       issuedAt.UTC().Truncate(time.Second).Format(time.RFC3339),
		KeyFingerprint: keyfile.Fingerprint(pub),
		AppVersion:     appVersion,
		Signature:      hex.EncodeToString(sig),
	}
}

// Marshal renders the document as indented JSON with a trailing newline.
func (f File) Marshal() ([]byte, error) {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal chain receipt: %w", err)
	}
	return append(data, '\n'), nil
}

// DefaultName is the suggested file name for a saved receipt.
func DefaultName(caseNumber string, count int, issuedAt time.Time) string {
	var b strings.Builder
	for _, r := range caseNumber {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	name := b.String()
	if name == "" {
		name = "case"
	}
	return fmt.Sprintf("dfnotes-chain-receipt-%s-%d-notes-%s.json", name, count, issuedAt.UTC().Format("20060102T150405Z"))
}

// Parse reads a receipt file that may have come from anyone and checks its
// form. It does not check the signature; call Check for that.
func Parse(data []byte) (File, error) {
	if len(data) > MaxSize {
		return File{}, fmt.Errorf("the file is too large to be a chain receipt (%d bytes)", len(data))
	}
	var f File
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return File{}, errors.New("the file is not a dfnotes chain receipt (it is not valid JSON in the expected form)")
	}
	if dec.More() {
		return File{}, errors.New("the file is not a dfnotes chain receipt (extra data after the document)")
	}
	if f.Format != Format {
		return File{}, errors.New("the file is not a dfnotes chain receipt")
	}
	if f.FormatVersion != FormatVersion {
		return File{}, fmt.Errorf("the chain receipt is format version %d, which this program does not know; get a newer version", f.FormatVersion)
	}
	return f, nil
}

// Check verifies a parsed receipt's signature against pub. It returns the
// issue time, or an error in plain words.
func (f File) Check(pub ed25519.PublicKey) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, f.IssuedAt)
	if err != nil || t.UTC().Format(time.RFC3339) != f.IssuedAt {
		return time.Time{}, errors.New("the chain receipt's time is not in the expected form")
	}
	sig, err := hex.DecodeString(f.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return time.Time{}, errors.New("the chain receipt's signature is not in the expected form")
	}
	if f.KeyFingerprint != keyfile.Fingerprint(pub) {
		return time.Time{}, errors.New("the chain receipt was signed by a different key")
	}
	if !Verify(pub, f.CaseID, f.NoteCount, f.HeadRecordHash, t, sig) {
		return time.Time{}, errors.New("the chain receipt's signature does not verify; the file was edited or is damaged")
	}
	return t, nil
}
