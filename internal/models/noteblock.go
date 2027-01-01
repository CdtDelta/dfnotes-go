package models

import "time"

type NoteBlock struct {
	BlockID        string    `json:"block_id"`
	CaseID         string    `json:"case_id"`
	EvidenceItemID *string   `json:"evidence_item_id,omitempty"`
	AmendsBlockID  *string   `json:"amends_block_id,omitempty"`
	ContentHash    string    `json:"content_hash"`
	PrevHash       string    `json:"prev_hash"`
	Signature      []byte    `json:"signature"`
	EncryptedBody  []byte    `json:"encrypted_body"`
	AuthorID       string    `json:"author_id"`
	CreatedAt      time.Time `json:"created_at"`
	Tags           []Tag     `json:"tags,omitempty"`

	// PayloadVersion says which signing payload the signature covers: 1 for
	// notes written before v0.15.0, 2 from then on. Zero is read as 1.
	PayloadVersion int `json:"payload_version"`
	// Sequence is the note's 1-based position in the case's chain. It is
	// signed for version 2 notes. For version 1 notes it was filled in by
	// migration 019 from the order they were saved in and is not signed.
	Sequence int `json:"sequence"`
	// AttachmentsManifest lists the images a version 2 note shows, one
	// "attachment id:SHA-256" line each, sorted. Its hash is signed.
	AttachmentsManifest string `json:"attachments_manifest,omitempty"`
	// ReasonHash is the SHA-256 of an amendment's reason; EncryptedReason is
	// the reason itself under the case key. Both empty unless the note amends
	// another.
	ReasonHash      string `json:"reason_hash,omitempty"`
	EncryptedReason []byte `json:"encrypted_reason,omitempty"`
}

// ChainReceipt is the signed statement of a case's chain head: how many
// notes the case has and the record hash of the last one. See
// internal/receipt for what is signed.
type ChainReceipt struct {
	CaseID         string
	NoteCount      int
	HeadRecordHash string
	IssuedAt       time.Time
	Signature      []byte
}
