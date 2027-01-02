import { useEffect, useState } from 'react';
import type { ReactNode } from 'react';

interface HelpSection {
    title: string;
    content: ReactNode;
}

interface HelpDialogProps {
    onClose: () => void;
}

const helpSections: HelpSection[] = [
    {
        title: 'Getting Started',
        content: (
            <div className="help-text">
                <p>
                    The dashboard lists all cases in the current database. Cases are shown with their case number,
                    title, classification level, and creation date.
                </p>
                <h3>Creating a Case</h3>
                <p>Click <strong>New Case</strong> from the dashboard to open the case creation form. All fields are required unless noted:</p>
                <ul>
                    <li><strong>Case Number</strong> -- your organization's case reference (e.g. DF-2025-001)</li>
                    <li><strong>Title</strong> -- a short descriptive name for the case</li>
                    <li><strong>Examiner</strong> -- the name of the lead examiner</li>
                    <li><strong>Organization</strong> -- the agency or team conducting the investigation</li>
                    <li><strong>Classification</strong> -- the sensitivity level (Unclassified through Top Secret)</li>
                    <li><strong>Ticket Number</strong> -- your organization's ticketing system reference</li>
                    <li><strong>Case Password</strong> -- on by default, optional at creation (see Case Password below). Choose a strong, unique password.
                        This password cannot be recovered. If lost, the case data is unrecoverable.</li>
                </ul>
                <h3>Case Password</h3>
                <p>
                    By default, every case has its own password in addition to your login password. You'll be
                    asked for it each time you open the case.
                </p>
                <p>
                    If you uncheck <strong>Require a case password</strong> when creating a case, the case opens
                    with your login alone. Before the case is created, dfnotes-go asks you to confirm this twice.
                </p>
                <p>What changes without a case password:</p>
                <ul>
                    <li>Anyone who can log in to dfnotes-go on this computer can open the case without being asked for anything else.</li>
                    <li>If you walk away while logged in, the case is not locked behind its own password.</li>
                </ul>
                <p>What stays the same:</p>
                <ul>
                    <li>Your notes are still encrypted, hashed, signed, and chained.</li>
                    <li>Chain verification and exports work exactly the same way.</li>
                </ul>
                <p>
                    This choice can't be changed later. If a case needs a password after it's created, create a new case.
                </p>
                <p>
                    Passwordless cases show a <strong>No case password</strong> badge on the dashboard. Locking one
                    returns you to the dashboard.
                </p>
                <h3>Opening and Unlocking a Case</h3>
                <p>
                    Click a case on the dashboard to open it. You will be prompted for the case password.
                    Enter the password and click Unlock Case (or press Enter). The case remains unlocked
                    until you explicitly lock it or navigate away from the case page.
                </p>
                <h3>Locking a Case</h3>
                <p>
                    Click the lock icon next to the case title, or use File &gt; Lock Case (Ctrl+L / Cmd+L).
                    Locking immediately purges the decryption key from memory. All case data requires the
                    password again to access.
                </p>
                <h3>Locking the App</h3>
                <p>
                    Use File &gt; Lock App (Ctrl+Shift+L / Cmd+Shift+L) to lock the whole application without
                    quitting it. The login key, the signing key and every case key are wiped and the login page
                    is shown. Log in again as usual; a case with a case password asks for it again.
                </p>
                <p>
                    The app also locks by itself after a set time with no keyboard or mouse input in its
                    window: 15 minutes by default, changed under Settings &gt; Security, where 0 means never.
                    An export in progress or an open file dialog holds the idle lock off until it finishes.
                    Every lock is recorded in the audit log.
                </p>
                <p>
                    Unsaved note text is kept as an encrypted draft (see Note Taking). Other unsaved input,
                    such as a half-filled timeline entry, case fact, task or evidence form, is lost when the
                    app locks.
                </p>
            </div>
        ),
    },
    {
        title: 'Case Overview',
        content: (
            <div className="help-text">
                <p>
                    The Case Overview tab shows metadata for the open case and provides inline controls
                    for fields that can change during an investigation.
                </p>
                <h3>Classification Level</h3>
                <p>
                    The classification level can be changed at any time via the inline <strong>Edit</strong> button
                    in the Classification field. Select a new level and click <strong>Save</strong>. The change
                    takes effect immediately and is recorded in the audit log.
                </p>
                <h3>Attorney-Client Privilege</h3>
                <p>
                    The privilege marker can be toggled at any time from Case Overview. When enabled, an amber
                    <strong> Attorney-Client Privilege</strong> badge appears in Case Overview and a smaller
                    <strong> Privileged</strong> badge appears on the case card on the dashboard. Click
                    <strong> Remove</strong> next to the badge to clear the flag, or click
                    <strong> + Add privilege marker</strong> to enable it. All changes are recorded in the audit log.
                </p>
            </div>
        ),
    },
    {
        title: 'Note Taking',
        content: (
            <div className="help-text">
                <p>
                    The note editor supports Markdown formatting. Use the Preview toggle to switch between
                    the raw editor and the rendered preview before committing.
                </p>
                <h3>Formatting</h3>
                <ul>
                    <li>A single line break joins the lines into one, as in standard Markdown. Put a blank
                        line between lines, or use a bulleted list, to keep them separate.</li>
                    <li>HTML tags typed or pasted into a note display as literal text. They are not rendered.</li>
                    <li>Links in notes are not clickable. A Markdown link is shown as its text followed by
                        its address in brackets, for example <code>vendor advisory (http://example.test/x)</code>,
                        so you can always see where it pointed. An address the app refuses to keep, such as
                        a <code>javascript:</code> one, shows as <code>(address not shown)</code>. The PDF
                        export prints links the same way. Evidence links such as <code>[[E001]]</code> are
                        the only links you can click.</li>
                    <li>Only attached images display. Images referenced by a web address do not load.</li>
                    <li>The app window does not accept drag and drop. Selected text cannot be dragged to a
                        new place in the editor; use cut and paste to move it.</li>
                </ul>
                <h3>Commit Workflow</h3>
                <p>
                    Write your note in the editor, optionally preview it, then click <strong>Commit Note</strong>.
                    Committed blocks are encrypted and added to the tamper-evident hash chain. A committed block
                    cannot be edited or deleted.
                </p>
                <h3>Correcting a Committed Note</h3>
                <p>
                    A committed note cannot be edited. If it contains an error, click <strong>Amend</strong>{' '}
                    under the note. A dialog opens with the note's text. Enter the reason for the change
                    (required), correct the text, and click <strong>Commit Amendment</strong>.
                </p>
                <ul>
                    <li>The amendment is a new signed note. Its signature covers which note it amends and your reason.</li>
                    <li>The original note is not changed and stays visible. It shows "Amended by note N" with the time, and links to the amendment.</li>
                    <li>The amendment shows "Amendment of note N" and the reason. When a note has been amended more than once, the newest is marked as the current version.</li>
                    <li>An amendment cannot be undone or edited. To correct it, amend the original note again.</li>
                    <li>An amendment stays under the same evidence item (or Master Notes) as the note it amends.</li>
                    <li>What you type in the Amend dialog, the reason and the text, is kept as an encrypted draft like the text of a note editor. Closing the dialog or locking the app does not lose it: the original note shows that an unfinished amendment is waiting, and Amend opens it again. A draft is never committed by itself. Discard draft in the dialog removes it.</li>
                </ul>
                <h3>Images in Notes</h3>
                <p>
                    Images you attach are part of what is signed: the note records the SHA-256 of each
                    image it shows. A note cannot be committed while an image it names is missing. If a
                    stored image later does not match, the note shows a notice in its place and Chain
                    Verification reports the note. Notes committed before v0.15.0 did not sign their
                    images.
                </p>
                <h3>Drafts</h3>
                <p>
                    Text you have typed but not committed is saved as a draft about 3 seconds after you stop
                    typing, at least every 10 seconds while you keep typing, and when you leave the editor,
                    lock the case or the app, or quit. If a draft cannot be saved, the app tells you and asks
                    before it locks, leaves the case or quits. Master Notes and each evidence item keep their own
                    draft. The draft is encrypted with the case's key and comes back when you next open the
                    case, with the line <strong>Draft saved ... Not committed.</strong> under the editor.
                    This is what keeps your text when the app locks or closes unexpectedly.
                </p>
                <p>
                    A draft is not a note. It only becomes one when you click <strong>Commit Note</strong>.
                    Drafts are not signed, not part of the hash chain, not scanned for IOCs, not in the audit
                    log, and not included in the PDF or the case export. They are included, encrypted, in
                    backups. Committing removes the draft; <strong>Discard draft</strong> removes it without
                    committing.
                </p>
                <h3>Note Levels</h3>
                <p>
                    Notes exist at two levels. <strong>Master Notes</strong> (the last tab) are case-wide
                    observations that are not specific to any evidence item. Each evidence item also has its
                    own note editor on its tab (E001, E002, etc.), used for item-specific analysis notes.
                </p>
            </div>
        ),
    },
    {
        title: 'Evidence Management',
        content: (
            <div className="help-text">
                <p>
                    Open the <strong>Evidence</strong> tab to register and manage evidence items for the case.
                </p>
                <h3>Evidence Numbering</h3>
                <p>
                    Evidence items are numbered using a configurable prefix and digit count set at case creation.
                    The default format is <code>E001</code>, <code>E002</code>, and so on. Custom formats such as
                    <code> DF-2025-001</code> are supported by setting a custom prefix and digit count when creating
                    the case. The prefix accepts alphanumeric characters, hyphens, and underscores. The
                    assigned item number and the name given at creation are displayed together in the
                    evidence list and when viewing an item's notes or details.
                </p>
                <h3>Registering Evidence</h3>
                <p>
                    Click <strong>Add Evidence Item</strong> and complete the form: name, evidence type, and
                    acquisition hash (the hash of the original source material, e.g. MD5 or SHA256 of a disk image).
                    An optional description can also be added.
                </p>
                <h3>Status Lifecycle</h3>
                <p>Each evidence item moves through the following statuses:</p>
                <ul>
                    <li><strong>Collected</strong> -- item has been received and logged</li>
                    <li><strong>Analyzing</strong> -- active examination in progress</li>
                    <li><strong>Processed</strong> -- analysis complete</li>
                    <li><strong>Archived</strong> -- item has been returned or secured in long-term storage</li>
                    <li><strong>Withdrawn</strong> -- item removed from the case. Withdrawn is a soft delete:
                        the item remains in the record and retains all its notes, but is marked as no longer active.</li>
                </ul>
                <h3>Chain of Custody</h3>
                <p>
                    Every status change generates an automatic chain of custody entry with a timestamp and
                    the authenticated user. Manual custody entries can also be added at any time from the
                    evidence item detail view.
                </p>
                <p>
                    <strong>Chain of custody entries are not signed.</strong> They are ordinary database records. They are not part of the signed hash chain,
                    so a change made directly in the database file would not be detected. Record a custody
                    event that must be defensible in a committed note as well.
                </p>
                <h3>Location Tracking</h3>
                <p>
                    Each evidence item has two location fields, both free text with no format constraints.
                </p>
                <ul>
                    <li>
                        <strong>Current Location</strong> -- where the evidence physically is right now
                        (for example, "Evidence locker B-12" or "Examiner workstation 3"). This field can
                        be set at item creation or edited at any time from the detail view. Every change
                        is automatically logged to the chain of custody with the old and new values. The
                        log entry reads "Location recorded: [value]" for a first entry, "Location updated:
                        [old] to [new]" when changed, or "Location cleared" when the field is cleared.
                    </li>
                    <li>
                        <strong>Archive Location</strong> -- the final disposition record for the item
                        after the case closes (for example, "Archive room A, box 7" or a network path
                        to long-term storage). When an item's status is set to <strong>Archived</strong>,
                        a prompt appears asking you to record the archive location. Click{' '}
                        <strong>Set Archive Location</strong> to save, or <strong>Set Later</strong> to
                        dismiss without saving. If you choose Set Later (or if you archive an item without
                        filling in the field), an amber <strong>Archive location not recorded</strong>{' '}
                        badge appears in the detail view header and a small amber indicator appears on the
                        evidence list row. The badge clears immediately once the archive location is
                        filled in, whether via the prompt or by editing the field directly in the detail
                        view. Archive location changes do not generate custody log entries.
                    </li>
                </ul>
                <h3>Evidence Tabs</h3>
                <p>
                    Each registered evidence item gets its own tab in the case tab bar (E001, E002, or your case's custom format,
                    ordered by registration date). That tab contains the note editor for item-specific notes.
                </p>
            </div>
        ),
    },
    {
        title: 'IOC Detection',
        content: (
            <div className="help-text">
                <p>
                    IOC (Indicator of Compromise) detection runs automatically each time a note block is committed.
                    No manual action is needed to trigger detection.
                </p>
                <h3>Detected Types</h3>
                <p>The following 12 IOC types are detected automatically:</p>
                <ul>
                    <li>IPv4 address</li>
                    <li>IPv6 address</li>
                    <li>Domain name</li>
                    <li>URL</li>
                    <li>Email address</li>
                    <li>MD5 hash</li>
                    <li>SHA1 hash</li>
                    <li>SHA256 hash</li>
                    <li>Windows file path</li>
                    <li>Unix file path</li>
                    <li>Windows registry key</li>
                    <li>CVE identifier</li>
                </ul>
                <p>
                    Common forensic file extensions such as <code>.dat</code>, <code>.evtx</code>,{' '}
                    <code>.pf</code>, <code>.lnk</code>, and <code>.pcap</code> are not treated as domains, so
                    a filename like <code>NTUSER.DAT</code> is not flagged as a domain name.
                </p>
                <p>
                    Two more types, <strong>file</strong> and <strong>User-Agent</strong>, are assigned by
                    hand only. See Editing IOC Type below.
                </p>
                <h3>Case-Wide Status</h3>
                <p>
                    Each IOC is tracked once per case as an indicator. When you confirm, dismiss, or promote a
                    value, the new status applies in every note that contains it, across Master Notes and every
                    evidence tab. Notes committed later that contain the same value inherit its current status
                    automatically, so you only need to review a value once.
                </p>
                <p>
                    Values are compared the way their type is normally written. Domains, email addresses,
                    hashes, CVE identifiers, registry keys, Windows paths, and the scheme and host of a URL
                    ignore letter case, so <code>EVIL.example.com</code> and <code>evil.example.com</code> are
                    the same indicator. IPv6 addresses are compared in their canonical form. The manual{' '}
                    <strong>file</strong> and <strong>User-Agent</strong> types and Unix paths must match exactly.
                </p>
                <h3>Highlight Colors</h3>
                <ul>
                    <li><strong>Yellow</strong> -- detected but not yet reviewed</li>
                    <li><strong>Red</strong> -- confirmed IOC of interest</li>
                    <li>False positive and promoted IOCs render as plain text in committed block view,
                        indistinguishable from non-IOC content. To review or restore false positive IOCs,
                        open the IOC Summary tab and enable <strong>Show False Positives</strong>.</li>
                </ul>
                <h3>URLs and Surrounding Punctuation</h3>
                <p>
                    A detected URL stops before punctuation that belongs to the sentence or the Markdown
                    around it: a closing bracket of a link, a full stop, a comma, emphasis marks. Brackets
                    that are part of the address are kept. If a URL really ends in one of those characters,
                    select the exact text and mark it by hand. Notes committed in v0.14.6 or earlier may
                    have stored a URL with a trailing bracket or full stop. Those values are not changed
                    automatically: set the old one to false positive and mark the correct text by hand. A
                    corrected value is a new indicator and starts as detected, even if you had confirmed
                    the old one, so confirm it again. The same applies when a later note brings in the
                    clean form of a URL that an older note stored with the extra character.
                </p>
                <h3>Reviewing IOCs</h3>
                <p>
                    Right-click any highlighted value in a committed block to open the context menu.
                    From there you can confirm the IOC, dismiss it as a false positive, promote it to
                    Case Facts, or restore a previously reviewed IOC back to detected status. The change
                    applies case-wide. If an action fails, the error is shown in the menu.
                </p>
                <h3>Marking Selected Text as an IOC</h3>
                <p>
                    To capture a value the automatic pipeline did not detect -- for example, a standalone
                    filename or a custom identifier -- highlight any text in a committed block view,
                    right-click, and select <strong>Mark as IOC</strong>. A modal opens with the type
                    pre-selected based on pattern matching against the selected text and the value
                    pre-filled from the selection. If no pattern matches the selected text, the type
                    field is left blank and must be chosen before submitting. The value is editable
                    before saving. After saving, the highlight appears in the block view immediately.
                    A manually marked IOC is confirmed; if the value was already tracked elsewhere in the
                    case as detected or false positive, it becomes confirmed everywhere.
                </p>
                <p>
                    From then on, every note you commit that contains the value is tagged with it
                    automatically, with the detection method shown as <strong>propagated</strong>. Notes
                    committed before you marked the value are not rescanned; if an earlier note also
                    contains it, mark it in that note as well. If the value is already tracked in the
                    note you are marking, the modal tells you so instead of creating a duplicate.
                </p>
                <h3>IOC Summary Tab</h3>
                <p>
                    The IOC Summary tab shows one row per indicator across the entire case. Each row shows
                    the type, the defanged value (for example, <code>192[.]168[.]1[.]1</code> or{' '}
                    <code>hxxps://example[.]com</code>), the status, how many notes contain it, the
                    evidence items it appears in, how it was detected (auto, manual, propagated, or a
                    combination), and when it was first seen. You can filter by IOC type and by evidence item.
                </p>
                <p>
                    Click the value to jump to its first appearance in chain order. Click the note count
                    to expand the row and see every occurrence with its evidence item and commit time;
                    click any occurrence to jump to that note block. Raw values are stored in the database;
                    defanging is applied only on display.
                </p>
                <p>
                    Unix file paths are detected and appear in the IOC Summary tab but are not highlighted
                    inline in committed block text, as they produce too many false positives in typical notes.
                </p>
                <h3>Editing IOC Type</h3>
                <p>
                    The IOC type assigned by auto-detection can be corrected from the IOC Summary tab via an
                    inline dropdown. This is useful when auto-detection misclassifies a value -- for example,
                    tagging a hash as the wrong algorithm. Changing the type resets the IOC status to detected,
                    since a review under the old type no longer applies.
                </p>
                <p>
                    If the same value is already tracked under the new type, a <strong>Merge indicators?</strong>{' '}
                    prompt shows the existing indicator's status and how many occurrences will move. Choosing{' '}
                    <strong>Merge</strong> folds the two into one indicator, which keeps the existing
                    indicator's status. Cancel leaves both unchanged.
                </p>
                <p>
                    <strong>file</strong> is a supported IOC type for standalone filenames (e.g.{' '}
                    <code>NTUSER.DAT</code>). File IOCs are defanged with <code>[.]</code> before the extension.
                    This type is not auto-detected; choose it when marking a value manually or by correcting
                    the type of an existing IOC in the Summary tab.
                </p>
                <p>
                    <strong>User-Agent</strong> is a supported IOC type for browser and tool User-Agent
                    strings (e.g. <code>Mozilla/5.0 (Windows NT 10.0; Win64; x64) ...</code>). It is not
                    auto-detected, because the text is free-form: select the whole string in a committed
                    block, right-click, and choose <strong>Mark as IOC</strong>. The type is pre-selected
                    when the selection starts like a User-Agent. The string is matched exactly as written,
                    including letter case, and is shown without defanging. Notes committed later that
                    contain the same string are linked to it automatically.
                </p>
                <h3>Promoting to Case Facts</h3>
                <p>
                    Detected or confirmed IOCs can be promoted to Case Facts when they turn out to be
                    known-good artifacts rather than threat indicators. Click <strong>Promote</strong> on
                    any detected or confirmed row in the IOC Summary tab, or right-click a highlighted
                    IOC value in a committed block and select <strong>Promote to Case Facts</strong>.
                    A modal opens with the type and value pre-filled from the IOC, and the evidence item
                    pre-selected when every occurrence is in the same one; fill in the required
                    description field and click <strong>Save</strong>. Promotion applies case-wide: the
                    value becomes plain text in every note, and the indicator moves to the{' '}
                    <strong>Promoted to Case Facts</strong> section at the bottom of the IOC Summary tab.
                </p>
                <h3>Restoring a Promoted IOC</h3>
                <p>
                    Click <strong>Restore</strong> on a row in the Promoted to Case Facts section. The
                    confirmation lists every case fact linked to the indicator. Restoring deletes all of
                    those case facts and returns the indicator to detected status, with its yellow
                    highlight back in every note. If you want to keep a fact, note its details before
                    restoring.
                </p>
                <h3>Cleaning Up a Value Listed Under Two Types</h3>
                <p>
                    The same text can end up tracked under two types, for example a filename detected as a
                    domain in an earlier version and later marked as a file. Only one highlight is shown in
                    the note. To clean up, find the unwanted row in the IOC Summary tab and either mark it{' '}
                    <strong>FP</strong> (false positive) or change its type to match the other row, which
                    offers to merge the two.
                </p>
                <p>
                    Promote, restore, and merge each complete as a single step: either everything is saved
                    or nothing changes. Every IOC status change is recorded in the audit log.
                </p>
            </div>
        ),
    },
    {
        title: 'Case Facts',
        content: (
            <div className="help-text">
                <p>
                    The Case Facts tab stores informational artifacts about an investigation -- things that are
                    useful reference data but are not indicators of compromise. Examples include subject usernames,
                    machine hostnames, operating system versions, IP addresses assigned to known-good systems,
                    and timezone settings found on an examined device.
                </p>
                <p>
                    Unlike IOCs, case facts are not detected automatically and carry no status lifecycle.
                    They are plain reference records you create and maintain manually.
                </p>
                <h3>Fact Fields</h3>
                <ul>
                    <li><strong>Type</strong> -- the kind of fact. Choose from the predefined list (username,
                        hostname, IP address, timezone, User-Agent, and so on) or select <strong>Custom</strong> for
                        anything that does not fit a predefined category.</li>
                    <li><strong>Description</strong> -- a short label identifying this specific fact
                        (e.g. "Suspect primary account" or "Workstation local time offset").</li>
                    <li><strong>Value</strong> -- the raw value (e.g. <code>jsmith</code> or <code>UTC-5</code>).
                        Values are stored and displayed as entered, without defanging.</li>
                    <li><strong>Evidence Item</strong> -- optionally links the fact to a specific evidence item.
                        Defaults to Case Level if not assigned.</li>
                    <li><strong>Source Block</strong> -- optionally links the fact to a committed note block
                        where this information was first documented. Click the block link in the Source column
                        to navigate directly to that block.</li>
                    <li><strong>Notes</strong> -- free text for additional context. Optional.</li>
                </ul>
                <h3>Adding, Editing, and Deleting Facts</h3>
                <p>
                    Click <strong>Add Fact</strong> above the table to open the add form. Fill in the required
                    fields (type, description, and value) and optionally assign an evidence item, source block,
                    and notes. Click <strong>Save</strong> to create the fact or <strong>Cancel</strong> to discard.
                </p>
                <p>
                    To edit a fact, click the <strong>Edit</strong> button on its row. The row converts to an
                    inline form with the same fields. If the fact was created by promoting an IOC, the source
                    IOC reference is shown as read-only and cannot be changed. Click <strong>Save</strong> to
                    apply changes or <strong>Cancel</strong> to revert.
                </p>
                <p>
                    To delete a fact, click the <strong>Delete</strong> button on its row. A confirmation prompt
                    appears inline before the deletion is applied. Deletion is permanent and cannot be undone.
                </p>
                <h3>Adding a Case Fact from a Selection</h3>
                <p>
                    To capture a value directly from a committed block, highlight the text in the
                    block view, right-click, and select <strong>Add as Case Fact</strong>. The
                    application navigates to the Case Facts tab and opens the add form with the value
                    field pre-populated from the selection. Fill in the required type and description
                    fields and click <strong>Save</strong> to create the fact.
                </p>
                <h3>Filtering</h3>
                <p>
                    Use the filter toolbar above the table to narrow the display. The <strong>Type</strong>{' '}
                    dropdown filters to a single fact type. The <strong>Evidence Item</strong> dropdown filters
                    to a specific item or to Case Level entries only. Both filters can be combined -- only rows
                    matching both conditions are shown. Clear either dropdown to remove that filter.
                </p>
                <h3>Promoting an IOC to Case Facts</h3>
                <p>
                    An IOC can be promoted to Case Facts when it turns out to be a known-good artifact rather
                    than a threat indicator -- for example, an IP address that belongs to a monitored system,
                    or a domain associated with approved software. Promoting it removes the IOC from the active
                    IOC table and records it as a case fact instead.
                </p>
                <p>
                    To promote from the IOC Summary tab, click <strong>Promote</strong> on any detected or
                    confirmed IOC row. To promote from a committed block, right-click a highlighted IOC value
                    and select <strong>Promote to Case Facts</strong>.
                </p>
                <p>
                    The promote modal pre-fills the type (mapped from the IOC type) and the value. Fill in the
                    required description field and adjust any other fields as needed, then click <strong>Save</strong>.
                    The IOC's highlight in committed block views changes to plain text immediately.
                </p>
                <h3>Promoted Section in IOC Summary</h3>
                <p>
                    Promoted IOCs appear in a separate <strong>Promoted to Case Facts</strong> section at the
                    bottom of the IOC Summary tab. The section shows the original IOC type, defanged value,
                    associated evidence item, and the time the IOC was promoted. It is only rendered when at
                    least one IOC has been promoted.
                </p>
                <h3>Restoring a Promoted IOC</h3>
                <p>
                    Click <strong>Restore</strong> on any row in the promoted section. A{' '}
                    <strong>Restore indicator?</strong> confirmation lists every case fact linked to the IOC.
                    Confirming deletes all of those case facts and returns the IOC to detected status,
                    restoring its yellow highlight in every committed block view that contains it. The IOC
                    can then be reviewed or confirmed the same as any other detected IOC.
                </p>
            </div>
        ),
    },
    {
        title: 'Timeline',
        content: (
            <div className="help-text">
                <p>
                    The Timeline tab provides a chronological record of events in the investigation.
                    Entries are created manually -- the timeline does not auto-populate from notes.
                </p>
                <h3>Adding Entries</h3>
                <p>
                    Click <strong>Add Entry</strong> and complete the form:
                </p>
                <ul>
                    <li><strong>Timestamp</strong> -- required. ISO 8601 format, in UTC by default
                        (e.g. <code>2025-03-15T14:30:00Z</code>). Fractional seconds are kept, up to
                        nanoseconds (9 digits). To enter offsets such as <code>-05:00</code>, turn on
                        <strong> Allow UTC offsets in timeline timestamps</strong> in Settings. Timestamps
                        are always stored in UTC; when you enter an offset, the original is kept and
                        shown as "Entered as".</li>
                    <li><strong>Event Description</strong> -- required. A brief description of the event.</li>
                    <li><strong>Investigator Notes</strong> -- optional. Additional context or observations.</li>
                    <li><strong>Display Timezone</strong> -- optional. An IANA timezone name
                        (e.g. <code>America/Chicago</code> or <code>Europe/London</code>). The timestamp
                        is also displayed converted to this timezone. Search by city name or UTC offset
                        in the timezone picker.</li>
                    <li><strong>Evidence Item</strong> -- optional. Links the entry to a specific evidence item.
                        The Source column on the timeline shows this link and is clickable.</li>
                </ul>
                <h3>Sorting</h3>
                <p>
                    Entries are sorted chronologically by actual time, including fractional seconds,
                    oldest first by default. Click the Timestamp column header to reverse the sort order.
                </p>
            </div>
        ),
    },
    {
        title: 'Task List',
        content: (
            <div className="help-text">
                <p>
                    The Tasks tab provides a per-case checklist for tracking investigation activities.
                    Tasks can be assigned to a specific evidence item or to the case overall.
                </p>
                <h3>Task Statuses</h3>
                <ul>
                    <li><strong>Open</strong> -- not yet started</li>
                    <li><strong>In Progress</strong> -- actively being worked</li>
                    <li><strong>Blocked</strong> -- cannot proceed, waiting on something</li>
                    <li><strong>Complete</strong> -- finished. A completion timestamp is recorded automatically.</li>
                    <li><strong>Not Applicable</strong> -- determined to be out of scope for this case</li>
                </ul>
                <p>All status transitions are permitted in any direction -- there is no enforced order.</p>
                <h3>Templates</h3>
                <p>
                    Templates are named task sets configured in File &gt; Settings under Task Templates.
                    Click <strong>Apply Template</strong> from the Tasks tab to instantiate a template.
                    You will be prompted to select a template and assign it to an evidence item or to the
                    case overall. All tasks in the template are added at once. Templates are useful for
                    standard workflows such as hard drive imaging or malware triage.
                </p>
                <p>
                    Task titles and descriptions can include placeholders like <code>{'{{HOST}}'}</code> or
                    <code>{'{{USER}}'}</code>. When you apply the template, you get a box for each placeholder,
                    and the value replaces it in every task. For example, <code>{'[{{HOST}}] Acquire evidence'}</code> applied
                    with <code>WS-042</code> becomes <code>[WS-042] Acquire evidence</code>. Names are
                    case-sensitive, and single braces and square brackets are plain text.
                </p>
                <h3>Linking Notes to Tasks</h3>
                <p>
                    Committed note blocks can be linked to tasks as documentation of the work performed.
                    Open a task's detail panel (click the task title) and click <strong>Link a Note</strong>{' '}
                    to attach one or more committed blocks. A note can link to multiple tasks, and a task
                    can have multiple linked notes. At report time, linked notes show exactly where the
                    supporting detail was recorded.
                </p>
                <p>
                    You can also link from the note side: each committed block card shows a
                    <strong> Link to Task</strong> button that opens a task picker.
                </p>
            </div>
        ),
    },
    {
        title: 'Tagging',
        content: (
            <div className="help-text">
                <p>
                    Tags help categorize and filter note blocks and evidence items. dfnotes-go includes
                    28 predefined standard tags organized into four categories.
                </p>
                <h3>Analysis Tags</h3>
                <ul>
                    <li>Malware, Phishing, Data Exfiltration, Unauthorized Access, Insider Threat, Ransomware</li>
                </ul>
                <h3>Status Tags</h3>
                <ul>
                    <li>Follow Up, Confirmed, Unconfirmed, False Positive</li>
                </ul>
                <h3>Priority Tags</h3>
                <ul>
                    <li>Critical, High, Medium, Low</li>
                </ul>
                <h3>Evidence Type Tags</h3>
                <ul>
                    <li>Disk Image, Memory Dump, Network Capture, Log File, Mobile Device, Cloud Data</li>
                </ul>
                <h3>Custom Tags</h3>
                <p>
                    Custom tags can be created per case. Click the tag selector on any note block or
                    evidence item and type a new tag name.
                </p>
                <h3>Filtering</h3>
                <p>
                    Each notes tab (Master Notes and each evidence item tab) has a tag filter in the
                    top right of the committed blocks area. Select one or more tags to show only blocks
                    that carry at least one of the selected tags. The filter count shows how many blocks
                    match out of the total.
                </p>
            </div>
        ),
    },
    {
        title: 'Backup',
        content: (
            <div className="help-text">
                <p>
                    Automated backups save a complete copy of the case database on a regular schedule.
                    Configure backups in File &gt; Settings under the <strong>Backup</strong> section.
                </p>
                <h3>Configuration</h3>
                <ul>
                    <li><strong>Backup Directory</strong> -- the folder where backup files are written</li>
                    <li><strong>Interval</strong> -- how often to back up, in hours (default: 6)</li>
                    <li><strong>Keep</strong> -- how many backups to retain. The oldest file is pruned
                        automatically when this limit is exceeded.</li>
                </ul>
                <h3>Backup Files</h3>
                <p>
                    Each backup is a complete snapshot of the database, including everything saved up
                    to the moment it runs, and is checked before it is kept. You do not need to close
                    the application or lock the case first. Files are named with an ISO 8601 timestamp:
                </p>
                <p><code>dfnotes-go_backup_20250315T143000Z.db</code></p>
                <p>
                    A backup is protected exactly as the database is. Note text, note images and drafts
                    inside it are encrypted. Case names, evidence details and custody log, timeline, case
                    facts, tasks, indicators, tags and the audit log are not, and can be read by anyone who
                    has the file. Keep backups on an encrypted disk.
                </p>
                <h3>Manual Backup</h3>
                <p>
                    Click <strong>Back Up Now</strong> in the Backup section of Settings to trigger an
                    immediate backup outside of the scheduled interval.
                </p>
                <h3>Failure Notifications</h3>
                <p>
                    If a scheduled backup fails, a notification banner appears at the top of the screen.
                    It does not auto-dismiss. Use <strong>Snooze</strong> to delay the notification or{' '}
                    <strong>Dismiss</strong> to clear it. The last backup time and status are shown in
                    Settings and persist across application restarts.
                </p>
                <h3>Upgrading to a New Version</h3>
                <p>
                    Back up the database, install the new version and open the database as usual. You do
                    not need to start fresh: a database from any earlier version is upgraded in place,
                    and the app makes its own copy of the database before it changes it. Existing notes
                    are not changed or re-signed and keep verifying as before.
                </p>
                <p>
                    When a new version needs a newer database format, the first start shows{' '}
                    <strong>Upgrading your database...</strong> while it saves a snapshot next to the
                    database (named like <code>dfnotes.pre-migration-v19-to-v20-&lt;time&gt;.db</code>)
                    and then upgrades it. The snapshot is a full copy, so this can take a few minutes
                    for a large database. Keep the app open until the login page appears. Closing it
                    part way does no harm to the database: each upgrade step is either finished or
                    undone, and the next start carries on. An unfinished snapshot has a name ending
                    in <code>.tmp</code> and is removed at that next start, so a file with the
                    snapshot name is always a complete copy.
                </p>
                <p>
                    Snapshots are not removed automatically. Once you are satisfied with the upgraded
                    database, delete them or move them to where you keep backups; a snapshot is
                    protected exactly as the database is.
                </p>
                <p>
                    The upgrade to v0.15.0 is one way. Afterwards, earlier versions can still open and
                    read the database but cannot add notes to it. To go back to an earlier version,
                    restore the backup. The app refuses to open a database written by a newer version
                    than itself.
                </p>
                <p>
                    An earlier version reading an upgraded database shows every note committed by v0.15.0 or later as Unverified, and its Chain Verification reports those notes as TAMPERED (signature invalid), because it does not know the new signing format. Nothing is damaged: open the database in v0.15.0 or later and the notes verify.
                </p>
                <p>
                    Notes committed before v0.10.0 show as TAMPERED (signature invalid) in every later
                    version. Those versions signed the content hash only, and existing notes are never
                    re-signed. Their content hashes and chain links are still checked. This alone does
                    not mean a note was altered.
                </p>
            </div>
        ),
    },
    {
        title: 'Export',
        content: (
            <div className="help-text">
                <p>
                    Use File &gt; Export Case to export the full case to an AES-256 encrypted 7z archive.
                    The case must be unlocked to export.
                </p>
                <h3>Export Process</h3>
                <p>
                    You will be prompted for an archive password (separate from the case password) and
                    a save location. The archive password is required to open the exported archive.
                </p>
                <h3>Archive Contents</h3>
                <ul>
                    <li><code>README.txt</code> -- description of the archive</li>
                    <li><code>HOW_TO_VERIFY.txt</code> -- a guide for the person who receives the export. See Chain Verification &gt; Letting Someone Else Check an Export</li>
                    <li><code>case_metadata.json</code> -- case metadata in plaintext JSON</li>
                    <li><code>master_notes/</code> -- one markdown file per committed block from Master Notes</li>
                    <li><code>evidence/[ITEM]/</code> -- metadata and block files for each evidence item.
                        The metadata.json for each item includes <code>current_location</code> and{' '}
                        <code>archive_location</code> fields.</li>
                    <li><code>ioc_summary.json</code> -- one entry per indicator with raw and defanged values,
                        its status, and every occurrence with its chain sequence number and evidence item number</li>
                    <li><code>case_facts.json</code> -- all case facts; <code>source_ioc_id</code> refers to an indicator</li>
                    <li><code>timeline.json</code> -- all timeline entries</li>
                    <li><code>tasks.json</code> -- all tasks with status and linked block references</li>
                    <li><code>attachments/</code> -- the images your notes reference, one file per image,
                        plus <code>index.json</code>. A note refers to an image as{' '}
                        <code>attachment:[id]</code>; the file is named with that id, and{' '}
                        <code>index.json</code> lists its original file name, type, size, SHA-256 and
                        the blocks that reference it.</li>
                    <li><code>audit_log.json</code> -- the case's audit log entries, oldest first</li>
                    <li><code>chain_verification.json</code> -- full hash chain data for independent verification</li>
                    <li><code>chain_receipt.json</code> -- the signed chain receipt (how many notes the case holds and which is last). See Chain Verification &gt; Chain Receipt</li>
                </ul>
                <p>
                    JSON files carry a <code>format_version</code> field so tools reading them can tell
                    which layout they use. A file without one is version 1. In this release{' '}
                    <code>ioc_summary.json</code> and <code>case_facts.json</code> are version 2.
                </p>
                <h3>The Database Is Not Included</h3>
                <p>
                    The archive does not contain the dfnotes-go database. The database holds every
                    case in your installation, not only the one you are exporting, so the archive
                    carries this case's records as plain files instead. Everything in it can be read
                    without dfnotes-go. To reopen a case in the application, use your original
                    database or one of its backups; keep backups for that purpose.
                </p>
                <p>
                    Each export is recorded in the case's audit log.
                </p>
                <h3>Important</h3>
                <p>
                    Once extracted, the archive contents are not encrypted. Handle extracted files
                    according to your organization's data handling policy for sensitive case material.
                </p>
                <h3>Opening the Archive</h3>
                <p>
                    Use the 7z command line tool to open exports. GUI archive managers including
                    Ubuntu's Archive Manager do not reliably support AES-256 encrypted 7z archives.
                </p>
                <p>
                    Export needs the 7-Zip command line program on this computer. The app looks in the
                    usual install folders, then on PATH.
                </p>
                <ul>
                    <li>Linux: <code>sudo apt install p7zip-full</code> (or <code>7zip</code> on newer releases)</li>
                    <li>Windows: install 7-Zip from 7-zip.org to its default folder, C:\Program Files\7-Zip. For another folder, add it to PATH.</li>
                    <li>macOS: <code>brew install sevenzip</code> or <code>brew install p7zip</code></li>
                </ul>
                <p>Extract command:</p>
                <p><code>7z x -p[password] archive.7z -o./output_dir/</code></p>
                <h3>PDF Export</h3>
                <p>
                    Use File &gt; Export PDF to generate a full case report as a PDF document. The PDF
                    includes all sections of the case: cover page, case facts, master notes, evidence
                    items, IOC summary, timeline, task list, and chain verification. Each evidence item
                    section includes Current Location and Archive Location rows when those fields are set.
                    Items with no location fields set show no blank rows for those fields.
                </p>
                <p>
                    The IOC summary lists one row per indicator with Evidence and Blocks (chain sequence
                    numbers) columns, in separate tables for confirmed and detected, promoted to case
                    facts, and dismissed IOCs.
                </p>
                <p>
                    A SHA-256 sidecar file is written alongside the PDF for integrity verification.
                </p>
            </div>
        ),
    },
    {
        title: 'Chain Verification',
        content: (
            <div className="help-text">
                <p>
                    The Chain Verification tab (the last tab in the case tab bar) lets you verify the
                    integrity of every committed block in the case on demand. It decrypts each block,
                    recomputes its SHA-256 content hash, verifies the Ed25519 digital signature, and
                    confirms that each block's chain link to its predecessor is intact. It also checks
                    the images in each note, the amendment links, and the chain receipt.
                </p>
                <h3>What a Note's Signature Covers</h3>
                <p>
                    Notes committed by v0.15.0 and later are signed under <strong>payload version 2</strong>.
                    The signature covers the case, the note's number, the commit time, the author, the
                    evidence item, any amended note and the reason, the text, the images, and the whole
                    previous record. Notes committed by earlier versions stay under payload version 1,
                    which covers the text, the previous note's text, the commit time and the note id.
                    Old notes are never re-signed. The <strong>Version</strong> column and the
                    "signed: v1" or "signed: v2" label under each note show which applies.
                </p>
                <h3>Running Verification</h3>
                <p>
                    Click <strong>Run verification</strong>. The result is ephemeral -- it is not cached
                    and runs fresh each time. A "Last run" timestamp is shown after the first run. Each
                    run is logged as a VERIFY entry in the case audit trail.
                </p>
                <h3>Reading the Results</h3>
                <p>
                    A green banner means the chain is intact and every block verified. A red banner means
                    at least one block failed, and shows the count and the sequence number of the first
                    failure.
                </p>
                <p>
                    The per-block table shows one row per committed block in chain order. Columns:
                </p>
                <ul>
                    <li><strong>#</strong> -- position in the chain (1 = genesis)</li>
                    <li><strong>Block ID</strong> -- truncated UUID of the block</li>
                    <li><strong>Source</strong> -- "Master Notes" or the evidence item tab it belongs to</li>
                    <li><strong>Committed</strong> -- commit timestamp in RFC3339 UTC</li>
                    <li><strong>Version</strong> -- the signing payload version, v1 or v2</li>
                    <li><strong>Hash</strong> -- PASS if the recomputed SHA-256 matches the stored hash; FAIL otherwise; n/a if decryption failed</li>
                    <li><strong>Signature</strong> -- PASS if the Ed25519 signature over the canonical payload verifies; FAIL otherwise</li>
                    <li><strong>Link</strong> -- n/a for the genesis block; OK if this block links to the block before it and carries the right number; BROKEN otherwise</li>
                    <li><strong>Result</strong> -- Verified, TAMPERED (with reason), or CHAIN BREAK (with detail)</li>
                </ul>
                <p>
                    Click any row to navigate directly to that block's tab.
                </p>
                <h3>Verdict Meanings</h3>
                <ul>
                    <li>
                        <strong>Verified</strong> -- all checks passed. The block's content is unchanged,
                        its signature is valid, and its chain link is intact.
                    </li>
                    <li>
                        <strong>TAMPERED</strong> -- at least one per-block check failed. The reason will
                        include: decryption failed (ciphertext altered), content hash mismatch, signature
                        invalid (a signed field was altered after commit), an image that is missing or was
                        altered or swapped, an amendment whose reason or target was altered, and a version 1
                        note found after a version 2 note.
                    </li>
                    <li>
                        <strong>CHAIN BREAK</strong> -- the block's own checks passed but its link to the
                        preceding block is broken. This typically follows a TAMPERED block: the next block
                        was committed pointing at the original hash, which no longer matches. In v0.14.0 and
                        earlier, two notes committed in the same second, or a system clock that moved back,
                        could also cause a break in an unaltered case. Those breaks are permanent;
                        VERIFICATION.md explains how to examine one.
                    </li>
                </ul>
                <h3>Chain Receipt</h3>
                <p>
                    Each time you commit a note the app also signs a <strong>chain receipt</strong>: a
                    statement that the case held this many notes at this time and which note was last.
                    The notes alone cannot show that the newest ones were removed, because a chain that
                    ends earlier still verifies. The receipt is what catches that.
                </p>
                <ul>
                    <li>The receipt is stored in the database, checked on every verification run, and written into every case export. This is automatic.</li>
                    <li>The line under the banner shows the result: it matches, there is none yet, or it FAILED with the reason. A failed receipt turns the banner red even when every note verifies.</li>
                    <li><strong>Save Chain Receipt</strong> saves a copy as a small file. Keep it outside the database: with the case file, in your evidence system, or send it to the other party. It holds nothing secret.</li>
                    <li><strong>Check Against Receipt</strong> compares the case with a receipt file saved earlier and says whether every note that existed then is still in place.</li>
                </ul>
                <h3>When Commit Note Is Refused for the Receipt</h3>
                <p>
                    Before a note or an amendment is committed, the app checks that the stored receipt
                    still matches the notes in the case. If it does not, the commit is refused and
                    nothing is written, because committing would sign a new receipt over the notes as
                    they are now and the mismatch would no longer show. Your note text stays in the
                    editor and as a draft.
                </p>
                <p>
                    A mismatch means notes or the receipt were removed or changed outside the app, or an
                    older copy of the database was restored. Run Chain Verification to see the finding.
                    You then have two ways on:
                </p>
                <ul>
                    <li><strong>Restore a backup</strong> in which the case verifies, if the mismatch is not expected.</li>
                    <li><strong>Record the mismatch and continue.</strong> Enter an explanation (required) and the app commits a signed Master Notes entry headed "CHAIN RECEIPT MISMATCH RECORD" with the finding, the number of notes in the case and your explanation. The entry is part of the chain and cannot be removed. Notes after it are covered by a new receipt. It does not show what, if anything, was removed.</li>
                </ul>
                <p>
                    A recorded mismatch does not turn a result red: the chain after it is intact. So that
                    it is not missed, the Chain Verification tab, the PDF report and the dfnotes-verify
                    checker each name the entry next to the result, under "Chain receipt mismatch
                    recorded", with what its finding says. The entry is recognised by its heading, which
                    is note text, so what is shown is what the note says.
                </p>
                <p>
                    Recording is only possible when the receipt is what disagrees: notes gone from the
                    end, or the receipt removed or altered. If a note is missing from inside the case, or
                    the last note is damaged so that it cannot be read, the chain cannot be continued. The app then refuses both the
                    note and the mismatch record. The only way to continue that case is to restore a
                    backup taken before the damage.
                </p>
                <p>
                    A case whose notes were all committed before v0.15.0 has no receipt yet and takes its
                    first new note without this check.
                </p>
                <p>
                    Limits: the receipt is signed with the same key as your notes. It protects against
                    someone who does not have your login. Someone who can sign in as you could remove
                    notes and write a new receipt; only a copy saved outside the database, before that,
                    shows it. Notes added and removed between two saved receipts are not caught. A case
                    whose notes were all committed before v0.15.0 gets its first receipt with the next
                    note you commit.
                </p>
                <p>
                    In an upgraded case, if every note committed since the upgrade were removed together
                    with the receipt, what is left looks like a case that has not had a new note yet.
                    Only a receipt saved outside the database shows that, so save one after the first
                    note you commit in an upgraded case.
                </p>
                <h3>Letting Someone Else Check an Export</h3>
                <p>
                    Someone you give a case export to can check it without dfnotes-go. They need three
                    things: the extracted export, your public key file, and the{' '}
                    <code>dfnotes-verify</code> program from the dfnotes-go release page.
                </p>
                <ol>
                    <li>
                        Open File &gt; Settings. Under Security, <strong>Signing key</strong> shows your
                        key fingerprint. Click <strong>Export Public Key</strong> and save the file. It
                        holds your public key only and is safe to hand out.
                    </li>
                    <li>
                        Give the key file to the recipient <strong>separately from the export</strong>: a
                        different message, different media, or in person. Tell them the fingerprint by
                        phone or in person so they can confirm the file is yours.
                    </li>
                    <li>
                        The recipient extracts the export, starts <code>dfnotes-verify</code>, and picks
                        the export folder and the key file. <code>HOW_TO_VERIFY.txt</code> inside the
                        export walks them through it. They need dfnotes-verify v0.15.0 or later; an
                        older checker refuses exports in the newer format.
                    </li>
                    <li>
                        Optional: give them a chain receipt you saved earlier, also separately. With it
                        the checker can show that no note that existed then has been removed.
                    </li>
                </ol>
                <p>
                    The key file and the program are not put inside the export on purpose. Anyone who
                    altered an export could replace whatever is inside it, so a check only means
                    something when the key and the program arrive another way.
                </p>
                <p>The checker gives one of three results:</p>
                <ul>
                    <li><strong>VERIFIED</strong> -- every note was signed with the key in the key file, its text and images are unchanged, the chain is unbroken, and the chain receipt matches.</li>
                    <li><strong>FAILED</strong> -- at least one note or the export as a whole did not check out. The report names the notes and the reasons.</li>
                    <li><strong>NOT VERIFIED</strong> -- no key file was given, so only the export's agreement with itself was checked.</li>
                </ul>
                <p>
                    A passing result has limits, and the checker lists the ones that apply every time.
                    The receipt inside an export shows the export was not shortened after it was written;
                    it does not show what happened before that, which is what a separately saved receipt
                    is for. For notes signed before v0.15.0, the evidence item a note is filed under and
                    its images are not covered. Chain of custody entries and the other files in the
                    export (audit log, tasks, timeline, case facts, indicators) are not signed.
                </p>
                <p>
                    Your key fingerprint is also printed in the PDF report's Chain Verification section
                    and written into each export. Every public key export is recorded in the audit log.
                    See <code>VERIFICATION.md</code> in the repository for the file formats and a short
                    script that repeats the check by hand.
                </p>
                <p>
                    The PDF export chain verification section renders the same results: the chain-intact
                    summary line, the per-block table, and a findings list for any failures.
                </p>
            </div>
        ),
    },
    {
        title: 'What Is Protected',
        content: (
            <div className="help-text">
                <h3>Encrypted in the Database</h3>
                <p>
                    The text of every committed note, every image attached to a note and every note draft
                    (AES-256-GCM with the case's key), your signing key, and your two-factor secret.
                </p>
                <h3>Not Encrypted in the Database</h3>
                <p>
                    Case names and numbers, evidence item details and their chain of custody log, timeline
                    entries, case facts, tasks, indicators (including values picked out of notes, such as IP
                    addresses and domains), tags and the audit log.
                </p>
                <p>
                    A backup is a copy of the database, so the same split applies to it. Anyone who can read
                    the database file or a backup can read this second list without any password. Keep the
                    database and its backups on an encrypted disk (BitLocker, FileVault, LUKS).
                </p>
                <h3>Tamper-Evident</h3>
                <p>
                    The tamper-evident chain covers committed note blocks only: their text, time, number,
                    author, evidence item, images and amendment links (for notes committed before v0.15.0:
                    text, time, id and order). <strong>Chain of custody entries are not signed.</strong> Chain of custody entries,
                    evidence item details (including the acquisition hash), timeline entries, case facts,
                    tasks, indicators and the audit log are ordinary database records. They are not hashed,
                    signed or chained, and a change made directly in the database file would not be detected.
                    Record anything that must be defensible in a committed note.
                </p>
                <h3>Two-Factor</h3>
                <p>
                    Two-factor protects logging in through the app. It does not add protection to a copied
                    database file: the note encryption depends on your password alone. Recovery codes let you
                    log in without your authenticator; store them as carefully as the password.
                </p>
                <h3>Lock</h3>
                <p>
                    Locking the app protects an unattended screen. It wipes the keys the app holds, and the
                    app then refuses work until you log in. It does not clear the computer's memory: note
                    text that was on screen or typed, and passwords you typed, can remain in the app's memory
                    until the app is quit, and anything the operating system wrote to a swap or hibernation
                    file is outside the app's reach. Lock is not a defense against someone who can read the
                    app's memory; quit the app for that, and use an encrypted disk.
                </p>
                <h3>Drafts</h3>
                <p>
                    Drafts are stored encrypted, and a replaced or deleted draft is overwritten in the
                    database file. Earlier versions of a draft can still remain, encrypted, in disk space
                    the filesystem has freed.
                </p>
            </div>
        ),
    },
    {
        title: 'Settings',
        content: (
            <div className="help-text">
                <p>Open File &gt; Settings (Ctrl+, / Cmd+,) to access application settings.</p>
                <h3>Themes</h3>
                <p>
                    Select a theme via View &gt; Theme. The theme is applied immediately and persisted
                    across restarts. A new installation starts on Light; a theme already saved on this
                    computer is kept. Available themes:
                </p>
                <ul>
                    <li>Light (default), Forensic Dark, Classic Dark, High Contrast</li>
                    <li>Solarized Dark, Monokai, Dracula</li>
                    <li>Nord, Gruvbox, Matrix, Forensic Blue</li>
                </ul>
                <h3>Database Location</h3>
                <p>
                    The current database path is shown in Settings. Click <strong>Change Location</strong>{' '}
                    to move the database to a new path (the file is moved and the original is deleted),
                    or to point the application at a different existing database (the original file is
                    untouched). The case must be locked before changing the database location.
                </p>
                <p>
                    On a computer with no database set up yet, the setup screen offers two choices:
                    create a new database at a path you choose, or{' '}
                    <strong>Open Existing Database...</strong> to pick a database you already use,
                    for example one copied from another computer. An existing database keeps its
                    identity: you log in with its password, and no new identity is created. If the
                    setup screen ever appears on a computer where you already have a database, do
                    not create a new one; use Open Existing Database, or close the app and start it
                    again.
                </p>
                <p>
                    Do not open the live database with other tools, such as a SQLite browser, while
                    dfnotes-go is running. To look inside a database, use a backup or a copy made
                    while dfnotes-go is closed. If another program is using the database, saving
                    waits a few seconds and then reports it; a note that could not be committed
                    stays in the editor, and committing again works once the other program is
                    closed. If the database is open elsewhere when dfnotes-go starts, it may show an
                    error and exit; close the other program and start it again.
                </p>
                <h3>Security</h3>
                <p>
                    <strong>Lock after idle</strong> sets how many minutes without keyboard or mouse input
                    pass before the app locks itself. The default is 15. Set it to 0 to never lock on idle.
                    See Getting Started &gt; Locking the App.
                </p>
                <p>
                    <strong>Signing key</strong> shows the SHA-256 fingerprint of the key that signs your
                    notes, and <strong>Export Public Key</strong> saves your public key file for someone
                    who needs to check your exports. See Chain Verification &gt; Letting Someone Else
                    Check an Export.
                </p>
                <h3>Config File Location</h3>
                <ul>
                    <li>Linux: <code>~/.config/dfnotes-go/config.json</code></li>
                    <li>macOS: <code>~/Library/Application Support/dfnotes-go/config.json</code></li>
                    <li>Windows: <code>%APPDATA%\dfnotes-go\config.json</code></li>
                </ul>
                <h3>Task Templates</h3>
                <p>
                    Create and manage named task sets in the <strong>Task Templates</strong> section of
                    Settings. Each template has a name and a list of tasks (each with a title and optional
                    description). Templates created here are available in the Tasks tab via
                    <strong> Apply Template</strong>. Use <code>{'{{NAME}}'}</code> in a task title or
                    description for a value you fill in when applying the template. Saving rejects duplicate
                    template names (ignoring case), blank task titles, and empty placeholders such as
                    <code>{'{{}}'}</code>.
                </p>
            </div>
        ),
    },
    {
        title: 'Documentation Reminder',
        content: (
            <div className="help-text">
                <p>
                    The documentation reminder fires a modal alert when too much time has passed without
                    committing a note, adding a timeline entry, or recording a custody action. It is designed
                    to prevent tunnel vision during long analysis sessions -- getting absorbed in examination
                    and letting documentation slip.
                </p>
                <h3>Enabling and Configuring</h3>
                <p>
                    Open File &gt; Settings and find the <strong>Documentation Reminder</strong> section.
                    Enable the toggle and set the interval in minutes (default: 30). An inline warning
                    appears when the interval is below 30 minutes but does not block saving.
                </p>
                <h3>What Resets the Timer</h3>
                <ul>
                    <li><strong>Full reset</strong> (restarts at the full interval): committing a note block,
                        adding a timeline entry, editing a timeline entry</li>
                    <li><strong>Partial reset</strong> (restarts at half the interval): changing an evidence
                        item's status, adding a manual custody log entry</li>
                </ul>
                <h3>When the Reminder Fires</h3>
                <p>
                    The application window comes to the foreground and a modal appears showing how many
                    minutes have elapsed since the last documentation action. Four actions are available:
                </p>
                <ul>
                    <li><strong>Document Now</strong> -- closes the modal and moves focus to the note editor
                        in the active tab. Does not reset the timer -- only an actual commit does that.</li>
                    <li><strong>Snooze 15 min</strong> -- dismisses the reminder for 15 minutes, then restarts
                        at the full interval</li>
                    <li><strong>Snooze 30 min</strong> -- dismisses the reminder for 30 minutes, then restarts
                        at the full interval</li>
                    <li><strong>Pause reminders</strong> -- suspends all reminders for the rest of the session</li>
                </ul>
                <h3>Pause Indicator</h3>
                <p>
                    When reminders are paused, a bar appears below the case tab bar reading
                    "Documentation reminders paused." Click <strong>Resume</strong> to re-enable them.
                    The pause state clears automatically when the case is locked -- the next unlock starts fresh.
                </p>
                <h3>Timer Scope</h3>
                <p>
                    The timer runs only while a case is unlocked. It does not run on the dashboard,
                    login screen, or setup wizard. Opening Settings does not interrupt the timer.
                </p>
            </div>
        ),
    },
    {
        title: 'Tips and Shortcuts',
        content: (
            <div className="help-text">
                <h3>Evidence Linking</h3>
                <p>
                    Type <code>[[</code> in any note to open the autocomplete dropdown, which lists all
                    registered evidence items showing their actual item numbers (e.g. <code>E001</code> or
                    <code>DF-2025-001</code> depending on the case's configured prefix). Select an item
                    or type the item number directly, for example <code>[[E001]]</code>. The rendered link
                    displays as <code>E001: Item Name</code> and is clickable in the committed block view.
                </p>
                <p>
                    You can also link by item name, for example <code>[[Laptop]]</code>. A name links
                    only when exactly one evidence item with that name existed at the time the note was
                    committed, so a note keeps its link if another item is given the same name later.
                    When two or more items match, the app does not guess: the text stays as typed with
                    a dotted underline, and hovering over it lists the matching item numbers. Use the
                    item number to link the one you mean. The stored note text is never changed either way.
                </p>
                <h3>Paste Handling</h3>
                <p>
                    Pasting formatted text (from a browser or document) converts it to Markdown
                    automatically. Tables from a web page or spreadsheet become Markdown tables, with the
                    first row as the header. Plain text pastes as-is without conversion.
                </p>
                <h3>Images</h3>
                <p>
                    Clipboard paste of images is not supported on Linux. Use the
                    <strong> Attach Image</strong> button in the editor toolbar to attach images via
                    the file dialog on any platform. Only attached images display in notes; an image
                    referenced by a web address does not load.
                </p>
                <h3>IOC Detection in Code Spans</h3>
                <p>
                    IOC detection runs on all committed block text including content inside backtick
                    code spans. A hash value or CVE inside a code span will be detected and highlighted.
                </p>
                <h3>Unix File Paths</h3>
                <p>
                    Unix file paths are detected by the backend and appear in the IOC Summary tab,
                    but they are not highlighted inline in the committed block view to avoid excessive
                    false positives in notes that contain shell commands or log output.
                </p>
                <h3>Hash Chain</h3>
                <p>
                    The hash chain is global per case. A block committed on the E001 tab chains to
                    the last block committed anywhere in the case, regardless of which tab or evidence
                    item it was on. The chain is linear across all notes. It follows the order in which notes
                    were saved, so a change to the system clock does not affect it.
                </p>
                <h3>Classification Levels</h3>
                <p>
                    Classification levels are metadata labels only. They are displayed on the case
                    header and included in exports but do not affect encryption strength or access
                    control within the application.
                </p>
            </div>
        ),
    },
];

export default function HelpDialog({ onClose }: HelpDialogProps) {
    const [activeIdx, setActiveIdx] = useState(0);

    useEffect(() => {
        const handler = (e: KeyboardEvent) => {
            if (e.key === 'Escape') onClose();
        };
        window.addEventListener('keydown', handler);
        return () => window.removeEventListener('keydown', handler);
    }, [onClose]);

    const section = helpSections[activeIdx];

    return (
        <div
            className="fixed inset-0 z-50 flex items-center justify-center"
            style={{ backgroundColor: 'rgba(0,0,0,0.65)' }}
            onClick={onClose}
        >
            <div
                className="help-dialog"
                onClick={(e) => e.stopPropagation()}
            >
                {/* Header */}
                <div className="help-header">
                    <span style={{ fontSize: '0.9375rem', fontWeight: 600, color: 'var(--text-primary)' }}>
                        User Guide
                    </span>
                    <button
                        onClick={onClose}
                        aria-label="Close"
                        style={{ color: 'var(--text-muted)', background: 'none', border: 'none', cursor: 'pointer', padding: '2px' }}
                    >
                        <svg className="w-5 h-5" fill="none" viewBox="0 0 24 24" strokeWidth={2} stroke="currentColor">
                            <path strokeLinecap="round" strokeLinejoin="round" d="M6 18L18 6M6 6l12 12" />
                        </svg>
                    </button>
                </div>

                {/* Body */}
                <div className="help-body">
                    {/* Left Nav */}
                    <nav className="help-nav">
                        {helpSections.map((s, idx) => (
                            <button
                                key={s.title}
                                className={`help-nav-item${activeIdx === idx ? ' active' : ''}`}
                                onClick={() => setActiveIdx(idx)}
                            >
                                {idx + 1}. {s.title}
                            </button>
                        ))}
                    </nav>

                    {/* Content */}
                    <div className="help-content">
                        <h2 style={{
                            fontSize: '1rem',
                            fontWeight: 600,
                            color: 'var(--text-primary)',
                            marginBottom: '12px',
                            paddingBottom: '8px',
                            borderBottom: '1px solid var(--border-color)',
                        }}>
                            {section.title}
                        </h2>
                        {section.content}
                    </div>
                </div>
            </div>
        </div>
    );
}
