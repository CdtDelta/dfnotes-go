import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { DiscardNoteDraft, GetNoteDraft, SaveNoteDraft } from '../../wailsjs/go/app/App';

// Unsaved note text is saved as an encrypted draft so that locking the app,
// by hand or after the idle time, does not lose it. The page holds the text
// only while the editor is on screen. A draft is never a note: only Commit
// Note makes one.
//
// One instance of this hook serves one editor for its whole life. The
// component that uses it must be keyed by case and evidence item, so that a
// different editor is a different instance and nothing from one can reach
// the other's text.

/** How long after the last key press a draft is saved. */
const SAVE_DELAY_MS = 3000;
/** The longest unsaved text waits while typing never pauses. */
const MAX_UNSAVED_MS = 10000;

type Flusher = () => Promise<boolean>;
const flushers = new Set<Flusher>();
// Saves already sent, including those of editors that have just gone away.
const inFlight = new Set<Promise<unknown>>();

/**
 * Saves every open editor's draft now. Resolves false if any save failed.
 * Called before a manual lock of the app or of a case, before leaving a case
 * and before quitting, so none of them costs typed text. It also waits for
 * saves that are already on their way.
 */
export async function flushAllDrafts(): Promise<boolean> {
    const results = await Promise.all([...flushers].map((f) => f()));
    const settled = await Promise.allSettled([...inFlight]);
    return results.every(Boolean) && settled.every((s) => s.status === 'fulfilled');
}

export interface NoteDraftState {
    content: string;
    setContent: (value: string) => void;
    /** ISO 8601 UTC time of the last successful save; empty when there is no saved draft. */
    savedAt: string;
    /** Set when the last save failed. The text is still in the editor. */
    saveError: string;
    /**
     * Set when the stored draft could not be read. Until retry() works or the
     * stored draft is discarded, nothing is saved from this editor and it
     * must not commit, so the stored draft cannot be replaced unseen.
     */
    loadError: string;
    /** Reads the stored draft again after a loadError. */
    retry: () => void;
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

function errorText(err: unknown): string {
    return err instanceof Error ? err.message : String(err);
}

/** Where one editor's draft is kept. All three talk to the backend. */
export interface DraftStore {
    /** The stored draft, or null when there is none. */
    load: () => Promise<{ content: string; updated_at: string } | null>;
    /** Stores the text. Empty text removes the draft. */
    save: (text: string) => Promise<void>;
    discard: () => Promise<void>;
}

/**
 * Editor text for one note editor, backed by an encrypted draft.
 * evidenceItemId is '' for Master Notes.
 */
export function useNoteDraft(caseId: string, evidenceItemId: string): NoteDraftState {
    const store = useMemo<DraftStore>(() => ({
        load: () => GetNoteDraft(caseId, evidenceItemId).then((d) => (d && d.content ? d : null)),
        save: (text) => SaveNoteDraft(caseId, evidenceItemId, text),
        discard: () => DiscardNoteDraft(caseId, evidenceItemId),
    }), [caseId, evidenceItemId]);
    return useDraft(store);
}

/**
 * The draft behaviour itself, for any editor whose unsaved text is one
 * string. The store must be stable (useMemo) for the life of the editor.
 */
export function useDraft(store: DraftStore): NoteDraftState {
    const [content, setContentState] = useState('');
    const [savedAt, setSavedAt] = useState('');
    const [saveError, setSaveError] = useState('');
    const [loadError, setLoadError] = useState('');
    const [loadAttempt, setLoadAttempt] = useState(0);

    const latest = useRef('');       // what the editor holds
    const saved = useRef('');        // what the backend holds
    const timer = useRef<number | undefined>(undefined);
    const dirtySince = useRef(0);    // when unsaved text first appeared; 0 when none
    const touched = useRef(false);   // the user typed before the draft loaded
    const paused = useRef(false);    // a commit is under way
    const blocked = useRef(false);   // the stored draft could not be read
    const mounted = useRef(true);

    const clearTimer = () => {
        window.clearTimeout(timer.current);
        timer.current = undefined;
    };

    const save = useCallback(async (): Promise<boolean> => {
        clearTimer();
        const text = latest.current;
        if (text === saved.current) {
            dirtySince.current = 0;
            return true;
        }
        if (blocked.current) return false;
        if (paused.current) return true;
        try {
            const sent = store.save(text);
            inFlight.add(sent);
            try {
                await sent;
            } finally {
                inFlight.delete(sent);
            }
            saved.current = text;
            if (latest.current === text) dirtySince.current = 0;
            if (mounted.current) {
                setSavedAt(text.trim() ? new Date().toISOString().replace(/\.\d{3}Z$/, 'Z') : '');
                setSaveError('');
            }
            return true;
        } catch (err: unknown) {
            if (mounted.current) setSaveError(errorText(err));
            return false;
        }
    }, [store]);

    // Load the draft for this editor. Text typed before it arrives wins.
    useEffect(() => {
        let cancelled = false;
        store.load()
            .then((draft) => {
                if (cancelled) return;
                blocked.current = false;
                setLoadError('');
                if (touched.current || !draft || !draft.content) return;
                latest.current = draft.content;
                saved.current = draft.content;
                setContentState(draft.content);
                setSavedAt(draft.updated_at);
            })
            .catch((err: unknown) => {
                if (cancelled) return;
                // There may be a stored draft that could not be shown. Saving
                // from this editor now would replace it unseen.
                blocked.current = true;
                clearTimer();
                setLoadError(errorText(err));
            });
        return () => {
            cancelled = true;
        };
    }, [store, loadAttempt]);

    // Save when the editor goes away (another tab, another case), and take
    // part in flushAllDrafts while it is on screen.
    useEffect(() => {
        mounted.current = true;
        flushers.add(save);
        return () => {
            mounted.current = false;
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
        if (blocked.current) return;
        const now = Date.now();
        if (dirtySince.current === 0) dirtySince.current = now;
        clearTimer();
        // Typing that never pauses still gets saved: once text has been
        // unsaved for MAX_UNSAVED_MS, save without waiting for a pause.
        const wait = Math.max(0, Math.min(SAVE_DELAY_MS, dirtySince.current + MAX_UNSAVED_MS - now));
        timer.current = window.setTimeout(() => void save(), wait);
    }, [save]);

    const reset = () => {
        clearTimer();
        latest.current = '';
        saved.current = '';
        dirtySince.current = 0;
        if (mounted.current) {
            setContentState('');
            setSavedAt('');
            setSaveError('');
        }
    };

    const retry = useCallback(() => setLoadAttempt((n) => n + 1), []);

    const discard = useCallback(async () => {
        clearTimer();
        await store.discard();
        blocked.current = false;
        if (mounted.current) setLoadError('');
        reset();
    }, [store]);

    const beginCommit = useCallback(() => {
        paused.current = true;
        clearTimer();
    }, []);

    const commitFailed = useCallback(() => {
        paused.current = false;
        // The commit may have failed after its editor went away. Its text is
        // then nowhere on screen, so it is saved as a draft at once and is
        // there when the editor is opened again.
        if (mounted.current) {
            timer.current = window.setTimeout(() => void save(), SAVE_DELAY_MS);
        } else {
            void save();
        }
    }, [save]);

    const committed = useCallback(() => {
        paused.current = false;
        reset();
    }, []);

    return { content, setContent, savedAt, saveError, loadError, retry, discard, beginCommit, committed, commitFailed };
}
