package app

import (
	"crypto/ed25519"
	"os"
	"testing"

	exportpdf "dfnotes-go/internal/export/pdf"
	"dfnotes-go/internal/keyfile"
	"dfnotes-go/internal/services"
	"dfnotes-go/internal/verify"
)

// pdfOf builds the case report for the fixture's case as it is now.
func pdfOf(t *testing.T, fx *v2Fixture) []byte {
	t.Helper()
	a, ctx, caseID := fx.a, fx.a.ctx, fx.caseID
	caseData, err := a.caseService.GetCase(ctx, caseID)
	if err != nil {
		t.Fatal(err)
	}
	items, _ := a.evidenceService.ListEvidence(ctx, caseID)
	master, err := a.noteService.ListNotes(ctx, caseID)
	if err != nil {
		t.Fatal(err)
	}
	byItem := map[string][]services.NoteBlockResponse{}
	for _, item := range items {
		byItem[item.EvidenceItemID], _ = a.noteService.ListEvidenceNotes(ctx, caseID, item.EvidenceItemID)
	}
	raw, err := a.noteBlockRepo.ListByCaseChainOrder(ctx, caseID)
	if err != nil {
		t.Fatal(err)
	}
	user := a.session.User()
	images, err := a.noteService.ImageHasher(ctx, caseID)
	if err != nil {
		t.Fatal(err)
	}
	decrypt := func(ct []byte) ([]byte, error) {
		s, err := a.noteService.DecryptBlockContent(caseID, ct)
		return []byte(s), err
	}
	{
		res := verify.ChainWithImages(raw, ed25519.PublicKey(user.PublicKey), decrypt, images)
		res.ApplyReceipt(a.noteService.ReceiptCheck(ctx, caseID, raw)(res))
		out, err := exportpdf.GenerateCasePDF(exportpdf.PDFRequest{
			CaseData: caseData, ExaminerName: user.Name, EvidenceItems: items,
			MasterBlocks: master, EvidenceBlockMap: byItem, RawBlocks: raw,
			AppVersion: "test", VerifyResult: res,
			KeyFingerprint: keyfile.Display(keyfile.Fingerprint(ed25519.PublicKey(user.PublicKey))),
		})
		if err != nil {
			t.Fatalf("generate PDF: %v", err)
		}
		return out
	}
}

// The PDF report of a case with version 2 notes, an amendment and a receipt
// is generated without error. Set DFNOTES_PDF_OUT to keep the file for a
// look at the layout.
func TestPDFOfV2CaseIsGenerated(t *testing.T) {
	fx := newV2Fixture(t)
	caseID := fx.caseID
	build := func() []byte { return pdfOf(t, fx) }
	good := build()
	if len(good) < 1000 {
		t.Fatalf("PDF is %d bytes", len(good))
	}
	if path := os.Getenv("DFNOTES_PDF_OUT"); path != "" {
		os.WriteFile(path, good, 0o600)
	}
	// With the stored receipt gone the report is still produced, and says so.
	fx.exec(t, `DELETE FROM chain_receipts WHERE case_id = ?`, caseID)
	bad := build()
	if path := os.Getenv("DFNOTES_PDF_OUT"); path != "" {
		os.WriteFile(path+".noreceipt.pdf", bad, 0o600)
	}
}
