package exportcheck

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dfnotes-go/internal/keyfile"
)

// The fixture writes an export the way the app's format is documented, with
// code that shares nothing with internal/export. The test in internal/app
// checks a tree the app itself wrote.

const (
	itemA = "aaaaaaaa-0000-4000-8000-000000000001"
	sep   = "\x1f"
)

type fxNote struct {
	id, item, text, at string
	hash, prev         string
	sig                []byte
	file               string
}

type fixture struct {
	t     *testing.T
	dir   string
	priv  ed25519.PrivateKey
	pub   ed25519.PublicKey
	notes []*fxNote
	// chain is the decoded chain file, edited by tests before write().
	chain map[string]any
}

func keyPair(seed byte) (ed25519.PublicKey, ed25519.PrivateKey) {
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
	return priv.Public().(ed25519.PublicKey), priv
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	fx := &fixture{t: t, dir: t.TempDir()}
	fx.pub, fx.priv = keyPair(1)
	texts := []struct{ item, text string }{
		{"", "Case opened.\n\nImage: ![shot](attachment:bbbbbbbb-0000-4000-8000-000000000001)"},
		{itemA, "Laptop imaged.\n-->\n\nA line that looks like the end of a header."},
		{"", ""},
		{itemA, "Ends with a line break.\n"},
	}
	prev := "genesis"
	for i, n := range texts {
		sum := sha256.Sum256([]byte(n.text))
		note := &fxNote{
			id:   fmt.Sprintf("cccccccc-0000-4000-8000-%012d", i+1),
			item: n.item, text: n.text,
			at:   time.Date(2026, 12, 31, 10, i, 0, 0, time.UTC).Format(time.RFC3339),
			hash: hex.EncodeToString(sum[:]), prev: prev,
		}
		fx.sign(note, fx.priv)
		prev = note.hash
		fx.notes = append(fx.notes, note)
	}
	perFolder := map[string]int{}
	for _, n := range fx.notes {
		folder := "master_notes"
		if n.item != "" {
			folder = "evidence/" + n.item + "_Laptop"
		}
		perFolder[folder]++
		n.file = fmt.Sprintf("%s/block_%03d_%s.md", folder, perFolder[folder], strings.NewReplacer("-", "", ":", "").Replace(n.at))
		fx.writeNote(n)
	}
	fx.put("evidence/"+itemA+"_Laptop/metadata.json", []byte("{}"))

	image := []byte("\x89PNG fixture")
	sum := sha256.Sum256(image)
	fx.put("attachments/bbbbbbbb-0000-4000-8000-000000000001.png", image)
	fx.putJSON("attachments/index.json", map[string]any{
		"format_version": 1, "exported_at": "2026-12-31T11:00:00Z", "count": 1,
		"attachments": []any{map[string]any{
			"attachment_id": "bbbbbbbb-0000-4000-8000-000000000001", "file": "bbbbbbbb-0000-4000-8000-000000000001.png",
			"original_filename": "shot.png", "content_type": "image/png", "size_bytes": len(image),
			"sha256": hex.EncodeToString(sum[:]), "referenced_by": []string{fx.notes[0].id},
		}},
		"missing": []any{},
	})
	fx.put("README.txt", []byte("readme"))
	fx.put("audit_log.json", []byte("[]"))
	fx.rebuildChain()
	fx.write()
	return fx
}

func (fx *fixture) sign(n *fxNote, priv ed25519.PrivateKey) {
	n.sig = ed25519.Sign(priv, []byte(n.hash+sep+n.prev+sep+n.at+sep+n.id))
}

func (fx *fixture) put(rel string, data []byte) {
	fx.t.Helper()
	p := filepath.Join(fx.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		fx.t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		fx.t.Fatal(err)
	}
}

func (fx *fixture) putJSON(rel string, v any) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fx.t.Fatal(err)
	}
	fx.put(rel, data)
}

func (fx *fixture) writeNote(n *fxNote) {
	item := n.item
	if item == "" {
		item = "master_notes"
	}
	fx.put(n.file, []byte(fmt.Sprintf("<!--\ndfnotes-go Block Record\nblock_id:            %s\ncase_id:             case\nevidence_item_id:    %s\ncommitted_at:        %s\ncontent_hash:        %s\nprevious_block_hash: %s\nexaminer:            user\n-->\n\n%s\n",
		n.id, item, n.at, n.hash, n.prev, n.text)))
}

