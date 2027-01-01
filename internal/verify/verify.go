package verify

import (
	"crypto/ed25519"
	"fmt"
	"regexp"
	"time"

	"dfnotes-go/internal/crypto"
	"dfnotes-go/internal/models"
)

// Verdict is the per-block outcome of chain verification.
type Verdict string

const (
	VerdictVerified   Verdict = "verified"
	VerdictTampered   Verdict = "tampered"
	VerdictChainBreak Verdict = "chain_break"
	// VerdictCannotVerify is given only to a note read from an export
	// (Records) whose fields this build cannot interpret. Chain never gives
	// it. It counts as a failure.
	VerdictCannotVerify Verdict = "cannot_verify"
)

// BlockCheck holds the raw per-block check outcomes.
type BlockCheck struct {
	Decrypted      bool // ciphertext decrypted (GCM auth tag ok)
	HashChecked    bool // false when the body did not decrypt
	HashValid      bool // recomputed content hash == stored content hash
	SignatureValid bool // signature over the canonical payload verifies
}

// Payload versions. An export labels each note with the version it was
// signed under; a missing label means 1, because exports written before the
// label existed are all version 1.
const (
	// PayloadV1 covers content hash, previous content hash, commit time and
	// block id (crypto.SigningPayload).
	PayloadV1 = 1
	// PayloadV2 also covers case, sequence, author, evidence item, amendment
	// link and reason, the images in the note, and links to the whole previous
	// record instead of its text (crypto.SigningPayloadV2).
	PayloadV2 = 2
)

// CurrentPayloadVersion is the version the app signs new notes with.
const CurrentPayloadVersion = PayloadV2

// KnownPayloadVersion reports whether this build knows how to verify a note
// signed under version v. A note under an unknown version is never passed.
func KnownPayloadVersion(v int) bool {
	return v == PayloadV1 || v == PayloadV2
}

// Version returns the payload version of a stored note; zero means 1.
func Version(b models.NoteBlock) int {
	if b.PayloadVersion == 0 {
		return PayloadV1
	}
	return b.PayloadVersion
}

// BlockResult is the per-block verdict for the chain.
type BlockResult struct {
	Sequence       int // 1-based position in chain order
	BlockID        string
	EvidenceItemID string // "" for master notes; raw id otherwise (service maps to item_number)
	CommittedAt    string // RFC3339 UTC
	IsAmendment    bool
	IsGenesis      bool
	Decrypted      bool
	HashChecked    bool
	HashValid      bool
	SignatureValid bool
	LinkValid      bool // genesis: true (n/a). otherwise prev_hash == predecessor content hash
	Verdict        Verdict
	Detail         string

	PayloadVersion int
	// AmendsBlockID is the note this one amends, or "".
	AmendsBlockID string
	// RecordHash is the hash the next version 2 note links to, and what a
	// chain receipt names as the head. Empty when the note's fields are not
	// in a form that can be hashed.
	RecordHash string
	// MismatchRecord is true when the note's text is headed as a chain
	// receipt mismatch record, and MismatchFinding is its finding line.
	// Set only for a note whose text matches its signed hash.
	MismatchRecord  bool
	MismatchFinding string
}

// Result is the whole-chain outcome.
type Result struct {
	ChainIntact     bool
	TotalBlocks     int
	FailedBlocks    int
	FirstFailureSeq int // 0 if none
	Blocks          []BlockResult

	// Receipt is filled in by the caller that holds a chain receipt; see
	// ApplyReceipt. Empty ReceiptStatus means no receipt was looked at.
	ReceiptStatus string // "", ReceiptOK, ReceiptNone or ReceiptFailed
	ReceiptDetail string
}

const (
	ReceiptOK     = "ok"
	ReceiptNone   = "none"
	ReceiptFailed = "failed"
)

