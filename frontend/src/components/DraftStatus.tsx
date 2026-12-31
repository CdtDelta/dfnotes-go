import { useState } from 'react';

interface DraftStatusProps {
    /** ISO 8601 UTC time of the last draft save; empty when there is none. */
    savedAt: string;
    saveError: string;
    /** The stored draft could not be read. */
    loadError: string;
    onRetry: () => void;
    onDiscard: () => Promise<void>;
}

/**
 * Says, under a note editor, that its text is a saved draft and not a
 * committed note, and offers to discard it.
 */
export default function DraftStatus({ savedAt, saveError, loadError, onRetry, onDiscard }: DraftStatusProps) {
    const [discardError, setDiscardError] = useState('');

    if (!savedAt && !saveError && !loadError && !discardError) return null;

    const handleDiscard = async () => {
        setDiscardError('');
        try {
            await onDiscard();
        } catch (err: unknown) {
            setDiscardError(err instanceof Error ? err.message : String(err));
        }
    };

    const linkClass = 'underline hover:text-[var(--text-primary)]';

    if (loadError) {
        return (
            <div className="flex flex-wrap items-center gap-3 text-xs text-[var(--text-error)]" data-testid="draft-status">
                <span>
                    The saved draft for this editor could not be loaded: {loadError}. Nothing typed here is saved,
                    and committing is off, so the saved draft is not replaced.
                </span>
                {discardError && <span>{discardError}</span>}
                <button type="button" onClick={onRetry} className={linkClass}>Try again</button>
                <button type="button" onClick={handleDiscard} className={linkClass}>Discard saved draft</button>
            </div>
        );
    }

    return (
        <div className="flex items-center gap-3 text-xs text-[var(--text-secondary)]" data-testid="draft-status">
            {saveError ? (
                <span className="text-[var(--text-error)]">Draft not saved: {saveError}</span>
            ) : savedAt ? (
                <span>Draft saved {savedAt}. Not committed.</span>
            ) : null}
            {discardError && <span className="text-[var(--text-error)]">{discardError}</span>}
            {savedAt && (
                <button type="button" onClick={handleDiscard} className={linkClass}>
                    Discard draft
                </button>
            )}
        </div>
    );
}
