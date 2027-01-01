package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dfnotes-go/internal/exportcheck"
	"dfnotes-go/internal/services"
)

// v2Export is an extracted export of the payload version 2 fixture plus the
// key file, for tests that alter the export and run the standalone checker.
type v2Export struct {
	t   *testing.T
	dir string
	key string
}

func exportV2(t *testing.T, fx *v2Fixture) *v2Export {
	t.Helper()
	key := filepath.Join(t.TempDir(), "key.json")
	if err := fx.a.writePublicKeyFile(key); err != nil {
		t.Fatal(err)
	}
	return &v2Export{t: t, dir: writeExportTree(t, fx.a, fx.caseID), key: key}
}

func (e *v2Export) check(receipts ...string) *exportcheck.Report {
	e.t.Helper()
	rep, err := exportcheck.Check(exportcheck.Options{ExportDir: e.dir, KeyFiles: []string{e.key}, ReceiptFiles: receipts})
	if err != nil {
		e.t.Fatalf("check: %v", err)
	}
	return rep
}

// editChain rewrites chain_verification.json through a generic map, so a
// test can change any field the way someone editing the file would.
func (e *v2Export) editChain(edit func(chain map[string]any, blocks []any) []any) {
	e.t.Helper()
	path := filepath.Join(e.dir, "chain_verification.json")
	data, err := os.ReadFile(path)
	if err != nil {
		e.t.Fatal(err)
	}
	var chain map[string]any
	if err := json.Unmarshal(data, &chain); err != nil {
		e.t.Fatal(err)
	}
	chain["blocks"] = edit(chain, chain["blocks"].([]any))
	out, _ := json.MarshalIndent(chain, "", "  ")
	if err := os.WriteFile(path, out, 0o600); err != nil {
		e.t.Fatal(err)
	}
}

// noteFile finds the exported .md file of a block.
func (e *v2Export) noteFile(blockID string) string {
	e.t.Helper()
	var found string
	filepath.WalkDir(e.dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".md") {
			if data, _ := os.ReadFile(p); strings.Contains(string(data), "block_id:            "+blockID) {
				found = p
			}
		}
		return nil
	})
	if found == "" {
		e.t.Fatalf("no note file for block %s", blockID)
	}
	return found
}

func (e *v2Export) imageFile(id string) string {
	e.t.Helper()
	m, _ := filepath.Glob(filepath.Join(e.dir, "attachments", id+".*"))
	if len(m) != 1 {
		e.t.Fatalf("image %s: %d files", id, len(m))
	}
	return m[0]
}

func TestCheckerOnV2Export(t *testing.T) {
	fx := newV2Fixture(t)
	e := exportV2(t, fx)
	rep := e.check()
	if rep.Verdict != exportcheck.Verified || rep.V2Notes != 5 || rep.V1Notes != 0 || !rep.Receipt.Present || !rep.Receipt.OK || rep.Receipt.NoteCount != 5 {
		t.Fatalf("genuine v2 export:\n%s", rep.Text())
	}
	text := rep.Text()
	for _, want := range []string{"Chain receipt", "chain of custody entries"} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	for _, bad := range []string{"Images in older notes", "Notes removed from the end. This export has no chain receipt"} {
		if strings.Contains(text, bad) {
			t.Errorf("report for an all-v2 export still says %q", bad)
		}
	}
}

