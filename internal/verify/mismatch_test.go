package verify

import (
	"strings"
	"testing"
)

func TestMismatchFinding(t *testing.T) {
	record := MismatchRecordHeading + "\n\nWhen this entry was committed...\n\n- Finding: the chain receipt records 10 notes but the case holds 9; notes were removed from the end\n- Notes in the case before this entry: 9\n"
	cases := []struct {
		name, text, finding string
		ok                  bool
	}{
		{"record", record, "the chain receipt records 10 notes but the case holds 9; notes were removed from the end", true},
		{"windows line ends", strings.ReplaceAll(record, "\n", "\r\n"), "the chain receipt records 10 notes but the case holds 9; notes were removed from the end", true},
		{"heading only", MismatchRecordHeading, "", true},
		{"heading with no finding", MismatchRecordHeading + "\nsomething typed by hand", "", true},
		{"ordinary note", "Imaged the disk.\n- Finding: nothing", "", false},
		{"heading not first", "Note\n" + MismatchRecordHeading + "\n- Finding: x", "", false},
		{"heading inside a longer line", MismatchRecordHeading + " (draft)\n- Finding: x", "", false},
		{"empty", "", "", false},
	}
	for _, c := range cases {
		finding, ok := MismatchFinding([]byte(c.text))
		if ok != c.ok || finding != c.finding {
			t.Errorf("%s: got %q, %v; want %q, %v", c.name, finding, ok, c.finding, c.ok)
		}
	}

	long, _ := MismatchFinding([]byte(MismatchRecordHeading + "\n- Finding: " + strings.Repeat("я", 1000) + "\x1b[31m"))
	if n := len([]rune(long)); n != maxFinding+3 {
		t.Errorf("long finding kept %d characters", n)
	}
	ctl, _ := MismatchFinding([]byte(MismatchRecordHeading + "\n- Finding: a\x1b[31mb\tc"))
	if strings.ContainsAny(ctl, "\x1b\t") {
		t.Errorf("control characters kept: %q", ctl)
	}

	if got := MismatchNote(10, "the receipt records 10 notes."); got != "Note 10 records a chain receipt mismatch. It says: the receipt records 10 notes. Read it." {
		t.Errorf("sentence: %q", got)
	}
	if got := MismatchNote(3, ""); !strings.Contains(got, "Note 3 is headed as a chain receipt mismatch record") {
		t.Errorf("sentence with no finding: %q", got)
	}
}
