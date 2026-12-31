package services

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"dfnotes-go/internal/crypto"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/timer"
	"dfnotes-go/internal/verify"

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

func (s *NoteService) CommitNote(ctx context.Context, req CommitNoteRequest) (*NoteBlockResponse, error) {
	if !s.session.IsAuthenticated() {
		return nil, errors.New("not authenticated")
	}
	if req.CaseID == "" || req.Content == "" {
		return nil, errors.New("case ID and content are required")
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

	// Get previous block hash for chaining
	prevHash := "genesis"
	lastBlock, err := s.noteBlockRepo.GetLastBlock(ctx, req.CaseID)
	if err != nil && err != models.ErrNotFound {
		return nil, err
	}
	if lastBlock != nil {
		prevHash = lastBlock.ContentHash
	}

	// generate identity-of-block fields BEFORE signing
	now := time.Now().UTC()
	blockID := uuid.New().String()

	contentHash := crypto.HashContent([]byte(req.Content))

	// Encrypt the content with the case key
	encryptedBody, err := crypto.Encrypt(caseKey, []byte(req.Content))
	if err != nil {
		return nil, err
	}

	// sign the canonical payload: content_hash + prev_hash + created_at + block_id
	signature := crypto.Sign(
		privateKey,
		crypto.SigningPayload(contentHash, prevHash, now, blockID),
	)

	block := &models.NoteBlock{
		BlockID:       blockID,
		CaseID:        req.CaseID,
		ContentHash:   contentHash,
		PrevHash:      prevHash,
		Signature:     signature,
		EncryptedBody: encryptedBody,
		AuthorID:      user.UserID,
		CreatedAt:     now,
	}

	if req.EvidenceItemID != "" {
		block.EvidenceItemID = &req.EvidenceItemID
	}

	if err := s.noteBlockRepo.Create(ctx, block); err != nil {
		return nil, err
	}

	s.timerService.ResetFull()

	// Audit log
	details, _ := json.Marshal(map[string]string{
		"action":       "commit_note",
		"block_id":     blockID,
		"case_id":      req.CaseID,
		"content_hash": contentHash,
	})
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

	return &NoteBlockResponse{
		BlockID:     blockID,
		CaseID:      req.CaseID,
		Content:     req.Content,
		ContentHash: contentHash,
		PrevHash:    prevHash,
		AuthorID:    user.UserID,
		CreatedAt:   now.Format(time.RFC3339),
		Verified:    true,
		Tags:        []TagResponse{},
	}, nil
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
	responses := make([]NoteBlockResponse, len(blocks))
	for i, block := range blocks {
		blockTags := tagsToResponse(block.Tags)

		check, plaintext := verify.BlockIntegrity(block, user.PublicKey, decrypt)

		content := "[decryption failed]"
		if check.Decrypted {
			content = string(plaintext)
		}

		responses[i] = NoteBlockResponse{
			BlockID:     block.BlockID,
			CaseID:      block.CaseID,
			Content:     content,
			ContentHash: block.ContentHash,
			PrevHash:    block.PrevHash,
			AuthorID:    block.AuthorID,
			CreatedAt:   block.CreatedAt.UTC().Format(time.RFC3339),
			Verified:    check.Decrypted && check.HashValid && check.SignatureValid,
			Tags:        blockTags,
		}
	}

	return responses, nil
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
	responses := make([]NoteBlockResponse, len(blocks))
	for i, block := range blocks {
		blockTags := tagsToResponse(block.Tags)

		check, plaintext := verify.BlockIntegrity(block, user.PublicKey, decrypt)

		content := "[decryption failed]"
		if check.Decrypted {
			content = string(plaintext)
		}

		responses[i] = NoteBlockResponse{
			BlockID:     block.BlockID,
			CaseID:      block.CaseID,
			Content:     content,
			ContentHash: block.ContentHash,
			PrevHash:    block.PrevHash,
			AuthorID:    block.AuthorID,
			CreatedAt:   block.CreatedAt.UTC().Format(time.RFC3339),
			Verified:    check.Decrypted && check.HashValid && check.SignatureValid,
			Tags:        blockTags,
		}
	}

	return responses, nil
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

	plaintext, err := crypto.Decrypt(caseKey, att.EncryptedData)
	if err != nil {
		return nil, errors.New("failed to decrypt attachment")
	}

	return &AttachmentResponse{
		AttachmentID: att.AttachmentID,
		Filename:     att.Filename,
		ContentType:  att.ContentType,
		Data:         base64.StdEncoding.EncodeToString(plaintext),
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
	res := verify.Chain(blocks, user.PublicKey, decrypt)

	details, _ := json.Marshal(map[string]any{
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
