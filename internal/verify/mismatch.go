package verify

import (
	"fmt"
	"strings"
)

// MismatchRecordHeading is the first line of the note the app writes when
// the examiner continues after a chain receipt mismatch.
const MismatchRecordHeading = "CHAIN RECEIPT MISMATCH RECORD"

// maxFinding bounds how much of a note's finding line is repeated next to
// a verification result.
const maxFinding = 300

// MismatchFinding reports whether a note's text is headed as a chain
// receipt mismatch record and returns what its finding line says, or "" if
// it has none. It reads signed note text and nothing else: anyone can type
// the heading, so a true result says what the note says, not that the app
// wrote it.
func MismatchFinding(content []byte) (finding string, ok bool) {
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	first, rest, _ := strings.Cut(text, "\n")
	if strings.TrimSpace(first) != MismatchRecordHeading {
		return "", false
	}
	for _, line := range strings.Split(rest, "\n") {
		if f, found := strings.CutPrefix(strings.TrimSpace(line), "- Finding: "); found {
			f = strings.Map(func(r rune) rune {
				if r < 0x20 || r == 0x7f {
					return ' '
				}
				return r
			}, strings.TrimSpace(f))
			if r := []rune(f); len(r) > maxFinding {
				f = string(r[:maxFinding]) + "..."
			}
			return f, true
		}
	}
	return "", true
}

// MismatchNote is the sentence shown beside a verification result for one
// note headed as a mismatch record.
func MismatchNote(sequence int, finding string) string {
	if finding == "" {
		return fmt.Sprintf("Note %d is headed as a chain receipt mismatch record. Read it.", sequence)
	}
	return fmt.Sprintf("Note %d records a chain receipt mismatch. It says: %s. Read it.", sequence, strings.TrimRight(finding, ". "))
}

// MismatchNotes returns one sentence for each note in the result that is
// headed as a mismatch record, oldest first.
func (r Result) MismatchNotes() []string {
	var out []string
	for _, b := range r.Blocks {
		if b.MismatchRecord {
			out = append(out, MismatchNote(b.Sequence, b.MismatchFinding))
		}
	}
	return out
}

// MismatchRecordsNotice is the fixed sentence that goes with MismatchNotes
// wherever they are shown.
const MismatchRecordsNotice = "A mismatch record means the examiner continued after the chain receipt stopped matching the case. " +
	"Notes may have been removed before it. The result covers the notes as they are now. " +
	"The heading is part of the note's text, so this reports what the note says."
