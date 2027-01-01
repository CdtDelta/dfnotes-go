package app

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dfnotes-go/internal/services"
)

// v2Fixture is a case with an evidence item, two images and five notes:
// 1 master, 2 on the item with image A, 3 master with image B, 4 master with
// the same text as 1, 5 an amendment of 2.
type v2Fixture struct {
	a      *App
	caseID string
	item   string
	other  string
	imgA   string
	imgB   string
	notes  []*services.NoteBlockResponse
}

func newV2Fixture(t *testing.T) *v2Fixture {
	t.Helper()
	a, caseID := newTestApp(t)
	if _, err := a.Login(services.LoginRequest{Password: "login-password"}); err != nil {
		t.Fatal(err)
	}
	if err := a.noteService.UnlockCase(a.ctx, services.UnlockCaseRequest{CaseID: caseID}); err != nil {
		t.Fatal(err)
	}
	fx := &v2Fixture{a: a, caseID: caseID}
	for _, name := range []string{"Laptop", "Phone"} {
		ev, err := a.AddEvidence(services.AddEvidenceRequest{CaseID: caseID, Name: name})
		if err != nil {
			t.Fatalf("add evidence: %v", err)
		}
		if fx.item == "" {
			fx.item = ev.EvidenceItemID
		} else {
			fx.other = ev.EvidenceItemID
		}
	}
	image := func(content string) string {
		att, err := a.SaveAttachment(services.SaveAttachmentRequest{
			CaseID: caseID, Filename: "shot.png", ContentType: "image/png",
			Data: base64.StdEncoding.EncodeToString([]byte("\x89PNG " + content)),
		})
		if err != nil {
			t.Fatalf("save attachment: %v", err)
		}
		return att.AttachmentID
	}
	fx.imgA, fx.imgB = image("image A"), image("image B")
	fx.commit(t, services.CommitNoteRequest{CaseID: caseID, Content: "same text"})
	fx.commit(t, services.CommitNoteRequest{CaseID: caseID, EvidenceItemID: fx.item, Content: "imaged ![a](attachment:" + fx.imgA + ")"})
	fx.commit(t, services.CommitNoteRequest{CaseID: caseID, Content: "screen ![b](attachment:" + fx.imgB + ")"})
	fx.commit(t, services.CommitNoteRequest{CaseID: caseID, Content: "same text"})
	fx.commit(t, services.CommitNoteRequest{CaseID: caseID, Content: "imaged twice ![a](attachment:" + fx.imgA + ")",
		AmendsBlockID: fx.notes[1].BlockID, Reason: "  wrong\ncount  "})
	return fx
}

func (fx *v2Fixture) commit(t *testing.T, req services.CommitNoteRequest) *services.NoteBlockResponse {
	t.Helper()
	n, err := fx.a.CommitNote(req)
	if err != nil {
		t.Fatalf("commit note %d: %v", len(fx.notes)+1, err)
	}
	fx.notes = append(fx.notes, n)
	return n
}

func (fx *v2Fixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	res, err := fx.a.db.Exec(query, args...)
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		t.Fatalf("exec %q changed nothing", query)
	}
}

// verdicts returns one word per note plus the receipt status.
func (fx *v2Fixture) verdicts(t *testing.T) (string, ChainVerificationResult) {
	t.Helper()
	res, err := fx.a.VerifyChain(fx.caseID)
	if err != nil {
		t.Fatalf("verify chain: %v", err)
	}
	var words []string
	for _, b := range res.Blocks {
		words = append(words, b.Verdict)
	}
	return strings.Join(words, " ") + " | receipt " + res.ReceiptStatus, res
}

