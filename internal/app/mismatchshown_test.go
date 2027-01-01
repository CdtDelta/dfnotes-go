package app

import (
	"os"
	"strings"
	"testing"

	"dfnotes-go/internal/exportcheck"
	"dfnotes-go/internal/services"
	"dfnotes-go/internal/verify"
)

// A recorded mismatch leaves the chain intact, so the result alone would
// hide it. Every place that shows a result must name the record beside it.
func TestRecordedMismatchIsShownBesideTheResult(t *testing.T) {
	fx := newV2Fixture(t)
	a := fx.a

	before, err := a.VerifyChain(fx.caseID)
	if err != nil || len(before.MismatchNotes) != 0 || before.MismatchNotice != "" {
		t.Fatalf("a case with no record names one: %v %+v", err, before.MismatchNotes)
	}
	if rep := exportV2(t, fx).check(); len(rep.MismatchNotes) != 0 || strings.Contains(rep.Text(), "MISMATCH RECORDED") {
		t.Fatalf("checker names a record in a case with none:\n%s", rep.Text())
	}

	fx.exec(t, `DELETE FROM note_blocks WHERE sequence = 5`)
	if _, err := a.RecordReceiptMismatch(fx.caseID, "restored an older backup"); err != nil {
		t.Fatal(err)
	}
	fx.commit(t, services.CommitNoteRequest{CaseID: fx.caseID, Content: "work continues"})
	const sentence = "Note 5 records a chain receipt mismatch. It says: the chain receipt records 5 notes but the case holds 4; notes were removed from the end. Read it."

	// The app's Chain Verification tab.
	res, err := a.VerifyChain(fx.caseID)
	if err != nil {
		t.Fatal(err)
	}
	if !res.ChainIntact || res.ReceiptStatus != verify.ReceiptOK {
		t.Fatalf("the result itself must stay intact: %+v", res)
	}
	if len(res.MismatchNotes) != 1 || res.MismatchNotes[0] != sentence || res.MismatchNotice != verify.MismatchRecordsNotice {
		t.Fatalf("tab: %q / %q", res.MismatchNotes, res.MismatchNotice)
	}
	for _, row := range res.Blocks {
		if row.MismatchRecord != (row.Sequence == 5) {
			t.Errorf("row %d mismatch_record = %v", row.Sequence, row.MismatchRecord)
		}
	}

	// The checker: still VERIFIED, with the record right under the result.
	rep := exportV2(t, fx).check()
	text := rep.Text()
	if rep.Verdict != exportcheck.Verified {
		t.Fatalf("checker verdict changed:\n%s", text)
	}
	if len(rep.MismatchNotes) != 1 || rep.MismatchNotes[0] != sentence {
		t.Fatalf("checker notes: %q", rep.MismatchNotes)
	}
	head, _, _ := strings.Cut(text, "Checked at:")
	if !strings.Contains(head, "CHAIN RECEIPT MISMATCH RECORDED") || !strings.Contains(head, "the case holds 4") {
		t.Errorf("the record is not next to the result:\n%s", head)
	}
	if !strings.Contains(text, "What happened before a chain receipt mismatch record") {
		t.Errorf("limits do not mention the record:\n%s", text)
	}

	// A note someone typed with the same heading is named too, as what the
	// note says; only the first line counts.
	fx.commit(t, services.CommitNoteRequest{CaseID: fx.caseID, Content: verify.MismatchRecordHeading + "\n\ntyped by hand"})
	fx.commit(t, services.CommitNoteRequest{CaseID: fx.caseID, Content: "I mention a " + verify.MismatchRecordHeading + " here"})
	res, _ = a.VerifyChain(fx.caseID)
	if len(res.MismatchNotes) != 2 || res.MismatchNotes[1] != "Note 7 is headed as a chain receipt mismatch record. Read it." {
		t.Fatalf("typed heading: %q", res.MismatchNotes)
	}

	// The report is produced; its text is checked by hand (DFNOTES_PDF_OUT).
	pdf := pdfOf(t, fx)
	if len(pdf) < 1000 {
		t.Fatalf("PDF is %d bytes", len(pdf))
	}
	if path := os.Getenv("DFNOTES_PDF_OUT"); path != "" {
		os.WriteFile(path+".mismatch.pdf", pdf, 0o600)
	}
}

// A note missing from inside the case cannot be continued past, by a note
// or by a mismatch record, and the message has to say what can be done.
func TestNoteMissingFromInsideTheCaseSaysWhatToDo(t *testing.T) {
	fx := newV2Fixture(t)
	fx.exec(t, `DELETE FROM note_blocks WHERE sequence = 3`)
	_, commitErr := fx.a.CommitNote(services.CommitNoteRequest{CaseID: fx.caseID, Content: "next"})
	_, recordErr := fx.a.RecordReceiptMismatch(fx.caseID, "why")
	for name, err := range map[string]error{"commit": commitErr, "record": recordErr} {
		if err == nil {
			t.Fatalf("%s was accepted", name)
		}
		for _, want := range []string{"a note is missing from inside this case", "holds 4 notes and the last one is numbered 5", "Run Verify Chain", "cannot be continued by recording a mismatch", "restore a backup"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s message lacks %q: %v", name, want, err)
			}
		}
	}
	if blocks, _ := fx.a.noteBlockRepo.ListByCaseChainOrder(fx.a.ctx, fx.caseID); len(blocks) != 4 {
		t.Fatalf("the case changed: %d notes", len(blocks))
	}
}
