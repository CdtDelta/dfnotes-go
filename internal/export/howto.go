package export

import (
	_ "embed"
	"fmt"
	"strings"

	"dfnotes-go/internal/keyfile"
	"dfnotes-go/internal/version"
)

// verifyExample is the short Python script printed at the end of
// HOW_TO_VERIFY.txt and in VERIFICATION.md. A test runs it against a real
// export and checks both documents carry it unchanged.
//
//go:embed verify_example.py
var verifyExample string

// passLimits is the part of the "what a pass does not show" list that
// depends on what this export holds.
func passLimits(noteCount, v1Notes int, hasReceipt bool) string {
	var b strings.Builder
	if hasReceipt {
		fmt.Fprintf(&b, `- Notes removed BEFORE this export was written. This export says it holds
  %d notes and carries a signed chain receipt (chain_receipt.json), so notes
  cut from the end of the export afterwards are caught. Someone able to sign
  in as the examiner could still have removed notes before exporting. A
  receipt the examiner saved earlier and gave you separately closes that for
  every note that existed when it was saved.
`, noteCount)
	} else {
		fmt.Fprintf(&b, `- Notes removed from the END of the case are not detected. This export has
  no chain receipt because all its notes were written by an older version.
  If the newest notes were cut off, the rest still verify. This export says
  it holds %d notes; ask the examiner for the number of notes and the time
  of the last one, and compare with the report.
`, noteCount)
	}
	if v1Notes > 0 {
		fmt.Fprintf(&b, `- %d of the notes were signed by a version before 0.15.0. For those notes,
  which evidence item a note is filed under is not signed, and images are
  not signed: the checker compares them with the list in
  attachments/index.json, and that list is not signed either.
`, v1Notes)
	}
	b.WriteString(`- What happened before a "chain receipt mismatch record". If the examiner
  kept adding notes after the chain receipt stopped matching the case (for
  example because notes had been removed), the app writes a note headed
  CHAIN RECEIPT MISMATCH RECORD with what it found and the examiner's
  explanation. The result stays VERIFIED, and the checker names such notes
  right under the result. Read them: the check cannot show what was removed
  before one. The heading is note text, so it shows what the note says.
`)
	return b.String()
}

// ReleasesURL is where the standalone checker is published.
const ReleasesURL = "https://github.com/CdtDelta/dfnotes-go/releases"

// howToVerifyName is the file's name at the top of the archive.
const howToVerifyName = "HOW_TO_VERIFY.txt"

// buildHowToVerify writes the plain-text guide for someone who was handed
// this export and wants to check it. It is written for a reader who has
// never seen dfnotes-go.
func buildHowToVerify(caseNumber, exportedAt string, pubKey []byte, noteCount, v1Notes int, hasReceipt bool) string {
	fingerprint := keyfile.Display(keyfile.Fingerprint(pubKey))
	var b strings.Builder
	fmt.Fprintf(&b, `HOW TO VERIFY THIS EXPORT
=========================
Case number: %s
Exported at: %s
Written by:  dfnotes-go %s
Notes in this export: %d

This is a case export from dfnotes-go, a program for forensic case notes.
Every note in it was signed by the examiner when it was committed. This file
explains how to check that the notes are the ones the examiner signed and
that none was changed, removed, or reordered.

WHAT YOU NEED
-------------
1. This export, extracted into a folder (you are reading a file from it).

2. The examiner's public key file. Its name looks like
       %s
   The examiner gives you this file SEPARATELY from the export: in a
   different message, on different media, or in person. It is deliberately
   not in this archive.

3. The checker program, dfnotes-verify, from the dfnotes-go release page:
       %s
   Use version %s or later: an older checker refuses this export's format.
   It is a single file, deliberately not in this archive either:
       dfnotes-verify-windows-amd64.exe   Windows
       dfnotes-verify-macos-arm64         macOS (Apple silicon)
       dfnotes-verify-linux-amd64         Linux
   On macOS and Linux a downloaded file has to be made runnable first:
       chmod +x dfnotes-verify-linux-amd64
   macOS and Windows may warn about a program from the internet; it is not
   signed by a vendor, which is one more reason to compare its SHA-256.

WHY THE KEY FILE AND THE PROGRAM ARE NOT IN HERE
------------------------------------------------
Someone who altered this export could also replace anything inside it,
including a key, a program, and this file. A check only means something if
the key and the program reach you another way.

For the same reason, do not trust the address above just because this file
gives it. Confirm it with the examiner, or find the project yourself. The
release page lists a SHA-256 for every download in SHA256SUMS.txt; compare it
with the file you downloaded before running it.

THE KEY FINGERPRINT
-------------------
The key that signed this export has this SHA-256 fingerprint:

    %s

The checker shows the fingerprint of the key file you give it. Ask the
examiner to read their fingerprint to you by phone or show it in person
(dfnotes-go shows it under Settings, Security), and compare all of it. The
copy printed here is a convenience and proves nothing, for the reason above.

4. Optional: a chain receipt file the examiner saved earlier and gave you
   separately. Its name looks like
       dfnotes-chain-receipt-CASE-12-notes-20270101T090000Z.json
   It is a signed statement of how many notes the case held at that time.
   With it the checker can show that no note that existed then has been
   removed since.

STEPS
-----
1. Start dfnotes-verify. Double-click it, or run it in a terminal:
       dfnotes-verify -key KEYFILE EXPORT_FOLDER
       dfnotes-verify -key KEYFILE -receipt RECEIPTFILE EXPORT_FOLDER
2. Choose the folder this export was extracted into.
3. Choose the examiner's public key file (and the receipt file, if you have
   one, in the same window).
4. Read the result.

   VERIFIED      Every note was signed with the key in your key file, its
                 text and images are unchanged, the chain is unbroken, and
                 the chain receipt matches.
   FAILED        At least one note or the export as a whole did not check
                 out. The report says which and why.
   NOT VERIFIED  No key file was given. The export agrees with itself, which
                 anyone who rewrote it could arrange. Get the key file.

5. Save the report if you need a record. It lists every note, the key
   fingerprint, the checker version and the time of the check.

The checker only reads. It does not change this folder, run anything from
it, or use the network.

WHAT A PASS DOES NOT SHOW
-------------------------
%s- Chain of custody entries, the audit log, tasks, timeline, case facts,
  indicators and case details are not signed. A PDF report, if you were given
  one, is not signed.
- A note's time is signed, but it is the time of the examiner's computer.
- That the key belongs to the examiner rests on how you received the key
  file.

OPENING THE NOTE FILES
----------------------
The .md files under master_notes and evidence hold the notes as the examiner
typed them, including text pasted from other sources. Open them as plain
text. Do not open them in a browser.

CHECKING WITHOUT THE PROGRAM
----------------------------
The format is documented in VERIFICATION.md in the dfnotes-go repository, and
the check can be done with any Ed25519 and SHA-256 implementation. The Python
script below does the core of it in about a hundred lines (it needs the
"cryptography" package). It is less thorough than dfnotes-verify: use it to
confirm the program's answer, not in place of it. Save everything below the
line as verify_example.py and run:

    python3 verify_example.py EXPORT_FOLDER KEYFILE

------------------------------------------------------------------------
`, caseNumber, exportedAt, version.AppVersion, noteCount,
		keyfile.DefaultName(pubKey), ReleasesURL, version.AppVersion, fingerprint,
		passLimits(noteCount, v1Notes, hasReceipt))
	b.WriteString(verifyExample)
	return b.String()
}
