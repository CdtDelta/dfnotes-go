# dfnotes-go: Chain Integrity Verification

This document describes the integrity model for dfnotes-go note blocks: what each
block carries, how verification works, what the verdicts mean, and how a third party
can independently re-verify an export without running dfnotes-go itself.

---

## What Each Committed Block Carries

When a note block is committed, dfnotes-go stores five things in the database for
each block:

**Encrypted content.** The block's markdown text, encrypted with AES-256-GCM using
the case-specific key. The key is derived from the case password via Argon2id and
stored wrapped by the application master key. The ciphertext includes a GCM
authentication tag that will fail to verify if the ciphertext bytes are altered.

**Content hash.** The SHA-256 hex digest of the plaintext content before encryption.
This is stored unencrypted. It is the fingerprint of the block's content.

**Previous-block hash.** The content hash of the immediately preceding committed
block in chain order (global per case, not per tab). The first block carries the
literal string "genesis". This forms the chain link. Chain order is the order in which
blocks were saved, not the order of their commit timestamps.

**Ed25519 signature.** A digital signature over the canonical payload, produced with
the examiner's Ed25519 private key. The canonical payload is constructed from four
fields, joined by ASCII Unit Separator (0x1F, decimal 31) in this exact order:

    content_hash + 0x1F + previous_block_hash + 0x1F + committed_at + 0x1F + block_id

where `committed_at` is the RFC3339 UTC commit timestamp truncated to whole seconds.
The delimiter (0x1F) cannot appear in hex hashes, RFC3339 timestamps, or UUIDs, so
the field boundaries are unambiguous. The signature is stored as raw bytes in the
database and exported as base64 in chain_verification.json.

**Block metadata.** Block ID (UUID), case ID, evidence item association (null for
Master Notes blocks), commit timestamp, and examiner ID. Stored in plaintext.

---

## What Verification Checks, Per Block

The `internal/verify` package runs four checks for each block in chain order, oldest
first:

**1. Decrypt.** Attempt to decrypt the ciphertext body with AES-256-GCM. The GCM
authentication tag fails if the ciphertext was altered. A decryption failure makes
the hash check impossible (there is no plaintext to hash) and it is skipped.
The signature check is still attempted, because it operates on stored fields rather
than the plaintext.

**2. Hash.** Recompute SHA-256 of the decrypted plaintext and compare to the stored
content hash. A mismatch means either the plaintext content or the stored content
hash was altered after the block was committed.

**3. Signature.** Rebuild the canonical payload from the block's stored fields
(content hash, previous-block hash, committed_at, block_id) and verify the stored
Ed25519 signature against the examiner's public key. A failure means at least one of
those four fields was altered after the block was committed.

**4. Chain link.** For non-genesis blocks, confirm that the block's
previous_block_hash matches the content_hash of the immediately preceding block in
chain order. A mismatch means a block was deleted, reordered, or its predecessor's
content hash was altered.

---

## Verdict Taxonomy

Each block receives exactly one verdict.

**VERIFIED** -- all four checks passed. The block's content is unchanged, the chain
link is intact, and the signature is valid.

**TAMPERED** -- at least one per-block check failed. Three detail strings are
possible:

- "decryption failed (ciphertext altered)" -- GCM authentication tag did not verify;
  the encrypted bytes were changed.
- "content hash mismatch" -- the block decrypted successfully, but the SHA-256 of
  the plaintext does not match the stored content_hash; one of the two was altered.
- "signature invalid (prev-hash, timestamp, id, or signature altered)" -- the stored
  Ed25519 signature does not verify against the current values of the four signed
  fields; at least one was changed after the block was committed.

**CHAIN BREAK** -- the block's own content and signature are intact, but its chain
link to the preceding block is broken. Three detail strings are possible:

- "chains to altered block N" -- the preceding block is TAMPERED and its content hash
  changed, so this block's stored previous_block_hash no longer matches. This is the
  normal cascade case.
- "does not chain to prior block (deleted or reordered)" -- the preceding block has
  no detected own-block tampering, but the link is still broken; a block may have
  been removed from the database or the sequence may have been reordered.
- "expected genesis block, predecessor missing" -- the first block in the retrieved
  sequence does not carry "genesis" as its previous_block_hash.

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

---

## How a Third Party Verifies an Export

Someone who is handed a case export checks it with three things:

1. **The export**, extracted from its 7z archive into a folder.
2. **The examiner's public key file**, which the examiner exports from Settings,
   Security, Export Public Key and hands over **separately from the export**.
3. **The `dfnotes-verify` program**, downloaded from the dfnotes-go release page. It
   is one file for Linux, Windows or macOS and needs no installation.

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

### Using dfnotes-verify

Double-click the program and it asks for the export folder and the key file with the
system's file pickers (on Linux this needs `zenity`, which most desktops have). Or
run it in a terminal:

    dfnotes-verify -key dfnotes-public-key-1a2b3c4d.json path/to/extracted-export
    dfnotes-verify -key KEYFILE -report report.txt EXPORT_FOLDER

