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
