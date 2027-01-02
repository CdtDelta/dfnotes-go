# dfnotes-go

**Version 0.15.3**

A cross-platform desktop application for recording and managing case notes during digital forensic investigations. Built with Go (Wails v2) and React, dfnotes-go provides a structured, tamper-evident note-taking system with a verifiable chain of custody for all entries.

> **Before you start: case export needs 7-Zip.** dfnotes-go does not include it. Install the 7-Zip command-line program before your first case so that File > Export Case works: [7-Zip](https://www.7-zip.org/) on Windows (default folder), `sudo apt install p7zip-full` on Linux, `brew install sevenzip` on macOS. Everything else, including the PDF report, works without it. Details are under [Requirements](#requirements).

---

## What It Does

dfnotes-go is built around a core principle: every note you write during an investigation should be defensible in legal proceedings. Every note block is hashed (SHA-256), digitally signed (Ed25519), encrypted (AES-256-GCM), and chained to the previous block. If anyone tampers with a block after it is committed, the chain breaks and the app shows it. That protection covers committed notes; see [What is and is not protected](#what-is-and-is-not-protected) for the records it does not cover.

Beyond integrity, it handles the practical side of forensic case work:

- Note text and note images encrypted per case, with a separate case password (on by default, optional at creation)
- Evidence item tracking with configurable numbering and chain of custody logging
- Automated IOC detection (12 types) with case-wide confirm/false positive/promote workflow: mark a value once and the status applies in every note that contains it
- Manual IOC and Case Fact creation from selected text in committed block views
- Case Facts tab for informational artifacts that are not IOCs
- Case timeline for key events
- Task list with templates and note linking for investigation workflow tracking
- Documentation reminder timer to prevent examiner tunnel vision
- Encrypted case export and automated backup
- Lock the app without quitting, by hand or after a set idle time
- Built-in user guide (Help > User Guide)

---

## Features

### Case Management
- Case creation with classification level (Unclassified through Top Secret), ticket number, examiner info
- Classification level editable from the Case Overview tab at any time; changes are audit logged
- Attorney-Client Privilege flag: set at case creation or toggled from Case Overview at any time; changes are audit logged; privileged cases show an amber badge in Case Overview and a Privileged badge on the dashboard case card
- Per-case encryption key derived from the case password via Argon2id, or randomly generated for cases created without one
- Optional case password, chosen per case at creation: the default is a separate case password; unchecking "Require a case password" creates a case that opens with the examiner login alone. The choice is confirmed twice with a plain-English warning and cannot be changed after creation. Passwordless cases show a "No case password" badge on the dashboard and a "Case password: Not required" line in Case Overview
- Case lock/unlock -- walk away from your workstation without exposing case data
- Multiple cases per installation, each with its own key for note text and images

### Note Taking
- Markdown editor with live preview; formatted text and tables pasted from a browser or document convert to Markdown
- Notes render as Markdown only: HTML tags display as literal text, links are not clickable (evidence links excepted), and only attached images display. A single line break joins lines; use a blank line or a bulleted list to keep them separate
- Block commit workflow: write, preview, commit -- committed blocks are read-only and tamper-evident
- To correct a committed note, use **Amend** on it: you give a reason and the corrected text, and a new signed note is committed that names the note it amends. The original stays unchanged and visible, and shows that it was amended, when, and by which note. An amendment cannot be undone or edited; amend the original again to correct it further. The reason and text typed in the Amend dialog are kept as an encrypted draft until you commit or discard them, like the text of a note editor
- Unsaved note text is kept as an encrypted draft, saved a few seconds after you stop typing, at least every 10 seconds while you keep typing, and when you lock, leave the case or quit, so locking the app or a crash does not lose it. A draft is not a note: it is not signed, chained, exported or included in reports, and it is removed when you commit or discard it
- Global hash chain per case: every committed block chains to the last saved block, regardless of which tab it came from or what the system clock says. Each note carries its number in the case
- Images in a note are part of what is signed. A note cannot be committed while an image it names is missing, and an image that no longer matches is not drawn: the note shows a notice in its place

### Evidence Management
- Evidence item registration with type, acquisition hash, status
- Configurable evidence numbering per case: set a prefix (e.g. DF-2025-) and digit count at case creation; default is E001, E002...; prefix accepts alphanumeric characters, hyphens, and underscores; live preview shown during case creation
- Status lifecycle: Collected, Analyzing, Processed, Archived, Withdrawn
- Automatic chain of custody entries on status change, plus manual entries
- Soft delete via Withdrawn status -- no hard deletes
- Current location field: free-text field recording where evidence physically is right now; every change is auto-logged to the chain of custody with the old and new values
- Archive location field: free-text field recording final disposition after a case closes; prompted via modal when an item is set to Archived (with a "Set Later" option); an amber badge appears in the detail view and list when an item is Archived but archive location has not been set; editable at any time from the detail view; changes do not generate custody log entries
- Dynamic evidence tabs (E001, E002, etc.) each with their own note editor
- Evidence linking in markdown using `[[E001]]` syntax (or any custom format like `[[DF-2025-001]]`) with autocomplete

### IOC Detection
- Automatic detection on block commit for 12 IOC types: IPv4, IPv6, domain, URL, email, MD5, SHA1, SHA256, Windows file path, Unix file path, registry key, CVE
- IOCs are tracked case-wide as indicators. Confirming, dismissing, or promoting a value applies to every note that contains it, and new notes inherit the status when committed
- Matching folds case where the type is case-insensitive (domains, emails, hashes, CVEs, registry keys, Windows paths, URL scheme and host); IPv6 addresses are compared in canonical form; the manual "file" type and Unix paths match exactly
- Common forensic file extensions (for example .dat, .evtx, .pf, .lnk, .pcap) are not detected as domains
- Manual "file" type for standalone filenames (e.g. NTUSER.DAT) -- not auto-detected, assignable when marking a value manually or via type correction
- Manual "User-Agent" type for browser and tool User-Agent strings -- not auto-detected because the text is free-form; matched exactly as written and not defanged
- Manual IOC creation from selected text: highlight any text in a committed block, right-click, choose "Mark as IOC" -- type is pre-selected via pattern matching, value is pre-filled and editable
- Manual IOCs propagate automatically to notes committed after the mark, recorded with detection method "propagated"; notes committed before the mark are not rescanned
- Marking a value that is already tracked in that note shows a message instead of an error
- Yellow highlight for detected IOCs, red for confirmed; false positive and promoted IOCs render as plain unstyled text in block view
- Right-click context menu to confirm, dismiss, promote to Case Facts, or restore status
- IOC Summary tab shows one row per indicator with type, defanged value, status, note count, evidence items, detection method, and first seen time; expand a row to see every occurrence and jump to it; clicking the value jumps to its first appearance in chain order
- IOC Summary filtering by type and evidence item
- IOC type editable from the IOC Summary tab via an inline dropdown -- useful when auto-detection misclassifies a value; changing the type to one that already exists for the same value offers to merge the two indicators
- Status or type changes in the IOC Summary tab immediately update highlights in all committed block views
- Promoted IOCs appear in a separate section at the bottom of IOC Summary with a Restore action
- Promote, restore, and merge each run as a single atomic transaction; IOC status changes are audit logged
- All IOC values stored raw, defanged only on display

### Case Facts
- Dedicated tab (after Case Overview, before Master Notes) for informational investigation artifacts
- Stores items like subject usernames, machine hostnames, IP addresses, OS versions, timezones, and similar reference data that are informational rather than indicators of compromise
- 17 predefined types (username, hostname, IP address, MAC address, OS version, timezone, email address, account SID, full name, phone number, device serial, URL, file path, domain, registry key, User-Agent, custom)
- Each fact has a type, description, value, optional evidence item association, optional source block link, and optional notes
- Quick entry from committed block view: highlight text, right-click, choose "Add as Case Fact" to open the add form pre-populated with the selection
- IOCs can be promoted directly to Case Facts from the IOC Summary tab or from the right-click context menu in block view -- promotion sets the IOC to a "promoted" status (plain text in block view) and creates the fact with provenance back to the source IOC
- Promoting an IOC is reversible: Restore in the promoted section of IOC Summary deletes the linked case facts and returns the IOC to detected status
- Filterable by type and evidence item, combinable
- Audit logged on create, update, and delete; not immutable
- Included in both the 7z export archive (case_facts.json) and the PDF export

### Timeline
- Manual timeline entries with ISO 8601 timestamp (required) and optional IANA display timezone
- Timestamps are stored in UTC with fractional seconds kept (up to nanoseconds); UTC offsets can be enabled in Settings, and the original is kept as "Entered as"
- Searchable timezone dropdown with city name and UTC offset lookup
- Sorted chronologically by actual time, ascending or descending
- Source navigation links to the originating evidence tab

### Task List
- Per-case task tracking with five statuses: Open, In Progress, Blocked, Complete, Not Applicable
- Completion timestamp recorded when a task is marked Complete
- Tasks assigned to a specific evidence item or to the case overall
- Task templates: named task sets configured in Settings, applied at any point during an investigation with evidence item assignment
- Template placeholders: task titles and descriptions can include placeholders like `{{HOST}}` or `{{USER}}`. When you apply the template, you get a box for each placeholder, and the value replaces it in every task. For example, `[{{HOST}}] Acquire evidence` applied with `WS-042` becomes `[WS-042] Acquire evidence`. Names are case-sensitive (`{{host}}` and `{{HOST}}` are two different boxes). Single braces and square brackets are plain text
- Template saves reject duplicate names (ignoring case), blank task titles, and empty placeholders such as `{{}}`
- Many-to-many note block linking: link committed note blocks to tasks as documentation of the work done
- Filtering by status and evidence item, combinable
- Tasks included in case export

### Documentation Reminder
- Countdown timer that alerts the examiner when too much time has passed without documenting something
- Runs only while a case is unlocked; stopped on lock
- Full reset on committed note block or timeline entry add/edit; partial reset (half interval) on evidence status change or manual custody log entry
- Reminder modal comes to the foreground when the timer fires; four options: Document Now, Snooze 15 min, Snooze 30 min, Pause reminders
- Pause state shown via a persistent banner with a Resume button; clears on case lock
- Configurable from Settings: enable/disable toggle and interval in minutes (default 30)
- Settings visit does not interrupt the timer or lock the case

### Tagging
- 28 predefined standard tags across analysis, status, priority, and evidence type categories
- Custom tag creation per case
- Tags on both note blocks and evidence items
- Tag filtering on notes and evidence list

### Theming
- 11 themes selectable from View > Theme: Light (default), Forensic Dark, Classic Dark, High Contrast, Solarized Dark, Monokai, Dracula, Nord, Gruvbox, Matrix, Forensic Blue
- Applied immediately, persisted across restarts

### Backup
- Automated backups: a complete snapshot of the SQLite database, taken through SQLite while the app is running and integrity-checked before it is kept. A backup is protected exactly as the database is: note text and images are encrypted, the other records are not (see [What is and is not protected](#what-is-and-is-not-protected)). Keep backups on an encrypted disk
- Configurable destination, interval (default 6 hours), and retention count
- Backup filenames include ISO 8601 UTC timestamps: `dfnotes-go_backup_YYYYMMDDTHHMMSSZ.db`
- Persistent failure notification banner with snooze and dismiss options
- Manual "Back up now" trigger in Settings
- Last backup timestamp and status survive application restarts

### Export
- Full case export to an AES-256 encrypted 7z archive
- User sets a separate archive password at export time (independent of the case password)
- User selects the save location via a native file dialog
- Archive contents:
  - `README.txt` -- description of the archive
  - `HOW_TO_VERIFY.txt` -- plain-text guide for the person who receives the export: what they need, where to get the checker, the key fingerprint, the steps, and what a pass does not show
  - `case_metadata.json` -- case metadata in plaintext
  - `master_notes/` -- one markdown file per committed block with hash/signature header
  - `evidence/[ITEM]/` -- metadata.json (includes current_location and archive_location) and block markdown files per evidence item
  - `ioc_summary.json` -- case-wide indicators with nested occurrences, chain sequence numbers and evidence item numbers (format_version 2)
  - `case_facts.json` -- all case facts with type, description, value, and source references (format_version 2; `source_ioc_id` refers to an indicator)
  - `timeline.json` -- all timeline entries (timestamps in UTC; `timestamp_as_entered` holds the original when entered with a UTC offset)
  - `tasks.json` -- all tasks with status, evidence item, and linked block references
  - `attachments/` -- the images the notes reference, one file per attachment named by its id, plus `index.json` (original file name, type, size, SHA-256, and the blocks that reference each image). Note files are not rewritten: a note's `attachment:<id>` reference matches the file named `<id>`
  - `audit_log.json` -- the case's audit log entries, oldest first (not signed)
  - `chain_verification.json` -- full hash chain with every signed field of each note, its signature and the app's own results (format_version 3); contains all fields needed for independent re-verification
  - `chain_receipt.json` -- the signed chain receipt: how many notes the case holds and which note is last. Present when the case has at least one note committed by v0.15.0 or later
- JSON files carry a per-file `format_version`; a file without one is version 1
- The database is not part of the archive. It holds every case in the installation, so the archive carries this case's records as plain files instead. To reopen a case in dfnotes-go, use the original database or a backup
- The archive password is passed to 7z on standard input on Linux and macOS, not on the command line
- Once extracted, archive contents are not encrypted -- handle according to your organization's data handling policy
- Export logged in the audit trail

### PDF Export
- Full case PDF export via File > Export PDF
- Classification level header and footer on every page, color-coded by level
- Sections: cover page, table of contents, case facts, master notes, evidence items, IOC summary, timeline, task list, chain verification, image appendix
- Note blocks rendered with full verification hash (SHA-256), commitment timestamp, and block ID; per-block headers show the real verification verdict from the chain run
- Chain verification section: explanatory statement, chain-intact summary line, per-block table (hash, signature, link, verdict), and a findings list for any failures
- IOC summary is one row per indicator with Evidence and Blocks (chain sequence) columns, in three tables: Confirmed and Detected, Promoted to Case Facts, and Dismissed
- IOC values displayed defanged throughout; case fact values displayed raw
- SHA-256 sidecar file written alongside the PDF for integrity verification
- Export logged in the audit trail

### Database Location
- Database location is configurable at first launch and changeable at any time in Settings
- The setup screen can open a database that already exists (Open Existing Database) instead of creating a new one; you log in with that database's password
- While the database is opened at startup the window shows a wait screen, and "Upgrading your database..." when a new version has to upgrade it first
- Move: closes connection, copies file, verifies integrity via SHA-256, deletes original, reopens at new path
- Point: validates schema of an existing database file, switches to it without touching the original
- Do not open the live database with other tools while dfnotes-go is running; work on a backup or an export instead
- Config file stored at `~/.config/dfnotes-go/config.json` (Linux), separate from the database

### Security
- User identity with Ed25519 keypair generated on first launch
- Optional TOTP MFA with QR code enrollment and one-time recovery codes. It protects logging in through the app; it does not add protection to a copied database file, where the note encryption depends on the password alone
- Master key derived from application password via Argon2id
- Per-case encryption keys wrapped by the master key. The case password is a second access gate on top of the examiner login, not a separate cryptographic boundary: anyone who has the login password can unwrap every case key
- Every successful case unlock is written to the audit log as an UNLOCK entry, recording whether a case password was used
- All note block content encrypted with AES-256-GCM
- Lock App (File menu, Ctrl+Shift+L): wipes the login key, the signing key and every case key the app holds and returns to the login page without quitting. The same happens after a set time with no keyboard or mouse input in the app (Settings > Security, 15 minutes by default, 0 for never). Each lock is written to the audit log. An export or an open file dialog holds the idle lock off until it finishes
- Note content is untrusted: a Content-Security-Policy blocks inline script and all off-origin loads, and links in notes cannot navigate the app window away (evidence links excepted)
- Links in notes are drawn as text followed by their address, never as links, and the window refuses dropped links and files. The policy also refuses inline styles

### What is and is not protected

**Encrypted in the database:** the text of every committed note, every image attached to a note and every note draft (AES-256-GCM with the case's key), your signing key, and your two-factor secret.

**Not encrypted in the database:** case names and numbers, evidence item details and their chain of custody log, timeline entries, case facts, tasks, indicators (including values picked out of notes, such as IP addresses and domains), tags and the audit log.

A backup is a copy of the database, so the same split applies to it. Anyone who can read the database file or a backup can read the second list without any password. Keep the database and its backups on an encrypted disk (BitLocker, FileVault, LUKS).

**Tamper-evident:** committed note blocks only: their text, time, number, author, evidence item, images and amendment links (notes committed before v0.15.0: text, time, id and order only). **Chain of custody entries are not signed.** Chain of custody entries, evidence item details (including the acquisition hash), timeline entries, case facts, tasks, indicators and the audit log are ordinary database records. They are not hashed, signed or chained, and a change made directly in the database file would not be detected. Record anything that must be defensible in a committed note.

**Two-factor** protects logging in through the app. It does not add protection to a copied database file: the note encryption depends on your password alone. Recovery codes let you log in without your authenticator; store them as carefully as the password.

**Lock** protects an unattended screen. It wipes the keys the app holds and the backend then refuses work until you log in. It does not clear the computer's memory: note text that was on screen or typed, and passwords you typed, can remain in the app's memory until the app is quit, and anything the operating system wrote to a swap or hibernation file is outside the app's reach. Lock is not a defense against someone who can read the app's memory; quit the app for that, and use an encrypted disk.

**Drafts** are stored encrypted, and a replaced or deleted draft is overwritten in the database file. Earlier versions of a draft can still remain, encrypted, in disk space the filesystem has freed.

### Chain Verification
- Button-triggered integrity check from the Chain Verification tab (far right of the tab bar)
- Decrypts each note, recomputes its SHA-256 content hash, and verifies the Ed25519 signature over the signed payload
- Notes committed by v0.15.0 and later are signed under **payload version 2**: the signature covers the case, the note's number, commit time, author, evidence item, any amended note and the reason, the text, the images, and the whole previous record. Notes committed earlier stay under payload version 1 (text hash, previous text hash, commit time, block id) and are never re-signed. The table shows each note's version
- Confirms each note's chain link and number, that no version 1 note follows a version 2 note, that images match, and that amendments point at an earlier original note under the same evidence item
- Verdict banner plus a per-note table in chain order; failed rows highlighted; click any row to navigate directly to that note
- Per-note verdicts: VERIFIED; TAMPERED with reason; CHAIN BREAK with detail
- Each run is logged as a VERIFY audit entry
- The same engine drives the live note badges, the Chain Verification tab, the 7z export chain_verification.json, the PDF chain verification section and dfnotes-verify

### Chain Receipt
- Every time a note is committed the app also signs a **chain receipt**: the case held N notes at this time and this was the last one. It is what lets a check notice that the newest notes were removed, which the notes alone cannot show
- The receipt is kept in the database, checked on every verification, and written into every case export automatically. Nothing to do for that
- **Save Chain Receipt** (Chain Verification tab) saves a copy as a small JSON file. Keep it outside the database: with the case file, in your evidence system, or send it to the other party. It holds nothing secret
- **Check Against Receipt** compares the case with a receipt file saved earlier and says whether every note that existed then is still there
- **Commit Note checks the receipt first.** If the stored receipt does not match the notes in the case, the note or amendment is refused and nothing is written; committing would sign a new receipt over the case as it is and the mismatch would stop showing. Restore a backup in which the case verifies, or choose **Record the mismatch and continue**: with a required explanation, the app commits a signed Master Notes entry stating the finding, and the case takes notes again. The entry stays in the chain for good, and the Chain Verification tab, the PDF report and the checker name it next to the result. When a note is missing from inside the case the chain itself is broken: neither a note nor a mismatch record is accepted, and restoring a backup is the only way to continue
- Limits: the receipt is signed with the same key as the notes, so it protects against someone without your login. Only a copy saved outside the database protects against notes being removed and a new receipt written. Notes added and removed between two saved receipts are not caught
- A case whose notes were all committed before v0.15.0 gets its first receipt with the next note
- In an upgraded case, if every note committed since the upgrade were removed together with the receipt, what is left is the older notes with no receipt, which is also how a case looks before its first new note. Only a receipt saved outside the database shows that. Save one after the first note you commit in an upgraded case

### Public Key Export and Independent Checking
- Settings > Security shows the fingerprint (SHA-256) of your signing key and has an **Export Public Key** button. It saves `dfnotes-public-key-<first 8 of the fingerprint>.json`, which holds the public key only
- Give the key file to whoever needs to check your exports, separately from the export itself, and tell them the fingerprint by phone or in person
- The recipient checks an extracted export with `dfnotes-verify`, a separate single-file program on the release page for Linux, Windows and macOS. Double-click it and pick the folder and the key file, or run `dfnotes-verify -key KEYFILE EXPORT_FOLDER`. Add `-receipt FILE` to also check a chain receipt you gave them earlier
- The recipient needs dfnotes-verify v0.15.0 or later for exports written by v0.15.0; an older checker refuses the newer format
- Results: **VERIFIED** (every note signed with the key in the key file, text and images unchanged, chain unbroken, receipt matches), **FAILED** (with the notes and reasons), or **NOT VERIFIED** (no key file given)
- The checker uses the same verification code as the Chain Verification tab, only reads, and never trusts the key written inside the export
- The fingerprint is also printed in the PDF report's Chain Verification section and written into each export
- A pass does not show everything: notes removed before a receipt was written, the evidence item and images of notes signed before v0.15.0, chain of custody entries, and the other files in the export are not covered. The report lists the limits that apply every time
- See [VERIFICATION.md](VERIFICATION.md) for the formats and a short Python script that repeats the check

### Upgrading from an earlier version
- Back up the database, install the new version and open the database as usual. There is no need to start fresh: a database from any earlier version upgrades in place, and all schema changes a database has missed are applied in order. The app also makes its own copy of the database before it changes the schema
- Existing notes are not changed or re-signed and keep verifying under the rules they were signed with. Each gets a note number from the order it was saved in. Notes you commit from now on are signed under payload version 2
- The upgrade is one way. After v0.15.0 has opened a database, earlier versions can still open and read it but cannot add notes to it (the database refuses and says to use v0.15.0 or later). To go back, restore the backup
- Earlier versions reading an upgraded database show every note committed by v0.15.0 or later as Unverified, and their Chain Verification reports those notes as TAMPERED (signature invalid), because they do not know the new signing format. Nothing is damaged: open the database in v0.15.0 or later and the notes verify
- v0.15.0 and later refuse to open a database written by a newer version than themselves

### User Guide
- Built-in help accessible from Help > User Guide
- 15 sections covering all features
- Fully theme-aware

---

## Requirements

### Runtime
- Linux (amd64), Windows (amd64), or macOS (arm64)
- For export: the 7-Zip command-line program (`7z` or `7zz`) must be installed. The app looks in the usual install folders, then on PATH
  - Linux: `sudo apt install p7zip-full` (or `7zip` on newer releases)
  - Windows: [7-Zip](https://www.7-zip.org/), installed to the default folder `C:\Program Files\7-Zip`. For another folder, add it to PATH
  - macOS: `brew install sevenzip` or `brew install p7zip`

> **Note for Linux users:** The Ubuntu Archive Manager (file-roller) and similar GUI archive tools do not support AES-256 encrypted 7z archives. Use the 7z command line to open exports:
> ```
> 7z x -p[yourpassword] export_file.7z -o./output_dir/
> ```

### Build Dependencies (if building from source)
- Go 1.21+
- Node.js 18+
- Wails v2: `go install github.com/wailsapp/wails/v2/cmd/wails@latest`
- Linux: `webkit2gtk-4.1` development libraries

---

## Building from Source

```bash
# Clone the repository
git clone https://github.com/CdtDelta/dfnotes-go.git
cd dfnotes-go

# Build (Linux)
wails build -tags webkit2_41

# Build (Windows/macOS)
wails build

# Binary location
build/bin/dfnotes-go
```

---

## Known Limitations

- **False chain breaks from v0.14.0 and earlier:** if two notes were committed within the same second, or the system clock moved back between notes, those versions could link a note to the wrong previous note. An unaltered case then shows CHAIN BREAK. The link is part of the signed data, so v0.14.1 prevents new cases of this but does not change existing ones. See [VERIFICATION.md](VERIFICATION.md) for how to examine one.
- **Notes committed before v0.10.0 show as TAMPERED (signature invalid):** those versions signed the content hash only. v0.10.0 changed what a signature covers and did not re-sign existing notes, so their signatures do not verify under any later version. The content hash and chain link of each such note are still checked. This is the same in every version since v0.10.0 and does not by itself mean a note was altered
- **Image clipboard paste** does not work on Linux due to WebKit2GTK Bug 218519. Use the "Attach Image" button in the editor toolbar to attach images via the native file dialog.
- **IOC detection in code spans:** IOC patterns match content inside inline code spans (backtick-wrapped text). A hash or CVE inside a code span will be detected and highlighted.
- **Unix file paths** are detected by the backend and appear in the IOC Summary tab but are not highlighted in the committed block view (too many false positives in rendered markdown).
- **Manual IOC selection across formatting boundaries:** If a text selection spans a markdown formatting boundary (e.g. a bold tag splitting a filename), the stored value is correct but the highlight pipeline may not match it in the rendered HTML. The IOC will still appear correctly in IOC Summary.
- **Export requires 7z:** The export feature runs the system's 7-Zip command-line program. If it is not installed, the export fails with a message saying what to install. See Requirements above.
- **Archive manager compatibility:** AES-256 encrypted 7z archives must be opened with the 7z CLI or 7-Zip. Most GUI archive managers including Ubuntu's file-roller do not support them.
- **Document Now focus:** The documentation reminder modal's Document Now button focuses the first textarea in the DOM (80ms delay) rather than targeting the editor via a named ref. Works correctly in practice since the notes editor is the only textarea present when the modal fires.
- **PDF bold text:** The PDF export renders bold text in regular weight. DejaVu Sans Bold is not yet embedded; bold style falls back to regular weight throughout the PDF.
- **Evidence item cross-referencing in export JSON:** `ioc_summary.json`, `metadata.json`, and `tasks.json` carry the human-readable `item_number`. `case_facts.json` and the markdown block file header comments still reference evidence items by raw `evidence_item_id` (UUID).
- **Manual IOCs are not retroactive:** a manually marked value propagates to notes committed after the mark. Notes committed before the mark are not rescanned; mark the value in those notes individually if needed.
- **Overlapping indicators:** if two indicators cover identical text in a note (for example a value detected as a domain before v0.12.0 and later marked as a file), the highlight shows one of them by priority. Clean up the other from the IOC Summary tab by marking it false positive or retyping it, which merges it into the matching indicator.

---

## Changelog

### v0.15.3 (2027-01-02)

**Fix: setup screen shown during a database upgrade**
- Starting a new version on a database that needed an upgrade could show the new-user setup screen instead of the login page. The window asked whether this was a first launch while the database was still being copied to its pre-migration snapshot and upgraded, and was told there was no database yet. It happened whenever the upgrade took longer than the window took to load, which a database of a few hundred megabytes is enough for. Starting the app again gave the login page, because the upgrade had finished by then
- The window now waits for the database. It shows **Opening your database...**, or **Upgrading your database...** with a short explanation while the snapshot and upgrade run, and only then the login page. Nothing is asked of the backend before it is ready, and the backend itself makes the early calls wait
- No data was at risk from the wrong screen by itself: quitting left the database either fully upgraded or untouched. Two things reachable from it are now closed. Creating a new database from that screen pointed the settings at the new, empty file, so every later start showed setup until the real database was selected again; creating a database is now refused once a database with an identity is open. Opening the existing file from that screen started a second upgrade beside the first, which failed with a database error and left an extra snapshot; it now waits as well
- A problem while checking the database at startup shows the reason with a Try Again button. It used to fall through to the setup screen

**Open Existing Database on the setup screen**
- The setup screen's first step has an **Open Existing Database...** button with a normal open-file dialog. It opens a database you already use and goes to its login page. Before, the only way was to type or browse to the file as if creating it, which made the system's save dialog ask whether to overwrite it (nothing was overwritten)
- A database from an older version opened this way is upgraded, with its snapshot, like any other

**Pre-migration snapshots**
- The snapshot is written under a name ending in `.tmp` and renamed once it has passed its integrity check, the way backups already are. Closing the app while the copy was being written used to leave a file with the snapshot's final name that opened as an empty database. An unfinished `.tmp` file is removed by the next upgrade
- No database change in this release: the schema stays at 20, and notes, signatures and chain receipts are not touched

### v0.15.2 (2027-01-01)

**Light is the default theme**
- A new installation starts on the Light theme. A theme already saved on a computer is kept, and that includes Forensic Dark on an installation that never opened the theme picker: the old default was written to the settings file, so it cannot be told apart from a choice. View > Theme changes it at any time
- The window is light while the app starts, before the saved theme is applied

**User-Agent type for IOCs and Case Facts**
- **User-Agent** can be chosen when marking selected text as an IOC, when correcting an indicator's type in the IOC Summary tab, and as a Case Fact type. Promoting a User-Agent IOC pre-selects the User-Agent fact type
- User-Agent strings are not detected automatically, because the text is free-form. Once one is marked, notes committed later that contain the same string are linked to it like any other indicator. The string is matched exactly as written (letter case included) and is shown without defanging
- Mark as IOC pre-selects User-Agent when the selection starts like one (for example `Mozilla/5.0 (...)` or a `User-Agent:` header), instead of picking up a URL or domain inside it
- In the Light theme, status colors are readable: the chain verification and chain receipt banners, Verified and pass text, evidence type and status badges, IOC type and status labels, warnings and error text now use dark text on pale tints. Muted text in Light is darker. Other themes look as before. The Back buttons in the setup wizard and the new case form follow the theme
- The database is upgraded to schema 20 on first open, to let the indicator table accept the new type. A snapshot is written next to the database first, as for every upgrade. Indicators, occurrences and case facts are copied unchanged; notes, signatures and chain receipts are not touched. v0.15.1 refuses to open an upgraded database. Releases before v0.15.0 do not have that check and still open it (they cannot add notes, as described for the v0.15.0 upgrade); do not go back to one without restoring the snapshot or a backup

### v0.15.1 (2027-01-01)

v0.15.0 was not published as a release. Everything prepared for it is part of v0.15.1, which is why the text and messages say "v0.15.0 or later".

**Integrity model: signing payload version 2**
- New notes are signed over twelve fields instead of four: case, note id, note number, commit time, author, evidence item, amended note, reason hash, text hash, image list hash and the hash of the whole previous record (payload and signature). Moving a note to another evidence item or case, renumbering it, or swapping an image now breaks its signature
- Existing notes are not re-signed. They stay payload version 1 and verify as before. A version 1 note that appears after a version 2 note is reported as TAMPERED
- Images are signed: each note stores a list of its images with their SHA-256 and signs the list. A note cannot be committed while an image it names is missing. An image that no longer matches is replaced by a notice in the note and fails verification

**Amendments**
- **Amend** on a committed note opens a dialog with the note's text and a required reason. Committing creates a new signed note that names the original; the original is unchanged and shows "Amended by note N". Amendments are shown in the notes list, the PDF report and the export
- An amendment always points at the original note, so several amendments of one note are a flat list. The newest is marked as the current version
- An unfinished amendment is kept as an encrypted draft through a lock or a closed dialog, and the original note says one is waiting

**Chain receipt**
- A signed statement of how many notes a case holds and which is last, written with every commit, checked on every verification, included in every export as `chain_receipt.json`, and saved to a file on request (Chain Verification tab, Save Chain Receipt). Check Against Receipt compares the case with a receipt saved earlier
- Removing the newest notes from a case or an export is now detected, within the limits described under Chain Receipt above
- Commit Note and Amend refuse to add to a case whose stored receipt does not match it. The way on is a backup, or a signed record of the mismatch with an explanation, which the Chain Verification tab, the PDF report and the checker then name next to the result

**Checker and export**
- `dfnotes-verify` reads both payload versions, checks images and amendments, checks the export's receipt, and takes `-receipt FILE` for a receipt handed over separately. The report says how many notes are under each version and lists only the limits that apply
- `chain_verification.json` is format_version 3 with the new signed fields. Exports from earlier versions are still accepted. dfnotes-verify v0.14.8 refuses v0.15.0 exports; use the checker from the same release
- The "Files ignored" list in a report now says how many names were left out when there are more than 200
- HOW_TO_VERIFY.txt, the Python example and VERIFICATION.md are rewritten for the above

**Upgrading**
- Databases from any earlier version upgrade in place (migration 019). The upgrade is one way: earlier versions can read an upgraded database but cannot add notes to it. See Upgrading from an earlier version

**Also**
- Chain of custody entries are still not signed; README, Help and the checker's report now say so plainly. Signing them is planned as its own change
- Release builds no longer carry a "modified" build marker
- The app refuses to open a database written by a newer version

**Case export finds 7-Zip**
- Case export failed on Windows with "7z binary not found" even with 7-Zip installed, because the 7-Zip installer does not add its folder to PATH and the app only looked there. The app now looks in the usual install folders first (Windows: `C:\Program Files\7-Zip`; macOS: Homebrew and MacPorts, which an app opened from Finder does not have on its PATH; Linux: `/usr/bin`, `/usr/local/bin`), then on PATH. It also accepts `7zz`, the name 7-Zip's own Linux and macOS builds use
- When 7-Zip is missing, the message says what to install on the system the app is running on
- On Windows no console window opens while the archive is written

**Program details**
- The Windows program file now carries real version details (product, version, company, copyright) instead of placeholders, and the macOS app bundle the real version

**Documentation**
- Help and VERIFICATION.md said a mismatch record is refused whenever the last note is damaged. It is refused when the last note cannot be read at all; a last note that was altered but is still readable shows as TAMPERED, and a record can be added after it

### v0.14.8 (2027-01-01)

**Public key export**
- Settings > Security shows your signing key's fingerprint and an Export Public Key button, which saves a small JSON file holding the public key only. Each export is recorded in the audit log
- The fingerprint is printed in the PDF report's Chain Verification section and written into each case export

**Standalone checker: dfnotes-verify**
- A separate program on the release page, for the person who receives a case export. It checks an extracted export against the examiner's public key file and reports VERIFIED, FAILED or NOT VERIFIED, with a row per note and a report that can be saved
- Works by double-click with file pickers (Linux needs `zenity`) or from the command line
- It checks signatures against the key file only, fails an export that names a different key, fails a note whose file is missing, changed, duplicated or filed elsewhere, and treats anything it does not understand as a failure
- Files a file manager leaves in a browsed folder (`.DS_Store`, `Thumbs.db`, `desktop.ini`, macOS `._` files) are listed in the report as ignored and do not fail an export. Any other extra file in a notes or images folder does
- Tested on Linux. The Windows and macOS builds have not been run by anyone yet

**Case export**
- New `HOW_TO_VERIFY.txt` at the top of the archive: a guide for the recipient that says to get the key file and the checker separately from the archive, and why
- `chain_verification.json` gains `format_version` (2), `examiner_key_fingerprint_sha256`, and `payload_version` on each note. Older exports are still accepted by the checker

**Integrity model**
- Nothing new is signed and no verification rule changed. The signed payload, hashes and encryption are the same; no migration
- VERIFICATION.md now describes the key file, the checker, and what a passing result does not show (notes removed from the end of a case are not detected)

### v0.14.7 (2026-12-31)

**Indicators**
- A URL detected in a note no longer keeps punctuation from the text around it. `[text](http://example.test/x)` used to be recorded as `http://example.test/x)`, and a sentence-ending full stop or comma was kept too. Closing brackets, sentence punctuation and emphasis marks at the end are now dropped; brackets that belong to the address, as in `wiki/Foo_(bar)`, are kept
- A URL in a code span or code block no longer keeps the closing backtick, so it is highlighted in the note as well
- Two Markdown links written with no space between them are recorded as two URLs, not one joined value
- Curly quotes, an ellipsis character and full-width punctuation right after a URL are dropped, and `http://` with nothing after it is not recorded
- Indicators already stored are not changed. To correct one, set it to false positive and mark the right text by hand. The corrected value is a new indicator and starts as detected, even if the old one was confirmed

**Fixes**
- The hover note on a shared evidence name lists the item numbers in order
- High Contrast theme: the selected Edit and Preview buttons in the note editor are readable
- Help notes that the window does not accept drag and drop, so selected text is moved with cut and paste

### v0.14.6 (2026-12-31)

**Note display**
- A Markdown link in a note is shown as its text followed by its address in brackets, in the committed note and in the preview, the way the PDF export already prints it. Nothing from note text is drawn as a link any more. An address the app refuses to keep (javascript:, data:, file: and similar) shows as "(address not shown)"
- `[[name]]` evidence links: a name links only when exactly one item with that name existed when the note was committed. When two or more match, the text stays as typed with a dotted underline and a hover note listing the matching item numbers. Item number links such as `[[E001]]` are unchanged. Stored notes are not changed; this is display only
- In the preview, `[[...]]` inside code is left as typed

**Security**
- The Content-Security-Policy no longer allows inline styles
- The window refuses dropped links and files
- Trusted Types is sent as a report-only policy: nothing is blocked, and anything it would catch is written to the log as a `[CSP] report-only` line

**Development**
- Frontend unit tests (`npm test` in `frontend/`), run in CI

### v0.14.5 (2026-12-31)

**Lock**
- File > Lock App (Ctrl+Shift+L) locks the app without quitting: the keys are wiped and the login page is shown. Logging in again is the normal login, and a case with a case password asks for it again
- Lock after idle: Settings > Security, 15 minutes by default, 0 for never. Upgrading turns this on at 15 minutes
- Each lock is recorded in the audit log as a LOGOUT entry with its reason (manual or idle)
- Settings and the theme picker are closed by a lock and no longer reappear after the next login

**Drafts**
- Unsaved note text in Master Notes and in each evidence item's notes is saved as an encrypted draft about 3 seconds after you stop typing, at least every 10 seconds while you keep typing, and when you lock, leave the case or quit. It is restored when the case is next opened. If a draft cannot be saved, the app asks before locking, leaving or quitting. "Draft saved ... Not committed." shows under the editor, with Discard draft
- A draft never becomes a note by itself: only Commit Note does that. Drafts are not signed, chained, audited, scanned for indicators, or included in the PDF or the 7z export. They are in backups, encrypted
- Adds one database table (migration 018). Older versions open the database and ignore it

**Documentation corrected**
- README and Help now say exactly what is encrypted and what is not, what the tamper-evident chain covers and what it does not (the chain of custody log is not covered), and what two-factor protects
- The amendment workflow described in earlier versions of this README and the User Guide was never available in the app. The text is removed; the feature is planned
- Backups were described as encrypted. Note text and images in a backup are encrypted; the other records are not
- The signed payload, hashes, chain verification and the encryption of committed notes are unchanged

### v0.14.4 (2026-12-31)

**Backend Checks**

These are checks the interface already made. The backend now makes them too, so they hold whatever calls it.
- A locked case no longer serves its evidence, timeline, tasks, case facts or indicators, and nothing can be added to it, until it is unlocked
- Login and case passwords must be at least 8 characters, checked when they are set
- Setup refuses to create a second identity in a database that already has one
- Moving or switching the database, saving templates and changing settings need a login. The database location can only be changed with Change Location
- Notes committed at the same moment can no longer link to the same previous note
- PDF export refuses to run if more than one case is unlocked, instead of picking one
- Saving evidence, timeline entries, tasks, case facts and indicator changes while another program is using the database now gives a plain message instead of "database is locked"
- A failed audit log write is now reported in the application log instead of being ignored

**Fixes**
- Setup wizard: choosing Open Existing Database now goes to the login page. It used to ask for a new identity, which added a second identity to the database
- Database-missing page: Create New Database now goes to the setup wizard. It used to show the same page again until the app was restarted
- Settings: saving the other settings no longer switches a just-saved documentation reminder setting back
- The Settings and Theme menu items no longer open their windows by themselves after login when they were clicked on the login screen
- The signed payload, hashes, chain verification and encryption are unchanged; no migration

### v0.14.3 (2026-12-31)

**Note Loss Fix and Export Overwrite Fix**
- Fixed a way saved notes could be lost on Linux, present in v0.14.2 and earlier. After a file dialog had shown the folder holding the database, another program opening the database (a SQLite browser, for example) could remove files the app was still writing to. Notes committed after that point were lost if the app was then killed or crashed; closing the app normally kept them. Chain verification could not show the loss, because the lost notes were the newest in the chain
- The database no longer uses SQLite's write-ahead log. Every commit is now written and synced to the database file itself before it is confirmed. An existing database is switched the first time this version opens it; no migration, and nothing in it changes. The `-wal` and `-shm` files next to the database go away
- The database is kept idle while a file dialog is open
- If another program has the database open the first time this version starts, the switch cannot be made. dfnotes-go shows an error window saying so and exits without changing the database. Close the other program and start it again
- Behavior change: while another program is reading the database, saving waits up to 5 seconds and then fails instead of going ahead. Commit Note then reports that another program is using the database; the text stays in the editor and committing again works once the other program is done. Earlier versions saved in that situation
- A 7z export that fails no longer removes an archive already at the destination. The new archive is written under a temporary name and replaces the old one only when it is complete
- Opening the live database with other tools while dfnotes-go is running is still not recommended. Use a backup or an export instead
- The signed payload, hashes and chain verification are unchanged

### v0.14.2 (2026-12-31)

**Backup and Export Fixes**
- Backups now contain everything saved up to the moment they run. Previously a backup copied the database file while the app had it open, which could leave out recently saved work. Backups made by earlier versions while the app was running may be missing the most recent notes from that session; make a new backup after upgrading
- A backup is checked with SQLite's integrity check before it is kept
- Case export no longer includes the database file. The database holds every case in the installation, so an archive of one case carried the others with it. Archives made by earlier versions contain the full database and should be handled accordingly
- Case export now includes the images referenced by notes (`attachments/`) and the case's audit log (`audit_log.json`)
- The archive password is no longer passed to 7z on the command line on Linux and macOS, where other local users could read it while the export ran
- Exporting over an existing archive now replaces it. Previously 7z added the new files to the old archive
- 7z and PDF exports are recorded in the audit log
- A case number containing a slash no longer breaks the suggested export file name
- Decrypted files left in the system temp folder by an interrupted export are removed at the next start
- The signed payload, hashes, chain verification and database layout are unchanged; no migration

### v0.14.1 (2026-12-31)

**Chain Link Fix and Interface Fixes**
- Fixes false chain breaks: a new note now links to the last saved note in the case. Previously it linked to the note with the latest commit time, so two notes in the same second, or a system clock that moved back, could make an unaltered case report CHAIN BREAK
- Notes already saved with a wrong link still show CHAIN BREAK, because the link is part of the signed data. VERIFICATION.md explains how to examine one
- The signed payload, commit timestamp format, hashes, exports and database layout are unchanged; no migration
- Pressing Enter while the "Create this case without a case password?" dialog is open now goes back, as intended. Previously it created the case, with its password
- Tables pasted from a web page or spreadsheet now convert to Markdown tables instead of one value per line
- Note cards show their background and border again (missing since v0.13.7)

### v0.14.0 (2026-10-31)

**Timeline Timestamp Normalization**
- Timeline entries now sort by actual time, including fractional seconds and UTC offsets, in the Timeline tab and the PDF
- Timestamps are stored in canonical UTC; trailing fractional zeros are trimmed and up to 9 fractional digits are kept
- Timestamp input is stricter: the format must match `2026-10-30T15:00:05Z` exactly, with the validation result shown as you type and a `Stored as:` preview when the stored form differs
- New setting, off by default: Allow UTC offsets in timeline timestamps. When on, offsets are converted to UTC and the original is shown as `Entered as:` in the Timeline tab and the PDF, and exported as `timestamp_as_entered` in `timeline.json`
- Existing entries are converted on upgrade (migration 017), with a pre-migration snapshot. Entries that fail the stricter format are left unchanged and must have their timestamp corrected before they can be edited
- Timeline entries remain outside the signed chain; note blocks, hashes and signatures are not affected

### v0.13.8 (2026-10-31)

**Timeline Overflow Fix**
- Long Event Description, Investigator Notes and Source text (hashes, paths, registry keys, URLs) now wraps inside the Timeline table instead of pushing it wider than the window; no horizontal scrolling
- Frontend only; no migration

### v0.13.7 (2026-10-29)

**Sticky Case Tab Bar**
- The case header, error banner and tab bar now stay pinned at the top of the case view while tab content scrolls underneath
- Jumping to a note block or task (from Chain Verification, Case Facts, IOC Summary, Tasks, or a note's task link) lands the target just below the pinned bar, even when the tabs wrap onto several rows
- Frontend only; no migration

### v0.13.6 (2026-10-23)

**Timeline Evidence Numbering Fix**
- The Timeline source column and the add-entry evidence dropdown now show each item's configured item number (for example `DF-2025-001`) instead of a positional `E001`-style label
- Evidence tab labels now read the item number directly instead of deriving it from the item's position
- Existing cases display correctly with no migration

### v0.13.5 (2026-10-16)

**Security**
- Fixes a vulnerability present in all previous releases: raw HTML in a committed note was rendered live in the application window, where it could run script, load remote resources, or navigate the window away
- Raw HTML in notes is no longer rendered. Tags typed or pasted into a note display as literal text, so note content can no longer run script, load remote resources, or change the app's layout
- Production builds send a Content-Security-Policy that blocks inline script, eval, and all loads from other origins
- Links in notes are not clickable (evidence links are the exception), so a link can no longer navigate the app window away or reload it. Blocked clicks on web links are logged to the terminal
- Remote images in notes and in the editor Preview do not load; only attached images display
- The editor Preview neutralizes javascript:, data: and file: links and no longer turns bare URLs and domains into links, matching the committed view
- IOC highlighting no longer parses HTML, fixing a case where a highlight could be inserted into an attribute value
- Exported block .md files are untrusted input; VERIFICATION.md now says to open them only as plain text or in a viewer with HTML disabled
- All changes are display-only. No stored data, content hashes, signatures, or chain verification are affected

### v0.13.0 (2026-10-16)

**Task Template Placeholders**
- Task templates can include placeholders like `{{HOST}}` or `{{USER}}` in task titles and descriptions. Apply Template shows an empty box for each placeholder, and the value replaces it in every task, so one template can be applied once per host and the tasks stay distinguishable
- Placeholder names are case-sensitive. Single braces and square brackets are plain text. A value that looks like a placeholder is inserted as literal text
- The Apply Template preview updates as you type, and Apply stays disabled until every box is filled
- Applying a template is now all-or-nothing: if any task fails to save, none are added

**Template Validation**
- Saving templates now rejects duplicate template names (ignoring case and surrounding spaces), blank task titles, and empty placeholders such as `{{}}`. Previously duplicates and blank titles were accepted
- The template editor stays open when a save is rejected, so edits are not lost
- Existing templates.json files with these problems still load. Fix the reported template before saving changes

### v0.12.0 (2026-10-14)

**Case-Wide IOC Indicators**
- IOC status is now case-wide. Confirming, dismissing, or promoting a value applies to every note that contains it, and new notes inherit the status when committed. Previously each note tracked its own copy, so the same hash pasted into five notes had to be marked five times and appeared five times in IOC Summary
- IOC Summary shows one row per indicator with its note count, evidence items, detection method and first-seen time; expand a row to see every occurrence and jump to it. Clicking the value jumps to its first appearance in chain order
- Values are matched case-insensitively where the type is case-insensitive (domains, emails, hashes, CVEs, registry keys, Windows paths, URL scheme and host). IPv6 addresses are compared in canonical form. The manual file type and Unix paths match exactly
- Manual IOCs now propagate to notes committed after the mark. Earlier notes are not rescanned
- Marking a value that is already tracked in the same note shows a message instead of an error
- Changing an IOC's type to one that already exists offers to merge the two
- Restore lists every linked case fact before deleting them. Promote pre-selects the evidence item when all occurrences share one
- Promote, restore and merge each run as a single atomic transaction. IOC status changes are now audit logged

**Detection**
- Forensic file extensions such as .dat, .evtx, .hve, .lnk, .pf, .pcap, .vmdk, .db and common document and image types are no longer detected as domains (NTUSER.DAT, for example). .pf and .py are real TLDs excluded on purpose; a domain missed this way can be marked manually once and propagates

**Interface**
- IOC highlight colors retuned for readable contrast in all 11 themes
- Errors from IOC actions are now shown instead of silently ignored
- IOC dialogs are theme-aware

**Export**
- ioc_summary.json is now format_version 2: one entry per indicator with nested occurrences, chain sequence numbers and evidence item numbers
- case_facts.json is now format_version 2; source_ioc_id refers to an indicator
- PDF IOC section shows one row per indicator with Evidence and Blocks columns. Promoted indicators have their own table (previously they appeared under Confirmed and Detected)

**Upgrade notes**
- Migration 016 converts existing IOC data in every case on first launch. It is one-way: older builds cannot open the database afterward. Back up before upgrading (Settings, Back up now)
- An automatic pre-migration snapshot is written next to the database before any pending migration runs
- Where the same value had different statuses in different notes, the merged indicator keeps the strongest (promoted, then confirmed, then false positive, then detected) and the merge is recorded in the audit log
- Values detected as domains before this release (such as NTUSER.DAT) keep their existing indicators; clean them up from IOC Summary by marking them false positive or retyping them

### v0.11.0 (2026-10-08)

**Optional Case Password**
- New "Require a case password" checkbox on the case creation form, checked by default
- Unchecking it creates a case protected by the examiner login only. A confirmation dialog explaining the impact appears when the box is unchecked and again when the case is created; "Go back" is the default button both times
- The choice is permanent for that case. There is no way to add or remove a case password after creation
- Passwordless cases open directly from the dashboard with no prompt, and locking one (header button or File > Lock Case) returns to the dashboard
- Passwordless cases use a random 32-byte case key wrapped by the master key. Note encryption, hashing, signing, and chain verification are unchanged; a passwordless case verifies exactly like any other
- "No case password" badge on the dashboard card and a read-only "Case password" field in Case Overview
- Disclosed in exports: `case_password_required` in case_metadata.json and a "Case Password" line on the PDF cover page
- Migration 015 adds `case_password_required` to the cases table, defaulting to required, so every existing case stays password-protected

**Audit**
- Every successful case unlock now writes an UNLOCK audit entry with the method used (`password` or `no_password`). Previously unlocks were not audited

**Security Hardening**
- Case password comparison now uses a constant-time compare
- Case key material is zeroed after the unlock comparison on both success and failure paths

### v0.10.2 (2026-07-31)

**Evidence Export Numbering Fix**
- PDF export (Evidence Items section, Timeline source column, Task List
  evidence column) and 7z export (tasks.json evidence labels) now use
  each case's configured evidence item_number instead of a positional
  E### label derived from creation order. Cases using a custom evidence
  prefix (e.g. DF-2025-) previously showed the default E001 format in
  exports regardless of configuration
- 7z export evidence metadata.json now includes an item_number field,
  giving each evidence item's configured number a canonical place in
  the export archive (previously only identifiable by the raw
  evidence_item_id UUID)

### v0.10.1 (2026-07-15)

**Evidence Item Identification**
- Evidence item number (e.g. E001, DF-2025-001) now displayed as a badge
  next to the item name in the evidence list and in the evidence detail
  view
- Evidence item note tabs now show a static header combining the item
  number and name above the note editor, so the tab's content is
  self-identifying without needing to cross-reference the evidence list

### v0.10.0 (2026-06-29)

**Chain Verification Engine**
- New `internal/verify` package with real per-block verification: decrypt each block, recompute the SHA-256 content hash, verify the Ed25519 signature over the canonical payload, and confirm chain linkage to the preceding block
- Block signatures now cover a canonical payload of four fields joined by ASCII Unit Separator (0x1F): content hash, previous-block hash, commit timestamp (RFC3339 UTC, second precision), and block id. Signatures previously covered the content hash only; blocks committed before 0.10.0 will show signature-invalid
- New Chain Verification tab (far right of the tab bar): button-triggered, ephemeral result; verdict banner plus a full per-block table in chain order; failed rows highlighted; click a row to navigate to the source block; run logged as a VERIFY audit entry
- Per-block verdict vocabulary: VERIFIED; TAMPERED with reason (decryption failed, content hash mismatch, signature invalid); CHAIN BREAK with detail (chains to altered block N, does not chain to prior block, expected genesis block)
- 7z export chain_verification.json now carries real per-block results plus the raw materials for independent re-verification: content_hash, previous_block_hash, committed_at, block_id, and base64-encoded signature, alongside verdict and detail
- PDF chain verification section now renders real verdicts from the same engine; per-block headers in Master Notes and Evidence sections show the real verdict, so a chain-break block no longer prints VERIFIED in its own header
- All surfaces (live note badges, Chain Verification tab, 7z export, PDF) run the same `internal/verify` engine and cannot disagree

### v0.9.0 (2026-06-26)

**Evidence Location Fields**
- Two new fields on every evidence item: Current Location (where the evidence is now) and Archive Location (final disposition after case closes)
- Current Location: free-text, editable at any time from the detail view; every change auto-logs a chain of custody entry with old and new values (e.g. "Location updated: Evidence locker B-12 -> Examiner workstation 3")
- Archive Location: free-text, editable at any time; prompted via modal when an item transitions to Archived status; modal includes a "Set Later" option that closes without saving; changes do not generate custody log entries
- Amber warning badge shown in the evidence detail view header and as an indicator on the evidence list when an item is Archived but archive location has not been recorded; badge clears immediately when the field is populated
- Withdrawn status does not trigger the archive location modal
- Migration 014 adds current_location and archive_location columns to evidence_items

**Export Format Updates**
- Both location fields are now included in evidence metadata.json inside the 7z archive export (present even when empty, as empty strings)
- PDF evidence items section renders Current Location and Archive Location rows when non-empty; no blank rows for unset fields

**PDF UTF-8 Font**
- Replaced the Latin-1 default font with embedded DejaVu Sans via go:embed and AddUTF8FontFromBytes
- Covers Latin Extended, Cyrillic, and Greek character ranges; CJK is a separate future decision
- Bold text currently renders in regular weight (DejaVu Sans Bold not yet embedded); all bold SetFont calls fall back to regular style

### v0.8.5 (2026-06-12)

**Manual IOC and Case Fact from Selection**
- Highlight any text in a committed note block (Master Notes or any evidence tab), right-click, and choose "Mark as IOC" or "Add as Case Fact"
- "Mark as IOC" opens a modal with the selected text pre-filled as the value; type is pre-selected via pattern matching (URL before domain, SHA256 before SHA1 before MD5); type is required if no pattern matches
- Manually created IOCs are stored with detection_method = "manual" and status = "confirmed"; the highlight appears in the block view immediately via iocVersion increment -- no tab switch or restart required
- "Add as Case Fact" switches to the Case Facts tab and opens the add form pre-populated with the selected text
- Right-clicking an existing IOC highlight while a selection is active shows both the existing IOC options and the new selection options simultaneously
- Duplicate manual IOC submissions (same block, type, and value) return a clear error message

### v0.8.0 (2026-06-12)

**Case Facts**
- New Case Facts tab (positioned after Case Overview, before Master Notes) for storing informational investigation artifacts that are not IOCs -- subject usernames, machine hostnames, IP addresses, OS versions, timezones, and similar reference data
- Each fact has a type (16 predefined types plus custom), description, value, optional evidence item association, optional source block link, and optional notes
- Filterable by type and evidence item, combinable with AND logic
- Audit logged on create, update, and delete; not immutable
- Included in the 7z export archive as case_facts.json and in the PDF export as a Case Facts section (between Case Overview and Master Notes)

**IOC Promotion**
- IOCs can now be promoted to Case Facts from the IOC Summary tab row actions or from the right-click context menu in committed block view
- Promotion modal pre-fills type (mapped from IOC type) and value (raw, not defanged); description and any overrides are entered by the analyst
- Promoted IOCs render as plain text in committed block view (same as false positive)
- Promoted IOCs appear in a separate "Promoted to Case Facts" section at the bottom of IOC Summary, distinct from the false positives section
- Restore action in the promoted section deletes the associated case fact and returns the IOC to detected status (yellow highlight) immediately via iocVersion increment
- Migrations 012 (case_facts table) and 013 (ioc_entries rebuilt with promoted in CHECK constraint)

### v0.7.1 (2026-06-10)

**Bug Fixes**
- Task list evidence item labels now use stored item_number values directly instead of deriving a positional E### label from sort order. Affected the task row evidence column, task detail panel linked note sources, and all evidence assignment dropdowns (filter toolbar, add task form, detail panel, apply template modal)

### v0.7.0 (2026-06-09)

**IOC Improvements**
- False positive IOCs no longer render with a strikethrough in committed block view -- they display as plain text. FP status is still tracked and manageable from the IOC Summary tab with Show False Positives enabled
- Restoring an IOC from false positive to detected in the Summary tab now immediately updates the highlight in all committed block views without requiring a tab switch or restart
- IOC type is now editable from the IOC Summary tab via an inline dropdown, useful when auto-detection misclassifies a value (e.g. a filename detected as a domain name)
- New "file" IOC type for standalone filenames (e.g. NTUSER.DAT), defanged with [.] before the extension; only reachable via manual type correction, not auto-detected

**Case Management**
- Classification level is now editable from the Case Overview tab; changes are audit logged
- Attorney-Client Privilege flag added: set at case creation or toggled at any time from Case Overview; changes are audit logged; privileged cases display an amber badge in Case Overview and a Privileged badge on the dashboard case card

**Evidence Numbering**
- Evidence items can now be numbered with a custom prefix and digit count, configured per case at creation time with a live preview
- Default format remains E001, E002... -- no change to existing behavior
- Prefix accepts alphanumeric characters, hyphens, and underscores
- `[[item_number]]` linking and autocomplete now use stored item numbers directly, supporting arbitrary formats like `[[DF-2025-001]]`

### v0.6.0 (2026-05-23)

**Documentation Reminder**
- Countdown timer that fires a modal when the examiner has not documented for the configured interval
- Full reset on committed note block or timeline entry add/edit; partial reset (half interval, minimum 1 minute) on evidence status change or manual custody log entry; task status changes do not reset the timer
- Modal brings the application window to the foreground; four buttons: Document Now, Snooze 15 min, Snooze 30 min, Pause reminders; no dismiss button
- Snooze resumes at full interval after the snooze period; pause is session-scoped and clears on case lock
- Pause indicator banner with Resume button
- Configurable from Settings: enable/disable toggle and interval in minutes (default 30); inline advisory shown when interval is below 30 minutes

**Settings Modal**
- Settings is now a modal overlay rather than a full-page route, so the active case stays unlocked and the documentation reminder timer keeps running during a Settings visit
- Backdrop click closes Settings only when no unsaved changes are present; Escape key also closes

### v0.5.0 (2026-05-21)

**PDF Export**
- Full case PDF export via File > Export PDF
- Classification level displayed as a color-coded header and footer bar on every page
- Cover page with case metadata, examiner info, export timestamp, and dfnotes-go version
- Table of contents with page numbers
- Master Notes section: all committed blocks in chain order, each with verification hash, commitment timestamp, block ID, and verification status; TAMPERED blocks shown in red
- Evidence Items section: per-item metadata, custody log, and committed note blocks
- IOC Summary section: confirmed and detected IOCs in a monospace table with defanged values; dismissed IOCs in a separate sub-table in gray
- Timeline section: record-block format with timestamp, optional secondary timezone, event description, and investigator notes
- Task List section: grouped by evidence item then by status; each task shows title, status, description, completion timestamp if applicable, and linked block references
- Chain Verification section: explanatory statement, chain-intact summary line, per-block validation table in monospace with red text for any failed rows
- Appendix A: all image attachments from committed note blocks
- SHA-256 sidecar file written alongside the PDF

### v0.4.5 (2026-05-19)

**Task List**
- New Tasks tab per case (positioned after Timeline, before Evidence Tracking)
- Five task statuses: Open, In Progress, Blocked, Complete, Not Applicable
- Completion timestamp recorded when a task is marked Complete
- Tasks assignable to a specific evidence item or to the case overall
- Task templates: named task sets stored in `~/.config/dfnotes-go/templates.json`, managed from Settings, applied from the Task List tab with evidence item assignment
- Many-to-many note block linking via junction table -- link notes to tasks and tasks to notes from either side
- Source navigation from linked notes and linked tasks with pulse animation
- Filtering by status and evidence item, combinable
- Tasks included in case export as `tasks.json`

**User Guide**
- Built-in help dialog accessible from Help > User Guide
- 12 sections covering all application features
- Fully theme-aware, no hardcoded colors

### v0.4.0 (2026-05-18)

**Config and Settings**
- Application configuration now stored in a dedicated config file at an OS-conventional path
- New Settings panel (File > Settings) for backup configuration, database location, template management, and about
- Unsaved changes indicator in Settings panel
- Database path now choosable at setup wizard

**Theming**
- 11 themes available via View > Theme
- Active theme applied immediately and persisted to config
- All colors defined as CSS custom properties -- fully theme-aware including IOC highlights
- Bordered pill-style tabs with accent color on active tab

**Database Location**
- Database location configurable at setup and changeable at any time from Settings
- Move: safely relocates the database with SHA-256 integrity verification and robust error recovery
- Point: switch to a different existing dfnotes-go database without touching the original

**Backup**
- Automated encrypted backups on configurable interval (default 6 hours)
- Configurable destination, interval, and retention count
- Last backup timestamp and status persisted in config
- Manual "Back up now" trigger in Settings
- Persistent failure notification banner with snooze and dismiss

**Export**
- Full case export to AES-256 encrypted 7z archive
- Separate archive password and native save location dialog
- Export logged in the audit trail
- Requires `p7zip-full` on Linux

### v0.3.0 (2026-05-15)

- IOC auto-detection (12 types) on block commit
- IOC highlighting with right-click confirm/false positive workflow
- IOC Summary tab with defanging, filtering, sorting, source navigation
- Timeline tab with ISO 8601 UTC timestamps and optional secondary timezone display
- Searchable timezone dropdown

### v0.2.0

- Evidence item registration and tracking
- Evidence status lifecycle and chain of custody logging
- Dynamic evidence item tabs (E001, E002, etc.)
- Evidence linking in markdown with [[E001]] syntax
- Standard and custom tagging system
- Tag filtering on notes and evidence
- Image attachment via native file dialog

### v0.1.0

- User identity with Ed25519 keypair generation
- Optional TOTP MFA
- Case creation with per-case password and encryption key derivation
- Markdown editor with live preview
- Block commit workflow with SHA-256 hashing and Ed25519 signing
- Global hash chain per case
- Tamper detection with verified/unverified badges
- Audit log

---

## Verification

See [VERIFICATION.md](VERIFICATION.md) for a full description of the integrity model: what each committed block carries, what the verification checks, the verdict taxonomy, and how a third party can independently re-verify an export using chain_verification.json and the examiner public key without running dfnotes-go.

---

## Related Projects

- **4n6time-go** -- Forensic timeline analysis app (same tech stack). Future integration planned to push timeline events from Plaso analysis into dfnotes-go case notes.
- **ezt-go** -- GUI wrapper for Eric Zimmerman's EZ Tools