The downloads are `dfnotes-verify-linux-amd64`, `dfnotes-verify-windows-amd64.exe`
and `dfnotes-verify-macos-arm64`. On Linux and macOS make the file runnable first
(`chmod +x`). The program is not signed by a vendor, so macOS and Windows may warn
about it; compare its SHA-256 with `SHA256SUMS.txt` on the release page. As of
v0.14.8 it has been run on Linux only; the Windows and macOS builds are untested.

`-key` may be given more than once; the export must match one of them. The exit
status is 0 for VERIFIED, 1 for FAILED, 2 for NOT VERIFIED and 3 when the check could
not run.

| Result | Meaning |
|--------|---------|
| **VERIFIED** | Every note was signed with the key in the key file, its text is unchanged, and the chain is unbroken |
| **FAILED** | At least one note did not verify, or the export as a whole has a problem: it names a different key from the key file, a note has no file, a file belongs to no note, a file's header disagrees with the signed list, an image does not match the export's list, or a file is not in a form the program knows |
| **NOT VERIFIED** | No key file was given. The notes were checked against the key written inside the export, which shows internal consistency only |

What the program does with an export:

- It reads `chain_verification.json` and takes each note's signed fields from it. The
  results the app wrote there (`verdict`, `hash_valid` and so on) are ignored.
- It compares the key the export names with the key file. If they differ the result
  is FAILED and both fingerprints are shown. Signatures are always checked against the
  key file's key, never the export's, when a key file is given.
- For each note it finds the one note file whose header carries the block id,
  recomputes the SHA-256 of the text, verifies the Ed25519 signature and checks the
  link to the note before it. These are the same rules as the app's Chain Verification
  tab, run by the same code (`internal/verify`).
- It requires the header of each note file (commit time, hashes, evidence item, case
  id) to agree with the signed list, because a person reads that header.
- It compares image files with `attachments/index.json` and reports them as unsigned.
- Files that a file manager leaves behind when a folder is browsed are not treated as
  part of the export: plain files named `.DS_Store`, `Thumbs.db` or `desktop.ini`,
  and macOS companion files whose names start with `._`. They are never opened, are
  listed in the report under "Files ignored", and do not change the result. Any other
  unexpected file in a notes or images folder fails the export.
- It reads only. It never writes into the export folder, runs anything, or uses the
  network. It opens only the file names an export defines, refuses links and
  oversized files, and treats a format or payload version it does not know as a
  failure, never as a pass.

The program is built from this repository (`cmd/dfnotes-verify`) by the release job.
`SHA256SUMS.txt` on the release page lists the hash of each download.

### What a VERIFIED result does not show

The program prints this list with every report.

1. **Notes removed from the end.** If the most recent notes are removed and the list
   is shortened to match, the notes that remain still verify. Compare the number of
   notes and the time of the last one with what the examiner states.
2. **Which evidence item a note is filed under.** The signature covers the text, time,
   id and chain position, not the evidence item.
3. **Images.** A note's text, including the attachment id, is signed. The image bytes
   are not, and neither is `attachments/index.json`.
4. **Everything else in the export.** The audit log, tasks, timeline, case facts,
   indicators, case details and the PDF report are not signed.
5. **Who holds the key.** A pass shows the notes were signed with the key in the key
   file. That the key is the examiner's rests on how the key file was received.

### What is in the export

`chain_verification.json` (format version 2 since v0.14.8; files without
`format_version` are version 1 and are still accepted):

| Field | Content |
|-------|---------|
| `format_version` | 2 |
| `examiner_public_key` | Hex-encoded Ed25519 public key (32 bytes = 64 hex characters) |
| `examiner_key_fingerprint_sha256` | SHA-256 of that key, hex. Added in format version 2 |
| `blocks` | One entry per note, in chain order |

Each block entry carries:

| Field | Content |
|-------|---------|
| `block_id` | UUID of the block |
| `sequence` | 1-based position in chain order |
| `evidence_item_id` | The evidence item's id, or null for Master Notes |
| `committed_at` | RFC3339 UTC commit timestamp (second precision) |
| `content_hash` | SHA-256 hex digest of the plaintext |
| `previous_block_hash` | Content hash of the preceding block, or "genesis" |
| `signature` | Base64-encoded raw Ed25519 signature (64 bytes, 88 base64 chars) |
| `payload_version` | Which signing payload the note was signed under. 1 for every note so far; a missing value means 1. Added in format version 2 |
| `verdict`, `detail`, `hash_valid`, `signature_valid`, `link_valid` | The app's own results at export time. A checker ignores them |

The archive also contains the decrypted block content as markdown files in
`master_notes/` and `evidence/<item id>_<name>/`. Each file begins with an HTML
comment header of exactly seven lines (block_id, case_id, evidence_item_id,
committed_at, content_hash, previous_block_hash, examiner), then a blank line, then
the plaintext content, then one added line break.

The block .md files contain the examiner's note text verbatim, including any text
pasted from untrusted sources. Treat them as untrusted input: view them as plain text
or in a Markdown viewer with HTML rendering disabled, not in a browser or a renderer
that executes HTML.

