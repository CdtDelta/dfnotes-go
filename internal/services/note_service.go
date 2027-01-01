package services

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"dfnotes-go/internal/crypto"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/receipt"
	"dfnotes-go/internal/timer"
	"dfnotes-go/internal/verify"
	"dfnotes-go/internal/version"

	"github.com/google/uuid"
)

type UnlockCaseRequest struct {
	CaseID       string `json:"case_id"`
	CasePassword string `json:"case_password"`
}

type CommitNoteRequest struct {
	CaseID         string `json:"case_id"`
	Content        string `json:"content"`
	EvidenceItemID string `json:"evidence_item_id"`
	// AmendsBlockID, when set, makes the note an amendment of that note (or
	// of the original that note amends). Reason is then required.
	AmendsBlockID string `json:"amends_block_id"`
	Reason        string `json:"reason"`
}

type NoteBlockResponse struct {
	BlockID     string        `json:"block_id"`
	CaseID      string        `json:"case_id"`
	Content     string        `json:"content"`
	ContentHash string        `json:"content_hash"`
	PrevHash    string        `json:"prev_hash"`
	AuthorID    string        `json:"author_id"`
	CreatedAt   string        `json:"created_at"`
	Verified    bool          `json:"verified"`
	Tags        []TagResponse `json:"tags"`

	EvidenceItemID string `json:"evidence_item_id"`
	PayloadVersion int    `json:"payload_version"`
	// Sequence is the note's number in the case, counted from 1.
	Sequence int `json:"sequence"`
	// ImageHashes gives the signed SHA-256 of each image a version 2 note
	// shows, by attachment id. The screen compares a loaded image with it.
	ImageHashes map[string]string `json:"image_hashes,omitempty"`

	// Set on an amendment: the original note, its number, the reason, and
	// whether a newer amendment of the same note exists.
	AmendsBlockID  string `json:"amends_block_id,omitempty"`
	AmendsSequence int    `json:"amends_sequence,omitempty"`
	AmendReason    string `json:"amend_reason,omitempty"`
	Superseded     bool   `json:"superseded,omitempty"`
	// Set on a note that has been amended: the newest amendment.
	AmendedByBlockID  string `json:"amended_by_block_id,omitempty"`
	AmendedBySequence int    `json:"amended_by_sequence,omitempty"`
	AmendedAt         string `json:"amended_at,omitempty"`
	// AmendDraftAt is set on an original note when an unfinished amendment
	// of it is saved as a draft: the time it was last saved.
	AmendDraftAt string `json:"amend_draft_at,omitempty"`
}