func (fx *fixture) rebuildChain() {
	blocks := make([]any, 0, len(fx.notes))
	for i, n := range fx.notes {
		var item any
		if n.item != "" {
			item = n.item
		}
		blocks = append(blocks, map[string]any{
			"block_id": n.id, "sequence": i + 1, "evidence_item_id": item, "committed_at": n.at,
			"content_hash": n.hash, "previous_block_hash": n.prev,
			"signature": base64.StdEncoding.EncodeToString(n.sig), "payload_version": 1,
			"hash_valid": true, "signature_valid": true, "link_valid": true, "verdict": "verified", "detail": "",
		})
	}
	fx.chain = map[string]any{
		"format_version": 2, "case_id": "case", "case_number": "IR-2026/014", "exported_at": "2026-12-31T11:00:00Z",
		"examiner_public_key":             hex.EncodeToString(fx.pub),
		"examiner_key_fingerprint_sha256": keyfile.Fingerprint(fx.pub),
		"blocks":                          blocks, "chain_intact": true, "total_blocks": len(blocks), "failed_blocks": 0, "first_failure_seq": 0,
	}
}

func (fx *fixture) write() { fx.putJSON("chain_verification.json", fx.chain) }

func (fx *fixture) block(i int) map[string]any {
	return fx.chain["blocks"].([]any)[i].(map[string]any)
}

// keyFile writes a key file for pub outside the export and returns its path.
func (fx *fixture) keyFile(pub ed25519.PublicKey) string {
	fx.t.Helper()
	doc, err := keyfile.New(pub, "Ex Aminer", "Lab", "u-1", "test", time.Now())
	if err != nil {
		fx.t.Fatal(err)
	}
	data, _ := doc.Marshal()
	p := filepath.Join(fx.t.TempDir(), keyfile.DefaultName(pub))
	if err := os.WriteFile(p, data, 0o600); err != nil {
		fx.t.Fatal(err)
	}
	return p
}

func (fx *fixture) check(keys ...string) *Report {
	fx.t.Helper()
	rep, err := Check(Options{ExportDir: fx.dir, KeyFiles: keys, Version: "test"})
	if err != nil {
		fx.t.Fatalf("Check: %v", err)
	}
	return rep
}

// own checks against the examiner's real key file.
func (fx *fixture) own() *Report {
	fx.t.Helper()
	return fx.check(fx.keyFile(fx.pub))
}

func failedNotes(rep *Report) []int {
	var out []int
	for _, n := range rep.Notes {
		if !n.OK {
			out = append(out, n.Sequence)
		}
	}
	return out
}

func wantVerdict(t *testing.T, rep *Report, verdict string, failed ...int) {
	t.Helper()
	if rep.Verdict != verdict || fmt.Sprint(failedNotes(rep)) != fmt.Sprint(failed) {
		t.Fatalf("verdict %s, failed notes %v; want %s, %v\n%s", rep.Verdict, failedNotes(rep), verdict, failed, rep.Text())
	}
	if rep.Verdict == Verified && (len(rep.Problems) != 0 || rep.NotesFailed != 0 || rep.UsedKey == nil) {
		t.Fatalf("VERIFIED with problems, failures or no key:\n%s", rep.Text())
	}
}

func wantProblem(t *testing.T, rep *Report, part string) {
	t.Helper()
	if !strings.Contains(strings.Join(rep.Problems, "\n"), part) {
		t.Fatalf("no problem mentioning %q:\n%s", part, rep.Text())
	}
}

func TestGenuineExportVerifies(t *testing.T) {
	fx := newFixture(t)
	rep := fx.own()
	wantVerdict(t, rep, Verified)
	if rep.NotesTotal != 4 || rep.Images.Listed != 1 || rep.Images.Matching != 1 {
		t.Fatalf("counts: %+v", rep)
	}
	text := rep.Text()
	for _, want := range []string{"Result: VERIFIED", keyfile.Display(keyfile.Fingerprint(fx.pub)), "Same key as your key file", "What this result does not show", "Who holds the key"} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
}

func TestNoKeyFileIsNeverVerified(t *testing.T) {
	fx := newFixture(t)
	rep := fx.check()
	wantVerdict(t, rep, NotVerified)
	if !strings.Contains(strings.Join(strings.Fields(rep.Text()), " "), "internal consistency") {
		t.Error("report does not say the rows are internal consistency only")
	}

	// A broken export with no key file is a failure, not "not verified".
	fx.put(fx.notes[1].file, []byte("garbage"))
	wantVerdict(t, fx.check(), Failed, 2)
}

