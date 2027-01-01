package verify

import (
	"crypto/ed25519"
	"time"

	"dfnotes-go/internal/crypto"
)

// Record is one note as a case export lists it: the signed fields as text,
// the signature, and the note's text as found in the export. It is the input
// to Records, which applies the same rules as Chain to data that came from a
// folder instead of the database.
type Record struct {
	BlockID        string
	EvidenceItemID string
	CommittedAt    string // as written in the export
	ContentHash    string
	PrevHash       string
	Signature      []byte
	PayloadVersion int

	// Version 2 fields, as written in the export. PrevHash above holds the
	// previous record hash for a version 2 note.
	CaseID              string
	Sequence            int
	AuthorID            string
	AmendsBlockID       string
	ReasonHash          string
	AttachmentsManifest string
	// Reason is the amendment reason as found in the export.
	Reason string
	// Images gives the SHA-256 of each image file found in the export, by
	// attachment id. Nil skips the image data check.
	Images ImageHasher
	// Content is the note text. HaveContent is false when the export holds no
	// usable note file for the record; NoContentDetail then says why.
	Content         []byte
	HaveContent     bool
	NoContentDetail string
}

// recordProblem returns why a record cannot be checked at all, or "". The
// signed fields are joined with a separator byte to form the payload, so each
// one is held to the exact shape the app writes; a field that could carry the
// separator, or a second spelling of the same time, is refused outright.
func recordProblem(r Record) (time.Time, string) {
	if !KnownPayloadVersion(r.PayloadVersion) {
		return time.Time{}, "signed under a payload version this program does not know; get a newer version"
	}
	if !reBlockID.MatchString(r.BlockID) {
		return time.Time{}, "block id is not in the form the app writes"
	}
	if !reHash.MatchString(r.ContentHash) {
		return time.Time{}, "content hash is not in the form the app writes"
	}
	if r.PrevHash != "genesis" && !reHash.MatchString(r.PrevHash) {
		return time.Time{}, "previous hash is not in the form the app writes"
	}
	t, err := time.Parse(time.RFC3339, r.CommittedAt)
	if err != nil || t.UTC().Format(time.RFC3339) != r.CommittedAt {
		return time.Time{}, "commit time is not in the form the app writes"
	}
	if len(r.Signature) != ed25519.SignatureSize {
		return time.Time{}, "signature is not the right length"
	}
	return t, ""
}

// Records verifies notes read from an export, in the order the export lists
// them, against pubKey. The per-note checks and the verdicts are the ones
// Chain uses; the only differences are that there is nothing to decrypt and
// that a record this build cannot interpret gets VerdictCannotVerify.
func Records(recs []Record, pubKey ed25519.PublicKey) Result {
	items := make([]chainItem, len(recs))
	for i, r := range recs {
		it := chainItem{
			result: BlockResult{
				BlockID:        r.BlockID,
				EvidenceItemID: r.EvidenceItemID,
				CommittedAt:    r.CommittedAt,
				PayloadVersion: r.PayloadVersion,
				AmendsBlockID:  r.AmendsBlockID,
				IsAmendment:    r.AmendsBlockID != "",
			},
			contentHash:   r.ContentHash,
			prevHash:      r.PrevHash,
			sequence:      r.Sequence,
			noBodyDetail:  r.NoContentDetail,
			sigFailDetail: "signature invalid (not signed by this key, or the hash, previous hash, time or id was altered)",
		}
		if it.noBodyDetail == "" {
			it.noBodyDetail = "note file missing"
		}
		t, problem := recordProblem(r)
		if problem != "" {
			it.cannotVerify = problem
		} else {
			var payload []byte
			if r.PayloadVersion == PayloadV2 {
				n := crypto.NoteV2{
					CaseID: r.CaseID, BlockID: r.BlockID, Sequence: r.Sequence, CreatedAt: t,
					AuthorID: r.AuthorID, EvidenceItemID: r.EvidenceItemID,
					AmendsBlockID: r.AmendsBlockID, ReasonHash: r.ReasonHash,
					ContentHash: r.ContentHash, AttachmentsHash: ManifestHash(r.AttachmentsManifest),
					PrevRecordHash: r.PrevHash,
				}
				if v2FieldsOK(n) {
					payload = crypto.SigningPayloadV2(n)
				}
				it.sigFailDetail = "signature invalid (not signed by this key, or a signed field or the image list was altered)"
			} else {
				payload = crypto.SigningPayload(r.ContentHash, r.PrevHash, t, r.BlockID)
			}
			if payload != nil {
				it.check.SignatureValid = crypto.Verify(pubKey, payload, r.Signature)
				it.result.RecordHash = crypto.RecordHash(payload, r.Signature)
			}
			if r.HaveContent {
				it.check.Decrypted = true
				it.check.HashChecked = true
				it.check.HashValid = crypto.HashContent(r.Content) == r.ContentHash
				if it.check.HashValid {
					it.result.MismatchFinding, it.result.MismatchRecord = MismatchFinding([]byte(r.Content))
				}
			}
			if r.PayloadVersion == PayloadV2 && it.check.SignatureValid && it.check.HashValid {
				if p := imageProblem(r.Content, r.AttachmentsManifest, r.Images); p != "" {
					it.tamperDetail = p
				}
				if r.AmendsBlockID != "" && crypto.HashContent([]byte(r.Reason)) != r.ReasonHash {
					it.tamperDetail = "amendment reason was altered or removed"
				}
			}
		}
		items[i] = it
	}
	return assemble(items)
}
