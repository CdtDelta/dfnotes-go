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
