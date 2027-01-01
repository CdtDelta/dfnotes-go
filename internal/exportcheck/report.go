package exportcheck

import (
	"fmt"
	"strings"

	"dfnotes-go/internal/keyfile"
	"dfnotes-go/internal/verify"
)

// Text renders the report as plain text, for the terminal and for the saved
// report file. Every value that came from the export or a key file was
// cleaned when the report was built.
func (r *Report) Text() string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	heading := func(s string) { line(""); line("%s", s); line("%s", strings.Repeat("-", len(s))) }

	line("dfnotes-go export check")
	line("=======================")
	line("Result: %s", r.Verdict)
	wrap(&b, r.Summary, "")
	if len(r.MismatchNotes) > 0 {
		line("")
		line("CHAIN RECEIPT MISMATCH RECORDED")
		for _, n := range r.MismatchNotes {
			wrap(&b, n, "- ")
		}
		wrap(&b, verify.MismatchRecordsNotice, "")
	}
	line("")
	line("Checked at:      %s", r.CheckedAt)
	line("Checker version: %s", r.CheckerVersion)
	line("Export folder:   %s", r.ExportDir)
	if r.ChainFileHash != "" {
		line("SHA-256 of chain_verification.json:")
		line("  %s", r.ChainFileHash)
	}
	if r.CaseNumber != "" || r.ExportedAt != "" {
		line("Case number:     %s (as written in the export, not signed)", r.CaseNumber)
		line("Exported at:     %s (as written in the export, not signed)", r.ExportedAt)
	}

	heading("Key")
	switch {
	case len(r.Keys) == 0:
		line("No key file was given.")
	default:
		for i := range r.Keys {
			k := &r.Keys[i]
			line("Key file: %s", k.File)
			if k.Error != "" {
				line("  Not usable: %s", k.Error)
				continue
			}
			line("  Fingerprint: %s", keyfile.Display(k.Fingerprint))
			line("  Says it belongs to: %s%s (a label in the file, not proof)", k.ExaminerName, orgSuffix(k.Organization))
			if r.UsedKey == k {
				line("  The notes were checked against this key.")
			}
		}
	}
	if r.ExportKeyFingerprint != "" {
		line("Key named inside the export:")
		line("  Fingerprint: %s", keyfile.Display(r.ExportKeyFingerprint))
		switch {
		case r.UsedKey == nil:
			line("  Not compared with anything, because no usable key file was given.")
		case r.UsedKey.Fingerprint == r.ExportKeyFingerprint:
			line("  Same key as your key file.")
		default:
			line("  DIFFERENT from your key file.")
		}
	}

	if len(r.Problems) > 0 {
		heading("Problems")
		for _, p := range r.Problems {
			wrap(&b, p, "- ")
		}
	}

	heading(fmt.Sprintf("Notes: %d checked, %d failed", r.NotesTotal, r.NotesFailed))
	if r.UsedKey == nil && r.NotesTotal > 0 {
		wrap(&b, "Checked against the key inside the export only. These rows show internal consistency, not a verified result.", "")
	}
	for _, n := range r.Notes {
		result := n.Result
		if !n.OK {
			result = strings.ToUpper(result)
		}
		line("%5d  %-13s  %s  %s", n.Sequence, result, n.CommittedAt, n.Filed)
		if !n.OK {
			line("       id %s", n.BlockID)
			if n.File != "" {
				line("       file %s", n.File)
			}
			wrap(&b, n.Detail, "       ")
		}
	}
	if r.NotesTotal > 0 && r.NotesFailed == 0 {
		last := r.Notes[len(r.Notes)-1]
		line("Last note in the export: number %d, committed %s.", last.Sequence, last.CommittedAt)
	}

	heading("Chain receipt")
	switch {
	case !r.Receipt.Present:
		wrap(&b, "The export has no chain receipt. Exports written before v0.15.0, and cases with no note committed since, have none.", "")
	case r.Receipt.OK:
		wrap(&b, "In the export: "+r.Receipt.Detail+".", "")
	default:
		wrap(&b, "In the export: FAILED. "+r.Receipt.Detail+".", "")
	}
	for _, rr := range r.OutsideReceipts {
		status := "FAILED. "
		if rr.OK {
			status = ""
		}
		wrap(&b, "Receipt file "+rr.File+": "+status+rr.Detail+".", "")
	}
	if r.NotesTotal > 0 {
		line("Notes by signing version: %d version 2, %d version 1.", r.V2Notes, r.V1Notes)
	}

	heading("Images")
	switch {
	case !r.Images.Checked:
		line("The export has no images folder.")
	case len(r.Images.Problems) > 0:
		line("%d listed, %d match the export's own list. Problems are listed above.", r.Images.Listed, r.Images.Matching)
	default:
		line("%d listed, %d match the export's own list. That list is not signed.", r.Images.Listed, r.Images.Matching)
		if r.V2Notes > 0 {
			wrap(&b, "Each version 2 note also signs the hash of every image it shows, and those images were checked against the notes.", "")
		}
	}

	if len(r.Ignored) > 0 {
		heading("Files ignored")
		wrap(&b, "These are files that a file manager leaves in folders (macOS and Windows). They were not opened, are not part of the export, and did not affect the result.", "")
		for _, p := range r.Ignored {
			line("  %s", p)
		}
		if r.IgnoredMore > 0 {
			line("  %d more not listed", r.IgnoredMore)
		}
	}

	heading("What this result does not show")
	for i, l := range r.Limits() {
		wrap(&b, l, fmt.Sprintf("%d. ", i+1))
	}
	return b.String()
}

func orgSuffix(org string) string {
	if org == "" {
		return ""
	}
	return ", " + org
}

// wrap writes text at up to 78 columns. The first line starts with prefix
// and later lines are indented to match.
func wrap(b *strings.Builder, text, prefix string) {
	const width = 78
	indent := strings.Repeat(" ", len(prefix))
	lineLen := len(prefix)
	b.WriteString(prefix)
	first := true
	for _, word := range strings.Fields(text) {
		if !first && lineLen+1+len(word) > width {
			b.WriteString("\n" + indent)
			lineLen = len(indent)
			first = true
		}
		if !first {
			b.WriteByte(' ')
			lineLen++
		}
		b.WriteString(word)
		lineLen += len(word)
		first = false
	}
	b.WriteByte('\n')
}