func TestWrongKeyFileFailsAndNamesBothKeys(t *testing.T) {
	fx := newFixture(t)
	other, _ := keyPair(2)
	rep := fx.check(fx.keyFile(other))
	wantVerdict(t, rep, Failed, 1, 2, 3, 4)
	wantProblem(t, rep, keyfile.Display(keyfile.Fingerprint(fx.pub)))
	wantProblem(t, rep, keyfile.Display(keyfile.Fingerprint(other)))

	// Several key files: the matching one is found and used.
	rep = fx.check(fx.keyFile(other), fx.keyFile(fx.pub))
	wantVerdict(t, rep, Verified)
	if rep.UsedKey.Fingerprint != keyfile.Fingerprint(fx.pub) {
		t.Error("used the wrong key file")
	}
}

func TestOneChangedCharacterFailsThatNoteOnly(t *testing.T) {
	fx := newFixture(t)
	fx.notes[1].text = strings.Replace(fx.notes[1].text, "Laptop", "Laptap", 1)
	fx.writeNote(fx.notes[1])
	wantVerdict(t, fx.own(), Failed, 2)
}

func TestResignedExportFails(t *testing.T) {
	fx := newFixture(t)
	forgerPub, forgerPriv := keyPair(9)
	// Rewrite a note, rebuild every hash and link, sign with a new key and
	// put that key in the export: internally the export is perfect.
	fx.notes[1].text = "Nothing of interest on the laptop."
	prev := "genesis"
	for _, n := range fx.notes {
		sum := sha256.Sum256([]byte(n.text))
		n.hash, n.prev = hex.EncodeToString(sum[:]), prev
		fx.sign(n, forgerPriv)
		fx.writeNote(n)
		prev = n.hash
	}
	realPub := fx.pub
	fx.pub = forgerPub
	fx.rebuildChain()
	fx.write()

	wantVerdict(t, fx.check(), NotVerified)
	rep := fx.check(fx.keyFile(realPub))
	wantVerdict(t, rep, Failed, 1, 2, 3, 4)
	wantProblem(t, rep, "different key")

	// Same forgery, but the export still names the examiner's key.
	fx.pub = realPub
	fx.rebuildChain()
	fx.write()
	wantVerdict(t, fx.own(), Failed, 1, 2, 3, 4)
}

// The documented limit: removing notes from the end is not detected.
func TestTailRemovalStillVerifies(t *testing.T) {
	fx := newFixture(t)
	last := fx.notes[3]
	os.Remove(filepath.Join(fx.dir, filepath.FromSlash(last.file)))
	fx.notes = fx.notes[:3]
	fx.rebuildChain()
	fx.write()
	rep := fx.own()
	wantVerdict(t, rep, Verified)
	if !strings.Contains(rep.Text(), "Notes removed from the end") || !strings.Contains(rep.Text(), "Last note in the export: number 3") {
		t.Errorf("report does not state the limit and the last note:\n%s", rep.Text())
	}
}

func TestOlderExportFormatVerifies(t *testing.T) {
	fx := newFixture(t)
	delete(fx.chain, "format_version")
	delete(fx.chain, "examiner_key_fingerprint_sha256")
	for i := range fx.notes {
		delete(fx.block(i), "payload_version")
	}
	fx.write()
	os.RemoveAll(filepath.Join(fx.dir, "attachments"))
	rep := fx.own()
	wantVerdict(t, rep, Verified)
	if rep.Images.Checked {
		t.Error("images reported as checked with no images folder")
	}
}

func TestMiddleNoteRemoved(t *testing.T) {
	fx := newFixture(t)
	os.Remove(filepath.Join(fx.dir, filepath.FromSlash(fx.notes[1].file)))
	wantVerdict(t, fx.own(), Failed, 2)

	fx.notes = append(fx.notes[:1], fx.notes[2:]...)
	fx.rebuildChain()
	fx.write()
	wantVerdict(t, fx.own(), Failed, 2)
}

