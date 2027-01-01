# dfnotes-go: Chain Integrity Verification

This document describes the integrity model for dfnotes-go notes: what each committed
note carries, how verification works, what the verdicts mean, and how a third party
can independently re-verify an export without running dfnotes-go itself.

It describes v0.15.0 and later. Notes committed by earlier versions stay valid and
are still verified under the rules they were signed with (payload version 1).

---

## What Each Committed Note Carries

A committed note ("block") is stored with:

**Encrypted content.** The note's markdown text, encrypted with AES-256-GCM using the
case-specific key. The key is derived from the case password via Argon2id and stored
wrapped by the application master key. The ciphertext includes a GCM authentication
tag that fails to verify if the ciphertext bytes are altered.

**Content hash.** The SHA-256 hex digest of the plaintext before encryption. Stored
unencrypted.

**Metadata.** Block id (UUID), case id, evidence item (empty for Master Notes), commit
time, author id, and since v0.15.0 the note's number in the case (`sequence`, starting
at 1, in the order notes were saved).

**A link to the note before it.** See the two payload versions below.

**An Ed25519 signature** over the signing payload, made with the examiner's private
key. Stored as raw bytes and exported as base64.

### Payload version 1 (notes committed before v0.15.0)

Four fields joined by the ASCII Unit Separator (0x1F), in this order:

    content_hash + 0x1F + previous_block_hash + 0x1F + committed_at + 0x1F + block_id

`previous_block_hash` is the content hash of the note saved just before it in the
case, or the literal string `genesis` for the first note. `committed_at` is the
RFC3339 UTC commit time in whole seconds.

A version 1 signature does not cover the case, the note's number, the author, the
evidence item the note is filed under, or the images it shows. Those gaps are why
version 2 exists. Version 1 notes are never re-signed: re-signing would replace the
evidence of when and what was originally signed.

### Payload version 2 (notes committed by v0.15.0 and later)

Twelve fields joined by 0x1F, in this order:

| # | Field | Value |
|---|-------|-------|
| 1 | tag | the literal `dfnotes-note-v2` |
| 2 | case_id | UUID of the case |
| 3 | block_id | UUID of the note |
| 4 | sequence | the note's number in the case, decimal, first note is 1 |
| 5 | committed_at | RFC3339 UTC, whole seconds |
| 6 | author_id | UUID of the examiner identity |
| 7 | evidence_item_id | UUID of the evidence item, or empty for Master Notes |
| 8 | amends_block_id | block id of the note this one amends, or empty |
| 9 | reason_hash | SHA-256 hex of the amendment reason text, or empty |
| 10 | content_hash | SHA-256 hex of the note text |
| 11 | attachments_hash | SHA-256 hex of the image list (below), or empty when the note shows no image |
| 12 | prev_record_hash | record hash of the note before it (below), or `genesis` |

Every field has a fixed form (lowercase UUIDs, lowercase hex, decimal digits), none
can contain 0x1F, and the tag means a version 2 signature can never be read as a
version 1 signature or as a chain receipt signature.

**Record hash.** The record hash of a note is SHA-256 over its signing payload bytes
followed by its 64 signature bytes. A version 2 note links to the record hash of the
note before it, whatever version that note is. So a version 2 link commits to every
signed field of the previous note and to its signature, not only to its text. The
first version 2 note in an upgraded case links to the record hash of the last version
1 note.

**Image list.** Images a note shows are written in its text as
`![label](attachment:<id>)`. The image list has one line per distinct image,
`<attachment id>:<SHA-256 hex of the image bytes>` followed by a line feed, sorted by
id. The list is stored with the note and exported; its SHA-256 is field 11. A note
cannot be committed while an image it names is missing.

**Amendments.** An amendment is an ordinary new note whose payload names the note it
amends (field 8) and the hash of a required reason (field 9). The reason text is
stored encrypted with the case key. The original note is never changed.

### The chain receipt

