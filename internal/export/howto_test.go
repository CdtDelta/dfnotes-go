package export

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestHowToVerify(t *testing.T) {
	pub := bytes.Repeat([]byte{7}, 32)
	old := buildHowToVerify("IR-1", "2026-12-31T11:00:00Z", pub, 12, 12, false)
	for _, want := range []string{"removed from the END", "no chain receipt", "12 of the notes were signed by a version before 0.15.0"} {
		if !strings.Contains(old, want) {
			t.Errorf("guide for an export of older notes lacks %q", want)
		}
	}
	text := buildHowToVerify("IR-1", "2026-12-31T11:00:00Z", pub, 12, 0, true)
	for _, bad := range []string{"removed from the END", "signed by a version before"} {
		if strings.Contains(text, bad) {
			t.Errorf("guide for an export of new notes still says %q", bad)
		}
	}
	for _, want := range []string{"HOW TO VERIFY THIS EXPORT", "SEPARATELY", ReleasesURL, "SHA256SUMS.txt", "Notes in this export: 12", "chain_receipt.json", "-receipt RECEIPTFILE", "Chain of custody entries", verifyExample} {
		if !strings.Contains(text, want) {
			t.Errorf("guide lacks %q", want[:min(len(want), 40)])
		}
	}
	for i, line := range strings.Split(text, "\n") {
		if len(line) > 100 {
			t.Errorf("line %d is %d characters wide", i+1, len(line))
		}
		for _, r := range line {
			if r > 126 || (r < 32 && r != '\t') {
				t.Errorf("line %d has the character %U; the guide is plain ASCII", i+1, r)
			}
		}
	}
	if got := cleanLine("IR-1\r\nRESULT: VERIFIED"); got != "IR-1 RESULT: VERIFIED" {
		t.Errorf("cleanLine = %q", got)
	}
}

// VERIFICATION.md prints the same script as the export's guide.
func TestVerificationDocCarriesTheScript(t *testing.T) {
	doc, err := os.ReadFile("../../VERIFICATION.md")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(doc, []byte("```python\n"+verifyExample+"```")) {
		t.Error("the Python script in VERIFICATION.md differs from internal/export/verify_example.py")
	}
}
