import { useState, useEffect, useCallback } from 'react';
import { CommitNote, ListEvidenceNotes } from '../../wailsjs/go/app/App';
import ReceiptMismatchNotice, { isReceiptMismatch } from './ReceiptMismatchNotice';
import { services } from '../../wailsjs/go/models';
import NoteBlockCard from './NoteBlockCard';
import NoteEditor from './NoteEditor';
import DraftStatus from './DraftStatus';
import { useNoteDraft } from '../hooks/useNoteDraft';
import TagFilter from './TagFilter';
import ErrorMessage from './ErrorMessage';

interface EvidenceNotesTabProps {
    caseId: string;
    evidenceItemId: string;
    evidenceItems?: services.EvidenceResponse[];
    onEvidenceClick?: (evidenceItemId: string) => void;
    onNavigateToTask?: (taskId: string) => void;
    iocVersion: number;
    onIocStatusChange: () => void;
    onAddAsCaseFact?: (value: string) => void;
}

export default function EvidenceNotesTab({ caseId, evidenceItemId, evidenceItems, onEvidenceClick, onNavigateToTask, iocVersion, onIocStatusChange, onAddAsCaseFact }: EvidenceNotesTabProps) {
    const draft = useNoteDraft(caseId, evidenceItemId);
    const { content, setContent } = draft;
    const [notes, setNotes] = useState<services.NoteBlockResponse[]>([]);
    const [loading, setLoading] = useState(true);
    const [committing, setCommitting] = useState(false);
    const [error, setError] = useState('');
    const [filterTagIds, setFilterTagIds] = useState<string[]>([]);

    const fetchNotes = useCallback(() => {
        setLoading(true);
        ListEvidenceNotes(caseId, evidenceItemId)
            .then((result) => setNotes(result || []))
            .catch((err: unknown) => setError(err instanceof Error ? err.message : String(err)))
            .finally(() => setLoading(false));
    }, [caseId, evidenceItemId]);

    useEffect(() => {
        fetchNotes();
    }, [fetchNotes]);

    const handleCommit = async () => {
        if (!content.trim() || draft.loadError) return;
        setCommitting(true);
        setError('');
        draft.beginCommit();
        try {
            await CommitNote({
                case_id: caseId,
                content: content.trim(),
                evidence_item_id: evidenceItemId,
            } as services.CommitNoteRequest);
            draft.committed();
            fetchNotes();
        } catch (err: unknown) {
            draft.commitFailed();
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setCommitting(false);
        }
    };

    const reversedNotes = [...notes].reverse();
    const filteredNotes = filterTagIds.length > 0
        ? reversedNotes.filter((block) =>
            (block.tags || []).some((tag) => filterTagIds.includes(tag.tag_id))
        )
        : reversedNotes;

    const currentItem = evidenceItems?.find((i) => i.evidence_item_id === evidenceItemId);

    return (
        <div className="space-y-6">
            {currentItem && (
                <h3 className="text-sm font-medium text-gray-400">
                    {currentItem.item_number} -- {currentItem.name}
                </h3>
            )}
            {/* Editor Section */}
            <NoteEditor
                caseId={caseId}
                content={content}
                onChange={setContent}
                evidenceItems={evidenceItems}
                onEvidenceClick={onEvidenceClick}
            />

            <div className="flex items-center justify-between gap-3">
                <DraftStatus savedAt={draft.savedAt} saveError={draft.saveError} loadError={draft.loadError} onRetry={draft.retry} onDiscard={draft.discard} />
                <span className="flex-1" />
                <button
                    onClick={handleCommit}
                    disabled={committing || !content.trim() || !!draft.loadError}
                    className="bg-green-600 hover:bg-green-700 disabled:bg-gray-700 disabled:text-gray-500 text-white py-2 px-4 rounded text-sm transition-colors"
                >
                    {committing ? 'Committing...' : 'Commit Note'}
                </button>
            </div>

            {isReceiptMismatch(error) ? (
                <ReceiptMismatchNotice
                    caseId={caseId}
                    message={error}
                    onDismiss={() => setError('')}
                    onRecorded={() => {
                        setError('');
                        fetchNotes();
                    }}
                />
            ) : (
                <ErrorMessage message={error} onDismiss={() => setError('')} />
            )}

            {/* Committed Notes */}
            <div>
                <div className="flex items-center justify-between mb-3">
                    <h3 className="text-sm font-medium text-gray-400">
                        Committed Notes ({filteredNotes.length}{filterTagIds.length > 0 ? ` of ${notes.length}` : ''})
                    </h3>
                    <TagFilter selectedTagIds={filterTagIds} onChange={setFilterTagIds} />
                </div>
                {loading ? (
                    <div className="flex justify-center py-8">
                        <div className="animate-spin rounded-full h-6 w-6 border-b-2 border-blue-400"></div>
                    </div>
                ) : filteredNotes.length === 0 ? (
                    <p className="text-gray-500 text-sm text-center py-8">
                        {filterTagIds.length > 0
                            ? 'No notes match the selected tags.'
                            : 'No notes committed yet. Write your first note above.'}
                    </p>
                ) : (
                    <div className="space-y-3">
                        {filteredNotes.map((block) => (
                            <NoteBlockCard
                                key={block.block_id}
                                block={block}
                                caseId={caseId}
                                evidenceItems={evidenceItems}
                                onEvidenceClick={onEvidenceClick}
                                onTagsChanged={fetchNotes}
                                onNavigateToTask={onNavigateToTask}
                                iocVersion={iocVersion}
                                onIocStatusChange={onIocStatusChange}
                                blockEvidenceItemId={evidenceItemId}
                                onAddAsCaseFact={onAddAsCaseFact}
                            />
                        ))}
                    </div>
                )}
            </div>
        </div>
    );
}
