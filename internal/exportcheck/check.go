// Package exportcheck verifies an extracted dfnotes-go case export against an
// examiner's public key file. It is the engine of the standalone checker
// (cmd/dfnotes-verify) and has no user interface of its own.
//
// Everything it reads is treated as written by an adversary. It only reads:
// it never writes into the export folder, runs anything, or uses the
// network. It opens only the file names an export defines, never follows a
// path out of the folder, bounds every size and count, and refuses what it
// does not understand instead of guessing. The verification rules themselves
// live in internal/verify and are the ones the app uses.
package exportcheck

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"dfnotes-go/internal/keyfile"
	"dfnotes-go/internal/verify"
)

// Limits. A real export is far below all of them.
const (
	maxChainFile     = 128 << 20
	maxIndexFile     = 32 << 20
	maxNoteFile      = 64 << 20
	maxAttachment    = 4 << 30
	maxNotes         = 200_000
	maxDirEntries    = 250_000
	maxEvidenceDirs  = 50_000
	maxAttachments   = 100_000
	maxProblemsShown = 200
)

// Overall verdicts.
const (
	Verified    = "VERIFIED"
	Failed      = "FAILED"
	NotVerified = "NOT VERIFIED"
)

// Options says what to check.
type Options struct {
	// ExportDir is the folder the export archive was extracted into.
	ExportDir string
	// KeyFiles are the examiner public key files the person was given,
	// separately from the export. With none, nothing can be verified.
	KeyFiles []string
	// Version is the checker's version, for the report.
	Version string
	// Now is the time for the report; zero means the current time.
	Now time.Time
}

// Key describes one key file that was offered.
type Key struct {
	File         string
	Fingerprint  string
	ExaminerName string
	Organization string
	Error        string // why the file could not be used, or ""
	pub          ed25519.PublicKey
}

// Note is the result for one note.
type Note struct {
	Sequence    int
	BlockID     string
	CommittedAt string
	Filed       string // "master notes" or the evidence item id
	File        string // path inside the export, or ""
	OK          bool
	Result      string // "verified", "tampered", "chain break", "cannot verify"
	Detail      string
}

// Report is everything the checker found.
type Report struct {
	Verdict string
	// Summary is one sentence saying what the verdict means here.
	Summary string
	// Problems are findings about the export as a whole.
	Problems []string

	CheckerVersion string
	CheckedAt      string
	ExportDir      string
	ChainFileHash  string // SHA-256 of chain_verification.json

	// Labels read from the export. Nothing vouches for them.
	CaseNumber string
	ExportedAt string

	ExportKeyFingerprint string // fingerprint of the key the export names
	UsedKey              *Key   // the key file the notes were checked against
	Keys                 []Key

	Notes       []Note
	NotesTotal  int
	NotesFailed int

	Images ImageReport

	// Ignored lists file manager leftovers found in the export's folders.
	// They are never opened and do not affect the verdict.
	Ignored []string
}

// leftover reports whether a directory entry is a file that a file manager
// writes into folders a person browses: .DS_Store and "._" companion files on
// macOS, Thumbs.db and desktop.ini on Windows. Only a plain file with one of
// these names counts. Such a file is never opened; it is listed in the report
// and otherwise left out of the check. Every other unexpected file still
// fails the export.
func leftover(e dirEntry) bool {
	if !e.regular {
		return false
	}
	switch e.name {
	case ".DS_Store", "Thumbs.db", "desktop.ini":
		return true
	}
	return strings.HasPrefix(e.name, "._")
}

func (r *Report) ignore(p string) {
	if len(r.Ignored) < maxProblemsShown {
		r.Ignored = append(r.Ignored, clean(p, 200))
	}
}

// ImageReport is the comparison of image files with the export's own list.
type ImageReport struct {
	Checked  bool
	Listed   int
	Matching int
	Problems []string
}

