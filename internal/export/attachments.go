package export

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

// reAttachmentRef matches the attachment ids notes use, the lowercase UUID
// from uuid.New().String(). It is the same shape the note card accepts in
// frontend/src/utils/markdownToHtml.ts.
var reAttachmentRef = regexp.MustCompile(`attachment:([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)

// Attachment is one decrypted image to write into the archive.
type Attachment struct {
	ID           string
	Filename     string // name of the file the examiner attached; recorded, never used as a path
	ContentType  string
	Data         []byte
	ReferencedBy []string // block ids, in the order the blocks were scanned
}

// MissingAttachment is an attachment a note references that could not be
// loaded or decrypted. It is listed in the index so the gap is visible.
type MissingAttachment struct {
	ID           string
	ReferencedBy []string
	Reason       string
}

// BlockContent pairs a block id with its decrypted text for reference scanning.
type BlockContent struct {
	BlockID string
	Content string
}

// AttachmentRef is an attachment id and the blocks that reference it.
type AttachmentRef struct {
	ID           string
	ReferencedBy []string
}

// FindAttachmentRefs returns every attachment referenced in blocks, in order
// of first appearance, with the blocks that reference each one. A block that
// mentions the same attachment twice is listed once.
func FindAttachmentRefs(blocks []BlockContent) []AttachmentRef {
	var refs []AttachmentRef
	index := make(map[string]int)
	for _, b := range blocks {
		seenInBlock := make(map[string]bool)
		for _, m := range reAttachmentRef.FindAllStringSubmatch(b.Content, -1) {
			id := m[1]
			if seenInBlock[id] {
				continue
			}
			seenInBlock[id] = true
			i, ok := index[id]
			if !ok {
				i = len(refs)
				index[id] = i
				refs = append(refs, AttachmentRef{ID: id})
			}
			refs[i].ReferencedBy = append(refs[i].ReferencedBy, b.BlockID)
		}
	}
	return refs
}

// attachmentExtensions maps the image types the app accepts to a file
// extension. Anything else is written as .bin: the stored content type comes
// from the database and must not choose an arbitrary extension.
var attachmentExtensions = map[string]string{
	"image/png":     ".png",
	"image/jpeg":    ".jpg",
	"image/gif":     ".gif",
	"image/bmp":     ".bmp",
	"image/webp":    ".webp",
	"image/svg+xml": ".svg",
}

// attachmentFileName builds the archive file name from the attachment id, so
// a reader can go from attachment:<id> in a note straight to the file. It
// returns "" for an id that is not the expected UUID shape, which keeps
// anything path-like out of the file system.
func attachmentFileName(id, contentType string) string {
	if !reAttachmentRef.MatchString("attachment:"+id) || len(id) != 36 {
		return ""
	}
	ext, ok := attachmentExtensions[contentType]
	if !ok {
		ext = ".bin"
	}
	return id + ext
}

type attachmentRecord struct {
	AttachmentID     string   `json:"attachment_id"`
	File             string   `json:"file"`
	OriginalFilename string   `json:"original_filename"`
	ContentType      string   `json:"content_type"`
	SizeBytes        int      `json:"size_bytes"`
	SHA256           string   `json:"sha256"`
	ReferencedBy     []string `json:"referenced_by"`
}

type missingAttachmentRecord struct {
	AttachmentID string   `json:"attachment_id"`
	ReferencedBy []string `json:"referenced_by"`
	Reason       string   `json:"reason"`
}

const attachmentIndexFormatVersion = 1

type attachmentIndex struct {
	FormatVersion int                       `json:"format_version"`
	ExportedAt    string                    `json:"exported_at"`
	Count         int                       `json:"count"`
	Attachments   []attachmentRecord        `json:"attachments"`
	Missing       []missingAttachmentRecord `json:"missing"`
}

// writeAttachments writes attachments/<id>.<ext> for every attachment and
// attachments/index.json describing them. The directory and index are written
// even when there are no attachments, so their absence never has to be
// interpreted. Note files are not touched: they must stay byte for byte what
// was hashed, so the link from a note to its image is the id alone.
func writeAttachments(tmpDir string, attachments []Attachment, missing []MissingAttachment, now time.Time) error {
	dir := filepath.Join(tmpDir, "attachments")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create attachments dir: %w", err)
	}

	index := attachmentIndex{
		FormatVersion: attachmentIndexFormatVersion,
		ExportedAt:    now.UTC().Format(time.RFC3339),
		Attachments:   make([]attachmentRecord, 0, len(attachments)),
		Missing:       make([]missingAttachmentRecord, 0, len(missing)),
	}
	for _, m := range missing {
		index.Missing = append(index.Missing, missingAttachmentRecord{
			AttachmentID: m.ID,
			ReferencedBy: nonNil(m.ReferencedBy),
			Reason:       m.Reason,
		})
	}

	for _, att := range attachments {
		name := attachmentFileName(att.ID, att.ContentType)
		if name == "" {
			index.Missing = append(index.Missing, missingAttachmentRecord{
				AttachmentID: att.ID,
				ReferencedBy: nonNil(att.ReferencedBy),
				Reason:       "attachment id is not a valid identifier",
			})
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), att.Data, 0o600); err != nil {
			return fmt.Errorf("write attachment %s: %w", att.ID, err)
		}
		sum := sha256.Sum256(att.Data)
		index.Attachments = append(index.Attachments, attachmentRecord{
			AttachmentID:     att.ID,
			File:             name,
			OriginalFilename: att.Filename,
			ContentType:      att.ContentType,
			SizeBytes:        len(att.Data),
			SHA256:           hex.EncodeToString(sum[:]),
			ReferencedBy:     nonNil(att.ReferencedBy),
		})
	}

	sort.SliceStable(index.Missing, func(i, j int) bool { return index.Missing[i].AttachmentID < index.Missing[j].AttachmentID })
	index.Count = len(index.Attachments)
	return writeJSON(filepath.Join(dir, "index.json"), index)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