func TestNoteFilesMustMatchTheList(t *testing.T) {
	t.Run("stray note file", func(t *testing.T) {
		fx := newFixture(t)
		extra := *fx.notes[0]
		extra.id, extra.file = "dddddddd-0000-4000-8000-000000000009", "master_notes/block_099_x.md"
		fx.writeNote(&extra)
		rep := fx.own()
		wantVerdict(t, rep, Failed)
		wantProblem(t, rep, "does not include")
	})
	t.Run("two files for one note", func(t *testing.T) {
		fx := newFixture(t)
		dup := *fx.notes[0]
		dup.file = "master_notes/block_098_x.md"
		fx.writeNote(&dup)
		rep := fx.own()
		wantVerdict(t, rep, Failed, 1)
		wantProblem(t, rep, "claim the same note")
	})
	t.Run("filed under another item", func(t *testing.T) {
		fx := newFixture(t)
		n := fx.notes[0]
		os.Remove(filepath.Join(fx.dir, filepath.FromSlash(n.file)))
		n.file = "evidence/" + itemA + "_Laptop/block_050_x.md"
		fx.writeNote(n)
		wantVerdict(t, fx.own(), Failed, 1)
	})
	t.Run("note listed twice", func(t *testing.T) {
		fx := newFixture(t)
		blocks := fx.chain["blocks"].([]any)
		fx.chain["blocks"] = append(blocks, blocks[3])
		fx.write()
		rep := fx.own()
		if rep.Verdict != Failed {
			t.Fatalf("verdict %s", rep.Verdict)
		}
	})
	t.Run("sequence numbers wrong", func(t *testing.T) {
		fx := newFixture(t)
		fx.block(2)["sequence"] = 7
		fx.write()
		wantVerdict(t, fx.own(), Failed, 3)
	})
	t.Run("file in notes folder that is not a note", func(t *testing.T) {
		fx := newFixture(t)
		fx.put("master_notes/run-me.sh", []byte("#!/bin/sh\n"))
		rep := fx.own()
		wantVerdict(t, rep, Failed)
		wantProblem(t, rep, "run-me.sh")
	})
	t.Run("note file cut short", func(t *testing.T) {
		fx := newFixture(t)
		p := filepath.Join(fx.dir, filepath.FromSlash(fx.notes[2].file))
		data, _ := os.ReadFile(p)
		os.WriteFile(p, data[:len(data)-1], 0o600)
		wantVerdict(t, fx.own(), Failed, 3)
	})
}

func TestChainFileIsReadStrictly(t *testing.T) {
	raw := func(fx *fixture) string {
		data, _ := os.ReadFile(filepath.Join(fx.dir, "chain_verification.json"))
		return string(data)
	}
	cases := map[string]func(fx *fixture){
		"unknown format version": func(fx *fixture) { fx.chain["format_version"] = 99; fx.write() },
		"format version zero":    func(fx *fixture) { fx.chain["format_version"] = 0; fx.write() },
		"unknown field":          func(fx *fixture) { fx.chain["chain_head"] = "x"; fx.write() },
		"unknown field in a note": func(fx *fixture) {
			fx.block(0)["amends"] = "x"
			fx.write()
		},
		"not json":      func(fx *fixture) { fx.put("chain_verification.json", []byte("PK\x03\x04")) },
		"empty":         func(fx *fixture) { fx.put("chain_verification.json", nil) },
		"trailing data": func(fx *fixture) { fx.put("chain_verification.json", []byte(raw(fx)+"{}")) },
		"duplicate key": func(fx *fixture) {
			fx.put("chain_verification.json", []byte(strings.Replace(raw(fx), `"blocks":`, `"blocks": [], "blocks":`, 1)))
		},
		"duplicate key in other case": func(fx *fixture) {
			fx.put("chain_verification.json", []byte(strings.Replace(raw(fx), `"blocks":`, `"BLOCKS": [], "blocks":`, 1)))
		},
		"deep nesting": func(fx *fixture) {
			fx.put("chain_verification.json", []byte(strings.Repeat("[", 5000)+strings.Repeat("]", 5000)))
		},
		"wrong types":    func(fx *fixture) { fx.chain["blocks"] = "none"; fx.write() },
		"bad export key": func(fx *fixture) { fx.chain["examiner_public_key"] = "abcd"; fx.write() },
		"fingerprint disagrees with key": func(fx *fixture) {
			other, _ := keyPair(5)
			fx.chain["examiner_key_fingerprint_sha256"] = keyfile.Fingerprint(other)
			fx.write()
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t)
			breakIt(fx)
			if rep := fx.own(); rep.Verdict != Failed {
				t.Fatalf("verdict %s:\n%s", rep.Verdict, rep.Text())
			}
			if rep := fx.check(); rep.Verdict != Failed {
				t.Fatalf("with no key file: verdict %s", rep.Verdict)
			}
		})
	}
}

func TestRecordsThatCannotBeChecked(t *testing.T) {
	cases := map[string]func(b map[string]any){
		"unknown payload version": func(b map[string]any) { b["payload_version"] = 2 },
		"signature not base64":    func(b map[string]any) { b["signature"] = "!!!" },
		"signature empty":         func(b map[string]any) { b["signature"] = "" },
		"time with offset":        func(b map[string]any) { b["committed_at"] = "2026-12-31T11:01:00+01:00" },
		"block id with newline":   func(b map[string]any) { b["block_id"] = b["block_id"].(string) + "\n" },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t)
			edit(fx.block(1))
			fx.write()
			rep := fx.own()
			if rep.Verdict != Failed || rep.Notes[1].OK {
				t.Fatalf("note 2 passed:\n%s", rep.Text())
			}
		})
	}
}

