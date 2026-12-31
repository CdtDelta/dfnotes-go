package app

import (
	"fmt"
	"time"
)

// ChainVerificationResult is the JSON-friendly DTO returned by VerifyChain.
type ChainVerificationResult struct {
	ChainIntact     bool               `json:"chain_intact"`
	TotalBlocks     int                `json:"total_blocks"`
	FailedBlocks    int                `json:"failed_blocks"`
	FirstFailureSeq int                `json:"first_failure_seq"`
	VerifiedAt      string             `json:"verified_at"` // RFC3339 UTC, set at binding time
	Blocks          []ChainBlockResult `json:"blocks"`
}

// ChainBlockResult is the per-block entry in ChainVerificationResult.
type ChainBlockResult struct {
	Sequence       int    `json:"sequence"`
	BlockID        string `json:"block_id"`
	Source         string `json:"source"`           // "Master" or item_number (display label)
	EvidenceItemID string `json:"evidence_item_id"` // "" for master notes; raw id otherwise
	CommittedAt    string `json:"committed_at"`
	IsAmendment    bool   `json:"is_amendment"`
	IsGenesis      bool   `json:"is_genesis"`
	Decrypted      bool   `json:"decrypted"`
	HashChecked    bool   `json:"hash_checked"`
	HashValid      bool   `json:"hash_valid"`
	SignatureValid bool   `json:"signature_valid"`
	LinkValid      bool   `json:"link_valid"`
	Verdict        string `json:"verdict"` // verified | tampered | chain_break
	Detail         string `json:"detail"`
}

// VerifyChain runs a full cryptographic verification of the case chain and
// returns a JSON-friendly result. Evidence item IDs are resolved to their
// item_number labels for display.
func (a *App) VerifyChain(caseID string) (ChainVerificationResult, error) {
	if a.noteService == nil {
		return ChainVerificationResult{}, fmt.Errorf("database not initialized")
	}

	res, err := a.noteService.VerifyCaseChain(a.ctx, caseID)
	if err != nil {
		return ChainVerificationResult{}, err
	}

	// Build EvidenceItemID -> item_number index for Source resolution.
	evidIndex := make(map[string]string)
	if a.evidenceService != nil {
		items, _ := a.evidenceService.ListEvidence(a.ctx, caseID)
		for _, item := range items {
			evidIndex[item.EvidenceItemID] = item.ItemNumber
		}
	}

	blocks := make([]ChainBlockResult, 0, len(res.Blocks))
	for _, br := range res.Blocks {
		source := "Master"
		if br.EvidenceItemID != "" {
			if label, ok := evidIndex[br.EvidenceItemID]; ok && label != "" {
				source = label
			} else {
				source = br.EvidenceItemID
			}
		}
		blocks = append(blocks, ChainBlockResult{
			Sequence:       br.Sequence,
			BlockID:        br.BlockID,
			Source:         source,
			EvidenceItemID: br.EvidenceItemID,
			CommittedAt:    br.CommittedAt,
			IsAmendment:    br.IsAmendment,
			IsGenesis:      br.IsGenesis,
			Decrypted:      br.Decrypted,
			HashChecked:    br.HashChecked,
			HashValid:      br.HashValid,
			SignatureValid: br.SignatureValid,
			LinkValid:      br.LinkValid,
			Verdict:        string(br.Verdict),
			Detail:         br.Detail,
		})
	}

	return ChainVerificationResult{
		ChainIntact:     res.ChainIntact,
		TotalBlocks:     res.TotalBlocks,
		FailedBlocks:    res.FailedBlocks,
		FirstFailureSeq: res.FirstFailureSeq,
		VerifiedAt:      time.Now().UTC().Format(time.RFC3339),
		Blocks:          blocks,
	}, nil
}