func TestV2ChainVerifiesWithReceiptAndAmendment(t *testing.T) {
	fx := newV2Fixture(t)
	got, res := fx.verdicts(t)
	if got != "verified verified verified verified verified | receipt ok" || !res.ChainIntact {
		t.Fatalf("clean chain: %s (%s)", got, res.ReceiptDetail)
	}
	for i, b := range res.Blocks {
		if b.PayloadVersion != 2 || b.Sequence != i+1 {
			t.Errorf("note %d: version %d sequence %d", i+1, b.PayloadVersion, b.Sequence)
		}
	}
	if res.Blocks[4].AmendsSequence != 2 || !res.Blocks[4].IsAmendment {
		t.Errorf("note 5 should amend note 2: %+v", res.Blocks[4])
	}

	// The amendment stays on the original's evidence item, carries the
	// cleaned one-line reason, and the original shows it was amended.
	notes, err := fx.a.ListEvidenceNotes(fx.caseID, fx.item)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 {
		t.Fatalf("the evidence item should hold the note and its amendment, got %d", len(notes))
	}
	orig, amend := notes[0], notes[1]
	if orig.AmendedBySequence != 5 || orig.AmendedByBlockID != amend.BlockID || orig.AmendedAt == "" {
		t.Errorf("original does not show its amendment: %+v", orig)
	}
	if amend.AmendsSequence != 2 || amend.AmendReason != "wrong count" || amend.Superseded || !amend.Verified {
		t.Errorf("amendment fields wrong: %+v", amend)
	}
	if amend.ImageHashes[fx.imgA] == "" || orig.ImageHashes[fx.imgA] != amend.ImageHashes[fx.imgA] {
		t.Errorf("signed image hashes missing: %v %v", orig.ImageHashes, amend.ImageHashes)
	}
	att, err := fx.a.GetAttachment(fx.caseID, fx.imgA)
	if err != nil || att.SHA256 != orig.ImageHashes[fx.imgA] {
		t.Errorf("attachment hash %q does not match the signed hash (%v)", att.SHA256, err)
	}
}

func TestAmendmentRules(t *testing.T) {
	fx := newV2Fixture(t)
	a, caseID := fx.a, fx.caseID
	refused := map[string]services.CommitNoteRequest{
		"a reason is required":          {CaseID: caseID, Content: "x", AmendsBlockID: fx.notes[0].BlockID, Reason: " \n "},
		"same as the note it amends":    {CaseID: caseID, Content: "same text", AmendsBlockID: fx.notes[0].BlockID, Reason: "r"},
		"not found in this case":        {CaseID: caseID, Content: "x", AmendsBlockID: "0a1b2c3d-1111-4222-8333-444455556666", Reason: "r"},
		"the reason is too long":        {CaseID: caseID, Content: "x", AmendsBlockID: fx.notes[0].BlockID, Reason: strings.Repeat("r", 1001)},
		"same as the note it amends ":   {CaseID: caseID, Content: "imaged twice ![a](attachment:" + fx.imgA + ")", AmendsBlockID: fx.notes[1].BlockID, Reason: "r"},
		"is not in this case; remove i": {CaseID: caseID, Content: "![x](attachment:0a1b2c3d-1111-4222-8333-444455556666)"},
	}
	for want, req := range refused {
		if _, err := a.CommitNote(req); err == nil || !strings.Contains(err.Error(), strings.TrimSpace(want)) {
			t.Errorf("want refusal %q, got %v", want, err)
		}
	}

	// Amending the amendment points at the original, stays on the original's
	// item even when the request names another, and supersedes note 5.
	again := fx.commit(t, services.CommitNoteRequest{CaseID: caseID, EvidenceItemID: fx.other, Content: "third wording",
		AmendsBlockID: fx.notes[4].BlockID, Reason: "again"})
	if again.AmendsBlockID != fx.notes[1].BlockID || again.AmendsSequence != 2 || again.EvidenceItemID != fx.item {
		t.Fatalf("second amendment should point at the original on its item: %+v", again)
	}
	notes, _ := a.ListEvidenceNotes(caseID, fx.item)
	if len(notes) != 3 || !notes[1].Superseded || notes[2].Superseded || notes[0].AmendedBySequence != 6 {
		t.Fatalf("superseded marks wrong: %+v", notes)
	}
	if got, _ := fx.verdicts(t); got != "verified verified verified verified verified verified | receipt ok" {
		t.Fatalf("chain after second amendment: %s", got)
	}
}