// Each case alters a genuine export the way someone without the signing key
// could, and the checker must fail it.
func TestCheckerCatchesAlteredV2Export(t *testing.T) {
	last := func(blocks []any) map[string]any { return blocks[len(blocks)-1].(map[string]any) }
	cases := []struct {
		name string
		edit func(t *testing.T, fx *v2Fixture, e *v2Export)
		want string // text the report must carry
	}{
		{"image file swapped for another", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			data, _ := os.ReadFile(e.imageFile(fx.imgB))
			os.WriteFile(e.imageFile(fx.imgA), data, 0o600)
		}, "altered or swapped"},
		{"image file removed", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			os.Remove(e.imageFile(fx.imgB))
		}, "missing"},
		{"note refiled under another evidence item", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			e.editChain(func(_ map[string]any, b []any) []any { b[1].(map[string]any)["evidence_item_id"] = fx.other; return b })
		}, "signature invalid"},
		{"note refiled to Master Notes", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			e.editChain(func(_ map[string]any, b []any) []any { b[1].(map[string]any)["evidence_item_id"] = nil; return b })
		}, "signature invalid"},
		{"author changed", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			e.editChain(func(_ map[string]any, b []any) []any {
				b[0].(map[string]any)["author_id"] = "11111111-1111-4111-8111-111111111111"
				return b
			})
		}, "signature invalid"},
		{"export presented as another case", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			e.editChain(func(c map[string]any, b []any) []any { c["case_id"] = "22222222-2222-4222-8222-222222222222"; return b })
		}, ""},
		{"amendment reason reworded", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			e.editChain(func(_ map[string]any, b []any) []any { last(b)["amend_reason"] = "typo"; return b })
		}, "reason"},
		{"amendment link dropped", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			e.editChain(func(_ map[string]any, b []any) []any {
				last(b)["amends_block_id"], last(b)["amend_reason"], last(b)["reason_hash"] = "", "", ""
				return b
			})
		}, "signature invalid"},
		{"two notes with the same text swapped", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			e.editChain(func(_ map[string]any, b []any) []any { b[0], b[3] = b[3], b[0]; return b })
		}, ""},
		{"last note removed, receipt left", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			os.Remove(e.noteFile(fx.notes[4].BlockID))
			e.editChain(func(_ map[string]any, b []any) []any { return b[:4] })
		}, "receipt"},
		{"last note and the receipt removed", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			os.Remove(e.noteFile(fx.notes[4].BlockID))
			os.Remove(filepath.Join(e.dir, "chain_receipt.json"))
			e.editChain(func(_ map[string]any, b []any) []any { return b[:4] })
		}, "receipt"},
		{"receipt count lowered", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			p := filepath.Join(e.dir, "chain_receipt.json")
			data, _ := os.ReadFile(p)
			os.WriteFile(p, []byte(strings.Replace(string(data), `"note_count": 5`, `"note_count": 4`, 1)), 0o600)
		}, "receipt"},
		{"note marked as an old-format note", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			e.editChain(func(_ map[string]any, b []any) []any { last(b)["payload_version"] = 1; return b })
		}, ""},
		{"image list emptied", func(t *testing.T, fx *v2Fixture, e *v2Export) {
			e.editChain(func(_ map[string]any, b []any) []any { b[2].(map[string]any)["attachments_manifest"] = ""; return b })
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fx := newV2Fixture(t)
			e := exportV2(t, fx)
			c.edit(t, fx, e)
			rep := e.check()
			if rep.Verdict != exportcheck.Failed {
				t.Fatalf("altered export was not failed:\n%s", rep.Text())
			}
			if c.want != "" && !strings.Contains(rep.Text(), c.want) {
				t.Errorf("report does not mention %q:\n%s", c.want, rep.Text())
			}
		})
	}
}

// A receipt saved earlier and handed over separately: an export that still
// holds the note it names passes, and an export from before it fails.
func TestCheckerWithASeparatelySavedReceipt(t *testing.T) {
	fx := newV2Fixture(t)
	early := exportV2(t, fx) // five notes
	atFive := filepath.Join(t.TempDir(), "five.json")
	if err := fx.a.writeChainReceipt(fx.caseID, atFive); err != nil {
		t.Fatal(err)
	}
	fx.commit(t, services.CommitNoteRequest{CaseID: fx.caseID, Content: "a sixth note"})
	atSix := filepath.Join(t.TempDir(), "six.json")
	if err := fx.a.writeChainReceipt(fx.caseID, atSix); err != nil {
		t.Fatal(err)
	}
	late := exportV2(t, fx) // six notes

	rep := late.check(atFive, atSix)
	if rep.Verdict != exportcheck.Verified || len(rep.OutsideReceipts) != 2 || !rep.OutsideReceipts[0].OK || !rep.OutsideReceipts[1].OK {
		t.Fatalf("a later export should satisfy both receipts:\n%s", rep.Text())
	}
	if !strings.Contains(rep.Text(), "Notes removed after your receipt was written are caught") {
		t.Errorf("limits do not reflect the outside receipt:\n%s", rep.Text())
	}

	// The five-note export is genuine and consistent with its own receipt,
	// but the recipient holds proof that a sixth note existed.
	if rep := early.check(); rep.Verdict != exportcheck.Verified {
		t.Fatalf("the earlier export alone should verify:\n%s", rep.Text())
	}
	rep = early.check(atSix)
	if rep.Verdict != exportcheck.Failed || rep.OutsideReceipts[0].OK {
		t.Fatalf("an export missing a note the receipt records was not failed:\n%s", rep.Text())
	}

	// A receipt for another case, and an edited one, fail the check too.
	other := newV2Fixture(t)
	foreign := filepath.Join(t.TempDir(), "foreign.json")
	if err := other.a.writeChainReceipt(other.caseID, foreign); err != nil {
		t.Fatal(err)
	}
	if rep := late.check(foreign); rep.Verdict != exportcheck.Failed {
		t.Fatalf("a receipt from another installation was accepted:\n%s", rep.Text())
	}
	data, _ := os.ReadFile(atFive)
	edited := filepath.Join(t.TempDir(), "edited.json")
	os.WriteFile(edited, []byte(strings.Replace(string(data), `"note_count": 5`, `"note_count": 3`, 1)), 0o600)
	if rep := late.check(edited); rep.Verdict != exportcheck.Failed {
		t.Fatalf("an edited receipt was accepted:\n%s", rep.Text())
	}
}