// Limits is the fixed list of what a passing result does not show. It is
// printed with every report, whatever the verdict.
var Limits = []string{
	"Notes removed from the end. If the most recent notes were removed and the list shortened to match, the notes that remain still verify. Compare the number of notes and the last note's time with what the examiner states.",
	"Which evidence item a note is filed under. The signature covers a note's text, time, id and position in the chain, not the item it was filed against.",
	"Images. Image files are compared with the export's own list, which is not signed. A note's text is signed, the picture it refers to is not.",
	"Everything else in the export. The audit log, tasks, timeline, case facts, indicators, case details and the PDF report are not signed.",
	"Who holds the key. A pass shows the notes were signed with the key in your key file. That the key belongs to the examiner rests on how you received the key file, which is why it must reach you separately from the export.",
}

type chainFile struct {
	FormatVersion          *int          `json:"format_version"`
	CaseID                 string        `json:"case_id"`
	CaseNumber             string        `json:"case_number"`
	ExportedAt             string        `json:"exported_at"`
	ExaminerPublicKey      string        `json:"examiner_public_key"`
	ExaminerKeyFingerprint string        `json:"examiner_key_fingerprint_sha256"`
	Blocks                 []chainRecord `json:"blocks"`
	ChainIntact            bool          `json:"chain_intact"`
	TotalBlocks            int           `json:"total_blocks"`
	FailedBlocks           int           `json:"failed_blocks"`
	FirstFailureSeq        int           `json:"first_failure_seq"`
}

type chainRecord struct {
	BlockID        string  `json:"block_id"`
	Sequence       int     `json:"sequence"`
	EvidenceItemID *string `json:"evidence_item_id"`
	CommittedAt    string  `json:"committed_at"`
	ContentHash    string  `json:"content_hash"`
	PrevBlockHash  string  `json:"previous_block_hash"`
	Signature      string  `json:"signature"`
	PayloadVersion *int    `json:"payload_version"`
	HashValid      bool    `json:"hash_valid"`
	SignatureValid bool    `json:"signature_valid"`
	LinkValid      bool    `json:"link_valid"`
	Verdict        string  `json:"verdict"`
	Detail         string  `json:"detail"`
}

// maxChainFormat is the newest chain_verification.json format this build
// reads. A missing format_version is 1.
const maxChainFormat = 2

type attachmentIndex struct {
	FormatVersion int    `json:"format_version"`
	ExportedAt    string `json:"exported_at"`
	Count         int    `json:"count"`
	Attachments   []struct {
		AttachmentID     string   `json:"attachment_id"`
		File             string   `json:"file"`
		OriginalFilename string   `json:"original_filename"`
		ContentType      string   `json:"content_type"`
		SizeBytes        int64    `json:"size_bytes"`
		SHA256           string   `json:"sha256"`
		ReferencedBy     []string `json:"referenced_by"`
	} `json:"attachments"`
	Missing []struct {
		AttachmentID string   `json:"attachment_id"`
		ReferencedBy []string `json:"referenced_by"`
		Reason       string   `json:"reason"`
	} `json:"missing"`
}

