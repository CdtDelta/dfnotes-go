package export

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"dfnotes-go/internal/crypto"
	"dfnotes-go/internal/ioc"
	"dfnotes-go/internal/keyfile"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/receipt"
	"dfnotes-go/internal/services"
	"dfnotes-go/internal/verify"
	"dfnotes-go/internal/version"
)

var (
	reSanitizeTS      = regexp.MustCompile(`[^a-zA-Z0-9]`)
	reSanitizeDirName = regexp.MustCompile(`[^a-zA-Z0-9_\-]`)
)

type ProgressFunc func(stage string, percent int)

type ExportRequest struct {
	CaseID          string
	ArchivePassword string
	ArchivePath     string // absolute path chosen by the user
	ExaminerName    string
	ExaminerPubKey  []byte
	Decrypt         func([]byte) ([]byte, error) // decrypts a block ciphertext with the active case key

	// Attachments are the decrypted images the case's notes reference, and
	// MissingAttachments the references that could not be resolved. See
	// attachments.go.
	Attachments        []Attachment
	MissingAttachments []MissingAttachment
	// AuditLog is the case's audit entries, oldest first.
	AuditLog []models.AuditLog

	// Receipt is the case's stored chain receipt as a file, nil when the case
	// has none yet. ReceiptCheck compares the chain with the stored receipt
	// and returns verify.ReceiptOK, ReceiptNone or ReceiptFailed with a
	// sentence; nil skips it.
	Receipt      *receipt.File
	ReceiptCheck func(verify.Result) (status, detail string)
}

type caseMetadata struct {
	CaseID              string `json:"case_id"`
	CaseNumber          string `json:"case_number"`
	Title               string `json:"title"`
	ExaminerName        string `json:"examiner_name"`
	Organization        string `json:"organization"`
	ClassificationLevel string `json:"classification_level"`
	TicketNumber        string `json:"ticket_number"`
	Description         string `json:"description"`
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
	// CasePasswordRequired is a human-readable disclosure, not a control, so it
	// keeps the positive name even though the in-code field is NoCasePassword.
	CasePasswordRequired bool `json:"case_password_required"`
}

type blockRecord struct {
	BlockID        string `json:"block_id"`
	Sequence       int    `json:"sequence"`
	EvidenceItemID any    `json:"evidence_item_id"`
	CommittedAt    string `json:"committed_at"`
	ContentHash    string `json:"content_hash"`
	PrevBlockHash  string `json:"previous_block_hash"`
	Signature      string `json:"signature"` // base64-encoded raw Ed25519 signature
	// PayloadVersion names the signing payload the note was signed under, so
	// a checker knows which rules to apply. A file without it is version 1.
	PayloadVersion int `json:"payload_version"`
	// The fields below are set for payload version 2 notes and empty for
	// version 1. For a version 2 note previous_block_hash is empty and
	// previous_record_hash holds the link, which is to the whole previous
	// record and not to its text.
	PrevRecordHash      string `json:"previous_record_hash"`
	AuthorID            string `json:"author_id"`
	AmendsBlockID       string `json:"amends_block_id"`
	AmendReason         string `json:"amend_reason"`
	ReasonHash          string `json:"reason_hash"`
	AttachmentsManifest string `json:"attachments_manifest"`
	HashValid           bool   `json:"hash_valid"`
	SignatureValid      bool   `json:"signature_valid"`
	LinkValid           bool   `json:"link_valid"`
	Verdict             string `json:"verdict"`
	Detail              string `json:"detail"`
}

// chainVerificationFormatVersion is 3 since the file gained the payload
// version 2 fields and the receipt outcome (v0.15.0). It was 2 when it gained
// format_version, examiner_key_fingerprint_sha256 and payload_version
// (v0.14.8). Files written before that carry no version and are read as 1.
// Version 3 (v0.15.0) adds the payload version 2 fields and the receipt result.
const chainVerificationFormatVersion = 3

