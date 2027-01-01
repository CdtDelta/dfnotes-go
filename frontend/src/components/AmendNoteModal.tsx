import { useMemo, useRef, useState } from 'react';
import { CommitNote, DiscardAmendDraft, GetAmendDraft, SaveAmendDraft } from '../../wailsjs/go/app/App';
import { services } from '../../wailsjs/go/models';
import Modal, { MODAL_BUTTON_PRIMARY, MODAL_BUTTON_SECONDARY, MODAL_ERROR, MODAL_INPUT, MODAL_LABEL } from './Modal';
import NoteEditor from './NoteEditor';
import DraftStatus from './DraftStatus';
import ReceiptMismatchNotice, { isReceiptMismatch } from './ReceiptMismatchNotice';
import { DraftStore, useDraft } from '../hooks/useNoteDraft';

interface AmendNoteModalProps {
    caseId: string;
    /** The note the examiner chose to amend. The backend points the amendment at the original it belongs to. */
    block: services.NoteBlockResponse;
    evidenceItems?: services.EvidenceResponse[];
    onClose: () => void;
    onAmended: () => void;
}

export const MAX_AMEND_REASON = 1000;

interface AmendFields {
    reason: string;
    content: string;
}

// The draft hook keeps one string per editor. An unfinished amendment is two
// fields, so they travel through it as one JSON string; '' means nothing has
// been typed and there is no draft.
function pack(fields: AmendFields): string {
    return JSON.stringify(fields);
}

function unpack(text: string): AmendFields | null {
    if (!text) return null;
    try {
        const v = JSON.parse(text) as Partial<AmendFields>;
        return { reason: String(v.reason ?? ''), content: String(v.content ?? '') };
    } catch {
        return null;
    }
}

// Amending never changes a committed note. It commits a new signed note that
// points at the original and carries the reason. What is typed here is kept
// as an encrypted draft, like the text of a note editor, so that closing the
// dialog or locking the app does not lose it. A draft is never committed by
// itself: only Commit Amendment makes the amendment.
export default function AmendNoteModal({ caseId, block, evidenceItems, onClose, onAmended }: AmendNoteModalProps) {
    const store = useMemo<DraftStore>(() => ({
        load: () => GetAmendDraft(caseId, block.block_id).then((d) => (
            d && d.updated_at ? { content: pack({ reason: d.reason, content: d.content }), updated_at: d.updated_at } : null
        )),
        save: (text) => {
            const f = unpack(text);
            return SaveAmendDraft(caseId, block.block_id, f ? f.reason : '', f ? f.content : '');
        },
        discard: () => DiscardAmendDraft(caseId, block.block_id),
    }), [caseId, block.block_id]);
    const draft = useDraft(store);
    const fields = unpack(draft.content) ?? { reason: '', content: block.content };
    const { reason, content } = fields;
    const [committing, setCommitting] = useState(false);
    const [error, setError] = useState('');
    const reasonRef = useRef<HTMLInputElement>(null);

    // Nothing typed is no draft: an untouched dialog leaves nothing behind.
    const setFields = (next: AmendFields) => {
        draft.setContent(next.reason.trim() === '' && next.content === block.content ? '' : pack(next));
    };
    const setReason = (value: string) => setFields({ reason: value, content });
    const setContent = (value: string) => setFields({ reason, content: value });

    const unchanged = content.trim() === block.content.trim();
    const canCommit = !committing && !draft.loadError && content.trim() !== '' && reason.trim() !== '' && !unchanged;
    const original = block.amends_sequence || block.sequence;

    const commit = async () => {
        if (!canCommit) return;
        setCommitting(true);
        setError('');
        draft.beginCommit();
        try {
            await CommitNote({
                case_id: caseId,
                content: content.trim(),
                evidence_item_id: block.evidence_item_id || '',
                amends_block_id: block.block_id,
                reason: reason.trim(),
            } as services.CommitNoteRequest);
            draft.committed();
            onAmended();
            onClose();
        } catch (err: unknown) {
            draft.commitFailed();
            setError(err instanceof Error ? err.message : String(err));
            setCommitting(false);
        }
    };

    return (
        <Modal
            title={`Amend note ${original}`}
            onClose={onClose}
            closeOnBackdrop={false}
            initialFocusRef={reasonRef}
            wide
            footer={
                <>
                    <button type="button" onClick={onClose} disabled={committing} className={MODAL_BUTTON_SECONDARY}>
                        Close
                    </button>
                    <button type="button" id="commit-amendment" onClick={commit} disabled={!canCommit} className={MODAL_BUTTON_PRIMARY}>
                        {committing ? 'Committing...' : 'Commit Amendment'}
                    </button>
                </>
            }
        >
            <p className="text-sm text-[var(--text-secondary)]">
                The original note stays exactly as it is and stays visible. This commits a new signed note
                that records what the text should have been and why. It cannot be undone. Until you commit,
                what you type here is kept as a draft, also if you close this window.
            </p>
            <div>
                <label htmlFor="amend-reason" className={MODAL_LABEL}>Reason for amendment (required)</label>
                <input
                    id="amend-reason"
                    ref={reasonRef}
                    type="text"
                    value={reason}
                    maxLength={MAX_AMEND_REASON}
                    onChange={(e) => setReason(e.target.value)}
                    placeholder="For example: wrong serial number transcribed"
                    className={MODAL_INPUT}
                />
            </div>
            <div>
                <div className={MODAL_LABEL}>Amended text</div>
                <NoteEditor caseId={caseId} content={content} onChange={setContent} evidenceItems={evidenceItems} heading="Amended text" />
            </div>
            {unchanged && content.trim() !== '' && (
                <p className="text-xs text-[var(--text-muted)]">Change the text to commit an amendment.</p>
            )}
            <DraftStatus savedAt={draft.savedAt} saveError={draft.saveError} loadError={draft.loadError} onRetry={draft.retry} onDiscard={draft.discard} />
            {/* Recording a mismatch does not reload the notes here: that would
                take this dialog off the screen. They reload when it closes. */}
            {error && (isReceiptMismatch(error) ? (
                <ReceiptMismatchNotice caseId={caseId} message={error} onDismiss={() => setError('')} onRecorded={() => setError('')} />
            ) : (
                <p className={MODAL_ERROR} role="alert">{error}</p>
            ))}
        </Modal>
    );
}
