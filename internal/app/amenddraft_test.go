package app

import (
	"strings"
	"testing"

	"dfnotes-go/internal/services"
)

// An unfinished amendment is kept as an encrypted draft, comes back with its
// reason, is shown on the original note, never becomes a note by itself, and
// goes when the amendment is committed.
func TestAmendDraft(t *testing.T) {
	fx := newV2Fixture(t)
	a, caseID := fx.a, fx.caseID
	original, amendment := fx.notes[1], fx.notes[4] // note 5 amends note 2

	if d, err := a.GetAmendDraft(caseID, original.BlockID); err != nil || d != (services.AmendDraft{}) {
		t.Fatalf("no draft yet: %+v %v", d, err)
	}
	if err := a.SaveNoteDraft(caseID, fx.item, "an ordinary note in progress"); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveAmendDraft(caseID, original.BlockID, "wrong count", "imaged three times"); err != nil {
		t.Fatalf("save: %v", err)
	}
	d, err := a.GetAmendDraft(caseID, original.BlockID)
	if err != nil || d.Reason != "wrong count" || d.Content != "imaged three times" || d.UpdatedAt == "" {
		t.Fatalf("draft = %+v %v", d, err)
	}
	// Amending the amendment is amending the original: one draft for both.
	if d2, _ := a.GetAmendDraft(caseID, amendment.BlockID); d2 != d {
		t.Fatalf("draft by the amendment's id = %+v", d2)
	}
	// Stored encrypted, and not as a note.
	var body []byte
	if err := a.db.QueryRow(`SELECT encrypted_body FROM note_drafts WHERE evidence_item_id LIKE 'amend:%'`).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "imaged three times") || strings.Contains(string(body), "wrong count") {
		t.Fatal("the amendment draft is stored in the clear")
	}
	before, _ := fx.verdicts(t)
	if strings.Count(before, "verified") != 5 {
		t.Fatalf("a draft changed the chain: %s", before)
	}
	// The original's card is told; other notes are not.
	notes, err := a.ListEvidenceNotes(caseID, fx.item)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range notes {
		if (n.AmendDraftAt != "") != (n.BlockID == original.BlockID) {
			t.Errorf("note %d: amend_draft_at = %q", n.Sequence, n.AmendDraftAt)
		}
	}

	// A note of another case is refused.
	other, err := a.CreateCase(services.CreateCaseRequest{CaseNumber: "IR-OTHER", Title: "Other", NoCasePassword: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.noteService.UnlockCase(a.ctx, services.UnlockCaseRequest{CaseID: other.CaseID}); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveAmendDraft(other.CaseID, original.BlockID, "r", "t"); err == nil {
		t.Error("a draft was saved against a note of another case")
	}
	if _, err := a.GetAmendDraft(other.CaseID, original.BlockID); err == nil {
		t.Error("a draft was read through another case")
	}

	// Committing an ordinary note on the same evidence item leaves the
	// amendment draft alone, and committing the amendment leaves the note
	// draft alone and removes its own.
	if err := a.SaveNoteDraft(caseID, fx.item, "an ordinary note in progress"); err != nil {
		t.Fatal(err)
	}
	fx.commit(t, services.CommitNoteRequest{CaseID: caseID, EvidenceItemID: fx.item, Content: "another note on the item"})
	if d, _ := a.GetAmendDraft(caseID, original.BlockID); d.Content != "imaged three times" {
		t.Fatalf("an ordinary commit removed the amendment draft: %+v", d)
	}
	if err := a.SaveNoteDraft(caseID, fx.item, "typed after that"); err != nil {
		t.Fatal(err)
	}
	fx.commit(t, services.CommitNoteRequest{CaseID: caseID, Content: d.Content, AmendsBlockID: amendment.BlockID, Reason: d.Reason})
	if d, _ := a.GetAmendDraft(caseID, original.BlockID); d != (services.AmendDraft{}) {
		t.Fatalf("the amendment draft outlived its commit: %+v", d)
	}
	if nd, _ := a.GetNoteDraft(caseID, fx.item); nd.Content != "typed after that" {
		t.Fatalf("committing an amendment removed the note draft: %q", nd.Content)
	}

	// Discard, and saving nothing, both remove it.
	if err := a.SaveAmendDraft(caseID, original.BlockID, "again", "more"); err != nil {
		t.Fatal(err)
	}
	if err := a.DiscardAmendDraft(caseID, original.BlockID); err != nil {
		t.Fatal(err)
	}
	if d, _ := a.GetAmendDraft(caseID, original.BlockID); d != (services.AmendDraft{}) {
		t.Fatalf("discarded draft is still there: %+v", d)
	}
	a.SaveAmendDraft(caseID, original.BlockID, "again", "more")
	if err := a.SaveAmendDraft(caseID, original.BlockID, " ", ""); err != nil {
		t.Fatal(err)
	}
	if d, _ := a.GetAmendDraft(caseID, original.BlockID); d != (services.AmendDraft{}) {
		t.Fatalf("an emptied draft is still there: %+v", d)
	}

	// After a lock the draft is unreadable until login, then it is back.
	a.SaveAmendDraft(caseID, original.BlockID, "kept through a lock", "text")
	a.LockSession()
	if _, err := a.GetAmendDraft(caseID, original.BlockID); err == nil {
		t.Fatal("draft readable while locked")
	}
	if _, err := a.Login(services.LoginRequest{Password: "login-password"}); err != nil {
		t.Fatal(err)
	}
	if err := a.noteService.UnlockCase(a.ctx, services.UnlockCaseRequest{CaseID: caseID}); err != nil {
		t.Fatal(err)
	}
	if d, err := a.GetAmendDraft(caseID, original.BlockID); err != nil || d.Reason != "kept through a lock" {
		t.Fatalf("draft after unlock: %+v %v", d, err)
	}
}