type chainVerification struct {
	FormatVersion     int    `json:"format_version"`
	CaseID            string `json:"case_id"`
	CaseNumber        string `json:"case_number"`
	ExportedAt        string `json:"exported_at"`
	ExaminerPublicKey string `json:"examiner_public_key"`
	// ExaminerKeyFingerprint is the SHA-256 of the key above. It is here so a
	// person can compare it with the fingerprint they were given; it proves
	// nothing by itself, since whoever alters this file can alter it too.
	ExaminerKeyFingerprint string        `json:"examiner_key_fingerprint_sha256"`
	Blocks                 []blockRecord `json:"blocks"`
	ChainIntact            bool          `json:"chain_intact"`
	TotalBlocks            int           `json:"total_blocks"`
	FailedBlocks           int           `json:"failed_blocks"`
	FirstFailureSeq        int           `json:"first_failure_seq"`
	// ReceiptStatus says how the chain compared with the case's chain
	// receipt when the export was written: "ok", "none" or "failed". The
	// receipt itself is chain_receipt.json.
	ReceiptStatus string `json:"receipt_status"`
	ReceiptDetail string `json:"receipt_detail"`
}

type taskExport struct {
	TaskID       string            `json:"task_id"`
	Title        string            `json:"title"`
	Description  string            `json:"description"`
	Status       string            `json:"status"`
	EvidenceItem string            `json:"evidence_item,omitempty"`
	TemplateName string            `json:"template_name,omitempty"`
	CreatedAt    string            `json:"created_at"`
	CompletedAt  string            `json:"completed_at,omitempty"`
	LinkedBlocks []taskLinkedBlock `json:"linked_blocks"`
}

type taskLinkedBlock struct {
	BlockID     string `json:"block_id"`
	Source      string `json:"source"`
	CommittedAt string `json:"committed_at"`
	ContentHash string `json:"content_hash"`
}

type caseFactExport struct {
	FactID         string  `json:"fact_id"`
	Type           string  `json:"type"`
	Label          string  `json:"label"`
	Value          string  `json:"value"`
	EvidenceItemID *string `json:"evidence_item_id"`
	SourceIOCID    *string `json:"source_ioc_id"`
	SourceBlockID  *string `json:"source_block_id"`
	Notes          string  `json:"notes"`
	CreatedAt      string  `json:"created_at"`
}

// caseFactsFormatVersion is 2 because source_ioc_id now holds an indicator
// id; in version 1 it held a per-occurrence ioc_entries id.
const caseFactsFormatVersion = 2

type caseFactsSummary struct {
	FormatVersion int              `json:"format_version"`
	ExportedAt    string           `json:"exported_at"`
	Count         int              `json:"count"`
	Facts         []caseFactExport `json:"facts"`
}

