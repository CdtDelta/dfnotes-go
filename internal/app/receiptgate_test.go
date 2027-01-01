package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"dfnotes-go/internal/models"
	"dfnotes-go/internal/services"
)

// wantRefused commits an ordinary note and requires the receipt refusal.
func wantRefused(t *testing.T, fx *v2Fixture, part string) {
	t.Helper()
	before, _ := fx.a.noteBlockRepo.ListByCaseChainOrder(fx.a.ctx, fx.caseID)
	_, err := fx.a.CommitNote(services.CommitNoteRequest{CaseID: fx.caseID, Content: "a note after the change"})
	var mismatch *services.ReceiptMismatchError
	if !errors.As(err, &mismatch) || !strings.HasPrefix(err.Error(), services.ReceiptMismatchPrefix) || !strings.Contains(err.Error(), part) {
		t.Fatalf("commit should be refused for the receipt (%q), got: %v", part, err)
	}
	after, _ := fx.a.noteBlockRepo.ListByCaseChainOrder(fx.a.ctx, fx.caseID)
	if len(after) != len(before) {
		t.Fatalf("a refused commit changed the case: %d notes, was %d", len(after), len(before))
	}
	if got, _ := fx.verdicts(t); !strings.HasSuffix(got, "receipt failed") {
		t.Fatalf("a refused commit changed the receipt result: %s", got)
	}
}

// A commit must not sign a new receipt over a chain the stored receipt does
// not match: that would hide what the old receipt shows.
func TestCommitRefusedWhenReceiptDoesNotMatch(t *testing.T) {
	cases := []struct {
		name   string
		break_ string
		part   string
	}{
		{"newest note removed", `DELETE FROM note_blocks WHERE sequence = 5`, "notes were removed from the end"},
		{"three newest notes removed", `DELETE FROM note_blocks WHERE sequence >= 3`, "notes were removed from the end"},
		{"receipt removed", `DELETE FROM chain_receipts`, "the chain receipt is missing"},
		{"receipt altered", `UPDATE chain_receipts SET note_count = 4`, "does not verify"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fx := newV2Fixture(t)
			fx.exec(t, c.break_)
			wantRefused(t, fx, c.part)
			// An amendment is a commit too.
			_, err := fx.a.CommitNote(services.CommitNoteRequest{CaseID: fx.caseID, Content: "amended", AmendsBlockID: fx.notes[0].BlockID, Reason: "why"})
			var mismatch *services.ReceiptMismatchError
			if !errors.As(err, &mismatch) {
				t.Fatalf("amendment should be refused too: %v", err)
			}
		})
	}
}

// The way forward: a signed record of the mismatch, after which the case
// takes notes again and the record stays in the chain.
func TestRecordReceiptMismatchThenContinue(t *testing.T) {
	fx := newV2Fixture(t)
	a := fx.a

	// Nothing to record while the receipt matches.
	if _, err := a.RecordReceiptMismatch(fx.caseID, "no reason"); err == nil || !strings.Contains(err.Error(), "no mismatch to record") {
		t.Fatalf("record with a matching receipt: %v", err)
	}
	// A note draft typed before the refusal must survive the record.
	if err := a.SaveNoteDraft(fx.caseID, "", "the note I was writing"); err != nil {
		t.Fatal(err)
	}

	fx.exec(t, `DELETE FROM note_blocks WHERE sequence >= 4`)
	wantRefused(t, fx, "records 5 notes but the case holds 3")

	if _, err := a.RecordReceiptMismatch(fx.caseID, "   "); err == nil || !strings.Contains(err.Error(), "explanation is required") {
		t.Fatalf("record without an explanation: %v", err)
	}
	rec, err := a.RecordReceiptMismatch(fx.caseID, "restored the backup\nof 2026-12-30 after a disk fault")
	if err != nil {
		t.Fatalf("record the mismatch: %v", err)
	}
	for _, want := range []string{
		services.MismatchRecordHeading,
		"the chain receipt records 5 notes but the case holds 3; notes were removed from the end",
		"Notes in the case before this entry: 3",
		"Examiner's explanation: restored the backup of 2026-12-30 after a disk fault",
	} {
		if !strings.Contains(rec.Content, want) {
			t.Errorf("record lacks %q:\n%s", want, rec.Content)
		}
	}
	if rec.Sequence != 4 || rec.EvidenceItemID != "" || rec.PayloadVersion != 2 {
		t.Errorf("record is note %d under %q, version %d", rec.Sequence, rec.EvidenceItemID, rec.PayloadVersion)
	}
	if draft, _ := a.GetNoteDraft(fx.caseID, ""); draft.Content != "the note I was writing" {
		t.Errorf("the note draft did not survive the record: %q", draft.Content)
	}

	// The case verifies again, takes notes again, and the record cannot be
	// taken back out without the chain showing it.
	if got, _ := fx.verdicts(t); got != "verified verified verified verified | receipt ok" {
		t.Fatalf("after the record: %s", got)
	}
	if _, err := a.RecordReceiptMismatch(fx.caseID, "again"); err == nil {
		t.Fatal("a second record was accepted with a matching receipt")
	}
	fx.commit(t, services.CommitNoteRequest{CaseID: fx.caseID, Content: "work continues"})
	if got, _ := fx.verdicts(t); got != "verified verified verified verified verified | receipt ok" {
		t.Fatalf("after continuing: %s", got)
	}
	fx.exec(t, `DELETE FROM note_blocks WHERE sequence = 4`)
	if got, _ := fx.verdicts(t); !strings.Contains(got, "chain_break") || !strings.HasSuffix(got, "receipt failed") {
		t.Fatalf("with the record removed: %s", got)
	}
}

