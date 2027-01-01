package crypto

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// payloadSep is ASCII Unit Separator (0x1F). It cannot appear in hex hashes,
// RFC3339 timestamps, or UUIDs, so it is an unambiguous field delimiter.
const payloadSep = "\x1f"

// SigningPayload builds the canonical byte sequence signed for a note block.
// created_at is canonicalized to UTC truncated to whole seconds, so that the
// commit-time value and the value re-read from the database produce a byte
// identical payload even if the stored precision differs. The truncation is the
// safeguard: do not change it without also proving the DB round-trip stays lossless.
func SigningPayload(contentHash, prevHash string, createdAt time.Time, blockID string) []byte {
	ts := createdAt.UTC().Truncate(time.Second).Format(time.RFC3339)
	return []byte(contentHash + payloadSep + prevHash + payloadSep + ts + payloadSep + blockID)
}

// NoteV2Tag is the first field of every version 2 payload. A version 1
// payload starts with 64 hex characters, so the two can never be confused.
const NoteV2Tag = "dfnotes-note-v2"

// NoteV2 holds the fields a version 2 note signature covers. The caller is
// responsible for each field being in its fixed form (UUID, hex, "genesis"
// or empty); verify.PayloadFor checks that before building a payload.
type NoteV2 struct {
	CaseID          string
	BlockID         string
	Sequence        int
	CreatedAt       time.Time
	AuthorID        string
	EvidenceItemID  string // empty for Master Notes
	AmendsBlockID   string // empty unless the note amends another
	ReasonHash      string // empty unless the note amends another
	ContentHash     string
	AttachmentsHash string // empty when the note shows no image
	PrevRecordHash  string // "genesis" for the first note of a case
}

// SigningPayloadV2 builds the canonical byte sequence signed for a version 2
// note: twelve fields in a fixed order joined by payloadSep. The time is
// canonicalized exactly as in SigningPayload.
func SigningPayloadV2(n NoteV2) []byte {
	ts := n.CreatedAt.UTC().Truncate(time.Second).Format(time.RFC3339)
	fields := []string{
		NoteV2Tag, n.CaseID, n.BlockID, strconv.Itoa(n.Sequence), ts, n.AuthorID,
		n.EvidenceItemID, n.AmendsBlockID, n.ReasonHash, n.ContentHash,
		n.AttachmentsHash, n.PrevRecordHash,
	}
	return []byte(strings.Join(fields, payloadSep))
}

// RecordHash is what the next version 2 note links to: the SHA-256 of a
// note's signed payload bytes followed by its signature. It covers every
// signed field and the signature, so two notes with the same text no longer
// look alike to the chain.
func RecordHash(payload, signature []byte) string {
	buf := make([]byte, 0, len(payload)+len(signature))
	buf = append(buf, payload...)
	buf = append(buf, signature...)
	return HashContent(buf)
}

func GenerateSigningKeyPair() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("generate key pair: %w", err)
	}
	return pub, priv, nil
}

func Sign(privateKey ed25519.PrivateKey, message []byte) []byte {
	return ed25519.Sign(privateKey, message)
}

func Verify(publicKey ed25519.PublicKey, message, sig []byte) bool {
	return ed25519.Verify(publicKey, message, sig)
}

func EncryptPrivateKey(key []byte, privateKey ed25519.PrivateKey) ([]byte, error) {
	return Encrypt(key, privateKey)
}

func DecryptPrivateKey(key, encryptedKey []byte) (ed25519.PrivateKey, error) {
	plaintext, err := Decrypt(key, encryptedKey)
	if err != nil {
		return nil, fmt.Errorf("decrypt private key: %w", err)
	}
	return ed25519.PrivateKey(plaintext), nil
}