// ExportCase collects all case data, builds a directory tree, archives it with
// 7z AES-256 encryption (shelling out to the 7z CLI), and returns the archive path.
func ExportCase(
	ctx context.Context,
	req ExportRequest,
	caseData *services.CaseResponse,
	evidenceItems []services.EvidenceResponse,
	masterBlocks []services.NoteBlockResponse,
	evidenceBlockMap map[string][]services.NoteBlockResponse,
	rawBlocks []models.NoteBlock,
	indicators []ioc.Indicator,
	timelineEntries []models.TimelineEntry,
	tasks []models.Task,
	caseFacts []models.CaseFact,
	progress ProgressFunc,
) (string, error) {
	if _, err := exec.LookPath("7z"); err != nil {
		return "", fmt.Errorf("7z binary not found -- install p7zip-full to enable export")
	}

	progress("preparing export directory", 5)

	tmpDir, err := os.MkdirTemp("", tempDirPattern)
	if err != nil {
		return "", fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	if err := WriteTree(tmpDir, req, caseData, evidenceItems, masterBlocks, evidenceBlockMap, rawBlocks, indicators, timelineEntries, tasks, caseFacts, progress); err != nil {
		return "", err
	}

	// --- create archive ---
	progress("creating encrypted archive", 85)
	archivePath := req.ArchivePath

	if err := create7z(archivePath, tmpDir, req.ArchivePassword); err != nil {
		// Nothing to clean up at archivePath: create7z only puts a finished
		// archive there, and anything already at that path is left alone.
		return "", err
	}

	progress("done", 100)
	return archivePath, nil
}

// WriteTree writes the files of a case export into tmpDir, which must exist
// and be empty. ExportCase archives the result; tests and the export checker's
// tests read it as a folder.
func WriteTree(
	tmpDir string,
	req ExportRequest,
	caseData *services.CaseResponse,
	evidenceItems []services.EvidenceResponse,
	masterBlocks []services.NoteBlockResponse,
	evidenceBlockMap map[string][]services.NoteBlockResponse,
	rawBlocks []models.NoteBlock,
	indicators []ioc.Indicator,
	timelineEntries []models.TimelineEntry,
	tasks []models.Task,
	caseFacts []models.CaseFact,
	progress ProgressFunc,
) error {
	// --- case_metadata.json ---
	progress("writing case metadata", 10)
	meta := caseMetadata{
		CaseID:               caseData.CaseID,
		CaseNumber:           caseData.CaseNumber,
		Title:                caseData.Title,
		ExaminerName:         req.ExaminerName,
		Organization:         caseData.Organization,
		ClassificationLevel:  caseData.Classification,
		TicketNumber:         caseData.TicketNumber,
		Description:          caseData.Description,
		CreatedAt:            caseData.CreatedAt,
		UpdatedAt:            caseData.UpdatedAt,
		CasePasswordRequired: !caseData.NoCasePassword,
	}
	if err := writeJSON(filepath.Join(tmpDir, "case_metadata.json"), meta); err != nil {
		return err
	}

	// The database file is deliberately not part of the archive. It holds
	// every case, not just this one, so including it would hand the recipient
	// the other cases' metadata. Everything needed to read and verify this
	// case is written below as plain files instead.

	// --- master notes ---
	progress("writing note blocks", 25)
	masterDir := filepath.Join(tmpDir, "master_notes")
	if err := os.MkdirAll(masterDir, 0o700); err != nil {
		return err
	}
	for i, block := range masterBlocks {
		filename := fmt.Sprintf("block_%03d_%s.md", i+1, sanitizeTS(block.CreatedAt))
		content := formatBlockFile(block, "master_notes", i+1)
		if err := os.WriteFile(filepath.Join(masterDir, filename), []byte(content), 0o600); err != nil {
			return fmt.Errorf("write block %s: %w", block.BlockID, err)
		}
	}

	// --- evidence items ---
	progress("writing evidence items", 40)
	evidDir := filepath.Join(tmpDir, "evidence")
	if err := os.MkdirAll(evidDir, 0o700); err != nil {
		return err
	}
	for _, item := range evidenceItems {
		dirName := sanitizeDirName(item.EvidenceItemID + "_" + item.Name)
		itemDir := filepath.Join(evidDir, dirName)
		if err := os.MkdirAll(itemDir, 0o700); err != nil {
			return err
		}

		// metadata.json
		evMeta := buildEvidenceMeta(item)
		if err := writeJSON(filepath.Join(itemDir, "metadata.json"), evMeta); err != nil {
			return err
		}

		// note blocks
		blocks := evidenceBlockMap[item.EvidenceItemID]
		for i, block := range blocks {
			filename := fmt.Sprintf("block_%03d_%s.md", i+1, sanitizeTS(block.CreatedAt))
			content := formatBlockFile(block, item.EvidenceItemID, i+1)
			if err := os.WriteFile(filepath.Join(itemDir, filename), []byte(content), 0o600); err != nil {
				return fmt.Errorf("write evidence block %s: %w", block.BlockID, err)
			}
		}
	}

	// --- ioc_summary.json ---
	progress("writing IOC summary", 55)
	// Evidence item index for evidence number labels, shared with tasks.json
	evidenceIndex := make(map[string]string, len(evidenceItems))
	for _, item := range evidenceItems {
		evidenceIndex[item.EvidenceItemID] = item.ItemNumber
	}
	iocSummary, missingSeq := buildIOCSummaryV2(indicators, verify.SequenceByBlock(rawBlocks), evidenceIndex, time.Now())
	if missingSeq > 0 {
		log.Printf("export: %d IOC occurrence(s) reference blocks not in the chain; block_sequence set to 0", missingSeq)
	}
	if err := writeJSON(filepath.Join(tmpDir, "ioc_summary.json"), iocSummary); err != nil {
		return err
	}

	// --- timeline.json ---
	progress("writing timeline", 65)
	if err := writeJSON(filepath.Join(tmpDir, "timeline.json"), timelineEntries); err != nil {
		return err
	}

	// --- tasks.json ---
	progress("writing tasks", 68)
	taskExports := make([]taskExport, 0, len(tasks))
	for _, t := range tasks {
		evLabel := ""
		if t.EvidenceItemID != nil {
			if label, ok := evidenceIndex[*t.EvidenceItemID]; ok {
				evLabel = label
			}
		}
		tname := ""
		if t.TemplateName != nil {
			tname = *t.TemplateName
		}
		cat := ""
		if t.CompletedAt != nil {
			cat = *t.CompletedAt
		}
		linkedBlocks := make([]taskLinkedBlock, 0, len(t.LinkedBlocks))
		for _, lb := range t.LinkedBlocks {
			src := "master_notes"
			if lb.Source != "" {
				if label, ok := evidenceIndex[lb.Source]; ok {
					src = label
				} else {
					src = lb.Source
				}
			}
			linkedBlocks = append(linkedBlocks, taskLinkedBlock{
				BlockID:     lb.BlockID,
				Source:      src,
				CommittedAt: lb.CommittedAt,
				ContentHash: lb.ContentHash,
			})
		}
		taskExports = append(taskExports, taskExport{
			TaskID:       t.TaskID,
			Title:        t.Title,
			Description:  t.Description,
			Status:       string(t.Status),
			EvidenceItem: evLabel,
			TemplateName: tname,
			CreatedAt:    t.CreatedAt,
			CompletedAt:  cat,
			LinkedBlocks: linkedBlocks,
		})
	}
	if err := writeJSON(filepath.Join(tmpDir, "tasks.json"), taskExports); err != nil {
		return err
	}

	// --- case_facts.json ---
	progress("writing case facts", 71)
	factExports := make([]caseFactExport, 0, len(caseFacts))
	for _, f := range caseFacts {
		factExports = append(factExports, caseFactExport{
			FactID:         f.FactID,
			Type:           f.Type,
			Label:          f.Label,
			Value:          f.Value,
			EvidenceItemID: f.EvidenceItemID,
			SourceIOCID:    f.SourceIOCID,
			SourceBlockID:  f.SourceBlockID,
			Notes:          f.Notes,
			CreatedAt:      f.CreatedAt,
		})
	}
	factsEnvelope := caseFactsSummary{
		FormatVersion: caseFactsFormatVersion,
		ExportedAt:    time.Now().UTC().Format(time.RFC3339),
		Count:         len(factExports),
		Facts:         factExports,
	}
	if err := writeJSON(filepath.Join(tmpDir, "case_facts.json"), factsEnvelope); err != nil {
		return err
	}

	// --- attachments/ ---
	progress("writing attachments", 72)
	if err := writeAttachments(tmpDir, req.Attachments, req.MissingAttachments, time.Now()); err != nil {
		return err
	}

	// --- audit_log.json ---
	progress("writing audit log", 74)
	if err := writeJSON(filepath.Join(tmpDir, "audit_log.json"), buildAuditLogExport(req.AuditLog, time.Now())); err != nil {
		return err
	}

	// --- chain_verification.json ---
	progress("verifying chain", 75)
	cv := buildChainVerification(caseData, rawBlocks, ed25519.PublicKey(req.ExaminerPubKey), req)
	// --- chain_receipt.json ---
	if req.Receipt != nil {
		data, err := req.Receipt.Marshal()
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tmpDir, "chain_receipt.json"), data, 0o600); err != nil {
			return fmt.Errorf("write chain_receipt.json: %w", err)
		}
	}
	if err := writeJSON(filepath.Join(tmpDir, "chain_verification.json"), cv); err != nil {
		return err
	}

	// --- HOW_TO_VERIFY.txt ---
	v1Notes := 0
	for _, b := range cv.Blocks {
		if b.PayloadVersion < 2 {
			v1Notes++
		}
	}
	howTo := buildHowToVerify(cleanLine(caseData.CaseNumber), cv.ExportedAt, req.ExaminerPubKey, len(cv.Blocks), v1Notes, req.Receipt != nil)
	if err := os.WriteFile(filepath.Join(tmpDir, howToVerifyName), []byte(howTo), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", howToVerifyName, err)
	}

	// --- README.txt ---
	progress("writing README", 80)
	readme := buildREADME(caseData, req.ExaminerName)
	if err := os.WriteFile(filepath.Join(tmpDir, "README.txt"), []byte(readme), 0o600); err != nil {
		return fmt.Errorf("write README: %w", err)
	}

	return nil
}