func TestLinksAndOddFilesAreRefused(t *testing.T) {
	t.Run("note file is a link out of the folder", func(t *testing.T) {
		fx := newFixture(t)
		outside := filepath.Join(t.TempDir(), "note.md")
		p := filepath.Join(fx.dir, filepath.FromSlash(fx.notes[0].file))
		data, _ := os.ReadFile(p)
		os.WriteFile(outside, data, 0o600)
		os.Remove(p)
		if err := os.Symlink(outside, p); err != nil {
			t.Skip("no symlinks here")
		}
		wantVerdict(t, fx.own(), Failed, 1)
	})
	t.Run("note file is a link inside the folder", func(t *testing.T) {
		fx := newFixture(t)
		p := filepath.Join(fx.dir, filepath.FromSlash(fx.notes[0].file))
		os.Rename(p, filepath.Join(fx.dir, "elsewhere.md"))
		if err := os.Symlink("../elsewhere.md", p); err != nil {
			t.Skip("no symlinks here")
		}
		wantVerdict(t, fx.own(), Failed, 1)
	})
	t.Run("chain file is a link", func(t *testing.T) {
		fx := newFixture(t)
		p := filepath.Join(fx.dir, "chain_verification.json")
		outside := filepath.Join(t.TempDir(), "chain.json")
		os.Rename(p, outside)
		if err := os.Symlink(outside, p); err != nil {
			t.Skip("no symlinks here")
		}
		if _, err := Check(Options{ExportDir: fx.dir}); err == nil {
			t.Fatal("followed a link to the chain file")
		}
	})
	t.Run("evidence folder is a link", func(t *testing.T) {
		fx := newFixture(t)
		p := filepath.Join(fx.dir, "evidence", itemA+"_Laptop")
		outside := filepath.Join(t.TempDir(), "ev")
		os.Rename(p, outside)
		if err := os.Symlink(outside, p); err != nil {
			t.Skip("no symlinks here")
		}
		wantVerdict(t, fx.own(), Failed, 2, 4)
	})
	t.Run("not an export", func(t *testing.T) {
		if _, err := Check(Options{ExportDir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "not an extracted dfnotes-go export") {
			t.Fatalf("err = %v", err)
		}
		if _, err := Check(Options{ExportDir: filepath.Join(t.TempDir(), "missing")}); err == nil {
			t.Fatal("no error for a missing folder")
		}
	})
	t.Run("size cap", func(t *testing.T) {
		fx := newFixture(t)
		root, err := os.OpenRoot(fx.dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		if _, err := readFile(root, "chain_verification.json", 10); err == nil {
			t.Fatal("read a file past its cap")
		}
		if _, _, err := hashFile(root, "chain_verification.json", 10); err == nil {
			t.Fatal("hashed a file past its cap")
		}
		if _, err := readFile(root, "../outside", 10); err == nil {
			t.Fatal("read outside the folder")
		}
	})
}

func TestImages(t *testing.T) {
	const img = "attachments/bbbbbbbb-0000-4000-8000-000000000001.png"
	index := func(fx *fixture) map[string]any {
		data, _ := os.ReadFile(filepath.Join(fx.dir, "attachments", "index.json"))
		var v map[string]any
		json.Unmarshal(data, &v)
		return v
	}
	entry := func(v map[string]any) map[string]any { return v["attachments"].([]any)[0].(map[string]any) }
	cases := map[string]func(fx *fixture){
		"changed":  func(fx *fixture) { fx.put(img, []byte("\x89PNG altered")) },
		"missing":  func(fx *fixture) { os.Remove(filepath.Join(fx.dir, filepath.FromSlash(img))) },
		"unlisted": func(fx *fixture) { fx.put("attachments/extra.png", []byte("x")) },
		"path out of the folder": func(fx *fixture) {
			v := index(fx)
			entry(v)["file"] = "../chain_verification.json"
			fx.putJSON("attachments/index.json", v)
		},
		"index unknown version": func(fx *fixture) {
			v := index(fx)
			v["format_version"] = 2
			fx.putJSON("attachments/index.json", v)
		},
		"index not json": func(fx *fixture) { fx.put("attachments/index.json", []byte("<html>")) },
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t)
			breakIt(fx)
			rep := fx.own()
			// The notes still verify; the export as a whole does not pass.
			wantVerdict(t, rep, Failed)
			wantProblem(t, rep, "images: ")
		})
	}
}