// A case whose notes all predate v0.15.0 has no receipt and must still take
// its first new note without any of this.
func TestFirstNoteOfAnUpgradedCaseIsNotRefused(t *testing.T) {
	a, caseID := newTestApp(t)
	if _, err := a.Login(services.LoginRequest{Password: "login-password"}); err != nil {
		t.Fatal(err)
	}
	if err := a.noteService.UnlockCase(a.ctx, services.UnlockCaseRequest{CaseID: caseID}); err != nil {
		t.Fatal(err)
	}
	// An empty case has no receipt either.
	other, err := a.CreateCase(services.CreateCaseRequest{CaseNumber: "IR-EMPTY", Title: "Empty", NoCasePassword: true})
	if err != nil {
		t.Fatalf("create case: %v", err)
	}
	if err := a.noteService.UnlockCase(a.ctx, services.UnlockCaseRequest{CaseID: other.CaseID}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CommitNote(services.CommitNoteRequest{CaseID: other.CaseID, Content: "first"}); err != nil {
		t.Fatalf("first note of an empty case: %v", err)
	}

	// A version 1 note, as an older release left it: the trigger that keeps
	// older releases out is lifted for the insert.
	if _, err := a.db.Exec(`DROP TRIGGER note_blocks_refuse_old_release`); err != nil {
		t.Fatal(err)
	}
	user := a.session.User()
	old := &models.NoteBlock{
		BlockID: "dddddddd-dddd-4ddd-8ddd-dddddddddddd", CaseID: caseID, ContentHash: strings.Repeat("ab", 32),
		PrevHash: "genesis", Signature: make([]byte, 64), EncryptedBody: []byte("x"), AuthorID: user.UserID,
		CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), PayloadVersion: 1, Sequence: 1,
	}
	if err := a.noteBlockRepo.Create(a.ctx, old, nil, nil); err != nil {
		t.Fatalf("insert a version 1 note: %v", err)
	}
	first, err := a.CommitNote(services.CommitNoteRequest{CaseID: caseID, Content: "first note after the upgrade"})
	if err != nil {
		t.Fatalf("first new note of an upgraded case: %v", err)
	}
	if first.Sequence != 2 || first.PayloadVersion != 2 {
		t.Fatalf("first new note is %d, version %d", first.Sequence, first.PayloadVersion)
	}
	// From here the case has a receipt, and losing it is refused.
	if _, err := a.db.Exec(`DELETE FROM chain_receipts WHERE case_id = ?`, caseID); err != nil {
		t.Fatal(err)
	}
	var mismatch *services.ReceiptMismatchError
	if _, err := a.CommitNote(services.CommitNoteRequest{CaseID: caseID, Content: "next"}); !errors.As(err, &mismatch) {
		t.Fatalf("commit with the receipt gone: %v", err)
	}
}