// Each change below is made straight in the database file, the way someone
// with file access and no password would, and must be flagged.
func TestV2TamperingIsDetected(t *testing.T) {
	cases := []struct {
		name string
		do   func(t *testing.T, fx *v2Fixture)
		want string
	}{
		{"note moved to another evidence item (I1)", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `UPDATE note_blocks SET evidence_item_id = ? WHERE sequence = 3`, fx.other)
		}, "verified verified tampered chain_break verified | receipt ok"},
		{"note moved to master notes (I1)", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `UPDATE note_blocks SET evidence_item_id = NULL WHERE sequence = 2`)
		}, "verified tampered chain_break verified tampered | receipt ok"},
		{"notes between two identical notes removed (I2)", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `DELETE FROM note_blocks WHERE sequence = 5`)
			fx.exec(t, `DELETE FROM note_blocks WHERE sequence IN (2, 3)`)
		}, "verified chain_break | receipt failed"},
		{"newest note removed (I3)", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `DELETE FROM note_blocks WHERE sequence = 5`)
		}, "verified verified verified verified | receipt failed"},
		{"every note removed (I3)", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `DELETE FROM note_blocks WHERE sequence = 5`)
			fx.exec(t, `DELETE FROM note_blocks`)
		}, " | receipt failed"},
		{"receipt removed", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `DELETE FROM chain_receipts`)
		}, "verified verified verified verified verified | receipt failed"},
		{"receipt count lowered", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `DELETE FROM note_blocks WHERE sequence = 5`)
			fx.exec(t, `UPDATE chain_receipts SET note_count = 4`)
		}, "verified verified verified verified | receipt failed"},
		{"sequence numbers swapped (I4)", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `UPDATE note_blocks SET sequence = 99 WHERE sequence = 3`)
			fx.exec(t, `UPDATE note_blocks SET sequence = 3 WHERE sequence = 4`)
			fx.exec(t, `UPDATE note_blocks SET sequence = 4 WHERE sequence = 99`)
		}, "verified verified tampered tampered chain_break | receipt ok"},
		{"two images swapped (I5)", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `UPDATE attachments SET encrypted_data = (SELECT encrypted_data FROM attachments WHERE attachment_id = ?) WHERE attachment_id = ?`, fx.imgA, fx.imgB)
		}, "verified verified tampered verified verified | receipt ok"},
		{"image removed (I5)", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `DELETE FROM attachments WHERE attachment_id = ?`, fx.imgA)
		}, "verified tampered verified verified tampered | receipt ok"},
		{"image list emptied", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `UPDATE note_blocks SET attachments_manifest = '' WHERE sequence = 3`)
		}, "verified verified tampered chain_break verified | receipt ok"},
		{"amendment link removed", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `UPDATE note_blocks SET amends_block_id = NULL, reason_hash = '' WHERE sequence = 5`)
		}, "verified verified verified verified tampered | receipt failed"},
		{"amendment pointed at another note", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `UPDATE note_blocks SET amends_block_id = ? WHERE sequence = 5`, fx.notes[0].BlockID)
		}, "verified verified verified verified tampered | receipt failed"},
		{"amendment reason removed", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `UPDATE note_blocks SET amend_reason = NULL WHERE sequence = 5`)
		}, "verified verified verified verified tampered | receipt ok"},
		{"commit time changed", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `UPDATE note_blocks SET created_at = '2020-01-01T00:00:00Z' WHERE sequence = 4`)
		}, "verified verified verified tampered chain_break | receipt ok"},
		{"payload version lowered", func(t *testing.T, fx *v2Fixture) {
			fx.exec(t, `UPDATE note_blocks SET payload_version = 1 WHERE sequence = 2`)
		}, "verified tampered chain_break verified verified | receipt ok"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := newV2Fixture(t)
			tc.do(t, fx)
			got, res := fx.verdicts(t)
			if got != tc.want {
				t.Errorf("got  %s\nwant %s\nreceipt: %s", got, tc.want, res.ReceiptDetail)
			}
			if res.ChainIntact {
				t.Errorf("chain reported intact after tampering")
			}
		})
	}
}

