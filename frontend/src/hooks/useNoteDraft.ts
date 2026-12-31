import { useCallback, useEffect, useRef, useState } from 'react';
import { DiscardNoteDraft, GetNoteDraft, SaveNoteDraft } from '../../wailsjs/go/main/App';

// Unsaved note text is saved as an encrypted draft so that locking the app,
// by hand or after the idle time, does not lose it. The page holds the text
// only while the editor is on screen. A draft is never a note: only Commit
// Note makes one.

/** How long after the last key press a draft is saved. */
const SAVE_DELAY_MS = 3000;

type Flusher = () => Promise<boolean>;
const flushers = new Set<Flusher>();
// Saves already sent, including those of editors that have just gone away.
const inFlight = new Set<Promise<unknown>>();

/**
 * Saves every open editor's draft now. Resolves false if any save failed.
 * Called before a manual lock of the app or of a case, so the lock never
 * costs typed text. It also waits for saves that are already on their way.
 */
export async function flushAllDrafts(): Promise<boolean> {
    const results = await Promise.all([...flushers].map((f) => f()));
    await Promise.allSettled([...inFlight]);
    return results.every(Boolean);
}

export interface NoteDraftState {
    content: string;
    setContent: (value: string) => void;
    /** ISO 8601 UTC time of the last successful save; empty when there is no saved draft. */
    savedAt: string;
    /** Set when the last save failed. The text is still in the editor. */
    saveError: string;
    /** Deletes the draft and empties the editor. */
    discard: () => Promise<void>;
    /**
     * Call before CommitNote. Stops draft saves until committed() or
     * commitFailed(), so a timed save cannot land after the commit has
     * removed the draft and put the committed text back as a draft.
     */
    beginCommit: () => void;
    /** Call after a successful commit: the backend has already removed the draft. */
    committed: () => void;
    /** Call after a failed commit: the text is still unsaved, so saving resumes. */
    commitFailed: () => void;
}

/**
 * Editor text for one note editor, backed by an encrypted draft.
 * evidenceItemId is '' for Master Notes.
 */
export function useNoteDraft(caseId: string, evidenceItemId: string): NoteDraftState {
    const [content, setContentState] = useState('');
    const [savedAt, setSavedAt] = useState('');
    const [saveError, setSaveError] = useState('');

    const latest = useRef('');      // what the editor holds
    const saved = useRef('');       // what the backend holds
    const timer = useRef<number | undefined>(undefined);
    const touched = useRef(false);  // the user typed before the draft loaded
    const paused = useRef(false);   // a commit is under way

    const save = useCallback(async (): Promise<boolean> => {
        window.clearTimeout(timer.current);
        timer.current = undefined;
        const text = latest.current;
        if (paused.current || text === saved.current) return true;
        try {
            const sent = SaveNoteDraft(caseId, evidenceItemId, text);
            inFlight.add(sent);
            try {
                await sent;
            } finally {
                inFlight.delete(sent);
            }
            saved.current = text;
            setSavedAt(text.trim() ? new Date().toISOString().replace(/\.\d{3}Z$/, 'Z') : '');
            setSaveError('');
            return true;
        } catch (err: unknown) {
            setSaveError(err instanceof Error ? err.message : String(err));
            return false;
        }
    }, [caseId, evidenceItemId]);

    // Load the draft for this editor. Text typed before it arrives wins.
    useEffect(() => {
        let cancelled = false;
        touched.current = false;
        latest.current = '';
        saved.current = '';
        setContentState('');
        setSavedAt('');
        setSaveError('');
        GetNoteDraft(caseId, evidenceItemId)
            .then((draft) => {
                if (cancelled || touched.current || !draft || !draft.content) return;
                latest.current = draft.content;
                saved.current = draft.content;
                setContentState(draft.content);
                setSavedAt(draft.updated_at);
            })
            .catch(() => {
                // No draft to restore. The editor starts empty.
            });
        return () => {
            cancelled = true;
        };
    }, [caseId, evidenceItemId]);

    // Save when the editor goes away (another tab, another case), and take
    // part in flushAllDrafts while it is on screen.
    useEffect(() => {
        flushers.add(save);
        return () => {
            flushers.delete(save);
            // After a lock this is refused, which is fine: the last timed
            // save is what stands. The result has nowhere to be shown.
            void save();
        };
    }, [save]);

    const setContent = useCallback((value: string) => {
        touched.current = true;
        latest.current = value;
        setContentState(value);
        window.clearTimeout(timer.current);
        timer.current = window.setTimeout(() => void save(), SAVE_DELAY_MS);
    }, [save]);

    const discard = useCallback(async () => {
        window.clearTimeout(timer.current);
        timer.current = undefined;
        await DiscardNoteDraft(caseId, evidenceItemId);
        latest.current = '';
        saved.current = '';
        setContentState('');
        setSavedAt('');
        setSaveError('');
    }, [caseId, evidenceItemId]);

    const beginCommit = useCallback(() => {
        paused.current = true;
        window.clearTimeout(timer.current);
        timer.current = undefined;
    }, []);

    const commitFailed = useCallback(() => {
        paused.current = false;
        timer.current = window.setTimeout(() => void save(), SAVE_DELAY_MS);
    }, [save]);

    const committed = useCallback(() => {
        paused.current = false;
        window.clearTimeout(timer.current);
        timer.current = undefined;
        latest.current = '';
        saved.current = '';
        setContentState('');
        setSavedAt('');
        setSaveError('');
    }, []);

    return { content, setContent, savedAt, saveError, discard, beginCommit, committed, commitFailed };
}
