import { useRef, useState } from 'react';
import { CommitNote } from '../../wailsjs/go/app/App';
import { services } from '../../wailsjs/go/models';
import Modal, { MODAL_BUTTON_PRIMARY, MODAL_BUTTON_SECONDARY, MODAL_ERROR, MODAL_INPUT, MODAL_LABEL } from './Modal';
import NoteEditor from './NoteEditor';

interface AmendNoteModalProps {
    caseId: string;
    /** The note the examiner chose to amend. The backend points the amendment at the original it belongs to. */
    block: services.NoteBlockResponse;
    evidenceItems?: services.EvidenceResponse[];
    onClose: () => void;
    onAmended: () => void;
}

export const MAX_AMEND_REASON = 1000;

// Amending never changes a committed note. It commits a new signed note that
// points at the original and carries the reason. The text here is not saved
// as a draft: closing the dialog, or locking the app, discards it.
export default function AmendNoteModal({ caseId, block, evidenceItems, onClose, onAmended }: AmendNoteModalProps) {
    const [content, setContent] = useState(block.content);
    const [reason, setReason] = useState('');
    const [committing, setCommitting] = useState(false);
    const [error, setError] = useState('');
    const reasonRef = useRef<HTMLInputElement>(null);

    const unchanged = content.trim() === block.content.trim();
    const canCommit = !committing && content.trim() !== '' && reason.trim() !== '' && !unchanged;
    const original = block.amends_sequence || block.sequence;

    const commit = async () => {
        if (!canCommit) return;
        setCommitting(true);
        setError('');
        try {
            await CommitNote({
                case_id: caseId,
                content: content.trim(),
                evidence_item_id: block.evidence_item_id || '',
                amends_block_id: block.block_id,
                reason: reason.trim(),
            } as services.CommitNoteRequest);
            onAmended();
            onClose();
        } catch (err: unknown) {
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
                        Cancel
                    </button>
                    <button type="button" id="commit-amendment" onClick={commit} disabled={!canCommit} className={MODAL_BUTTON_PRIMARY}>
                        {committing ? 'Committing...' : 'Commit Amendment'}
                    </button>
                </>
            }
        >
            <p className="text-sm text-[var(--text-secondary)]">
                The original note stays exactly as it is and stays visible. This commits a new signed note
                that records what the text should have been and why. It cannot be undone.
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
            {error && <p className={MODAL_ERROR} role="alert">{error}</p>}
        </Modal>
    );
}
