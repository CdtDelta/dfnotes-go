package verify

import (
	"fmt"
	"testing"
	"time"

	"dfnotes-go/internal/crypto"
	"dfnotes-go/internal/models"
)

// recordsFixture builds a three-note chain both ways: as database blocks and
// as the records an export would list for them.
func recordsFixture(t *testing.T) ([]models.NoteBlock, []Record, []byte, func() ([]byte, []byte)) {
	t.Helper()
	pub, priv := testKeys(t)
	key := testCaseKey()
	at := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	texts := []string{"first note", "second note\nwith two lines", "third note"}
	var blocks []models.NoteBlock
	var recs []Record
	prev := "genesis"
	for i, text := range texts {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1)
		b := makeBlock(t, priv, key, id, "case1", text, prev, at.Add(time.Duration(i)*time.Minute))
		blocks = append(blocks, b)
		recs = append(recs, Record{
			BlockID:        id,
			CommittedAt:    b.CreatedAt.Format(time.RFC3339),
			ContentHash:    b.ContentHash,
			PrevHash:       b.PrevHash,
			Signature:      b.Signature,
			PayloadVersion: PayloadV1,
			Content:        []byte(text),
			HaveContent:    true,
		})
		prev = b.ContentHash
	}
	return blocks, recs, key, func() ([]byte, []byte) { return pub, priv }
}

// The two entry points must agree: what the app says about a chain and what
// the checker says about the same chain read from an export.
func TestRecordsAgreesWithChain(t *testing.T) {
	blocks, recs, key, keys := recordsFixture(t)
	pub, _ := keys()

	compare := func(name string) {
		t.Helper()
		fromDB := Chain(blocks, pub, decryptFunc(key))
		fromExport := Records(recs, pub)
		if fromDB.ChainIntact != fromExport.ChainIntact || fromDB.FailedBlocks != fromExport.FailedBlocks || fromDB.FirstFailureSeq != fromExport.FirstFailureSeq {
			t.Fatalf("%s: summary differs: db %+v, export %+v", name, fromDB, fromExport)
		}
		for i := range fromDB.Blocks {
			d, e := fromDB.Blocks[i], fromExport.Blocks[i]
			if d.Verdict != e.Verdict || d.HashValid != e.HashValid || d.SignatureValid != e.SignatureValid || d.LinkValid != e.LinkValid || d.IsGenesis != e.IsGenesis || d.Sequence != e.Sequence {
				t.Errorf("%s: block %d differs: db %+v, export %+v", name, i+1, d, e)
			}
		}
	}
	compare("clean")
	if res := Records(recs, pub); !res.ChainIntact || res.TotalBlocks != 3 {
		t.Fatalf("clean export not intact: %+v", res)
	}

	// The same edit made to both forms gives the same verdicts.
	blocks[1].PrevHash, recs[1].PrevHash = blocks[2].ContentHash, blocks[2].ContentHash
	compare("previous hash edited")
	blocks[1].PrevHash, recs[1].PrevHash = blocks[0].ContentHash, blocks[0].ContentHash

	blocks, recs = append(blocks[:1], blocks[2:]...), append(recs[:1], recs[2:]...)
	compare("middle note removed")
}

func TestRecordsVerdicts(t *testing.T) {
	_, clean, _, keys := recordsFixture(t)
	pub, _ := keys()
	otherPub, otherPriv := testKeys(t)

	fresh := func() []Record { return append([]Record(nil), clean...) }
	verdicts := func(recs []Record, key []byte) []Verdict {
		var out []Verdict
		for _, b := range Records(recs, key).Blocks {
			out = append(out, b.Verdict)
		}
		return out
	}
	expect := func(name string, got []Verdict, want ...Verdict) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	ok, bad, brk, cannot := VerdictVerified, VerdictTampered, VerdictChainBreak, VerdictCannotVerify

	r := fresh()
	r[1].Content = []byte("second note\nwith two lines.")
	expect("text edited", verdicts(r, pub), ok, bad, ok)

	r = fresh()
	r[2].HaveContent = false
	expect("note file missing", verdicts(r, pub), ok, ok, bad)

	expect("wrong key", verdicts(fresh(), otherPub), bad, bad, bad)

	r = fresh()
	expect("last note removed", verdicts(r[:2], pub), ok, ok)

	// Every note re-signed with another key verifies under that key and
	// fails under the examiner's. Which key is trusted is the caller's job.
	r = fresh()
	for i := range r {
		ts, _ := time.Parse(time.RFC3339, r[i].CommittedAt)
		r[i].Signature = crypto.Sign(otherPriv, crypto.SigningPayload(r[i].ContentHash, r[i].PrevHash, ts, r[i].BlockID))
	}
	expect("re-signed, examiner key", verdicts(r, pub), bad, bad, bad)
	expect("re-signed, signer key", verdicts(r, otherPub), ok, ok, ok)

	r = fresh()
	r[1].PayloadVersion = 99
	expect("unknown payload version", verdicts(r, pub), ok, cannot, ok)

	r = fresh()
	r[1].PayloadVersion = 0
	expect("payload version zero", verdicts(r, pub), ok, cannot, ok)

	// A second spelling of the same instant is refused, not normalized.
	for name, ts := range map[string]string{
		"offset":     "2026-12-31T11:01:00+01:00",
		"fraction":   "2026-12-31T10:01:00.000Z",
		"lower case": "2026-12-31t10:01:00z",
		"not a time": "yesterday",
	} {
		r = fresh()
		r[1].CommittedAt = ts
		expect("commit time "+name, verdicts(r, pub), ok, cannot, ok)
	}

	// A separator byte inside a field must not be able to shift the payload.
	r = fresh()
	r[1].BlockID = r[1].BlockID + "\x1f"
	expect("separator in block id", verdicts(r, pub), ok, cannot, ok)
	r = fresh()
	r[1].ContentHash = r[1].ContentHash[:32] + "\x1f" + r[1].ContentHash[33:]
	expect("separator in content hash", verdicts(r, pub), ok, cannot, brk)
	r = fresh()
	r[1].ContentHash = "ABCDEF" + r[1].ContentHash[6:]
	expect("upper case hash", verdicts(r, pub), ok, cannot, brk)
	r = fresh()
	r[1].Signature = r[1].Signature[:63]
	expect("short signature", verdicts(r, pub), ok, cannot, ok)

	res := Records(nil, pub)
	if !res.ChainIntact || res.TotalBlocks != 0 {
		t.Errorf("empty: %+v", res)
	}
}
