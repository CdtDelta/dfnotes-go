import { useState } from 'react';
import { RecordReceiptMismatch } from '../../wailsjs/go/app/App';

/** Start of the error Commit Note gives when the stored chain receipt does not match the case. */
export const RECEIPT_MISMATCH_PREFIX = 'chain receipt mismatch: ';
const MAX_EXPLANATION = 1000;

export function isReceiptMismatch(message: string): boolean {
    return message.includes(RECEIPT_MISMATCH_PREFIX);
}

interface ReceiptMismatchNoticeProps {
    caseId: string;
    /** The error text from Commit Note. */
    message: string;
    /** Called after the record is committed; the case takes notes again. */
    onRecorded: () => void;
    onDismiss: () => void;
}

// Shown in place of the ordinary error when Commit Note refuses because the
// chain receipt does not match the notes in the case. Nothing was committed.
// The only way on from inside the app is a signed record of the mismatch,
// which needs an explanation and an explicit click. The note the examiner
// was writing is not touched by it.
export default function ReceiptMismatchNotice({ caseId, message, onRecorded, onDismiss }: ReceiptMismatchNoticeProps) {
    const [explanation, setExplanation] = useState('');
    const [working, setWorking] = useState(false);
    const [error, setError] = useState('');
    const finding = message
        .slice(message.indexOf(RECEIPT_MISMATCH_PREFIX) + RECEIPT_MISMATCH_PREFIX.length)
        .replace(/\.? The note was not committed\.$/, '.');

    const record = async () => {
        if (!explanation.trim() || working) return;
        setWorking(true);
        setError('');
        try {
            await RecordReceiptMismatch(caseId, explanation.trim());
            onRecorded();
        } catch (err: unknown) {
            setError(err instanceof Error ? err.message : String(err));
            setWorking(false);
        }
    };

    return (
        <div className="receipt-mismatch px-4 py-3 rounded border border-red-700 bg-red-900/30 text-sm text-red-300 space-y-2" role="alert">
            <p className="font-medium">Your note was not committed: the chain receipt does not match this case.</p>
            <p className="break-words">{finding}</p>
            <p className="text-red-200">
                The receipt records how many notes this case held when the last note was committed. A mismatch
                means notes or the receipt were removed or changed outside the app, or an older copy of the
                database was restored. Run Chain Verification to see the details. If this is unexpected, stop
                and restore a backup. Your note text is still in the editor.
            </p>
            <p className="text-red-200">
                To keep working in this database, record the mismatch. That commits a signed Master Notes
                entry stating the finding and your explanation. It cannot be removed, and notes after it are
                covered by a new receipt.
            </p>
            <label htmlFor="mismatch-explanation" className="block text-xs text-red-200">Explanation (required)</label>
            <input
                id="mismatch-explanation"
                type="text"
                value={explanation}
                maxLength={MAX_EXPLANATION}
                onChange={(e) => setExplanation(e.target.value)}
                placeholder="For example: restored the backup of 2026-12-30 after a disk fault"
                className="w-full px-3 py-2 rounded border border-red-800 bg-gray-900 text-gray-100 text-sm"
            />
            <div className="flex gap-2">
                <button
                    type="button"
                    id="record-mismatch"
                    onClick={record}
                    disabled={!explanation.trim() || working}
                    className="px-3 py-1.5 rounded border border-red-600 bg-red-800/60 text-red-100 text-sm disabled:opacity-50"
                >
                    {working ? 'Recording...' : 'Record the mismatch and continue'}
                </button>
                <button type="button" onClick={onDismiss} disabled={working} className="px-3 py-1.5 rounded border border-gray-600 text-gray-300 text-sm">
                    Close
                </button>
            </div>
            {error && <p className="text-red-200">{error}</p>}
        </div>
    );
}