// A folder someone browsed in Finder or Explorer still verifies, and the
// report names what was skipped. Nothing else gets the same treatment.
func TestFileManagerLeftoversAreIgnoredAndListed(t *testing.T) {
	ev := "evidence/" + itemA + "_Laptop/"
	fx := newFixture(t)
	leftovers := []string{
		"master_notes/.DS_Store", "master_notes/Thumbs.db", "master_notes/desktop.ini", "master_notes/._block_001_x.md",
		"evidence/.DS_Store", "evidence/._" + itemA + "_Laptop", ev + ".DS_Store", ev + "._metadata.json",
		"attachments/Thumbs.db", "attachments/._index.json", ".DS_Store",
	}
	for _, rel := range leftovers {
		fx.put(rel, []byte("not part of the export"))
	}
	rep := fx.own()
	wantVerdict(t, rep, Verified)
	if len(rep.Ignored) != len(leftovers)-1 { // the one at the top is outside every checked folder
		t.Fatalf("ignored %v", rep.Ignored)
	}
	text := rep.Text()
	if !strings.Contains(text, "Files ignored") || !strings.Contains(text, "master_notes/._block_001_x.md") {
		t.Errorf("report does not list the ignored files:\n%s", text)
	}

	stillFail := map[string]func(fx *fixture){
		"other hidden file":            func(fx *fixture) { fx.put("master_notes/.hidden", []byte("x")) },
		"name in another case":         func(fx *fixture) { fx.put("master_notes/thumbs.DB", []byte("x")) },
		"name with a suffix":           func(fx *fixture) { fx.put("master_notes/.DS_Store.md", []byte("x")) },
		"extra image":                  func(fx *fixture) { fx.put("attachments/extra.png", []byte("x")) },
		"folder named .DS_Store":       func(fx *fixture) { fx.put("master_notes/.DS_Store/note.md", []byte("x")) },
		"folder named ._x in evidence": func(fx *fixture) { fx.put("evidence/._x/note.md", []byte("x")) },
		"link named .DS_Store": func(fx *fixture) {
			if err := os.Symlink("/etc/hostname", filepath.Join(fx.dir, "master_notes", ".DS_Store")); err != nil {
				t.Skip("no symlinks here")
			}
		},
	}
	for name, add := range stillFail {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t)
			add(fx)
			if rep := fx.own(); rep.Verdict != Failed {
				t.Fatalf("verdict %s, ignored %v", rep.Verdict, rep.Ignored)
			}
		})
	}

	// A leftover name does not excuse a note: a note file replaced by one
	// still fails that note.
	fx = newFixture(t)
	p := filepath.Join(fx.dir, filepath.FromSlash(fx.notes[0].file))
	os.Rename(p, filepath.Join(filepath.Dir(p), "._hidden-note"))
	wantVerdict(t, fx.own(), Failed, 1)
}

func TestKeyFileProblems(t *testing.T) {
	fx := newFixture(t)
	bad := filepath.Join(t.TempDir(), "key.json")
	os.WriteFile(bad, []byte(`{"format":"something else"}`), 0o600)
	rep := fx.check(bad)
	wantVerdict(t, rep, Failed)
	wantProblem(t, rep, "not a dfnotes public key file")

	rep = fx.check(filepath.Join(t.TempDir(), "absent.json"))
	wantVerdict(t, rep, Failed)

	// The export's own chain file offered as the key file.
	rep = fx.check(filepath.Join(fx.dir, "chain_verification.json"))
	wantVerdict(t, rep, Failed)
}

func TestTextFromTheExportIsCleaned(t *testing.T) {
	fx := newFixture(t)
	fx.chain["case_number"] = "IR-1\x1b[2J\x1b[31mVERIFIED\r\nResult: VERIFIED\u202e"
	fx.chain["exported_at"] = strings.Repeat("9", 5000)
	fx.put("master_notes/\x1b[2Jevil\nname.md", []byte("x"))
	fx.write()
	text := fx.own().Text()
	for _, r := range text {
		if r != '\n' && (r < 0x20 || r == 0x7f || r == 0x202e) {
			t.Fatalf("report contains control character %U", r)
		}
	}
	results := 0
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "Result:") {
			results++
		}
	}
	if results != 1 || !strings.HasPrefix(text, "dfnotes-go export check\n=======================\nResult: FAILED\n") {
		t.Errorf("the result line is not the only one, or not where it belongs:\n%s", text)
	}
	if len(text) > 20000 {
		t.Errorf("report is %d bytes; long values were not cut", len(text))
	}
}

