import { useState } from 'react';

interface DraftStatusProps {
    /** ISO 8601 UTC time of the last draft save; empty when there is none. */
    savedAt: string;
    saveError: string;
    onDiscard: () => Promise<void>;
}

/**
 * Says, under a note editor, that its text is a saved draft and not a
 * committed note, and offers to discard it.
 */
export default function DraftStatus({ savedAt, saveError, onDiscard }: DraftStatusProps) {
    const [discardError, setDiscardError] = useState('');

    if (!savedAt && !saveError && !discardError) return null;

    const handleDiscard = async () => {
        setDiscardError('');
        try {
            await onDiscard();
        } catch (err: unknown) {
            setDiscardError(err instanceof Error ? err.message : String(err));
        }
    };

    return (
        <div className="flex items-center gap-3 text-xs text-[var(--text-secondary)]" data-testid="draft-status">
            {saveError ? (
                <span className="text-[var(--text-error)]">Draft not saved: {saveError}</span>
            ) : savedAt ? (
                <span>Draft saved {savedAt}. Not committed.</span>
            ) : null}
            {discardError && <span className="text-[var(--text-error)]">{discardError}</span>}
            {savedAt && (
                <button
                    type="button"
                    onClick={handleDiscard}
                    className="underline hover:text-[var(--text-primary)]"
                >
                    Discard draft
                </button>
            )}
        </div>
    );
}
