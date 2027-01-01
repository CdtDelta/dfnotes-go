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

func (s *NoteService) CommitNote(ctx context.Context, req CommitNoteRequest) (*NoteBlockResponse, error) {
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
			return nil, errors.New("the last note in this case is damaged; run Verify Chain before adding notes")
		}
		sequence = last.Sequence + 1
		if last.Sequence != n {
			return nil, errors.New("the notes in this case are out of order; run Verify Chain before adding notes")
		}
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

	if err := s.noteBlockRepo.Create(ctx, block, rc); err != nil {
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
	return s.noteResponses(allBlocks, blocks, user.PublicKey, decrypt), nil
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
	return s.noteResponses(blocks, blocks, user.PublicKey, decrypt), nil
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
	count, head := res.Head()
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
