package export

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestHowToVerify(t *testing.T) {
	pub := bytes.Repeat([]byte{7}, 32)
	text := buildHowToVerify("IR-1", "2026-12-31T11:00:00Z", pub, 12)
	for _, want := range []string{"HOW TO VERIFY THIS EXPORT", "SEPARATELY", ReleasesURL, "SHA256SUMS.txt", "Notes in this export: 12", "removed from the END", verifyExample} {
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