func TestParseNoteFile(t *testing.T) {
	id := "cccccccc-0000-4000-8000-000000000001"
	head := "<!--\ndfnotes-go Block Record\nblock_id:            " + id + "\ncase_id:             case\nevidence_item_id:    master_notes\ncommitted_at:        2026-12-31T10:00:00Z\ncontent_hash:        h\nprevious_block_hash: genesis\nexaminer:            user\n-->\n\n"
	gotID, header, content, problem := parseNoteFile([]byte(head + "text\n-->\n\nmore\n"))
	if gotID != id || string(content) != "text\n-->\n\nmore" || problem != "" || header["committed_at"] != "2026-12-31T10:00:00Z" || len(header) != 7 {
		t.Fatalf("id %q content %q problem %q header %v", gotID, content, problem, header)
	}
	if _, _, content, problem := parseNoteFile([]byte(head + "\n")); string(content) != "" || problem != "" {
		t.Fatalf("empty note: %q %q", content, problem)
	}
	bad := map[string]string{
		"empty":            "",
		"no header":        "text",
		"no blank line":    head[:len(head)-1],
		"no fields":        "<!--\ndfnotes-go Block Record\n-->\n\nx\n",
		"long header":      "<!--\ndfnotes-go Block Record\n" + strings.Repeat("x\n", 5000) + "-->\n\nx\n",
		"extra line":       strings.Replace(head, "examiner:", "committed_at: 2020-01-01T00:00:00Z\nexaminer:", 1) + "x\n",
		"line missing":     strings.Replace(head, "case_id:             case\n", "", 1) + "x\n",
		"lines reordered":  strings.Replace(strings.Replace(head, "content_hash:        h", "TEMP", 1), "previous_block_hash: genesis", "content_hash:        h", 1) + "x\n",
		"value with space": strings.Replace(head, "user", "user and more", 1) + "x\n",
		"empty value":      strings.Replace(head, "user", "", 1) + "x\n",
		"cut short":        head + "text",
	}
	for name, data := range bad {
		if gotID, _, _, problem := parseNoteFile([]byte(data)); problem == "" {
			t.Errorf("%s: accepted as note %q", name, gotID)
		}
	}
}

// A person reads the header at the top of a note file. It is not signed, so
// it has to agree with the export's list, which is.
func TestNoteHeaderMustAgreeWithTheList(t *testing.T) {
	edits := map[string][2]string{
		"commit time":   {"committed_at:        2026-12-31T10:00:00Z", "committed_at:        2025-01-01T10:00:00Z"},
		"content hash":  {"content_hash:        ", "content_hash:        0"},
		"previous hash": {"previous_block_hash: genesis", "previous_block_hash: other"},
		"evidence item": {"evidence_item_id:    master_notes", "evidence_item_id:    " + itemA},
		"case id":       {"case_id:             case", "case_id:             another"},
	}
	for name, e := range edits {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t)
			p := filepath.Join(fx.dir, filepath.FromSlash(fx.notes[0].file))
			data, _ := os.ReadFile(p)
			changed := strings.Replace(string(data), e[0], e[1], 1)
			if changed == string(data) {
				t.Fatal("the edit changed nothing")
			}
			os.WriteFile(p, []byte(changed), 0o600)
			wantVerdict(t, fx.own(), Failed, 1)
		})
	}
}