Images referenced by notes are in `attachments/`. A note refers to an image as
`attachment:<id>`, and the image file is named `<id>` plus an extension, so the note
files are never rewritten and their content hashes keep matching.
`attachments/index.json` lists each image's original file name, content type, size,
SHA-256 and the blocks that reference it, and lists under `missing` any reference
whose image could not be read at export time. The SHA-256 values are computed when
the archive is written.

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

**Step 1: Content hash.** For each block, locate the markdown file whose header
carries its block_id. Extract the plaintext: the bytes after the closing `-->` and
blank line, without the one trailing line break the export appends. Compute SHA-256
of those bytes. The result must match the block's `content_hash`.

**Step 2: Signature.** Rebuild the signing payload (payload version 1) by joining
four fields with a single 0x1F byte between each:

    content_hash + 0x1F + previous_block_hash + 0x1F + committed_at + 0x1F + block_id

All four values come from chain_verification.json, used exactly as written.
Base64-decode `signature` to get the raw 64-byte signature and verify it against the
payload with the key from step 0, using standard Ed25519 verification.

**Step 3: Chain links.** For each block at sequence N > 1, confirm that its
`previous_block_hash` matches the `content_hash` of the block at sequence N-1. The
block at sequence 1 must have `previous_block_hash` equal to "genesis".

**Step 4: Completeness.** Every block has exactly one note file and every note file
belongs to a block.

### Example script (Python)

This script does steps 0 to 4. It is also printed at the end of every export's
HOW_TO_VERIFY.txt. It is less thorough than dfnotes-verify (it does not check file
headers, images, or the stricter format rules), so use it to confirm the program's
answer, not in place of it. It needs the `cryptography` package.

```python
#!/usr/bin/env python3
# Checks a dfnotes-go case export against the examiner's public key file.
# Usage: python3 verify_example.py EXPORT_FOLDER KEY_FILE
# Needs the "cryptography" package (pip install cryptography).
import base64, glob, hashlib, json, os, sys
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

notes = {}
paths = glob.glob(os.path.join(folder, "master_notes", "*.md"))
paths += glob.glob(os.path.join(folder, "evidence", "*", "*.md"))
for path in paths:
    header, _, text = open(path, "rb").read().partition(b"\n-->\n\n")
    lines = [l for l in header.split(b"\n") if l.startswith(b"block_id:")]
    ids = [l.split(b":", 1)[1].strip().decode() for l in lines]
    notes.setdefault(ids[0] if ids else path, []).append(text[:-1])

failed, previous = 0, "genesis"
for number, b in enumerate(chain["blocks"], 1):
    problems = []
    texts = notes.pop(b["block_id"], [])
    if len(texts) != 1:
        problems.append("no note file, or more than one")
    elif hashlib.sha256(texts[0]).hexdigest() != b["content_hash"]:
        problems.append("text changed")
    fields = [b["content_hash"], b["previous_block_hash"], b["committed_at"], b["block_id"]]
    try:
        verifier.verify(base64.b64decode(b["signature"]), "\x1f".join(fields).encode())
    except Exception:
        problems.append("signature invalid")
    if b["previous_block_hash"] != previous:
        problems.append("chain break")
    if b.get("payload_version", 1) != 1:
        problems.append("unknown payload version")
    previous = b["content_hash"]
    failed += bool(problems)
    print(number, b["committed_at"], "ok" if not problems else "FAILED: " + ", ".join(problems))
if notes:
    failed += 1
    print("FAILED: %d note file(s) that the export's list does not include" % len(notes))
if failed:
    sys.exit("FAILED")
print("VERIFIED: %d notes signed with key %s" % (len(chain["blocks"]), key["fingerprint_sha256"]))
```

---

## What the Signature Does and Does Not Attest

The Ed25519 signature attests that the content hash, chain position (via the
previous-block hash), commit timestamp, and block id were all present with those
exact values when the block was committed by the holder of the private key
corresponding to the examiner's public key.

The signature does not establish:

**Author identity beyond the key.** In the current single-user model, the key
belongs to one examiner identity per installation. There is no multi-user key
separation; the signature does not distinguish between analysts who may have shared
an installation.

**The cause of a mismatch.** A failed check means the stored record no longer
matches what was committed. It does not distinguish between deliberate tampering,
storage corruption, or an application defect. The check is a consistency test, not
a forensic determination of intent.

**Third-party key attestation.** The examiner's key pair is generated on first
launch. There is no certificate authority or external attestation binding the key to
the examiner's identity. The binding is procedural: the examiner exports the public
key file and gives it, and its fingerprint, to the recipient through a channel
separate from the export. A recipient who received the key only inside or alongside
the export has no basis for trusting it.

**That the chain is complete.** A chain that ends early verifies (see "What a
VERIFIED result does not show" above).

---

## Deferred

A signed statement of where the chain ends (so that notes removed from the end are
detected), signing of the evidence item a note is filed under, and note amendments
are planned together with the next signing payload version.

Multi-user key separation (signing the author ID as part of the payload) is also
deferred. In the current model, a single keypair covers all blocks committed by
the installation.
