package verify

import (
	"crypto/ed25519"
	"fmt"
	"strings"
	"testing"
	"time"

	"dfnotes-go/internal/crypto"
	"dfnotes-go/internal/models"
)

const (
	mixedCase   = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	mixedAuthor = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

func mixedID(n int) string { return fmt.Sprintf("cccccccc-cccc-4ccc-8ccc-%012d", n) }

// mixedChain builds an upgraded case: v1 notes first, each linking to the
// text of the one before, then v2 notes, each linking to the whole record
// before it.
func mixedChain(t *testing.T, priv ed25519.PrivateKey, key []byte, v1, v2 int) []models.NoteBlock {
	t.Helper()
	var blocks []models.NoteBlock
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	prev := "genesis"
	for i := 1; i <= v1; i++ {
		b := makeBlock(t, priv, key, mixedID(i), mixedCase, fmt.Sprintf("old note %d", i), prev, at.Add(time.Duration(i)*time.Minute))
		b.AuthorID, b.PayloadVersion, b.Sequence = mixedAuthor, PayloadV1, i
		prev = b.ContentHash
		blocks = append(blocks, b)
	}
	for i := v1 + 1; i <= v1+v2; i++ {
		blocks = append(blocks, v2Block(t, priv, key, i, blocks, fmt.Sprintf("new note %d", i), at.Add(time.Duration(i)*time.Minute)))
	}
	return blocks
}

// v2Block signs a version 2 note that follows the blocks given.
func v2Block(t *testing.T, priv ed25519.PrivateKey, key []byte, seq int, before []models.NoteBlock, content string, at time.Time) models.NoteBlock {
	t.Helper()
	enc, err := crypto.Encrypt(key, []byte(content))
	if err != nil {
		t.Fatal(err)
	}
	b := models.NoteBlock{
		BlockID: mixedID(seq), CaseID: mixedCase, AuthorID: mixedAuthor, CreatedAt: at,
		ContentHash: crypto.HashContent([]byte(content)), EncryptedBody: enc,
		PayloadVersion: PayloadV2, Sequence: seq, PrevHash: "genesis",
	}
	if len(before) > 0 {
		b.PrevHash = RecordHashOf(before[len(before)-1])
	}
	payload, ok := PayloadFor(b)
	if !ok {
		t.Fatalf("note %d: payload fields not in form", seq)
	}
	b.Signature = crypto.Sign(priv, payload)
	return b
}

func verdictWords(res Result) string {
	var w []string
	for _, b := range res.Blocks {
		w = append(w, string(b.Verdict))
	}
	return strings.Join(w, " ")
}

func TestUpgradedCaseVerifies(t *testing.T) {
	pub, priv := testKeys(t)
	key := testCaseKey()
	blocks := mixedChain(t, priv, key, 3, 3)
	res := Chain(blocks, pub, decryptFunc(key))
	if !res.ChainIntact || res.TotalBlocks != 6 {
		t.Fatalf("upgraded case: %s", verdictWords(res))
	}
	for i, b := range res.Blocks {
		want := PayloadV1
		if i >= 3 {
			want = PayloadV2
		}
		if b.PayloadVersion != want {
			t.Errorf("note %d reported as version %d", i+1, b.PayloadVersion)
		}
	}
	// The first v2 note commits to the last v1 note's signature, not only
	// its text: a v1 note re-signed with the same text breaks the link.
	resigned := append([]models.NoteBlock(nil), blocks...)
	resigned[2] = makeBlock(t, priv, key, resigned[2].BlockID, mixedCase, "old note 3", resigned[2].PrevHash, resigned[2].CreatedAt.Add(time.Hour))
	res = Chain(resigned, pub, decryptFunc(key))
	if res.Blocks[2].Verdict != VerdictVerified || res.Blocks[3].Verdict != VerdictChainBreak {
		t.Fatalf("re-signed v1 note before a v2 note: %s", verdictWords(res))
	}
}

// A note made to look like an old-format note cannot be added after the
// case has moved to version 2, even when it is validly signed and linked by
// text the way version 1 notes are.
func TestVersion1NoteAfterVersion2IsTampered(t *testing.T) {
	pub, priv := testKeys(t)
	key := testCaseKey()
	blocks := mixedChain(t, priv, key, 2, 2)
	late := makeBlock(t, priv, key, mixedID(5), mixedCase, "slipped in", blocks[3].ContentHash, blocks[3].CreatedAt.Add(time.Minute))
	late.PayloadVersion, late.Sequence, late.AuthorID = PayloadV1, 5, mixedAuthor
	res := Chain(append(blocks, late), pub, decryptFunc(key))
	if res.ChainIntact || res.Blocks[4].Verdict != VerdictTampered || !strings.Contains(res.Blocks[4].Detail, "version 1 note follows a version 2 note") {
		t.Fatalf("downgrade: %s (%s)", verdictWords(res), res.Blocks[4].Detail)
	}
	for i := 0; i < 4; i++ {
		if res.Blocks[i].Verdict != VerdictVerified {
			t.Errorf("note %d: %s", i+1, res.Blocks[i].Verdict)
		}
	}
}

func TestVersion2PositionAndRemoval(t *testing.T) {
	pub, priv := testKeys(t)
	key := testCaseKey()
	blocks := mixedChain(t, priv, key, 0, 4)

	// A note removed from the middle: the next one no longer links.
	res := Chain(append(append([]models.NoteBlock(nil), blocks[:1]...), blocks[2:]...), pub, decryptFunc(key))
	if res.Blocks[0].Verdict != VerdictVerified || res.Blocks[1].Verdict != VerdictChainBreak {
		t.Fatalf("middle note removed: %s", verdictWords(res))
	}
	// Notes removed from the end still verify on their own; only the
	// receipt shows it. HasRecordAt is what the receipt checks use.
	full := Chain(blocks, pub, decryptFunc(key))
	count, head := full.Head()
	if count != 4 || head != RecordHashOf(blocks[3]) {
		t.Fatalf("head = %d %s", count, head)
	}
	short := Chain(blocks[:3], pub, decryptFunc(key))
	if !short.ChainIntact {
		t.Fatalf("shortened chain: %s", verdictWords(short))
	}
	if short.HasRecordAt(count, head) {
		t.Fatal("a shortened chain claims to hold the removed head")
	}
	if !full.HasRecordAt(3, RecordHashOf(blocks[2])) || full.HasRecordAt(3, RecordHashOf(blocks[3])) {
		t.Fatal("HasRecordAt does not match records by position")
	}
	// An unknown payload version never verifies.
	odd := append([]models.NoteBlock(nil), blocks...)
	odd[3].PayloadVersion = 3
	if res := Chain(odd, pub, decryptFunc(key)); res.Blocks[3].Verdict == VerdictVerified {
		t.Fatal("a note with an unknown payload version verified")
	}
}
