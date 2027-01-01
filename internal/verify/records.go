package verify

import (
	"crypto/ed25519"
	"regexp"
	"time"

	"dfnotes-go/internal/crypto"
)

// PayloadV1 is the signing payload every note has used so far: content hash,
// previous hash, commit time and block id (crypto.SigningPayload). An export
// labels each note with the version it was signed under. A missing label
// means 1, because exports written before the label existed are all version 1.
const PayloadV1 = 1

// CurrentPayloadVersion is the version the app signs new notes with.
const CurrentPayloadVersion = PayloadV1

// KnownPayloadVersion reports whether this build knows how to verify a note
// signed under version v. A note under an unknown version is never passed.
func KnownPayloadVersion(v int) bool {
	return v == PayloadV1
}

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
	// Content is the note text. HaveContent is false when the export holds no
	// usable note file for the record; NoContentDetail then says why.
	Content         []byte
	HaveContent     bool
	NoContentDetail string
}

var (
	reHash    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reBlockID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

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
			},
			contentHash:   r.ContentHash,
			prevHash:      r.PrevHash,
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
			payload := crypto.SigningPayload(r.ContentHash, r.PrevHash, t, r.BlockID)
			it.check.SignatureValid = crypto.Verify(pubKey, payload, r.Signature)
			if r.HaveContent {
				it.check.Decrypted = true
				it.check.HashChecked = true
				it.check.HashValid = crypto.HashContent(r.Content) == r.ContentHash
			}
		}
		items[i] = it
	}
	return assemble(items)
}