Each time a note is committed, the app also signs a **chain receipt**: a statement
that the case held N notes at that time and that the last one had a given record
hash. Its signed payload is six fields joined by 0x1F:

    dfnotes-chain-receipt-v1 + 0x1F + case_id + 0x1F + note_count + 0x1F +
    head_record_hash + 0x1F + issued_at + 0x1F + key_fingerprint

`key_fingerprint` is the SHA-256 hex of the 32 public key bytes. The receipt is
replaced in the database in the same transaction that stores the note, is written
into every case export as `chain_receipt.json`, and can be saved to a file at any
time from the Chain Verification tab (Save Chain Receipt).

Before it commits a note, the app checks that the stored receipt matches the notes the
case holds and refuses the commit when it does not, so that a new receipt is never
signed over a case the old receipt contradicts. The examiner can restore a backup, or
have the app commit a **mismatch record**: an ordinary signed version 2 note in Master
Notes, written by the app, whose text starts with `CHAIN RECEIPT MISMATCH RECORD` and
states the finding, the number of notes in the case and the examiner's explanation.
After it the receipt matches again. The record is evidence that the examiner saw and
acknowledged a mismatch at that point; it is note text, so it is as trustworthy as any
other signed note and no more.

A mismatch record does not change a result: the chain after it is intact and the
checker says VERIFIED. So that it is not missed, every place that shows a result names
it next to the result, with what its finding line says: the Chain Verification tab,
the Chain Verification section of the PDF report (which then does not say "No
anomalies detected"), and the checker's report and result window, under the heading
"CHAIN RECEIPT MISMATCH RECORDED". A reviewer who sees it should read the note and ask
the examiner about it, because notes may have been removed before it and no check can
show which. The record is recognised by its heading, the first line of the signed note
text. Anyone can type that heading into a note, so what is shown is what the note
says, not proof of who wrote it, and a record typed with a different heading is not
picked out.

Recording a mismatch is possible when the receipt is the only thing that disagrees:
notes gone from the end, or the receipt itself removed or altered. When a note is
missing from inside the case, or the last note is damaged so that it cannot be read, the
chain cannot be continued. The app then refuses both the commit and the mismatch
record, and says so. The only way to continue that case is to restore a backup taken
before the damage. A last note that was altered but is still readable is a different
case: it shows as TAMPERED, a record can be added after it, and the chain stays failed.

The notes alone cannot show that the newest ones were removed: a chain that simply
ends earlier still verifies. The receipt closes that, within limits set out under
"What a VERIFIED result does not show".

---

## What Verification Checks, Per Note

The `internal/verify` package runs these checks for each note in chain order, oldest
first. The app's Chain Verification tab, the PDF report, the case export and the
`dfnotes-verify` program all use this one package.

**1. Decrypt** (app only). Decrypt the ciphertext with AES-256-GCM. A failure makes
the hash check impossible and it is skipped; the signature check still runs because
it uses stored fields.

**2. Hash.** Recompute SHA-256 of the plaintext and compare with the stored content
hash.

**3. Signature.** Rebuild the signing payload for the note's payload version from the
stored fields and verify the Ed25519 signature against the examiner's public key. A
payload version the program does not know is a failure, never a pass.

**4. Chain link.** Version 1: `previous_block_hash` equals the content hash of the
note before it (`genesis` for the first). Version 2: `prev_record_hash` equals the
record hash of the note before it, and the signed `sequence` equals the note's
position.

**5. Version order.** A version 1 note that follows a version 2 note is TAMPERED. An
upgraded case moves from version 1 to version 2 once and never back, so this stops
someone presenting a newly made note as an old one with fewer signed fields.

**6. Images** (version 2). The image ids in the note text must be exactly the ids in
the signed image list, and each image's bytes must hash to the listed value.

**7. Amendments** (version 2). The amended note must exist earlier in the same case,
be filed under the same evidence item (or both under Master Notes), and must itself
be an original, not another amendment. The stored reason must hash to the signed
reason hash.

**8. Chain receipt** (whole case). The stored receipt's signature must verify, its
note count must equal the number of notes, and its head must equal the record hash of
the last note. A case with any version 2 note and no receipt fails. A case holding
only version 1 notes has no receipt until its next note is committed; that is
reported as "none", not as a failure.

---

## Verdict Taxonomy

Each note receives exactly one verdict.

**VERIFIED** -- every check passed.

**TAMPERED** -- a check on the note itself failed. Detail strings:

- "decryption failed (ciphertext altered)"
- "content hash mismatch"
- "signature invalid (prev-hash, timestamp, id, or signature altered)" (version 1)
- "signature invalid (a signed field, the image list or the signature was altered)"
  (version 2)
- "version 1 note follows a version 2 note"
- "image list does not match the images in the note text", "image <id> is missing or
  cannot be read", "image <id> was altered or swapped"
- "amendment reason was altered or removed", and the amendment link failures
- an unknown payload version

**CHAIN BREAK** -- the note's own content and signature are intact, but its place in
the chain is wrong. Detail strings:

- "chains to altered block N" -- the note before it is TAMPERED. The normal cascade.
- "does not chain to prior block (deleted or reordered)"
- "expected genesis block, predecessor missing"
- "signed as note N but found at position M" (version 2)

**Chain receipt** is reported once for the case: "matches the chain receipt of
<time>: N notes", "none", or FAILED with one of: the receipt is missing, its
signature does not verify, it records more notes than the case holds (notes were
removed from the end), it records fewer (the receipt was replaced with an older one),
or it names a different last note. A failed receipt makes the chain not intact even
when every note verifies.

### Cascade

Editing one block's content hash makes that block TAMPERED. The next block in the
chain was committed pointing at the original hash; its previous_block_hash no longer
matches. That next block receives CHAIN BREAK -- detail "chains to altered block N".
The TAMPERED block is the root cause; the CHAIN BREAK on the following block is the
downstream effect. This precedence is intentional: the block that actually changed is
named TAMPERED, and downstream breaks point back to it by sequence number.

### Chain breaks caused by versions before v0.14.1

Versions up to v0.14.0 chose the previous block by commit timestamp instead of save
order. If two blocks were committed within the same second, or the system clock moved
back between commits, a new block could link to an earlier block than the one saved
just before it. An unaltered case then shows CHAIN BREAK -- detail "does not chain to
prior block (deleted or reordered)". The link is part of the signed payload, so later
versions report these breaks and do not repair them.

A break is consistent with this cause when all of the following hold:

- the block's own content hash and signature verify;
- its `previous_block_hash` equals the `content_hash` of an earlier block in the same
  export, not a hash that is missing from it;
- the `committed_at` value of the block it links to is the same as, or later than, that
  of the block immediately before it in sequence.

This is an explanation to weigh, not proof that nothing was altered. A deleted block
normally leaves a `previous_block_hash` that matches no block in the export.

Under payload version 2 this cannot happen: the link is to the note saved just before
it and the note's number is signed.

### Notes committed before v0.10.0

Versions before v0.10.0 signed the content hash only. v0.10.0 introduced the
four-field payload and did not re-sign existing notes, so a note committed before
v0.10.0 shows TAMPERED -- "signature invalid" in every later version. Its content
hash and its chain link are still checked. This alone does not mean the note was
altered, and it cannot be told apart by the signature from a note whose signed
fields were changed.

---

## How a Third Party Verifies an Export

Someone who is handed a case export checks it with:

1. **The export**, extracted from its 7z archive into a folder.
2. **The examiner's public key file**, which the examiner exports from Settings,
   Security, Export Public Key and hands over **separately from the export**.
3. **The `dfnotes-verify` program**, downloaded from the dfnotes-go release page. It
   is one file for Linux, Windows or macOS and needs no installation.
4. Optionally, **a chain receipt the examiner saved earlier** and handed over
   separately, which proves that no note that existed then has been removed since.

The key file and the program are deliberately not inside the export. Anyone who
altered an export could replace whatever is inside it, so a check against a key or a
program taken from the export shows only that the export agrees with itself. The
export does carry `HOW_TO_VERIFY.txt`, a plain-text guide for the recipient that says
this and gives the steps.

### The public key file

`dfnotes-public-key-<first 8 characters of the fingerprint>.json`:

| Field | Content |
|-------|---------|
| `format` | `dfnotes-public-key` |
| `format_version` | 1 |
| `algorithm` | `Ed25519` |
| `public_key` | The 32-byte public key, hex (64 characters) |
| `fingerprint_sha256` | SHA-256 of the 32 raw key bytes, hex (64 characters) |
| `examiner_name`, `organization`, `user_id` | Labels from the installation. Not proof of anything |
| `exported_at` | RFC3339 UTC |
| `app_version` | The dfnotes-go version that wrote the file |

The file holds nothing secret. The **fingerprint** is how people compare keys: the
app shows it in Settings, prints it in the PDF report's Chain Verification section and
writes it into each export (`examiner_key_fingerprint_sha256` and HOW_TO_VERIFY.txt),
and the checker shows it for the key file it is given. The copies inside an export or
a PDF are conveniences. What ties a key to an examiner is the examiner giving the
fingerprint to the recipient directly, by phone or in person.

### The chain receipt file

`chain_receipt.json` in an export, or
`dfnotes-chain-receipt-<case number>-<N>-notes-<time>.json` when saved from the app:

| Field | Content |
|-------|---------|
| `format` | `dfnotes-chain-receipt` |
| `format_version` | 1 |
| `case_id` | UUID of the case. Signed |
| `case_number` | Label. Not signed |
| `note_count` | Number of notes in the case when the receipt was signed. Signed |
| `head_record_hash` | Record hash of the last note, or `genesis` for an empty case. Signed |
| `issued_at` | RFC3339 UTC. Signed |
| `examiner_key_fingerprint_sha256` | Fingerprint of the signing key. Signed |
| `app_version` | Label. Not signed |
| `signature` | Hex-encoded Ed25519 signature (128 characters) |

The app saves a receipt only while the case's chain verifies. A saved receipt holds
nothing secret. Its value comes from being kept somewhere the database is not: with
the case file, in an evidence management system, or sent to the other party at the
time.

### Using dfnotes-verify

Double-click the program and it asks for the export folder and then for the key file
(a saved chain receipt can be selected in the same picker) with the system's file
pickers (on Linux this needs `zenity`, which most desktops have). Or run it in a
terminal:

    dfnotes-verify -key dfnotes-public-key-1a2b3c4d.json path/to/extracted-export
    dfnotes-verify -key KEYFILE -receipt RECEIPTFILE -report report.txt EXPORT_FOLDER

The downloads are `dfnotes-verify-linux-amd64`, `dfnotes-verify-windows-amd64.exe`
and `dfnotes-verify-macos-arm64`. On Linux and macOS make the file runnable first
(`chmod +x`). The program is not signed by a vendor, so macOS and Windows may warn
about it; compare its SHA-256 with `SHA256SUMS.txt` on the release page. As of
v0.15.0 it has been run on Linux only; the Windows and macOS builds are untested.

`-key` may be given more than once; the export must match one of them. `-receipt`
may be given more than once. The exit status is 0 for VERIFIED, 1 for FAILED, 2 for
NOT VERIFIED and 3 when the check could not run. Use the dfnotes-verify from the same
release as the app that wrote the export, or a later one: an older checker refuses an
export format it does not know.

| Result | Meaning |
|--------|---------|
| **VERIFIED** | Every note was signed with the key in the key file, its text and images are unchanged, the chain is unbroken, and the chain receipt matches |
| **FAILED** | At least one note did not verify, the chain receipt is missing or does not match, a receipt you supplied is not met, or the export as a whole has a problem: it names a different key from the key file, a note has no file, a file belongs to no note, a file's header disagrees with the signed list, an image does not match, or a file is not in a form the program knows |
| **NOT VERIFIED** | No key file was given. The notes were checked against the key written inside the export, which shows internal consistency only |

What the program does with an export:

- It reads `chain_verification.json` and takes each note's signed fields from it. The
  results the app wrote there (`verdict`, `hash_valid`, `receipt_status` and so on)
  are ignored.
- It compares the key the export names with the key file. If they differ the result
  is FAILED and both fingerprints are shown. Signatures are always checked against the
  key file's key, never the export's, when a key file is given.
- For each note it finds the one note file whose header carries the block id and runs
  checks 2 to 7 above with the same code as the app.
- It requires the header of each note file to agree with the signed list, because a
  person reads that header.
- For version 2 notes it hashes each image file under `attachments/` and compares it
  with the note's signed image list. For version 1 notes it compares images with
  `attachments/index.json` and reports them as unsigned.
- It checks `chain_receipt.json` against the key file and the last note.
- For each receipt given with `-receipt` it checks the signature, that it is for this
  case, and that the export still contains, at that position, the note the receipt
  names as the last one. An export with fewer notes than the receipt records fails.
- Files that a file manager leaves behind when a folder is browsed are not treated as
  part of the export: plain files named `.DS_Store`, `Thumbs.db` or `desktop.ini`,
  and macOS companion files whose names start with `._`. They are never opened, are
  listed in the report under "Files ignored" (the first 200 by name, then a count of
  the rest), and do not change the result. Any other unexpected file in a notes or
  images folder fails the export.
- It reads only. It never writes into the export folder, runs anything, or uses the
  network. It opens only the file names an export defines, refuses links and
  oversized files, and treats a format or payload version it does not know as a
  failure, never as a pass.

The program is built from this repository (`cmd/dfnotes-verify`) by the release job.
`SHA256SUMS.txt` on the release page lists the hash of each download.

### What a VERIFIED result does not show

The program prints the list that applies with every report.

1. **Notes removed before a receipt was written.** The receipt inside an export shows
   the export was not shortened after it was written. It is signed with the same key
   as the notes, so someone able to sign in as the examiner could remove the newest
   notes and commit or export again, producing a new receipt. A receipt the examiner
   saved earlier and gave you separately closes that for every note that existed when
   it was saved. Notes added and removed again between two receipts are not caught.
2. **An upgraded case cut back to its older notes.** If every version 2 note and the
   receipt are removed, what remains is a version 1 chain with no receipt, which is
   also what a case looks like before its first version 2 note. A separately saved
   receipt shows it.
3. **Older notes.** For notes signed under payload version 1, the evidence item a note
   is filed under and the images it shows are not signed. The report says how many
   notes are version 1.
4. **Chain of custody entries and everything else in the export.** The audit log,
   tasks, timeline, case facts, indicators, chain of custody entries, case details
   and the PDF report are not signed.
5. **The times.** A note's commit time is signed, so it has not been changed since,
   but it is the time of the examiner's computer.
6. **Who holds the key.** A pass shows the notes were signed with the key in the key
   file. That the key is the examiner's rests on how the key file was received.

### What is in the export

`chain_verification.json` (format version 3 since v0.15.0, 2 in v0.14.8; files
without `format_version` are version 1; all are still accepted):

| Field | Content |
|-------|---------|
| `format_version` | 3 |
| `case_id` | UUID of the case. Part of every version 2 payload |
| `examiner_public_key` | Hex-encoded Ed25519 public key (32 bytes = 64 hex characters) |
| `examiner_key_fingerprint_sha256` | SHA-256 of that key, hex |
| `blocks` | One entry per note, in chain order |
| `receipt_status`, `receipt_detail` | The app's own receipt check at export time. A checker ignores them |

Each block entry carries:

| Field | Content |
|-------|---------|
| `block_id` | UUID of the note |
| `sequence` | The note's number. Signed in version 2 |
| `evidence_item_id` | The evidence item's id, or null for Master Notes. Signed in version 2 |
| `committed_at` | RFC3339 UTC commit time (whole seconds) |
| `content_hash` | SHA-256 hex digest of the note text |
| `payload_version` | 1 or 2. A missing value means 1 |
| `previous_block_hash` | Version 1: content hash of the note before it, or `genesis`. Empty for version 2 |
| `previous_record_hash` | Version 2: record hash of the note before it, or `genesis`. Empty for version 1 |
| `author_id` | Version 2: UUID of the examiner identity |
| `amends_block_id` | Version 2: the amended note's block id, or empty |
| `amend_reason` | Version 2: the amendment reason as text, or empty |
| `reason_hash` | Version 2: SHA-256 hex of `amend_reason`, or empty |
| `attachments_manifest` | Version 2: the image list, or empty |
| `signature` | Base64-encoded raw Ed25519 signature (64 bytes, 88 base64 chars) |
| `verdict`, `detail`, `hash_valid`, `signature_valid`, `link_valid` | The app's own results at export time. A checker ignores them |

`chain_receipt.json` is the chain receipt described above.

The archive also contains the decrypted note text as markdown files in
`master_notes/` and `evidence/<item id>_<name>/`. Each file begins with an HTML
comment header of seven lines (block_id, case_id, evidence_item_id, committed_at,
content_hash, previous_block_hash, examiner), or nine for an amendment (those seven
plus amends_block_id and amendment_reason), then a blank line, then the plaintext,
then one added line break. For a version 2 note the `previous_block_hash` line is
empty.

The note .md files contain the examiner's note text verbatim, including any text
pasted from untrusted sources. Treat them as untrusted input: view them as plain text
or in a Markdown viewer with HTML rendering disabled, not in a browser or a renderer
that executes HTML.

Images referenced by notes are in `attachments/`. A note refers to an image as
`attachment:<id>`, and the image file is named `<id>` plus an extension, so the note
files are never rewritten and their content hashes keep matching.
`attachments/index.json` lists each image's original file name, content type, size,
SHA-256 and the notes that reference it, and lists under `missing` any reference
whose image could not be read at export time. That index is not signed; for version
2 notes the signed image list is what counts.

`audit_log.json` holds the case's audit entries, oldest first. Audit entries are
not signed or chained.

The archive does not contain the dfnotes-go database (archives made by v0.14.1 and
earlier did). Nothing in the verification steps needs it.

### Verifying by hand

The check needs nothing but SHA-256 and Ed25519, so it can be repeated without
dfnotes-verify.

**Step 0: The key.** Take the public key from the key file, not from the export.
Confirm that SHA-256 of the 32 key bytes equals the file's `fingerprint_sha256` and
the fingerprint the examiner gave you. If `examiner_public_key` in
chain_verification.json is a different key, stop: the export fails.

**Step 1: Content hash.** For each note, locate the markdown file whose header
carries its block_id. Extract the plaintext: the bytes after the closing `-->` and
blank line, without the one trailing line break the export appends. Its SHA-256 must
match the note's `content_hash`.

**Step 2: Signature.** Rebuild the signing payload for the note's `payload_version`
as set out above, from the values in chain_verification.json used exactly as written
(`case_id` comes from the top of that file; a null `evidence_item_id` is the empty
string; the attachments hash is SHA-256 of `attachments_manifest`, or empty when
that is empty). Base64-decode `signature` and verify it with the key from step 0.

**Step 3: Chain links.** Keep, for each note, its content hash and its record hash
(SHA-256 of payload bytes followed by the 64 signature bytes). A version 1 note's
`previous_block_hash` must equal the previous note's content hash; a version 2
note's `previous_record_hash` must equal the previous note's record hash and its
`sequence` must equal its position. The first note links to `genesis`. No version 1
note may follow a version 2 note.

**Step 4: Images and amendments** (version 2). Each line of the image list names an
image file under `attachments/` whose SHA-256 must match, and the ids in the note
text must be exactly the listed ids. For an amendment, SHA-256 of `amend_reason` must
equal `reason_hash`, and the amended note must be an earlier original note filed
under the same evidence item.

**Step 5: Completeness.** Every note has exactly one note file and every note file
belongs to a note.

**Step 6: Chain receipt.** Rebuild the receipt payload from `chain_receipt.json`,
using the fingerprint of the key from step 0, and verify its hex-decoded signature.
Its `note_count` must equal the number of notes and its `head_record_hash` must equal
the last note's record hash. If any note is version 2 the receipt must be present.

### Example script (Python)

This script does steps 0 to 6. It is also printed at the end of every export's
HOW_TO_VERIFY.txt. It is less thorough than dfnotes-verify (it does not check file
headers, the stricter format rules, or a separately saved receipt), so use it to
confirm the program's answer, not in place of it. It needs the `cryptography`
package.

```python
#!/usr/bin/env python3
# Checks a dfnotes-go case export against the examiner's public key file.
# Usage: python3 verify_example.py EXPORT_FOLDER KEY_FILE
# Needs the "cryptography" package (pip install cryptography).
import base64, glob, hashlib, json, os, re, sys
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

folder, key_path = sys.argv[1], sys.argv[2]
key = json.load(open(key_path))
pub = bytes.fromhex(key["public_key"])
if key.get("format") != "dfnotes-public-key" or len(pub) != 32:
    sys.exit("not a dfnotes public key file")
if hashlib.sha256(pub).hexdigest() != key["fingerprint_sha256"]:
    sys.exit("the key file's fingerprint does not match its key")
chain = json.load(open(os.path.join(folder, "chain_verification.json")))
if bytes.fromhex(chain["examiner_public_key"]) != pub:
    sys.exit("FAILED: the export names a different key from the one in your key file")
verifier = Ed25519PublicKey.from_public_bytes(pub)  # the key file's key, never the export's
sha = lambda data: hashlib.sha256(data).hexdigest()
IMAGE = re.compile(rb"!\[[^\]]*\]\(attachment:([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})\)")


def signed_ok(fields, signature):
    try:
        verifier.verify(signature, "\x1f".join(fields).encode())
        return True
    except Exception:
        return False


notes = {}
paths = glob.glob(os.path.join(folder, "master_notes", "*.md"))
paths += glob.glob(os.path.join(folder, "evidence", "*", "*.md"))
for path in paths:
    header, _, text = open(path, "rb").read().partition(b"\n-->\n\n")
    lines = [l for l in header.split(b"\n") if l.startswith(b"block_id:")]
    ids = [l.split(b":", 1)[1].strip().decode() for l in lines]
    notes.setdefault(ids[0] if ids else path, []).append(text[:-1])

failed, prev_text_hash, prev_record, prev_version, seen = 0, "genesis", "genesis", 1, {}
for number, b in enumerate(chain["blocks"], 1):
    problems = []
    version = b.get("payload_version", 1)
    signature = base64.b64decode(b["signature"])
    texts = notes.pop(b["block_id"], [])
    if len(texts) != 1:
        problems.append("no note file, or more than one")
    elif sha(texts[0]) != b["content_hash"]:
        problems.append("text changed")
    if version == 1:
        fields = [b["content_hash"], b["previous_block_hash"], b["committed_at"], b["block_id"]]
        if b["previous_block_hash"] != prev_text_hash:
            problems.append("chain break")
        if prev_version == 2:
            problems.append("version 1 note after a version 2 note")
    elif version == 2:
        manifest = b["attachments_manifest"]
        fields = ["dfnotes-note-v2", chain["case_id"], b["block_id"], str(b["sequence"]),
                  b["committed_at"], b["author_id"], b["evidence_item_id"] or "",
                  b["amends_block_id"], b["reason_hash"], b["content_hash"],
                  sha(manifest.encode()) if manifest else "", b["previous_record_hash"]]
        if b["previous_record_hash"] != prev_record or b["sequence"] != number:
            problems.append("chain break")
        listed = dict(line.split(":") for line in manifest.splitlines())
        shown = {m.decode() for m in IMAGE.findall(texts[0])} if len(texts) == 1 else set(listed)
        if set(listed) != shown:
            problems.append("image list does not match the note text")
        for image_id, want in listed.items():
            files = glob.glob(os.path.join(folder, "attachments", image_id + ".*"))
            if len(files) != 1 or sha(open(files[0], "rb").read()) != want:
                problems.append("image %s changed or missing" % image_id)
        if b["amends_block_id"]:
            if sha(b["amend_reason"].encode()) != b["reason_hash"]:
                problems.append("amendment reason changed")
            target = seen.get(b["amends_block_id"])
            if not target or target["amends_block_id"] or \
                    target["evidence_item_id"] != b["evidence_item_id"]:
                problems.append("bad amendment link")
    else:
        fields = []
        problems.append("unknown payload version")
    if not signed_ok(fields, signature):
        problems.append("signature invalid")
    prev_text_hash, prev_version = b["content_hash"], version
    prev_record = sha("\x1f".join(fields).encode() + signature)
    seen[b["block_id"]] = {"amends_block_id": b.get("amends_block_id", ""),
                           "evidence_item_id": b["evidence_item_id"]}
    failed += bool(problems)
    print(number, b["committed_at"], "ok" if not problems else "FAILED: " + ", ".join(problems))
if notes:
    failed += 1
    print("FAILED: %d note file(s) that the export's list does not include" % len(notes))

receipt_path = os.path.join(folder, "chain_receipt.json")
if os.path.exists(receipt_path):
    r = json.load(open(receipt_path))
    fields = ["dfnotes-chain-receipt-v1", r["case_id"], str(r["note_count"]),
              r["head_record_hash"], r["issued_at"], sha(pub)]
    if not signed_ok(fields, bytes.fromhex(r["signature"])) or r["case_id"] != chain["case_id"]:
        failed += 1
        print("FAILED: the chain receipt is not signed by this key for this case")
    elif r["note_count"] != len(chain["blocks"]) or r["head_record_hash"] != prev_record:
        failed += 1
        print("FAILED: the chain receipt does not match the last note (notes removed?)")
    else:
        print("chain receipt ok: %d notes as of %s" % (r["note_count"], r["issued_at"]))
elif any(b.get("payload_version", 1) == 2 for b in chain["blocks"]):
    failed += 1
    print("FAILED: chain_receipt.json is missing")
if failed:
    sys.exit("FAILED")
print("VERIFIED: %d notes signed with key %s" % (len(chain["blocks"]), key["fingerprint_sha256"]))
```

---

## What the Signature Does and Does Not Attest

A version 2 signature attests that the holder of the examiner's private key signed
this text, with these images, as note number N of this case, filed under this
evidence item, by this author id, at this time on the examiner's computer, directly
after the previous record, and (for an amendment) as a correction of a named earlier
note for a stated reason.

The signature does not establish:

**Author identity beyond the key.** The author id is signed, but an installation has
one examiner identity and one key. The signature does not distinguish between people
who shared an installation.

**The cause of a mismatch.** A failed check means the stored record no longer matches
what was committed. It does not distinguish between deliberate tampering, storage
corruption, or an application defect.

**Third-party key attestation.** The examiner's key pair is generated on first
launch. There is no certificate authority binding the key to the examiner. The
binding is procedural: the examiner exports the public key file and gives it, and its
fingerprint, to the recipient through a channel separate from the export.

**Protection from the key holder.** Everything here detects changes made by someone
without the private key. Someone who can sign in as the examiner can sign new notes
and new receipts. Receipts saved outside the database, and exports handed over at the
time, are what limit that.

**Chain of custody entries.** Custody entries on evidence items are stored and
exported but are not signed or chained. Signing them as their own records is planned.

---

## Upgrading

Opening a database with v0.15.0 upgrades it in place (a copy is made first, as for
every schema change). Existing notes are not re-signed or altered; each gets its
number from the order it was saved in. New notes are signed under payload version 2.
After the upgrade, releases before v0.15.0 can still open the database and read it
but cannot add notes to it: the database refuses the insert and says to use v0.15.0
or later. v0.15.0 and later refuse to open a database written by a newer release
than themselves.

---

## Deferred

Signing chain of custody entries. Multi-user key separation (one key per examiner
sharing a database).