var (
	reUUID       = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	reSHA256     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reAttachFile = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.[a-z]{2,5}$`)
)

// Check verifies the export. It returns an error only when there is nothing
// to report on: the folder cannot be opened or is not a dfnotes-go export.
// Every other finding, however bad, is in the Report.
func Check(opts Options) (*Report, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	rep := &Report{
		CheckerVersion: opts.Version,
		CheckedAt:      now.UTC().Truncate(time.Second).Format(time.RFC3339),
		ExportDir:      clean(opts.ExportDir, 400),
	}

	root, err := os.OpenRoot(opts.ExportDir)
	if err != nil {
		return nil, fmt.Errorf("cannot open the export folder: %w", err)
	}
	defer root.Close()

	chainData, err := readFile(root, "chain_verification.json", maxChainFile)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errors.New("this folder is not an extracted dfnotes-go export: it has no chain_verification.json. Choose the folder the archive was extracted into")
		}
		return nil, fmt.Errorf("cannot read chain_verification.json: %w", err)
	}
	sum := sha256.Sum256(chainData)
	rep.ChainFileHash = hex.EncodeToString(sum[:])

	rep.loadKeys(opts.KeyFiles)

	var cf chainFile
	if err := decodeStrict(chainData, &cf); err != nil {
		rep.fail("chain_verification.json cannot be read, so no note can be checked: " + err.Error())
		rep.conclude()
		return rep, nil
	}
	rep.CaseNumber = clean(cf.CaseNumber, 120)
	rep.ExportedAt = clean(cf.ExportedAt, 40)

	format := 1
	if cf.FormatVersion != nil {
		format = *cf.FormatVersion
	}
	if format < 1 || format > maxChainFormat {
		rep.fail(fmt.Sprintf("chain_verification.json is format version %d, which this program does not know. Get a newer version of the checker", format))
		rep.conclude()
		return rep, nil
	}
	if len(cf.Blocks) > maxNotes {
		rep.fail(fmt.Sprintf("the export lists %d notes, more than this program will check", len(cf.Blocks)))
		rep.conclude()
		return rep, nil
	}

	// The key the export names. It is never trusted: it is only compared
	// with the key file, and used to say so when they differ.
	exportKey, err := hex.DecodeString(cf.ExaminerPublicKey)
	if err != nil || len(exportKey) != ed25519.PublicKeySize {
		rep.fail("the export does not name a valid Ed25519 public key")
		exportKey = nil
	} else {
		rep.ExportKeyFingerprint = keyfile.Fingerprint(exportKey)
		if cf.ExaminerKeyFingerprint != "" && cf.ExaminerKeyFingerprint != rep.ExportKeyFingerprint {
			rep.fail("the fingerprint written in the export does not match the key written in the export")
		}
	}

	checkKey := rep.chooseKey(exportKey)

	recs, files := rep.readNotes(root, cf.Blocks)
	rep.judge(recs, files, cf.Blocks, cf.CaseID, checkKey)
	rep.checkImages(root)
	rep.conclude()
	return rep, nil
}

func (r *Report) fail(msg string) {
	if len(r.Problems) < maxProblemsShown {
		r.Problems = append(r.Problems, msg)
	} else if len(r.Problems) == maxProblemsShown {
		r.Problems = append(r.Problems, "more problems were found and are not listed")
	}
}

func (r *Report) loadKeys(paths []string) {
	for _, p := range paths {
		k := Key{File: clean(p, 400)}
		data, err := readOutsideFile(p, keyfile.MaxSize)
		if err != nil {
			k.Error = "cannot be read: " + clean(err.Error(), 200)
		} else if doc, pub, err := keyfile.Parse(data); err != nil {
			k.Error = err.Error()
		} else {
			k.pub = pub
			k.Fingerprint = doc.Fingerprint
			k.ExaminerName = clean(doc.ExaminerName, 120)
			k.Organization = clean(doc.Organization, 120)
		}
		r.Keys = append(r.Keys, k)
	}
}

// chooseKey picks the key the notes are checked against. With a key file
// that matches the key the export names, that is the key file's key. With key
// files that do not match, the export fails and the notes are still checked
// against the first usable key file, so the rows show what that key signed.
// With no usable key file the export's own key is used, and the result can
// never be better than NOT VERIFIED.
func (r *Report) chooseKey(exportKey ed25519.PublicKey) ed25519.PublicKey {
	var usable []int
	for i, k := range r.Keys {
		if k.Error != "" {
			r.fail(fmt.Sprintf("key file %s: %s", k.File, k.Error))
			continue
		}
		usable = append(usable, i)
	}
	if len(usable) == 0 {
		return exportKey
	}
	for _, i := range usable {
		if exportKey != nil && bytes.Equal(r.Keys[i].pub, exportKey) {
			r.UsedKey = &r.Keys[i]
			return r.Keys[i].pub
		}
	}
	r.UsedKey = &r.Keys[usable[0]]
	if exportKey != nil {
		var have []string
		for _, i := range usable {
			have = append(have, keyfile.Display(r.Keys[i].Fingerprint))
		}
		r.fail(fmt.Sprintf("the export was signed with a different key from the one in your key file. Export key fingerprint: %s. Your key file: %s",
			keyfile.Display(r.ExportKeyFingerprint), strings.Join(have, "; ")))
	}
	return r.UsedKey.pub
}

// noteFile is one note file found in the export.
type noteFile struct {
	path    string
	filed   string // "" for master notes, else the evidence item id from the folder name
	blockID string
	header  map[string]string
	content []byte
	problem string
}

// readNotes finds every note file and pairs it with the records.
func (r *Report) readNotes(root *os.Root, blocks []chainRecord) ([]verify.Record, map[string]*noteFile) {
	files := map[string]*noteFile{}
	budget := maxDirEntries
	add := func(dir, filed string) {
		names, err := listDir(root, dir, &budget)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				r.fail(fmt.Sprintf("cannot list %s: %s", clean(dir, 200), clean(err.Error(), 200)))
			}
			return
		}
		for _, e := range names {
			p := path.Join(dir, e.name)
			if e.name == "metadata.json" && filed != "" {
				continue
			}
			if leftover(e) {
				r.ignore(p)
				continue
			}
			if !e.regular || !strings.HasSuffix(e.name, ".md") {
				r.fail(fmt.Sprintf("%s is not a note file and does not belong in an export's notes folder", clean(p, 200)))
				continue
			}
			nf := &noteFile{path: p, filed: filed}
			data, err := readFile(root, p, maxNoteFile)
			if err != nil {
				r.fail(fmt.Sprintf("cannot read %s: %s", clean(p, 200), clean(err.Error(), 200)))
				continue
			}
			nf.blockID, nf.header, nf.content, nf.problem = parseNoteFile(data)
			if nf.blockID == "" {
				r.fail(fmt.Sprintf("%s is not a note file the app wrote: %s", clean(p, 200), nf.problem))
				continue
			}
			if other, dup := files[nf.blockID]; dup {
				r.fail(fmt.Sprintf("two note files claim the same note: %s and %s", clean(other.path, 200), clean(p, 200)))
				other.problem = "two note files claim this note"
				continue
			}
			files[nf.blockID] = nf
		}
	}

	add("master_notes", "")
	evidence, err := listDir(root, "evidence", &budget)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		r.fail("cannot list the evidence folder: " + clean(err.Error(), 200))
	}
	if len(evidence) > maxEvidenceDirs {
		r.fail("the evidence folder holds more items than this program will check")
		evidence = evidence[:maxEvidenceDirs]
	}
	for _, e := range evidence {
		if leftover(e) {
			r.ignore(path.Join("evidence", e.name))
			continue
		}
		// An item's folder is its id, an underscore, then its name.
		if !e.dir || len(e.name) < 37 || !reUUID.MatchString(e.name[:36]) || e.name[36] != '_' {
			r.fail(fmt.Sprintf("evidence/%s is not an evidence item folder the app wrote", clean(e.name, 200)))
			continue
		}
		add(path.Join("evidence", e.name), e.name[:36])
	}

	recs := make([]verify.Record, len(blocks))
	for i, b := range blocks {
		rec := verify.Record{
			BlockID:        b.BlockID,
			CommittedAt:    b.CommittedAt,
			ContentHash:    b.ContentHash,
			PrevHash:       b.PrevBlockHash,
			PayloadVersion: verify.PayloadV1,
		}
		if b.PayloadVersion != nil {
			rec.PayloadVersion = *b.PayloadVersion
		}
		if b.EvidenceItemID != nil {
			rec.EvidenceItemID = *b.EvidenceItemID
		}
		// A signature that is not base64 stays empty and is refused by the
		// length check in internal/verify.
		if sig, err := base64.StdEncoding.Strict().DecodeString(b.Signature); err == nil {
			rec.Signature = sig
		}
		if nf, ok := files[b.BlockID]; ok && nf.problem == "" {
			rec.Content = nf.content
			rec.HaveContent = true
		} else if ok {
			rec.NoContentDetail = nf.problem
		} else {
			rec.NoContentDetail = "the export has no note file for this note"
		}
		recs[i] = rec
	}
	return recs, files
}

// judge runs the shared rules and adds the checks that only make sense for an
// export: every note has one file, every file belongs to a note, and each is
// filed where its record says.
func (r *Report) judge(recs []verify.Record, files map[string]*noteFile, blocks []chainRecord, caseID string, key ed25519.PublicKey) {
	r.NotesTotal = len(recs)
	if key == nil {
		// No key file and no usable key in the export: nothing to check
		// signatures against. Hashes and links alone are not a result.
		r.fail("there is no key to check signatures against")
		key = make(ed25519.PublicKey, ed25519.PublicKeySize)
	}
	res := verify.Records(recs, key)

	seen := map[string]int{}
	for i, br := range res.Blocks {
		n := Note{
			Sequence:    br.Sequence,
			BlockID:     clean(br.BlockID, 40),
			CommittedAt: clean(br.CommittedAt, 40),
			Filed:       "master notes",
			Detail:      br.Detail,
		}
		if br.EvidenceItemID != "" {
			n.Filed = "evidence item " + clean(br.EvidenceItemID, 40)
		}
		switch br.Verdict {
		case verify.VerdictVerified:
			n.OK, n.Result = true, "verified"
		case verify.VerdictTampered:
			n.Result = "tampered"
		case verify.VerdictChainBreak:
			n.Result = "chain break"
		default:
			n.Result = "cannot verify"
		}
		nf := files[recs[i].BlockID]
		if nf != nil {
			n.File = clean(nf.path, 200)
		}

		// Checks beyond the shared rules. They can only turn a pass into a
		// failure.
		downgrade := func(result, detail string) {
			if n.OK {
				n.OK, n.Result, n.Detail = false, result, detail
			}
		}
		if blocks[i].Sequence != i+1 {
			downgrade("cannot verify", fmt.Sprintf("listed in position %d but numbered %d", i+1, blocks[i].Sequence))
		}
		if first, dup := seen[recs[i].BlockID]; dup {
			downgrade("cannot verify", fmt.Sprintf("the same note id is also listed in position %d", first))
		} else {
			seen[recs[i].BlockID] = i + 1
		}
		if nf != nil && nf.filed != recs[i].EvidenceItemID {
			downgrade("cannot verify", "the note file is in a different folder from where the export's list files the note")
		}
		if nf != nil {
			filed := recs[i].EvidenceItemID
			if filed == "" {
				filed = "master_notes"
			}
			for _, f := range []struct{ key, want string }{
				{"committed_at", recs[i].CommittedAt},
				{"content_hash", recs[i].ContentHash},
				{"previous_block_hash", recs[i].PrevHash},
				{"evidence_item_id", filed},
				{"case_id", caseID},
			} {
				if nf.header[f.key] != f.want {
					downgrade("tampered", fmt.Sprintf("the header of the note file gives a different %s from the export's list", strings.ReplaceAll(f.key, "_", " ")))
				}
			}
		}
		if !n.OK {
			r.NotesFailed++
		}
		r.Notes = append(r.Notes, n)
	}

	var stray []string
	for id, nf := range files {
		if _, listed := seen[id]; !listed {
			stray = append(stray, nf.path)
		}
	}
	sort.Strings(stray)
	for _, p := range stray {
		r.fail(fmt.Sprintf("%s is a note file that the export's list of notes does not include, so it was not checked", clean(p, 200)))
	}
}

func (r *Report) checkImages(root *os.Root) {
	data, err := readFile(root, "attachments/index.json", maxIndexFile)
	if errors.Is(err, fs.ErrNotExist) {
		// Exports written before v0.14.2 have no images folder.
		return
	}
	im := &r.Images
	im.Checked = true
	problem := func(msg string) {
		if len(im.Problems) < maxProblemsShown {
			im.Problems = append(im.Problems, msg)
		}
	}
	if err != nil {
		problem("cannot read attachments/index.json: " + clean(err.Error(), 200))
		return
	}
	var idx attachmentIndex
	if err := decodeStrict(data, &idx); err != nil {
		problem("attachments/index.json cannot be read: " + err.Error())
		return
	}
	if idx.FormatVersion != 1 {
		problem(fmt.Sprintf("attachments/index.json is format version %d, which this program does not know", idx.FormatVersion))
		return
	}
	if len(idx.Attachments) > maxAttachments {
		problem("the export lists more images than this program will check")
		return
	}
	im.Listed = len(idx.Attachments)
	listed := map[string]bool{"index.json": true}
	for _, a := range idx.Attachments {
		name := clean(a.File, 80)
		if !reAttachFile.MatchString(a.File) || !reSHA256.MatchString(a.SHA256) {
			problem(fmt.Sprintf("image entry %s is not in the form the app writes", name))
			continue
		}
		if listed[a.File] {
			problem(fmt.Sprintf("image %s is listed twice", name))
			continue
		}
		listed[a.File] = true
		got, size, err := hashFile(root, "attachments/"+a.File, maxAttachment)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			problem(fmt.Sprintf("image %s is listed but the file is missing", name))
		case err != nil:
			problem(fmt.Sprintf("image %s cannot be read: %s", name, clean(err.Error(), 200)))
		case got != a.SHA256 || size != a.SizeBytes:
			problem(fmt.Sprintf("image %s does not match the export's list (the file was changed or damaged)", name))
		default:
			im.Matching++
		}
	}
	budget := maxDirEntries
	entries, err := listDir(root, "attachments", &budget)
	if err != nil {
		problem("cannot list the attachments folder: " + clean(err.Error(), 200))
		return
	}
	for _, e := range entries {
		if leftover(e) && !listed[e.name] {
			r.ignore(path.Join("attachments", e.name))
			continue
		}
		if !listed[e.name] {
			problem(fmt.Sprintf("attachments/%s is not in the export's list of images", clean(e.name, 200)))
		}
	}
}

// conclude sets the verdict from everything found.
func (r *Report) conclude() {
	for _, p := range r.Images.Problems {
		r.fail("images: " + p)
	}
	switch {
	case len(r.Problems) > 0 || r.NotesFailed > 0:
		r.Verdict = Failed
		switch {
		case r.NotesFailed > 0 && len(r.Problems) > 0:
			r.Summary = fmt.Sprintf("%d of %d notes did not verify, and there are problems with the export as a whole.", r.NotesFailed, r.NotesTotal)
		case r.NotesFailed > 0:
			r.Summary = fmt.Sprintf("%d of %d notes did not verify.", r.NotesFailed, r.NotesTotal)
		default:
			r.Summary = "There are problems with the export as a whole. See below."
		}
	case r.UsedKey == nil:
		r.Verdict = NotVerified
		r.Summary = fmt.Sprintf("No key file was given. The %d notes agree with the key written inside the export, which shows only that the export is consistent with itself. Anyone who rewrote the notes could have written that key too. Check again with the examiner's key file.", r.NotesTotal)
	default:
		r.Verdict = Verified
		r.Summary = fmt.Sprintf("All %d notes were signed with the key in your key file, are unchanged, and are in an unbroken chain.", r.NotesTotal)
		if r.NotesTotal == 0 {
			r.Summary = "The export lists no notes, so there was nothing to check. Its key matches your key file."
		}
	}
}

// headerKeys are the lines of a note file's header, in the order the app
// writes them.
var headerKeys = []string{"block_id", "case_id", "evidence_item_id", "committed_at", "content_hash", "previous_block_hash", "examiner"}

// parseNoteFile splits a note file into its header fields and the note text.
// The text is what was hashed: everything after the header and the blank
// line, less the one line break the export adds at the end. On failure
// blockID is "" and problem says why; a file with a usable header but a
// damaged body returns the id and a problem.
//
// The header must be exactly the seven lines the app writes. A person reads
// the header, so judge compares every field in it that the export's list also
// holds, and a header that says something else fails the note.
func parseNoteFile(data []byte) (blockID string, header map[string]string, content []byte, problem string) {
	const start = "<!--\ndfnotes-go Block Record\n"
	const end = "\n-->\n\n"
	if !bytes.HasPrefix(data, []byte(start)) {
		return "", nil, nil, "it does not start with the note header"
	}
	// The search starts on the last line break of the opening, so a header
	// with no fields at all is still found (and then refused).
	fieldsFrom := len(start) - 1
	stop := bytes.Index(data[fieldsFrom:min(len(data), fieldsFrom+4096)], []byte(end))
	if stop < 0 {
		return "", nil, nil, "its header does not end where a note header ends"
	}
	stop += fieldsFrom
	var lines []string
	if stop > len(start) {
		lines = strings.Split(string(data[len(start):stop]), "\n")
	}
	if len(lines) != len(headerKeys) {
		return "", nil, nil, "its header does not have the lines a note header has"
	}
	header = map[string]string{}
	for i, key := range headerKeys {
		rest, ok := strings.CutPrefix(lines[i], key+":")
		value := strings.TrimLeft(rest, " ")
		if !ok || value == "" || strings.ContainsAny(value, " \t\r") {
			return "", nil, nil, "its header does not have the lines a note header has"
		}
		header[key] = value
	}
	blockID = header["block_id"]
	if !reUUID.MatchString(blockID) {
		return "", nil, nil, "its header has no usable block id"
	}
	body := data[stop+len(end):]
	if len(body) == 0 || body[len(body)-1] != '\n' {
		return blockID, header, nil, "the note file is cut short"
	}
	return blockID, header, body[:len(body)-1], ""
}

type dirEntry struct {
	name    string
	regular bool
	dir     bool
}

// listDir lists a folder inside the export, sorted by name. Links and
// anything that is neither a plain file nor a folder are reported as neither.
func listDir(root *os.Root, name string, budget *int) ([]dirEntry, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("it is not a folder")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []dirEntry
	for {
		batch, err := f.ReadDir(1024)
		for _, e := range batch {
			*budget--
			if *budget < 0 {
				return nil, errors.New("the export holds more files than this program will read")
			}
			t := e.Type()
			out = append(out, dirEntry{name: e.Name(), regular: t.IsRegular(), dir: t.IsDir()})
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

// openRegular opens a plain file inside the export. A link, device or folder
// is refused, and so is a file over max bytes.
func openRegular(root *os.Root, name string, max int64) (*os.File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("it is not a plain file")
	}
	if info.Size() > max {
		return nil, fmt.Errorf("it is larger than this program will read (%d bytes)", info.Size())
	}
	return root.Open(name)
}

func readFile(root *os.Root, name string, max int64) ([]byte, error) {
	f, err := openRegular(root, name, max)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errors.New("it is larger than this program will read")
	}
	return data, nil
}

func hashFile(root *os.Root, name string, max int64) (string, int64, error) {
	f, err := openRegular(root, name, max)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, max+1))
	if err != nil {
		return "", 0, err
	}
	if n > max {
		return "", 0, errors.New("it is larger than this program will read")
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// readOutsideFile reads a file the person chose themselves (a key file),
// which is not inside the export folder.
func readOutsideFile(name string, max int64) ([]byte, error) {
	info, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("it is not a plain file")
	}
	if info.Size() > max {
		return nil, errors.New("it is too large to be a key file")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, max))
}