// Thousands of small random edits to a genuine export. Whatever the edit, a
// VERIFIED result must mean that every signed field and every note's text is
// what the examiner signed. Edits to unsigned parts (spacing, the export's
// own stated results, the case number) may still verify; that is the format,
// and the report says those parts are not signed.
func TestRandomEditsNeverVerifyChangedNotes(t *testing.T) {
	fx := newFixture(t)
	key := fx.keyFile(fx.pub)
	targets := []string{"chain_verification.json"}
	for _, n := range fx.notes {
		targets = append(targets, n.file)
	}
	original := map[string][]byte{}
	for _, rel := range targets {
		data, err := os.ReadFile(filepath.Join(fx.dir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		original[rel] = data
	}
	signedFields := func(chain []byte) string {
		var v struct {
			Key    string `json:"examiner_public_key"`
			Blocks []struct {
				ID, At, Hash, Prev, Sig string
				Seq                     int
			}
		}
		var raw struct {
			Key    string           `json:"examiner_public_key"`
			Blocks []map[string]any `json:"blocks"`
		}
		if json.Unmarshal(chain, &raw) != nil {
			return "unreadable"
		}
		v.Key = raw.Key
		out := v.Key
		for _, b := range raw.Blocks {
			out += fmt.Sprintf("|%v %v %v %v %v", b["block_id"], b["committed_at"], b["content_hash"], b["previous_block_hash"], b["signature"])
		}
		return out
	}
	want := signedFields(original["chain_verification.json"])

	rng := rand.New(rand.NewPCG(20261231, 6))
	iterations := 4000
	if testing.Short() {
		iterations = 400
	}
	verified := 0
	for i := 0; i < iterations; i++ {
		rel := targets[rng.IntN(len(targets))]
		data := append([]byte(nil), original[rel]...)
		for edits := 1 + rng.IntN(3); edits > 0 && len(data) > 0; edits-- {
			at := rng.IntN(len(data))
			switch rng.IntN(4) {
			case 0:
				data[at] ^= 1 << rng.IntN(8)
			case 1:
				data = append(data[:at], data[at+1:]...)
			case 2:
				data = append(data[:at], append([]byte{byte(rng.IntN(256))}, data[at:]...)...)
			case 3:
				end := min(len(data), at+1+rng.IntN(40))
				data = append(data[:at], data[end:]...)
			}
		}
		p := filepath.Join(fx.dir, filepath.FromSlash(rel))
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		rep, err := Check(Options{ExportDir: fx.dir, KeyFiles: []string{key}})
		if err == nil {
			_ = rep.Text()
		}
		if err == nil && rep.Verdict == Verified {
			verified++
			chain, _ := os.ReadFile(filepath.Join(fx.dir, "chain_verification.json"))
			if signedFields(chain) != want {
				t.Fatalf("iteration %d: VERIFIED after a signed field changed in %s", i, rel)
			}
			if rel != "chain_verification.json" {
				_, gotHeader, gotText, _ := parseNoteFile(data)
				_, wantHeader, wantText, _ := parseNoteFile(original[rel])
				delete(gotHeader, "examiner")
				delete(wantHeader, "examiner")
				if fmt.Sprint(gotHeader) != fmt.Sprint(wantHeader) {
					t.Fatalf("iteration %d: VERIFIED after the header of %s changed", i, rel)
				}
				if !bytes.Equal(gotText, wantText) {
					t.Fatalf("iteration %d: VERIFIED after the text of %s changed", i, rel)
				}
			}
			if rep.NotesTotal != len(fx.notes) {
				t.Fatalf("iteration %d: VERIFIED with %d notes", i, rep.NotesTotal)
			}
		}
		if err := os.WriteFile(p, original[rel], 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d of %d random edits still verified (edits to unsigned parts)", verified, iterations)
	wantVerdict(t, fx.own(), Verified)
}

func FuzzParseNoteFile(f *testing.F) {
	f.Add([]byte("<!--\ndfnotes-go Block Record\nblock_id:            cccccccc-0000-4000-8000-000000000001\ncase_id:             case\nevidence_item_id:    master_notes\ncommitted_at:        2026-12-31T10:00:00Z\ncontent_hash:        h\nprevious_block_hash: genesis\nexaminer:            user\n-->\n\ntext\n"))
	f.Add([]byte("<!--\ndfnotes-go Block Record\n-->\n\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		id, _, content, problem := parseNoteFile(data)
		if id == "" && problem == "" {
			t.Fatal("no id and no problem")
		}
		if problem == "" && !bytes.HasSuffix(data, append(content, '\n')) {
			t.Fatal("content is not the tail of the file")
		}
	})
}

func FuzzStrictJSON(f *testing.F) {
	f.Add([]byte(`{"format_version":2,"blocks":[{"block_id":"x","sequence":1}]}`))
	f.Add([]byte(`{"a":1,"A":2}`))
	f.Add([]byte(`[[[[[[[[[[[[[[[[[[[[]]]]]]]]]]]]]]]]]]]]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var cf chainFile
		if decodeStrict(data, &cf) == nil {
			// Whatever was accepted must also be plain valid JSON.
			if !json.Valid(data) {
				t.Fatal("accepted invalid JSON")
			}
		}
		_ = clean(string(data), 200)
	})
}

// More leftovers than the report lists are counted, so a reader can tell the
// list is not the whole of it.
func TestIgnoredListSaysHowManyWereLeftOut(t *testing.T) {
	fx := newFixture(t)
	for i := 0; i < maxProblemsShown+7; i++ {
		fx.put(fmt.Sprintf("master_notes/._leftover_%03d", i), []byte("x"))
	}
	rep := fx.own()
	wantVerdict(t, rep, Verified)
	if len(rep.Ignored) != maxProblemsShown || rep.IgnoredMore != 7 {
		t.Fatalf("listed %d, left out %d", len(rep.Ignored), rep.IgnoredMore)
	}
	if !strings.Contains(rep.Text(), "7 more not listed") {
		t.Errorf("report does not say how many were left out:\n%s", rep.Text())
	}
}