func create7z(archivePath, srcDir, password string) error {
	// 7z "a" adds to an archive that already exists, so a file the user chose
	// to overwrite would keep its old contents alongside the new ones. The new
	// archive is therefore built under a temporary name in the same folder and
	// renamed over the destination only once 7z has succeeded. An existing
	// archive is never removed first: if 7z fails or is not installed, it is
	// still there.
	tmpPath, err := partialArchivePath(archivePath)
	if err != nil {
		return err
	}

	// Run 7z with srcDir as the working directory so that "." refers to its
	// contents; this adds files at the archive root with no srcDir prefix.
	// -mhe=on encrypts file headers too.
	// -mx=0 stores without compression (fast; forensic archives are unambiguous).
	// How the password reaches 7z is platform specific, see sevenzip_*.go.
	out, err := run7z(srcDir, password, "-mhe=on", "-mx=0", "-t7z", tmpPath, ".")
	if err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("7z failed: %w -- %s", err, out)
	}
	if err := os.Rename(tmpPath, archivePath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("move finished archive into place: %w", err)
	}
	return nil
}

// partialArchivePath returns an unused name next to archivePath for the
// archive while it is being written. It ends in .7z so 7z does not append an
// extension of its own. The file is not created.
func partialArchivePath(archivePath string) (string, error) {
	dir, base := filepath.Split(archivePath)
	suffix := make([]byte, 6)
	for i := 0; i < 10; i++ {
		if _, err := rand.Read(suffix); err != nil {
			return "", fmt.Errorf("name temporary archive: %w", err)
		}
		candidate := filepath.Join(dir, fmt.Sprintf(".%s.%x.partial.7z", base, suffix))
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("name temporary archive: no unused name next to %s", archivePath)
}

// formatBlockFile writes a note file: a seven-line header, two more lines
// when the note is an amendment, then the note text exactly as it was hashed.
func formatBlockFile(block services.NoteBlockResponse, evidenceItemID string, seq int) string {
	amendment := ""
	if block.AmendsBlockID != "" {
		amendment = fmt.Sprintf("amends_block_id:     %s\namendment_reason:    %s\n", block.AmendsBlockID, cleanLine(block.AmendReason))
	}
	return fmt.Sprintf(`<!--
dfnotes-go Block Record
block_id:            %s
case_id:             %s
evidence_item_id:    %s
committed_at:        %s
content_hash:        %s
previous_block_hash: %s
examiner:            %s
%s-->

%s
`, block.BlockID, block.CaseID, evidenceItemID, block.CreatedAt,
		block.ContentHash, block.PrevHash, block.AuthorID, amendment, block.Content)
}

func buildChainVerification(caseData *services.CaseResponse, rawBlocks []models.NoteBlock, pubKey ed25519.PublicKey, req ExportRequest) chainVerification {
	pubKeyHex := hex.EncodeToString(pubKey)
	// Images are checked against the very files this export carries.
	exported := make(map[string]string, len(req.Attachments))
	for _, att := range req.Attachments {
		exported[att.ID] = crypto.HashContent(att.Data)
	}
	images := func(id string) (string, bool) { h, ok := exported[id]; return h, ok }
	res := verify.ChainWithImages(rawBlocks, pubKey, req.Decrypt, images)
	if req.ReceiptCheck != nil {
		res.ApplyReceipt(req.ReceiptCheck(res))
	}

	records := make([]blockRecord, 0, len(res.Blocks))
	for i, br := range res.Blocks {
		var evidID any
		if br.EvidenceItemID != "" {
			evidID = br.EvidenceItemID
		}
		// Raw signing-payload fields come from the same ordered rawBlocks slice
		// so a third party can rebuild the signed payload and verify independently.
		rec := blockRecord{
			BlockID:        br.BlockID,
			Sequence:       br.Sequence,
			EvidenceItemID: evidID,
			CommittedAt:    br.CommittedAt,
			PayloadVersion: br.PayloadVersion,
			HashValid:      br.HashValid,
			SignatureValid: br.SignatureValid,
			LinkValid:      br.LinkValid,
			Verdict:        string(br.Verdict),
			Detail:         br.Detail,
		}
		if i < len(rawBlocks) {
			b := rawBlocks[i]
			rec.ContentHash = b.ContentHash
			rec.Signature = base64.StdEncoding.EncodeToString(b.Signature)
			if verify.Version(b) == verify.PayloadV2 {
				rec.PrevRecordHash = b.PrevHash
				rec.AuthorID = b.AuthorID
				rec.ReasonHash = b.ReasonHash
				rec.AttachmentsManifest = b.AttachmentsManifest
				if b.AmendsBlockID != nil {
					rec.AmendsBlockID = *b.AmendsBlockID
					if reason, err := req.Decrypt(b.EncryptedReason); err == nil {
						rec.AmendReason = string(reason)
					}
				}
			} else {
				rec.PrevBlockHash = b.PrevHash
			}
		}
		records = append(records, rec)
	}

	return chainVerification{
		FormatVersion:          chainVerificationFormatVersion,
		CaseID:                 caseData.CaseID,
		CaseNumber:             caseData.CaseNumber,
		ExportedAt:             time.Now().UTC().Format(time.RFC3339),
		ExaminerPublicKey:      pubKeyHex,
		ExaminerKeyFingerprint: keyfile.Fingerprint(pubKey),
		Blocks:                 records,
		ChainIntact:            res.ChainIntact,
		TotalBlocks:            res.TotalBlocks,
		FailedBlocks:           res.FailedBlocks,
		FirstFailureSeq:        res.FirstFailureSeq,
		ReceiptStatus:          res.ReceiptStatus,
		ReceiptDetail:          res.ReceiptDetail,
	}
}

type evidenceMeta struct {
	ItemID          string                          `json:"item_id"`
	ItemNumber      string                          `json:"item_number"`
	Name            string                          `json:"name"`
	Description     string                          `json:"description"`
	Type            string                          `json:"type"`
	AcquisitionHash string                          `json:"acquisition_hash"`
	Status          string                          `json:"status"`
	CurrentLocation string                          `json:"current_location"`
	ArchiveLocation string                          `json:"archive_location"`
	CreatedAt       string                          `json:"created_at"`
	ChainOfCustody  []services.CustodyEntryResponse `json:"chain_of_custody"`
}

func buildEvidenceMeta(item services.EvidenceResponse) evidenceMeta {
	return evidenceMeta{
		ItemID:          item.EvidenceItemID,
		ItemNumber:      item.ItemNumber,
		Name:            item.Name,
		Description:     item.Description,
		Type:            item.EvidenceType,
		AcquisitionHash: item.ContentHash,
		Status:          item.Status,
		CurrentLocation: item.CurrentLocation,
		ArchiveLocation: item.ArchiveLocation,
		CreatedAt:       item.CreatedAt,
		ChainOfCustody:  item.CustodyLog,
	}
}

func buildREADME(caseData *services.CaseResponse, examiner string) string {
	return fmt.Sprintf(`dfnotes-go Case Export
======================
Case Number: %s
Exported At: %s
Exported By: %s
dfnotes-go Version: %s

CONTENTS
--------
case_metadata.json  - Case metadata in plaintext JSON.
master_notes/       - Committed note blocks from Master Notes tab (markdown).
evidence/           - Per-evidence-item metadata and note blocks.
attachments/        - Images referenced by the notes, one file per attachment, plus
                      index.json. A note refers to an image as attachment:<id>; the
                      file is named <id> with an extension, and index.json lists the
                      original file name, type, size, SHA-256 and the blocks that
                      reference it. Note files are never rewritten to point at them.
ioc_summary.json    - Case-wide IOC indicators with status and every occurrence (format_version 2).
timeline.json       - All timeline entries (timestamps in UTC; timestamp_as_entered holds the original when entered with a UTC offset).
tasks.json          - All investigation tasks with status and linked block references.
case_facts.json     - All case facts (format_version 2; source_ioc_id refers to an indicator).
audit_log.json      - This case's audit log entries, oldest first. Not signed.
chain_verification.json - Full hash chain data for independent verification.
chain_receipt.json  - Signed statement of how many notes the case holds and which
                      is last. Absent when every note predates dfnotes-go 0.15.0.
HOW_TO_VERIFY.txt   - How to check this export, for the person who receives it.

The dfnotes-go database is not included. It holds every case in the
installation, not only this one. Everything in this archive is readable without
dfnotes-go; to reopen the case in the application, use the original database
or one of its backups.

VERIFICATION
------------
HOW_TO_VERIFY.txt, next to this file, explains how someone who was given this
export checks it: with the examiner's public key file and the dfnotes-verify
program, both obtained separately from this archive. chain_verification.json
holds the signed fields for every note, and each markdown block file starts
with a header giving its block id, content hash and previous block hash. An
amendment's header also names the note it amends and the reason.
Chain of custody entries in evidence metadata are not signed.
`,
		caseData.CaseNumber,
		time.Now().UTC().Format(time.RFC3339),
		examiner,
		version.AppVersion,
	)
}

// cleanLine keeps free text from the database on one line of a text file.
func cleanLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", filepath.Base(path), err)
	}
	return os.WriteFile(path, data, 0o600)
}

func sanitizeTS(ts string) string {
	return reSanitizeTS.ReplaceAllString(ts, "")
}

func sanitizeDirName(s string) string {
	return reSanitizeDirName.ReplaceAllString(s, "_")
}