type SaveAttachmentRequest struct {
	CaseID      string `json:"case_id"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Data        string `json:"data"`
}

type AttachmentResponse struct {
	AttachmentID string `json:"attachment_id"`
	Filename     string `json:"filename"`
	ContentType  string `json:"content_type"`
	Data         string `json:"data"`
	// SHA256 is the hash of the image as stored, set by GetAttachment. The
	// screen compares it with the hash the note signed.
	SHA256 string `json:"sha256"`
}

type NoteService struct {
	noteBlockRepo  models.NoteBlockRepository
	caseRepo       models.CaseRepository
	auditRepo      models.AuditLogRepository
	attachmentRepo models.AttachmentRepository
	session        *Session
	timerService   timer.Service
	mu             sync.RWMutex
	caseKeys       map[string][]byte
	drafts         DraftStore // caseID → decrypted case key

	// commitMu makes "read the last block, then insert the new one" a single
	// step. Without it two commits running at once could both link to the
	// same previous block. It changes nothing about what is hashed or signed.
	commitMu sync.Mutex
}

func NewNoteService(
	noteBlockRepo models.NoteBlockRepository,
	caseRepo models.CaseRepository,
	auditRepo models.AuditLogRepository,
	attachmentRepo models.AttachmentRepository,
	session *Session,
	timerService timer.Service,
) *NoteService {
	return &NoteService{
		noteBlockRepo:  noteBlockRepo,
		caseRepo:       caseRepo,
		auditRepo:      auditRepo,
		attachmentRepo: attachmentRepo,
		session:        session,
		timerService:   timerService,
		caseKeys:       make(map[string][]byte),
	}
}

func (s *NoteService) UnlockCase(ctx context.Context, req UnlockCaseRequest) error {
	if !s.session.IsAuthenticated() {
		return errors.New("not authenticated")
	}
	if req.CaseID == "" {
		return errors.New("case ID is required")
	}

	c, err := s.caseRepo.GetByID(ctx, req.CaseID)
	if err != nil {
		return err
	}

	if c.NoCasePassword {
		return s.unlockWithoutPassword(ctx, c)
	}

	// The password check can only happen once the case is loaded, because
	// passwordless cases accept an empty password.
	if req.CasePassword == "" {
		return errors.New("case ID and case password are required")
	}

	// Derive what the case key should be from the entered password
	candidateKey := crypto.DeriveKey(req.CasePassword, c.Salt)

	// Unwrap the real case key stored at creation time (encrypted under user's master key)
	storedKey, err := crypto.Decrypt(s.session.DerivedKey(), c.EncryptedKey)
	if err != nil {
		clear(candidateKey)
		return errors.New("invalid case password")
	}

	// Constant-time compare so response timing does not leak how many key
	// bytes matched.
	match := subtle.ConstantTimeCompare(candidateKey, storedKey) == 1
	clear(storedKey)
	if !match {
		clear(candidateKey)
		return errors.New("invalid case password")
	}

	s.mu.Lock()
	s.caseKeys[req.CaseID] = candidateKey
	s.mu.Unlock()

	s.auditUnlock(ctx, c.CaseID, "password")
	return nil
}

// unlockWithoutPassword unwraps the case key with the master key alone. Any
// supplied password is ignored; there is nothing to compare it against.
func (s *NoteService) unlockWithoutPassword(ctx context.Context, c *models.Case) error {
	storedKey, err := crypto.Decrypt(s.session.DerivedKey(), c.EncryptedKey)
	if err != nil {
		return errors.New("unable to unlock case: case key could not be decrypted")
	}

	s.mu.Lock()
	s.caseKeys[c.CaseID] = storedKey
	s.mu.Unlock()

	s.auditUnlock(ctx, c.CaseID, "no_password")
	return nil
}

// auditUnlock records a successful unlock and how it was authorized, so the
// audit trail shows which cases were opened without a case password.
func (s *NoteService) auditUnlock(ctx context.Context, caseID, method string) {
	details, _ := json.Marshal(map[string]string{"method": method})
	recordAudit(ctx, s.auditRepo, &models.AuditLog{
		LogID:      uuid.New().String(),
		CaseID:     &caseID,
		UserID:     s.session.User().UserID,
		Action:     models.AuditActionUnlock,
		EntityType: "case",
		EntityID:   caseID,
		Details:    details,
		CreatedAt:  time.Now().UTC(),
	})
}

// HasActiveCases returns true if any case is currently unlocked.
func (s *NoteService) HasActiveCases() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.caseKeys) > 0
}

// IsCaseUnlocked reports whether the case's key is in memory, which is what
// "unlocked" means: the case password was given, or the case has none and was
// opened.
func (s *NoteService) IsCaseUnlocked(caseID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.caseKeys[caseID]
	return ok
}

// SoleActiveCaseID returns the ID of the unlocked case, or "" if none is
// unlocked. The interface keeps one case unlocked at a time. If more than one
// ever is, it returns an error instead of picking one: map order is random,
// and an export of the wrong case must not be possible.
func (s *NoteService) SoleActiveCaseID() (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.caseKeys) > 1 {
		return "", errors.New("more than one case is unlocked; lock the others first")
	}
	for id := range s.caseKeys {
		return id, nil
	}
	return "", nil
}

func (s *NoteService) LockCase(ctx context.Context, caseID string) error {
	if !s.session.IsAuthenticated() {
		return errors.New("not authenticated")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if key, ok := s.caseKeys[caseID]; ok {
		for i := range key {
			key[i] = 0
		}
		delete(s.caseKeys, caseID)
	}

	return nil
}

func (s *NoteService) getCaseKey(caseID string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, ok := s.caseKeys[caseID]
	if !ok {
		return nil, errors.New("case is locked")
	}
	// A copy: locking zeroes the stored key in place, and an encryption
	// already under way must finish with the whole key.
	return append([]byte(nil), key...), nil
}

// DecryptBlockContent decrypts a note block's encrypted body using the active case key.
// Returns an error if the case is locked.
func (s *NoteService) DecryptBlockContent(caseID string, encryptedBody []byte) (string, error) {
	key, err := s.getCaseKey(caseID)
	if err != nil {
		return "", err
	}
	plaintext, err := crypto.Decrypt(key, encryptedBody)
	if err != nil {
		return "", fmt.Errorf("decrypt block: %w", err)
	}
	return string(plaintext), nil
}

// MaxAmendReason bounds an amendment reason. A reason is one line of text.
const MaxAmendReason = 1000

// cleanReason trims a reason and folds any line breaks and control
// characters into spaces, so a reason is always a single line wherever it
// is shown or exported.
func cleanReason(reason string) string {
	reason = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, reason)
	return strings.Join(strings.Fields(reason), " ")
}

// imageHasher returns the function that gives the SHA-256 of an image of
// this case as it is stored now, decrypted. An image of another case, a
// missing image and one that does not decrypt all count as missing.
func (s *NoteService) imageHasher(ctx context.Context, caseID string, caseKey []byte) verify.ImageHasher {
	return func(attachmentID string) (string, bool) {
		att, err := s.attachmentRepo.GetByID(ctx, attachmentID)
		if err != nil || att.CaseID != caseID {
			return "", false
		}
		plaintext, err := crypto.Decrypt(caseKey, att.EncryptedData)
		if err != nil {
			return "", false
		}
		return crypto.HashContent(plaintext), true
	}
}

// ReceiptMismatchError is returned by CommitNote when the chain receipt
// stored for the case does not match the notes the case holds. Nothing was
// committed. Committing anyway would sign a new receipt over the notes as
// they are now and so hide what the old receipt shows.
type ReceiptMismatchError struct{ Detail string }

// ReceiptMismatchPrefix starts the error text, so the screens can tell this
// refusal from any other and offer the way forward.
const ReceiptMismatchPrefix = "chain receipt mismatch: "

func (e *ReceiptMismatchError) Error() string {
	return ReceiptMismatchPrefix + e.Detail + ". The note was not committed."
}

// MismatchRecordHeading is the first line of the note RecordReceiptMismatch
// commits.
const MismatchRecordHeading = verify.MismatchRecordHeading

// CommitNote signs and stores a note. It refuses with a
// *ReceiptMismatchError when the stored chain receipt does not match the
// case.
func (s *NoteService) CommitNote(ctx context.Context, req CommitNoteRequest) (*NoteBlockResponse, error) {
	return s.commitNote(ctx, req, nil)
}

// RecordReceiptMismatch is the way forward after CommitNote refused: it
// commits a signed Master Notes entry, written by the app, stating what the
// receipt recorded, what the case holds and the examiner's explanation. The
// new receipt then covers the notes as they are, and the record of the
// mismatch stays in the chain for good. It refuses when the receipt matches.
func (s *NoteService) RecordReceiptMismatch(ctx context.Context, caseID, explanation string) (*NoteBlockResponse, error) {
	explanation = cleanReason(explanation)
	if explanation == "" {
		return nil, errors.New("an explanation is required to record a chain receipt mismatch")
	}
	if utf8.RuneCountInString(explanation) > MaxAmendReason {
		return nil, fmt.Errorf("the explanation is too long (limit %d characters)", MaxAmendReason)
	}
	record := func(detail string, notes int) string {
		return fmt.Sprintf("%s\n\nWhen this entry was committed, the chain receipt stored for this case did not match the notes in the case.\n\n"+
			"- Finding: %s\n- Notes in the case before this entry: %d\n- Examiner's explanation: %s\n\n"+
			"This entry was written by dfnotes-go when the examiner chose to continue adding notes. "+
			"Notes committed after it are covered by a new receipt. It does not show what, if anything, was removed.",
			MismatchRecordHeading, detail, notes, explanation)
	}
	return s.commitNote(ctx, CommitNoteRequest{CaseID: caseID, Content: "pending"}, record)
}

// restoreToContinue ends the messages for damage that neither Commit Note
// nor a mismatch record can continue past.
const restoreToContinue = "This cannot be continued by recording a mismatch: restore a backup taken before the damage (Help > Backup), then re-enter any notes written since."

// commitNote does the work of CommitNote. mismatchRecord is nil for an
// ordinary note; otherwise the stored receipt must be failing and the
// note's text is what mismatchRecord returns for the finding.
func (s *NoteService) commitNote(ctx context.Context, req CommitNoteRequest, mismatchRecord func(detail string, notes int) string) (*NoteBlockResponse, error) {
	if !s.session.IsAuthenticated() {
		return nil, errors.New("not authenticated")
	}
	if req.CaseID == "" || req.Content == "" {
		return nil, errors.New("case ID and content are required")
	}
	reason := cleanReason(req.Reason)
	if req.AmendsBlockID != "" {
		if reason == "" {
			return nil, errors.New("a reason is required to amend a note")
		}
		if utf8.RuneCountInString(reason) > MaxAmendReason {
			return nil, fmt.Errorf("the reason is too long (limit %d characters)", MaxAmendReason)
		}
	}

	// Held from reading the last block until the new block is stored, so
	// no other commit can link to the same previous block in between.
	// LockAll takes it too: a commit either finishes whole before the
	// session is locked or is refused after it.
	s.commitMu.Lock()
	defer s.commitMu.Unlock()

	if !s.session.IsAuthenticated() {
		return nil, errors.New("not authenticated")
	}
	caseKey, err := s.getCaseKey(req.CaseID)
	if err != nil {
		return nil, err
	}
	user := s.session.User()
	privateKey := s.session.PrivateKey()
	if user == nil || privateKey == nil {
		return nil, errors.New("not authenticated")
	}
	decrypt := func(ct []byte) ([]byte, error) { return crypto.Decrypt(caseKey, ct) }

	// The whole chain is read, not only the last note: the new note's
	// sequence number and link come from it, and an amendment needs the
	// note it amends.
	chain, err := s.noteBlockRepo.ListByCaseChainOrder(ctx, req.CaseID)
	if err != nil {
		return nil, err
	}

	evidenceItemID := req.EvidenceItemID
	amendsBlockID := ""
	if req.AmendsBlockID != "" {
		original, current, err := amendTarget(chain, req.AmendsBlockID)
		if err != nil {
			return nil, err
		}
		// An amendment always points at the original note and stays on the
		// original's evidence item, whatever the request says.
		amendsBlockID = original.BlockID
		evidenceItemID = ""
		if original.EvidenceItemID != nil {
			evidenceItemID = *original.EvidenceItemID
		}
		if text, err := decrypt(current.EncryptedBody); err == nil && string(text) == req.Content {
			return nil, errors.New("the amended text is the same as the note it amends")
		}
	}

	// Link to the whole previous record, version 1 or 2, not to its text.
	prevRecordHash := "genesis"
	sequence := 1
	if n := len(chain); n > 0 {
		last := chain[n-1]
		prevRecordHash = verify.RecordHashOf(last)
		if prevRecordHash == "" {
			return nil, errors.New("the last note in this case is damaged, so no note can be added after it. Run Verify Chain to see what it found. " + restoreToContinue)
		}
		sequence = last.Sequence + 1
		if last.Sequence != n {
			return nil, fmt.Errorf("a note is missing from inside this case or its notes are out of order (it holds %d notes and the last one is numbered %d), so no note can be added. Run Verify Chain to see where. "+restoreToContinue, n, last.Sequence)
		}
	}

	// The stored receipt must still describe the notes this one is about
	// to follow. Checked here, under the commit lock, because storing the
	// note replaces the receipt: a commit onto a shortened chain would sign
	// a fresh receipt over it and the removal would no longer show.
	hasV2 := false
	for i := range chain {
		hasV2 = hasV2 || verify.Version(chain[i]) == verify.PayloadV2
	}
	status, detail := receiptStatus(ctx, s.noteBlockRepo, req.CaseID, hasV2, len(chain), prevRecordHash, ed25519.PublicKey(user.PublicKey))
	switch {
	case mismatchRecord == nil && status == verify.ReceiptFailed:
		return nil, &ReceiptMismatchError{Detail: detail}
	case mismatchRecord != nil && status != verify.ReceiptFailed:
		return nil, errors.New("the chain receipt matches this case; there is no mismatch to record")
	case mismatchRecord != nil:
		req.Content = mismatchRecord(detail, len(chain))
	}

	// generate identity-of-block fields BEFORE signing
	now := time.Now().UTC()
	blockID := uuid.New().String()

	contentHash := crypto.HashContent([]byte(req.Content))

	// Every image the note shows is hashed as stored and the list is signed
	// with the note. A note that names an image the case does not hold is
	// refused, because its signature could never be checked.
	manifest, missing := verify.BuildManifest(verify.AttachmentIDs(req.Content), s.imageHasher(ctx, req.CaseID, caseKey))
	if missing != "" {
		return nil, fmt.Errorf("image %s is not in this case; remove it from the note or attach it again", missing)
	}

	// Encrypt the content with the case key
	encryptedBody, err := crypto.Encrypt(caseKey, []byte(req.Content))
	if err != nil {
		return nil, err
	}

	block := &models.NoteBlock{
		BlockID:             blockID,
		CaseID:              req.CaseID,
		ContentHash:         contentHash,
		PrevHash:            prevRecordHash,
		EncryptedBody:       encryptedBody,
		AuthorID:            user.UserID,
		CreatedAt:           now,
		PayloadVersion:      verify.PayloadV2,
		Sequence:            sequence,
		AttachmentsManifest: manifest,
	}
	if evidenceItemID != "" {
		block.EvidenceItemID = &evidenceItemID
	}
	if amendsBlockID != "" {
		block.AmendsBlockID = &amendsBlockID
		block.ReasonHash = crypto.HashContent([]byte(reason))
		if block.EncryptedReason, err = crypto.Encrypt(caseKey, []byte(reason)); err != nil {
			return nil, err
		}
	}

	// Sign the version 2 payload. PayloadFor is the same function the
	// verifier uses, so what is signed is by construction what is checked.
	payload, ok := verify.PayloadFor(*block)
	if !ok {
		return nil, errors.New("the note could not be signed: a field is not in the expected form")
	}
	block.Signature = crypto.Sign(privateKey, payload)

	// The chain receipt names this note as the new head and is stored in
	// the same transaction as the note.
	head := crypto.RecordHash(payload, block.Signature)
	receiptSig, err := receipt.Sign(privateKey, req.CaseID, sequence, head, now)
	if err != nil {
		return nil, err
	}
	rc := &models.ChainReceipt{CaseID: req.CaseID, NoteCount: sequence, HeadRecordHash: head, IssuedAt: now, Signature: receiptSig}

	// The draft this note was typed as goes in the same transaction. An
	// amendment has its own draft; a mismatch record was not typed at all,
	// and the note the examiner was writing when Commit Note refused must
	// keep its draft.
	var clearDraft *string
	switch {
	case mismatchRecord != nil:
	case amendsBlockID != "":
		key := amendDraftPrefix + amendsBlockID
		clearDraft = &key
	default:
		key := evidenceItemID
		clearDraft = &key
	}
	if err := s.noteBlockRepo.Create(ctx, block, rc, clearDraft); err != nil {
		return nil, err
	}

	s.timerService.ResetFull()

	// Audit log
	auditDetails := map[string]string{
		"action":       "commit_note",
		"block_id":     blockID,
		"case_id":      req.CaseID,
		"content_hash": contentHash,
	}
	if amendsBlockID != "" {
		auditDetails["action"] = "amend_note"
		auditDetails["amends_block_id"] = amendsBlockID
	}
	if mismatchRecord != nil {
		auditDetails["action"] = "record_receipt_mismatch"
		auditDetails["finding"] = detail
	}
	details, _ := json.Marshal(auditDetails)
	recordAudit(ctx, s.auditRepo, &models.AuditLog{
		LogID:      uuid.New().String(),
		CaseID:     &req.CaseID,
		UserID:     user.UserID,
		Action:     models.AuditActionSign,
		EntityType: "note_block",
		EntityID:   blockID,
		Details:    details,
		CreatedAt:  now,
	})

	all := append(chain, *block)
	resp := s.noteResponses(all, all[len(all)-1:], user.PublicKey, decrypt)[0]
	return &resp, nil
}

// amendTarget finds, for the note the examiner chose to amend, the original
// note (the one an amendment must point at) and the current version of it
// (the newest amendment, or the original when there is none).
func amendTarget(chain []models.NoteBlock, blockID string) (original, current *models.NoteBlock, err error) {
	for i := range chain {
		if chain[i].BlockID == blockID {
			original = &chain[i]
		}
	}
	if original == nil {
		return nil, nil, errors.New("the note to amend was not found in this case")
	}
	if original.AmendsBlockID != nil {
		target := *original.AmendsBlockID
		original = nil
		for i := range chain {
			if chain[i].BlockID == target {
				original = &chain[i]
			}
		}
		if original == nil {
			return nil, nil, errors.New("the note to amend points at a note that is not in this case")
		}
	}
	current = original
	for i := range chain {
		if chain[i].AmendsBlockID != nil && *chain[i].AmendsBlockID == original.BlockID {
			current = &chain[i]
		}
	}
	return original, current, nil
}

// noteResponses builds the responses for blocks. chain is every note of the
// case in chain order; it supplies the amendment links in both directions.
func (s *NoteService) noteResponses(chain, blocks []models.NoteBlock, pubKey ed25519.PublicKey, decrypt func([]byte) ([]byte, error)) []NoteBlockResponse {
	seq := make(map[string]int, len(chain))
	latest := make(map[string]*models.NoteBlock) // original id to its newest amendment
	for i := range chain {
		seq[chain[i].BlockID] = chain[i].Sequence
		if chain[i].AmendsBlockID != nil {
			latest[*chain[i].AmendsBlockID] = &chain[i]
		}
	}

	responses := make([]NoteBlockResponse, len(blocks))
	for i, block := range blocks {
		check, plaintext := verify.BlockIntegrity(block, pubKey, decrypt)

		content := "[decryption failed]"
		if check.Decrypted {
			content = string(plaintext)
		}

		r := NoteBlockResponse{
			BlockID:        block.BlockID,
			CaseID:         block.CaseID,
			Content:        content,
			ContentHash:    block.ContentHash,
			PrevHash:       block.PrevHash,
			AuthorID:       block.AuthorID,
			CreatedAt:      block.CreatedAt.UTC().Format(time.RFC3339),
			Verified:       check.Decrypted && check.HashValid && check.SignatureValid,
			Tags:           tagsToResponse(block.Tags),
			PayloadVersion: verify.Version(block),
			Sequence:       block.Sequence,
		}
		if block.EvidenceItemID != nil {
			r.EvidenceItemID = *block.EvidenceItemID
		}
		if listed, ok := verify.ParseManifest(block.AttachmentsManifest); ok && len(listed) > 0 {
			r.ImageHashes = listed
		}
		if block.AmendsBlockID != nil {
			r.AmendsBlockID = *block.AmendsBlockID
			r.AmendsSequence = seq[r.AmendsBlockID]
			if reason, err := decrypt(block.EncryptedReason); err == nil && crypto.HashContent(reason) == block.ReasonHash {
				r.AmendReason = string(reason)
			} else {
				r.AmendReason = "[reason could not be read]"
				r.Verified = false
			}
			if newest := latest[r.AmendsBlockID]; newest != nil && newest.BlockID != block.BlockID {
				r.Superseded = true
			}
		}
		if newest := latest[block.BlockID]; newest != nil {
			r.AmendedByBlockID = newest.BlockID
			r.AmendedBySequence = newest.Sequence
			r.AmendedAt = newest.CreatedAt.UTC().Format(time.RFC3339)
		}
		responses[i] = r
	}
	return responses
}

func (s *NoteService) ListNotes(ctx context.Context, caseID string) ([]NoteBlockResponse, error) {
	if !s.session.IsAuthenticated() {
		return nil, errors.New("not authenticated")
	}

	caseKey, err := s.getCaseKey(caseID)
	if err != nil {
		return nil, err
	}

	allBlocks, err := s.noteBlockRepo.ListByCase(ctx, caseID)
	if err != nil {
		return nil, err
	}

	// Filter to case-level notes only (exclude evidence-linked blocks)
	var blocks []models.NoteBlock
	for _, block := range allBlocks {
		if block.EvidenceItemID == nil {
			blocks = append(blocks, block)
		}
	}

	user := s.session.User()
	decrypt := func(ct []byte) ([]byte, error) { return crypto.Decrypt(caseKey, ct) }
	out := s.noteResponses(allBlocks, blocks, user.PublicKey, decrypt)
	s.markAmendDrafts(ctx, caseID, out)
	return out, nil
}

func (s *NoteService) ListEvidenceNotes(ctx context.Context, caseID, evidenceItemID string) ([]NoteBlockResponse, error) {
	if !s.session.IsAuthenticated() {
		return nil, errors.New("not authenticated")
	}

	caseKey, err := s.getCaseKey(caseID)
	if err != nil {
		return nil, err
	}

	blocks, err := s.noteBlockRepo.ListByEvidence(ctx, evidenceItemID)
	if err != nil {
		return nil, err
	}

	user := s.session.User()
	decrypt := func(ct []byte) ([]byte, error) { return crypto.Decrypt(caseKey, ct) }
	// An amendment stays on its original's evidence item, so the item's own
	// notes hold every amendment link that matters here.
	out := s.noteResponses(blocks, blocks, user.PublicKey, decrypt)
	s.markAmendDrafts(ctx, caseID, out)
	return out, nil
}

func tagsToResponse(tags []models.Tag) []TagResponse {
	result := make([]TagResponse, len(tags))
	for i, t := range tags {
		result[i] = TagResponse{TagID: t.TagID, Name: t.Name, Color: t.Color}
	}
	return result
}

func (s *NoteService) SaveAttachment(ctx context.Context, req SaveAttachmentRequest) (*AttachmentResponse, error) {
	if !s.session.IsAuthenticated() {
		return nil, errors.New("not authenticated")
	}
	if req.CaseID == "" || req.Data == "" {
		return nil, errors.New("case ID and data are required")
	}

	caseKey, err := s.getCaseKey(req.CaseID)
	if err != nil {
		return nil, err
	}

	rawData, err := base64.StdEncoding.DecodeString(req.Data)
	if err != nil {
		return nil, errors.New("invalid base64 data")
	}

	encrypted, err := crypto.Encrypt(caseKey, rawData)
	if err != nil {
		return nil, err
	}

	attID := uuid.New().String()
	att := &models.Attachment{
		AttachmentID:  attID,
		CaseID:        req.CaseID,
		Filename:      req.Filename,
		ContentType:   req.ContentType,
		EncryptedData: encrypted,
		CreatedAt:     time.Now().UTC(),
	}

	if err := s.attachmentRepo.Create(ctx, att); err != nil {
		return nil, err
	}

	return &AttachmentResponse{
		AttachmentID: attID,
		Filename:     req.Filename,
		ContentType:  req.ContentType,
	}, nil
}

func (s *NoteService) GetAttachment(ctx context.Context, caseID, attachmentID string) (*AttachmentResponse, error) {
	if !s.session.IsAuthenticated() {
		return nil, errors.New("not authenticated")
	}

	caseKey, err := s.getCaseKey(caseID)
	if err != nil {
		return nil, err
	}

	att, err := s.attachmentRepo.GetByID(ctx, attachmentID)
	if err != nil {
		return nil, err
	}
	if att.CaseID != caseID {
		return nil, models.ErrNotFound
	}

	plaintext, err := crypto.Decrypt(caseKey, att.EncryptedData)
	if err != nil {
		return nil, errors.New("failed to decrypt attachment")
	}

	return &AttachmentResponse{
		AttachmentID: att.AttachmentID,
		Filename:     att.Filename,
		ContentType:  att.ContentType,
		Data:         base64.StdEncoding.EncodeToString(plaintext),
		SHA256:       crypto.HashContent(plaintext),
	}, nil
}

// VerifyCaseChain runs a full cryptographic verification of the case chain.
// Requires authentication and an unlocked case. Writes a VERIFY audit entry.
func (s *NoteService) VerifyCaseChain(ctx context.Context, caseID string) (verify.Result, error) {
	if !s.session.IsAuthenticated() {
		return verify.Result{}, errors.New("not authenticated")
	}

	caseKey, err := s.getCaseKey(caseID)
	if err != nil {
		return verify.Result{}, err
	}

	blocks, err := s.noteBlockRepo.ListByCaseChainOrder(ctx, caseID)
	if err != nil {
		return verify.Result{}, fmt.Errorf("list blocks: %w", err)
	}

	user := s.session.User()
	decrypt := func(ct []byte) ([]byte, error) { return crypto.Decrypt(caseKey, ct) }
	res := verify.ChainWithImages(blocks, user.PublicKey, decrypt, s.imageHasher(ctx, caseID, caseKey))
	s.applyStoredReceipt(ctx, caseID, blocks, user.PublicKey, &res)

	details, _ := json.Marshal(map[string]any{
		"receipt":           res.ReceiptStatus,
		"chain_intact":      res.ChainIntact,
		"total_blocks":      res.TotalBlocks,
		"failed_blocks":     res.FailedBlocks,
		"first_failure_seq": res.FirstFailureSeq,
	})
	recordAudit(ctx, s.auditRepo, &models.AuditLog{
		LogID:      uuid.New().String(),
		CaseID:     &caseID,
		UserID:     user.UserID,
		Action:     models.AuditActionVerify,
		EntityType: "case",
		EntityID:   caseID,
		Details:    details,
		CreatedAt:  time.Now().UTC(),
	})

	return res, nil
}

// applyStoredReceipt compares the chain with the case's stored chain
// receipt and records the outcome on res. A case gets its receipt with its
// first version 2 note, so a case holding only version 1 notes has none and
// that is not a failure. A version 2 note with no receipt is.
func (s *NoteService) applyStoredReceipt(ctx context.Context, caseID string, blocks []models.NoteBlock, pubKey ed25519.PublicKey, res *verify.Result) {
	status, detail := StoredReceiptStatus(ctx, s.noteBlockRepo, caseID, blocks, pubKey, *res)
	res.ApplyReceipt(status, detail)
}

// StoredReceiptStatus is the receipt rule, shared by Verify Chain and the
// exports.
func StoredReceiptStatus(ctx context.Context, repo models.NoteBlockRepository, caseID string, blocks []models.NoteBlock, pubKey ed25519.PublicKey, res verify.Result) (status, detail string) {
	hasV2 := false
	for i := range blocks {
		if verify.Version(blocks[i]) == verify.PayloadV2 {
			hasV2 = true
		}
	}
	count, head := res.Head()
	return receiptStatus(ctx, repo, caseID, hasV2, count, head, pubKey)
}

// receiptStatus compares the stored receipt with a chain of count notes
// whose last record hash is head. Commit Note uses it too, before it
// replaces the receipt.
func receiptStatus(ctx context.Context, repo models.NoteBlockRepository, caseID string, hasV2 bool, count int, head string, pubKey ed25519.PublicKey) (status, detail string) {
	rc, err := repo.GetReceipt(ctx, caseID)
	if errors.Is(err, models.ErrNotFound) {
		if hasV2 {
			return verify.ReceiptFailed, "the chain receipt is missing; it was removed, or notes were taken from another database"
		}
		return verify.ReceiptNone, "no chain receipt yet; one is written with the next note committed in this case"
	}
	if err != nil {
		return verify.ReceiptFailed, "the chain receipt could not be read"
	}
	if !receipt.Verify(pubKey, rc.CaseID, rc.NoteCount, rc.HeadRecordHash, rc.IssuedAt, rc.Signature) || rc.CaseID != caseID {
		return verify.ReceiptFailed, "the chain receipt's signature does not verify; it was altered"
	}
	switch {
	case rc.NoteCount > count:
		return verify.ReceiptFailed, fmt.Sprintf("the chain receipt records %d notes but the case holds %d; notes were removed from the end", rc.NoteCount, count)
	case rc.NoteCount < count:
		return verify.ReceiptFailed, fmt.Sprintf("the chain receipt records %d notes but the case holds %d; the receipt was replaced with an older one", rc.NoteCount, count)
	case rc.HeadRecordHash != head:
		return verify.ReceiptFailed, "the chain receipt names a different last note; the last note was replaced"
	}
	return verify.ReceiptOK, fmt.Sprintf("matches the chain receipt of %s: %d notes", rc.IssuedAt.UTC().Format(time.RFC3339), count)
}

// ReceiptFile returns the case's stored chain receipt as a file document,
// or nil when the case has none yet. The stored receipt is returned as it
// is, checked or not; StoredReceiptStatus is what judges it.
func (s *NoteService) ReceiptFile(ctx context.Context, caseID, caseNumber string) (*receipt.File, error) {
	if !s.session.IsAuthenticated() {
		return nil, errors.New("not authenticated")
	}
	rc, err := s.noteBlockRepo.GetReceipt(ctx, caseID)
	if errors.Is(err, models.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f := receipt.New(s.session.User().PublicKey, rc.CaseID, caseNumber, rc.NoteCount, rc.HeadRecordHash, rc.IssuedAt, rc.Signature, version.AppVersion)
	return &f, nil
}

// ReceiptCheck returns the function an export uses to compare its chain
// result with the stored receipt.
func (s *NoteService) ReceiptCheck(ctx context.Context, caseID string, blocks []models.NoteBlock) func(verify.Result) (string, string) {
	pub := s.session.User().PublicKey
	return func(res verify.Result) (string, string) {
		return StoredReceiptStatus(ctx, s.noteBlockRepo, caseID, blocks, pub, res)
	}
}

// ImageHasher returns the function that hashes this case's stored images,
// for callers outside the service that verify a chain. The case must be
// unlocked.
func (s *NoteService) ImageHasher(ctx context.Context, caseID string) (verify.ImageHasher, error) {
	caseKey, err := s.getCaseKey(caseID)
	if err != nil {
		return nil, err
	}
	return s.imageHasher(ctx, caseID, caseKey), nil
}

func (s *NoteService) ClearAll() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for id, key := range s.caseKeys {
		for i := range key {
			key[i] = 0
		}
		delete(s.caseKeys, id)
	}
}

// LockAll drops every case key for a session lock. It waits for a commit
// that is under way, and calls clearSession while still holding the commit
// lock, so no commit can run between the case keys and the session going.
func (s *NoteService) LockAll(clearSession func()) {
	s.commitMu.Lock()
	defer s.commitMu.Unlock()
	s.ClearAll()
	if clearSession != nil {
		clearSession()
	}
}

// DraftStore keeps unsaved note text. See database.DraftRepo.
type DraftStore interface {
	Save(ctx context.Context, caseID, evidenceItemID string, encryptedBody []byte, at time.Time) error
	Get(ctx context.Context, caseID, evidenceItemID string) ([]byte, time.Time, error)
	Delete(ctx context.Context, caseID, evidenceItemID string) error
	ListWithPrefix(ctx context.Context, caseID, prefix string) (map[string]time.Time, error)
}

// SetDraftStore gives the service somewhere to keep drafts.
func (s *NoteService) SetDraftStore(store DraftStore) {
	s.drafts = store
}

// MaxDraftBytes bounds one draft. Far above any real note, and small enough
// that a runaway caller cannot fill the database.
const MaxDraftBytes = 4 << 20

// NoteDraft is unsaved note text handed back to its editor.
type NoteDraft struct {
	Content   string `json:"content"`
	UpdatedAt string `json:"updated_at"` // ISO 8601 UTC; empty when there is no draft
}

// SaveDraft stores the unsaved text of one editor, encrypted with the case
// key. evidenceItemID is empty for Master Notes. Empty content removes the
// draft. A draft is never a note: it is not hashed, signed, chained, audited
// or scanned for indicators, and only CommitNote makes a note.
func (s *NoteService) SaveDraft(ctx context.Context, caseID, evidenceItemID, content string) error {
	if !s.session.IsAuthenticated() {
		return errors.New("not authenticated")
	}
	if s.drafts == nil {
		return errors.New("drafts are not available")
	}
	if caseID == "" {
		return errors.New("case ID is required")
	}
	if strings.TrimSpace(content) == "" {
		return s.drafts.Delete(ctx, caseID, evidenceItemID)
	}
	if len(content) > MaxDraftBytes {
		return errors.New("draft is too large to save")
	}
	caseKey, err := s.getCaseKey(caseID)
	if err != nil {
		return err
	}
	encryptedBody, err := crypto.Encrypt(caseKey, []byte(content))
	if err != nil {
		return err
	}
	return s.drafts.Save(ctx, caseID, evidenceItemID, encryptedBody, time.Now().UTC())
}

// GetDraft returns the unsaved text of one editor, or an empty NoteDraft.
func (s *NoteService) GetDraft(ctx context.Context, caseID, evidenceItemID string) (NoteDraft, error) {
	if !s.session.IsAuthenticated() {
		return NoteDraft{}, errors.New("not authenticated")
	}
	if s.drafts == nil {
		return NoteDraft{}, nil
	}
	caseKey, err := s.getCaseKey(caseID)
	if err != nil {
		return NoteDraft{}, err
	}
	body, at, err := s.drafts.Get(ctx, caseID, evidenceItemID)
	if errors.Is(err, models.ErrNotFound) {
		return NoteDraft{}, nil
	}
	if err != nil {
		return NoteDraft{}, err
	}
	plaintext, err := crypto.Decrypt(caseKey, body)
	if err != nil {
		return NoteDraft{}, fmt.Errorf("decrypt draft: %w", err)
	}
	return NoteDraft{Content: string(plaintext), UpdatedAt: at.UTC().Format(time.RFC3339)}, nil
}

// amendDraftPrefix marks the draft of an unfinished amendment. Its key is the
// prefix plus the block id of the original note, so it can never be the
// draft of a note editor, whose key is an evidence item id or empty.
const amendDraftPrefix = "amend:"

// AmendDraft is an unfinished amendment handed back to the Amend dialog.
type AmendDraft struct {
	Reason    string `json:"reason"`
	Content   string `json:"content"`
	UpdatedAt string `json:"updated_at"` // ISO 8601 UTC; empty when there is no draft
}

// amendDraftKey checks that the note belongs to the case and returns the
// draft key, which is by the original note: amending an amendment amends
// the original.
func (s *NoteService) amendDraftKey(ctx context.Context, caseID, blockID string) (string, error) {
	block, err := s.noteBlockRepo.GetByID(ctx, blockID)
	if err != nil {
		return "", err
	}
	if block.CaseID != caseID {
		return "", models.ErrNotFound
	}
	if block.AmendsBlockID != nil {
		return amendDraftPrefix + *block.AmendsBlockID, nil
	}
	return amendDraftPrefix + block.BlockID, nil
}

// SaveAmendDraft stores the reason and text typed in the Amend dialog for
// one note, encrypted with the case key. Both empty removes the draft. Like
// a note draft it is never a note: only CommitNote makes an amendment.
func (s *NoteService) SaveAmendDraft(ctx context.Context, caseID, blockID, reason, content string) error {
	if !s.session.IsAuthenticated() {
		return errors.New("not authenticated")
	}
	if s.drafts == nil {
		return errors.New("drafts are not available")
	}
	key, err := s.amendDraftKey(ctx, caseID, blockID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" && strings.TrimSpace(content) == "" {
		return s.drafts.Delete(ctx, caseID, key)
	}
	if len(content)+len(reason) > MaxDraftBytes {
		return errors.New("draft is too large to save")
	}
	caseKey, err := s.getCaseKey(caseID)
	if err != nil {
		return err
	}
	plain, err := json.Marshal(AmendDraft{Reason: reason, Content: content})
	if err != nil {
		return err
	}
	encryptedBody, err := crypto.Encrypt(caseKey, plain)
	if err != nil {
		return err
	}
	return s.drafts.Save(ctx, caseID, key, encryptedBody, time.Now().UTC())
}

// GetAmendDraft returns the unfinished amendment of one note, or an empty
// AmendDraft.
func (s *NoteService) GetAmendDraft(ctx context.Context, caseID, blockID string) (AmendDraft, error) {
	if !s.session.IsAuthenticated() {
		return AmendDraft{}, errors.New("not authenticated")
	}
	if s.drafts == nil {
		return AmendDraft{}, nil
	}
	caseKey, err := s.getCaseKey(caseID)
	if err != nil {
		return AmendDraft{}, err
	}
	key, err := s.amendDraftKey(ctx, caseID, blockID)
	if err != nil {
		return AmendDraft{}, err
	}
	body, at, err := s.drafts.Get(ctx, caseID, key)
	if errors.Is(err, models.ErrNotFound) {
		return AmendDraft{}, nil
	}
	if err != nil {
		return AmendDraft{}, err
	}
	plaintext, err := crypto.Decrypt(caseKey, body)
	if err != nil {
		return AmendDraft{}, fmt.Errorf("decrypt draft: %w", err)
	}
	var draft AmendDraft
	if err := json.Unmarshal(plaintext, &draft); err != nil {
		return AmendDraft{}, fmt.Errorf("read draft: %w", err)
	}
	draft.UpdatedAt = at.UTC().Format(time.RFC3339)
	return draft, nil
}

// DiscardAmendDraft removes the unfinished amendment of one note.
func (s *NoteService) DiscardAmendDraft(ctx context.Context, caseID, blockID string) error {
	if !s.session.IsAuthenticated() {
		return errors.New("not authenticated")
	}
	if s.drafts == nil {
		return nil
	}
	key, err := s.amendDraftKey(ctx, caseID, blockID)
	if err != nil {
		return err
	}
	return s.drafts.Delete(ctx, caseID, key)
}

// markAmendDrafts sets AmendDraftAt on each original note that has an
// unfinished amendment saved, so its card can say so.
func (s *NoteService) markAmendDrafts(ctx context.Context, caseID string, notes []NoteBlockResponse) {
	if s.drafts == nil || len(notes) == 0 {
		return
	}
	drafts, err := s.drafts.ListWithPrefix(ctx, caseID, amendDraftPrefix)
	if err != nil || len(drafts) == 0 {
		return
	}
	for i := range notes {
		if at, ok := drafts[amendDraftPrefix+notes[i].BlockID]; ok {
			notes[i].AmendDraftAt = at.UTC().Format(time.RFC3339)
		}
	}
}

// DiscardDraft removes the unsaved text of one editor.
func (s *NoteService) DiscardDraft(ctx context.Context, caseID, evidenceItemID string) error {
	if !s.session.IsAuthenticated() {
		return errors.New("not authenticated")
	}
	if s.drafts == nil {
		return nil
	}
	return s.drafts.Delete(ctx, caseID, evidenceItemID)
}