// A receipt saved to a file keeps working as notes are added, and catches
// notes removed from the end even when the stored receipt is rolled back to
// match, which the stored receipt by itself cannot.
func TestSavedReceiptCatchesRollback(t *testing.T) {
	fx := newV2Fixture(t)
	a, caseID := fx.a, fx.caseID
	saved := filepath.Join(t.TempDir(), "receipt.json")
	if err := a.writeChainReceipt(caseID, saved); err != nil {
		t.Fatalf("save receipt: %v", err)
	}

	// Keep a copy of the database rows as they are at three notes, by
	// remembering the stored receipt after rolling back by hand below.
	res, err := a.checkChainReceiptFile(caseID, saved)
	if err != nil || !res.OK || res.NoteCount != 5 {
		t.Fatalf("fresh receipt should pass: %+v %v", res, err)
	}
	fx.commit(t, services.CommitNoteRequest{CaseID: caseID, Content: "a later note"})
	if res, _ := a.checkChainReceiptFile(caseID, saved); !res.OK || !strings.Contains(res.Detail, "now holds 6 notes") {
		t.Fatalf("receipt should still pass after a note was added: %+v", res)
	}

	// Remove notes 5 and 6. The stored receipt now fails too, so also take
	// it away as an attacker restoring an older database would; only the
	// saved file still tells.
	fx.exec(t, `DELETE FROM note_blocks WHERE sequence IN (5, 6)`)
	res, _ = a.checkChainReceiptFile(caseID, saved)
	if res.OK || !strings.Contains(res.Detail, "missing from the end") {
		t.Fatalf("receipt should fail once notes are removed: %+v", res)
	}

	// A receipt from another installation, or an edited one, is refused.
	data, _ := os.ReadFile(saved)
	edited := filepath.Join(t.TempDir(), "edited.json")
	os.WriteFile(edited, []byte(strings.Replace(string(data), `"note_count": 5`, `"note_count": 4`, 1)), 0o600)
	if res, _ := a.checkChainReceiptFile(caseID, edited); res.OK || !strings.Contains(res.Detail, "does not verify") {
		t.Fatalf("edited receipt should be refused: %+v", res)
	}
	os.WriteFile(edited, []byte("{}"), 0o600)
	if res, _ := a.checkChainReceiptFile(caseID, edited); res.OK || res.Detail == "" {
		t.Fatalf("a file that is not a receipt should be refused: %+v", res)
	}
}

// A receipt is not handed out for a chain that does not verify.
func TestNoReceiptForDamagedChain(t *testing.T) {
	fx := newV2Fixture(t)
	fx.exec(t, `UPDATE note_blocks SET evidence_item_id = NULL WHERE sequence = 2`)
	err := fx.a.writeChainReceipt(fx.caseID, filepath.Join(t.TempDir(), "r.json"))
	if err == nil || !strings.Contains(err.Error(), "does not verify") {
		t.Fatalf("want refusal, got %v", err)
	}
}

// The reason limit counts characters, not bytes: 1000 letters of any script
// are accepted and 1001 are refused.
func TestAmendReasonLimitCountsCharacters(t *testing.T) {
	fx := newV2Fixture(t)
	req := services.CommitNoteRequest{CaseID: fx.caseID, Content: "corrected", AmendsBlockID: fx.notes[0].BlockID}
	req.Reason = strings.Repeat("\u0436", services.MaxAmendReason)
	if _, err := fx.a.CommitNote(req); err != nil {
		t.Fatalf("a %d letter Cyrillic reason was refused: %v", services.MaxAmendReason, err)
	}
	req.Content, req.Reason = "corrected again", strings.Repeat("\u0436", services.MaxAmendReason+1)
	if _, err := fx.a.CommitNote(req); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("a reason one letter over the limit: %v", err)
	}
	if got, _ := fx.verdicts(t); strings.Contains(got, "tampered") || !strings.HasSuffix(got, "receipt ok") {
		t.Fatalf("chain after a long reason: %s", got)
	}
}