var (
	reHash    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reBlockID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// v2FieldsOK reports whether every field of a version 2 payload is in the
// fixed form the app writes. The fields are joined with a separator byte, so
// a field that could carry that byte, or a second spelling of the same
// value, must never reach the payload builder.
func v2FieldsOK(n crypto.NoteV2) bool {
	optID := func(s string) bool { return s == "" || reBlockID.MatchString(s) }
	optHash := func(s string) bool { return s == "" || reHash.MatchString(s) }
	return reBlockID.MatchString(n.CaseID) &&
		reBlockID.MatchString(n.BlockID) &&
		n.Sequence >= 1 &&
		reBlockID.MatchString(n.AuthorID) &&
		optID(n.EvidenceItemID) &&
		optID(n.AmendsBlockID) &&
		optHash(n.ReasonHash) &&
		(n.AmendsBlockID == "") == (n.ReasonHash == "") &&
		reHash.MatchString(n.ContentHash) &&
		optHash(n.AttachmentsHash) &&
		(n.PrevRecordHash == "genesis" || reHash.MatchString(n.PrevRecordHash))
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// PayloadFor returns the bytes a stored note's signature covers, under the
// note's own payload version. ok is false when the version is unknown or a
// version 2 field is not in its fixed form; such a note cannot verify.
func PayloadFor(b models.NoteBlock) (payload []byte, ok bool) {
	switch Version(b) {
	case PayloadV1:
		return crypto.SigningPayload(b.ContentHash, b.PrevHash, b.CreatedAt, b.BlockID), true
	case PayloadV2:
		n := crypto.NoteV2{
			CaseID:          b.CaseID,
			BlockID:         b.BlockID,
			Sequence:        b.Sequence,
			CreatedAt:       b.CreatedAt,
			AuthorID:        b.AuthorID,
			EvidenceItemID:  deref(b.EvidenceItemID),
			AmendsBlockID:   deref(b.AmendsBlockID),
			ReasonHash:      b.ReasonHash,
			ContentHash:     b.ContentHash,
			AttachmentsHash: ManifestHash(b.AttachmentsManifest),
			PrevRecordHash:  b.PrevHash,
		}
		if !v2FieldsOK(n) {
			return nil, false
		}
		return crypto.SigningPayloadV2(n), true
	}
	return nil, false
}

// RecordHashOf returns the hash the next note links to for a stored note,
// or "" when the note's fields cannot be put into a payload.
func RecordHashOf(b models.NoteBlock) string {
	payload, ok := PayloadFor(b)
	if !ok {
		return ""
	}
	return crypto.RecordHash(payload, b.Signature)
}

// BlockIntegrity verifies a single block's own integrity: decrypt, recompute
// hash, verify signature under the block's payload version. For a version 2
// note it also checks that the signed image list matches the images named in
// the text (not the image data; Chain does that). It does NOT check chain
// linkage. Returns the checks and the decrypted plaintext (nil if decrypt
// failed) so callers can reuse the plaintext without decrypting twice. Used
// by both Chain (below) and the live note list path so the badge and the tool
// run byte identical per-block logic.
func BlockIntegrity(b models.NoteBlock, pubKey ed25519.PublicKey, decrypt func([]byte) ([]byte, error)) (BlockCheck, []byte) {
	var c BlockCheck

	// Signature and hash-of-record both verify against stored fields and do not
	// need the plaintext, so evaluate the signature even if decryption fails.
	if payload, ok := PayloadFor(b); ok {
		c.SignatureValid = crypto.Verify(pubKey, payload, b.Signature)
	}

	plaintext, err := decrypt(b.EncryptedBody)
	if err != nil {
		c.Decrypted = false
		c.HashChecked = false
		c.HashValid = false
		return c, nil
	}
	c.Decrypted = true
	c.HashChecked = true
	c.HashValid = crypto.HashContent(plaintext) == b.ContentHash
	if Version(b) == PayloadV2 && c.HashValid && imageProblem(plaintext, b.AttachmentsManifest, nil) != "" {
		// The text is what was signed but the image list beside it is not the
		// one that was signed with it. Report it as a signature failure: the
		// signature does not cover what is stored.
		c.SignatureValid = false
	}
	return c, plaintext
}

// Chain verifies a full case chain. blocks MUST be supplied in chain order,
// oldest first (by sequence). pubKey is the committing identity's public key.
// decrypt decrypts a ciphertext with the active case key. Image data is not
// checked; use ChainWithImages for that.
func Chain(blocks []models.NoteBlock, pubKey ed25519.PublicKey, decrypt func([]byte) ([]byte, error)) Result {
	return ChainWithImages(blocks, pubKey, decrypt, nil)
}

// ChainWithImages is Chain plus a check of every image a version 2 note
// shows against the hash the note signed. images may be nil to skip that.
func ChainWithImages(blocks []models.NoteBlock, pubKey ed25519.PublicKey, decrypt func([]byte) ([]byte, error), images ImageHasher) Result {
	items := make([]chainItem, len(blocks))
	for i := range blocks {
		b := blocks[i]
		check, plaintext := BlockIntegrity(b, pubKey, decrypt)
		it := chainItem{
			check: check,
			result: BlockResult{
				BlockID:        b.BlockID,
				CommittedAt:    b.CreatedAt.UTC().Truncate(time.Second).Format(time.RFC3339),
				IsAmendment:    b.AmendsBlockID != nil,
				AmendsBlockID:  deref(b.AmendsBlockID),
				PayloadVersion: Version(b),
				RecordHash:     RecordHashOf(b),
			},
			contentHash:   b.ContentHash,
			prevHash:      b.PrevHash,
			sequence:      b.Sequence,
			noBodyDetail:  "decryption failed (ciphertext altered)",
			sigFailDetail: "signature invalid (prev-hash, timestamp, id, or signature altered)",
		}
		if Version(b) == PayloadV2 {
			it.sigFailDetail = "signature invalid (a signed field, the image list or the signature was altered)"
			if check.Decrypted && check.HashValid && check.SignatureValid && images != nil {
				it.tamperDetail = imageProblem(plaintext, b.AttachmentsManifest, images)
			}
			if b.AmendsBlockID != nil && check.Decrypted && check.HashValid && check.SignatureValid {
				reason, err := decrypt(b.EncryptedReason)
				if err != nil || crypto.HashContent(reason) != b.ReasonHash {
					it.tamperDetail = "amendment reason was altered or removed"
				}
			}
		}
		if b.EvidenceItemID != nil {
			it.result.EvidenceItemID = *b.EvidenceItemID
		}
		if check.Decrypted && check.HashValid {
			it.result.MismatchFinding, it.result.MismatchRecord = MismatchFinding(plaintext)
		}
		items[i] = it
	}
	return assemble(items)
}

// chainItem is one note reduced to what the chain rules need, so that notes
// from the database (Chain) and notes from an export (Records) go through
// the same linkage and verdict code.
type chainItem struct {
	check       BlockCheck
	result      BlockResult // identity fields; assemble fills in the rest
	contentHash string
	prevHash    string // v1: previous note's content hash. v2: previous note's record hash.
	sequence    int    // signed for v2; ignored for v1
	// noBodyDetail is the detail text when the note's text is not available:
	// a failed decryption in the app, a missing note file in an export.
	noBodyDetail string
	// sigFailDetail is the detail text for a signature that does not verify.
	sigFailDetail string
	// tamperDetail, when set, names something beside the note that no longer
	// matches what the note signed: an image, an amendment reason.
	tamperDetail string
	// cannotVerify, when set, says why the note could not be checked at all.
	// Only Records sets it.
	cannotVerify string
}

// assemble applies linkage and verdict precedence to items in chain order,
// oldest first.
func assemble(items []chainItem) Result {
	res := Result{TotalBlocks: len(items), ChainIntact: true}
	index := make(map[string]int, len(items)) // block id to position, notes seen so far

	for i, it := range items {
		check := it.check
		br := it.result
		br.Sequence = i + 1
		br.Decrypted = check.Decrypted
		br.HashChecked = check.HashChecked
		br.HashValid = check.HashValid
		br.SignatureValid = check.SignatureValid
		v2 := br.PayloadVersion == PayloadV2

		// Linkage. The first note is genesis iff its link is the literal
		// "genesis". A version 1 note links to the previous note's content
		// hash; a version 2 note links to the previous note's whole record.
		switch {
		case i == 0:
			br.IsGenesis = it.prevHash == "genesis"
			br.LinkValid = br.IsGenesis
		case v2:
			br.LinkValid = items[i-1].result.RecordHash != "" && it.prevHash == items[i-1].result.RecordHash
		default:
			br.LinkValid = it.prevHash == items[i-1].contentHash
		}

		// A version 1 note may never follow a version 2 note. Without this
		// rule the new fields could be stripped from a note to pass it off as
		// an old one.
		downgrade := i > 0 && !v2 && items[i-1].result.PayloadVersion == PayloadV2

		// An amendment must point at an earlier note of the same evidence
		// item, and always at the original, never at another amendment.
		amendProblem := ""
		if v2 && br.AmendsBlockID != "" {
			j, found := index[br.AmendsBlockID]
			switch {
			case !found:
				amendProblem = "amends a note that is not earlier in this chain"
			case items[j].result.EvidenceItemID != br.EvidenceItemID:
				amendProblem = "amends a note on a different evidence item"
			case items[j].result.AmendsBlockID != "":
				amendProblem = "amends another amendment instead of the original note"
			}
		}

		// Verdict precedence: own-block tampering outranks a downstream link break,
		// so the root cause is named on the block that actually changed.
		switch {
		case it.cannotVerify != "":
			br.Verdict = VerdictCannotVerify
			br.Detail = it.cannotVerify
		case !check.Decrypted:
			br.Verdict = VerdictTampered
			br.Detail = it.noBodyDetail
		case !check.HashValid:
			br.Verdict = VerdictTampered
			br.Detail = "content hash mismatch"
		case !check.SignatureValid:
			br.Verdict = VerdictTampered
			br.Detail = it.sigFailDetail
		case downgrade:
			br.Verdict = VerdictTampered
			br.Detail = "version 1 note follows a version 2 note"
		case it.tamperDetail != "":
			br.Verdict = VerdictTampered
			br.Detail = it.tamperDetail
		case amendProblem != "":
			br.Verdict = VerdictTampered
			br.Detail = amendProblem
		case !br.LinkValid:
			br.Verdict = VerdictChainBreak
			if i == 0 {
				br.Detail = "expected genesis block, predecessor missing"
			} else if res.Blocks[i-1].Verdict == VerdictTampered {
				br.Detail = fmt.Sprintf("chains to altered block %d", i)
			} else {
				br.Detail = "does not chain to prior block (deleted or reordered)"
			}
		case v2 && it.sequence != i+1:
			br.Verdict = VerdictChainBreak
			br.Detail = fmt.Sprintf("signed as note %d but found at position %d", it.sequence, i+1)
		default:
			br.Verdict = VerdictVerified
		}

		if br.Verdict != VerdictVerified {
			res.ChainIntact = false
			res.FailedBlocks++
			if res.FirstFailureSeq == 0 {
				res.FirstFailureSeq = br.Sequence
			}
		}
		index[br.BlockID] = i
		res.Blocks = append(res.Blocks, br)
	}

	return res
}

// Head returns what a chain receipt written now would name: the number of
// notes and the record hash of the last one ("genesis" for an empty chain).
func (r Result) Head() (count int, head string) {
	if len(r.Blocks) == 0 {
		return 0, "genesis"
	}
	return len(r.Blocks), r.Blocks[len(r.Blocks)-1].RecordHash
}

// HasRecordAt reports whether the chain still holds, at position count, the
// note whose record hash is head. It is the test for a receipt written
// earlier: notes added since are fine, a shorter chain or a different note
// at that position is not.
func (r Result) HasRecordAt(count int, head string) bool {
	if count == 0 {
		return head == "genesis"
	}
	if count < 0 || count > len(r.Blocks) || head == "" {
		return false
	}
	return r.Blocks[count-1].RecordHash == head
}

// ApplyReceipt records the outcome of comparing the chain with its current
// receipt. problem "" means the receipt matches. A failed receipt makes the
// chain not intact even when every note verifies, because it means notes
// are missing from the end.
func (r *Result) ApplyReceipt(status, detail string) {
	r.ReceiptStatus = status
	r.ReceiptDetail = detail
	if status == ReceiptFailed {
		r.ChainIntact = false
	}
}
