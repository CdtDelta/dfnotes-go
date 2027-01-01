package verify

import (
	"regexp"
	"sort"
	"strings"

	"dfnotes-go/internal/crypto"
)

// reAttachment matches an image in note text exactly as the note renderer
// does: ![alt](attachment:<lowercase uuid>). Anything else is not drawn as
// an image, so it is not part of what the note shows.
var reAttachment = regexp.MustCompile(`!\[[^\]]*\]\(attachment:([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\)`)

// AttachmentIDs returns the ids of the images a note's text shows, sorted,
// each once.
func AttachmentIDs(text string) []string {
	seen := map[string]bool{}
	var ids []string
	for _, m := range reAttachment.FindAllStringSubmatch(text, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			ids = append(ids, m[1])
		}
	}
	sort.Strings(ids)
	return ids
}

// ImageHasher returns the SHA-256 (lowercase hex) of an image as it is now,
// and false when the image is missing or cannot be read.
type ImageHasher func(attachmentID string) (string, bool)

// BuildManifest lists the images of a note as "id:sha256" lines in id order.
// It returns the id of the first image that hash cannot provide.
func BuildManifest(ids []string, hash ImageHasher) (manifest, missing string) {
	var b strings.Builder
	for _, id := range ids {
		h, ok := hash(id)
		if !ok {
			return "", id
		}
		b.WriteString(id + ":" + h + "\n")
	}
	return b.String(), ""
}

// ManifestHash is the value signed for a manifest: empty for a note with no
// image, the SHA-256 of the manifest text otherwise.
func ManifestHash(manifest string) string {
	if manifest == "" {
		return ""
	}
	return crypto.HashContent([]byte(manifest))
}

// ParseManifest reads a manifest back into id to hash. It accepts only the
// exact form BuildManifest writes.
func ParseManifest(manifest string) (map[string]string, bool) {
	out := map[string]string{}
	if manifest == "" {
		return out, true
	}
	if !strings.HasSuffix(manifest, "\n") {
		return nil, false
	}
	prev := ""
	for _, line := range strings.Split(strings.TrimSuffix(manifest, "\n"), "\n") {
		id, h, ok := strings.Cut(line, ":")
		if !ok || !reBlockID.MatchString(id) || !reHash.MatchString(h) || id <= prev {
			return nil, false
		}
		out[id] = h
		prev = id
	}
	return out, true
}

// imageProblem compares a version 2 note's signed image list with the note's
// text and, when hash is given, with the images as they are now. It returns
// "" when everything agrees.
func imageProblem(text []byte, manifest string, hash ImageHasher) string {
	listed, ok := ParseManifest(manifest)
	if !ok {
		return "image list is not in the form the app writes"
	}
	ids := AttachmentIDs(string(text))
	if len(ids) != len(listed) {
		return "image list does not match the images in the note text"
	}
	for _, id := range ids {
		want, ok := listed[id]
		if !ok {
			return "image list does not match the images in the note text"
		}
		if hash == nil {
			continue
		}
		got, ok := hash(id)
		if !ok {
			return "image " + id + " is missing or cannot be read"
		}
		if got != want {
			return "image " + id + " was altered or swapped"
		}
	}
	return ""
}
