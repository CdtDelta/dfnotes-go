import { useEffect, useRef, useState, useCallback } from 'react';
import { useParams, useNavigate } from 'react-router-dom';
import { GetCase, UnlockCase, LockCase, ListEvidence, IsDocReminderPaused } from '../../wailsjs/go/main/App';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { flushAllDrafts } from '../hooks/useNoteDraft';
import ConfirmDialog from '../components/ConfirmDialog';
import { services } from '../../wailsjs/go/models';
import ClassificationBadge from '../components/ClassificationBadge';
import CaseOverviewTab from '../components/CaseOverviewTab';
import EvidenceTab from '../components/EvidenceTab';
import EvidenceNotesTab from '../components/EvidenceNotesTab';
import MasterNotesTab from '../components/MasterNotesTab';
import IOCSummaryTab from '../components/IOCSummaryTab';
import TimelineTab from '../components/TimelineTab';
import TaskListTab from '../components/TaskListTab';
import CaseFactsTab from '../components/CaseFactsTab';
import ChainVerificationTab from '../components/ChainVerificationTab';
import ErrorMessage from '../components/ErrorMessage';
import ExportDialog from '../components/ExportDialog';
import PasswordInput from '../components/PasswordInput';
import DocReminderModal from '../components/DocReminderModal';
import DocReminderPausedBanner from '../components/DocReminderPausedBanner';

type PageState = 'loading' | 'locked' | 'unlocked' | 'unlock-failed';

export default function CaseDetailPage() {
    const { caseId } = useParams<{ caseId: string }>();
    const navigate = useNavigate();

    const [pageState, setPageState] = useState<PageState>('loading');
    const [caseData, setCaseData] = useState<services.CaseResponse | null>(null);
    const [activeTab, setActiveTab] = useState<string>('overview');
    const [password, setPassword] = useState('');
    const [error, setError] = useState('');
    const [unlocking, setUnlocking] = useState(false);
    const [evidenceItems, setEvidenceItems] = useState<services.EvidenceResponse[]>([]);
    const [showExportDialog, setShowExportDialog] = useState(false);
    const [reminderVisible, setReminderVisible] = useState(false);
    const [minutesElapsed, setMinutesElapsed] = useState(0);
    const [reminderPaused, setReminderPaused] = useState(false);
    const [iocVersion, setIocVersion] = useState(0);
    const incrementIocVersion = useCallback(() => setIocVersion(v => v + 1), []);
    const [caseFactPreFill, setCaseFactPreFill] = useState('');

    const handleAddAsCaseFact = useCallback((value: string) => {
        setCaseFactPreFill(value);
        setActiveTab('facts');
    }, []);

    // Always-current ref so the unmount cleanup can read the latest pageState
    const pageStateRef = useRef<PageState>('loading');
    useEffect(() => { pageStateRef.current = pageState; });

    const reminderCleanupRef = useRef<(() => void) | null>(null);

    const teardownReminder = useCallback(() => {
        if (reminderCleanupRef.current) {
            reminderCleanupRef.current();
            reminderCleanupRef.current = null;
        }
        setReminderVisible(false);
        setReminderPaused(false);
    }, []);

    // Auto-lock when navigating away while the case is unlocked so caseKeys
    // are never left populated after the user leaves the case page.
    useEffect(() => {
        return () => {
            if (pageStateRef.current === 'unlocked' && caseId) {
                // Drafts first: a draft cannot be saved to a locked case.
                void flushAllDrafts().finally(() => LockCase(caseId).catch(() => {}));
            }
            teardownReminder();
        };
    }, [caseId, teardownReminder]);

    const fetchEvidenceItems = useCallback(() => {
        if (!caseId) return;
        ListEvidence(caseId)
            .then((result) => setEvidenceItems(result || []))
            .catch(() => {});
    }, [caseId]);

    // Returns whether UnlockCase itself succeeded, so the passwordless path can
    // tell an unlock failure apart from a later reminder setup error.
    // shouldAbort lets the passwordless effect bail out if the page went away
    // while UnlockCase was in flight, before any listener is registered.
    const unlockWithPassword = async (casePassword: string, shouldAbort?: () => boolean): Promise<boolean> => {
        if (!caseId) return false;
        let unlocked = false;
        setUnlocking(true);
        setError('');
        try {
            await UnlockCase({ case_id: caseId, case_password: casePassword } as services.UnlockCaseRequest);
            if (shouldAbort?.()) {
                // The unmount auto-lock saw 'loading' and skipped, so the key
                // must be zeroed here.
                LockCase(caseId).catch(() => {});
                return false;
            }
            unlocked = true;
            setPassword('');
            setPageState('unlocked');
            fetchEvidenceItems();

            reminderCleanupRef.current = EventsOn('doc:reminder:fired', (payload: { minutesElapsed: number }) => {
                setMinutesElapsed(payload.minutesElapsed);
                setReminderVisible(true);
            });
            const paused = await IsDocReminderPaused();
            setReminderPaused(paused);
        } catch (err: unknown) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setUnlocking(false);
        }
        return unlocked;
    };

    useEffect(() => {
        if (!caseId) return;
        let cancelled = false;
        GetCase(caseId)
            .then(async (result) => {
                setCaseData(result);
                // Explicit === true: a missing or undefined value means a
                // password is required (fail closed).
                if (result.no_case_password !== true) {
                    setPageState('locked');
                    return;
                }
                const unlocked = await unlockWithPassword('', () => cancelled);
                if (cancelled) {
                    // unlockWithPassword already re-locked the case if needed.
                    return;
                }
                if (!unlocked) {
                    setPageState('unlock-failed');
                }
            })
            .catch((err: unknown) => {
                setError(err instanceof Error ? err.message : String(err));
                setPageState('locked');
            });
        return () => { cancelled = true; };
    }, [caseId]);

    const handleUnlock = async () => {
        if (!caseId || !password) return;
        await unlockWithPassword(password);
    };

    const isPasswordless = caseData?.no_case_password === true;
    const showStickyBar = pageState === 'unlocked' && caseData !== null;

    // Publish the pinned bar's height so jump targets can clear it via
    // scroll-margin-top. The height changes when evidence tabs wrap or an
    // error appears, so it is observed rather than measured once.
    const stickyBarRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        const el = stickyBarRef.current;
        if (!showStickyBar || !el) return;
        const root = document.documentElement;
        const observer = new ResizeObserver(() => {
            root.style.setProperty('--sticky-offset', `${el.getBoundingClientRect().height}px`);
        });
        observer.observe(el);
        return () => {
            observer.disconnect();
            root.style.removeProperty('--sticky-offset');
        };
    }, [showStickyBar]);

    // What to do once the user has seen that a draft could not be saved and
    // chose to go on anyway.
    const [unsavedDraftAction, setUnsavedDraftAction] = useState<'lock' | 'leave' | null>(null);

    // Locking the case or leaving it drops the editor's text. It is saved as
    // a draft first; if that fails the user is asked before anything is lost.
    const requestLock = async () => {
        if (await flushAllDrafts()) {
            await handleLock();
        } else {
            setUnsavedDraftAction('lock');
        }
    };

    const requestLeave = async () => {
        if (pageStateRef.current !== 'unlocked' || await flushAllDrafts()) {
            navigate('/');
        } else {
            setUnsavedDraftAction('leave');
        }
    };

    const handleLock = async () => {
        if (!caseId) return;
        try {
            await LockCase(caseId);
            teardownReminder();
            if (isPasswordless) {
                navigate('/');
                return;
            }
            setPageState('locked');
            setActiveTab('overview');
        } catch (err: unknown) {
            setError(err instanceof Error ? err.message : String(err));
        }
    };

    const handlePasswordKeyDown = (e: React.KeyboardEvent) => {
        if (e.key === 'Enter') {
            handleUnlock();
        }
    };

    const handleEvidenceClick = useCallback((evidenceItemId: string) => {
        setActiveTab(`evidence-notes-${evidenceItemId}`);
    }, []);

    const handleNavigate = useCallback((tab: string, blockId?: string) => {
        setActiveTab(tab);
        if (blockId) {
            setTimeout(() => {
                const el = document.getElementById(blockId);
                if (!el) return;
                el.scrollIntoView({ behavior: 'smooth', block: 'start' });
                el.classList.add('block-target');
                setTimeout(() => el.classList.remove('block-target'), 1500);
            }, 80);
        }
    }, []);

    const handleNavigateToBlock = useCallback((blockId: string, evidenceItemId: string | null) => {
        const tab = evidenceItemId ? `evidence-notes-${evidenceItemId}` : 'notes';
        handleNavigate(tab, blockId);
    }, [handleNavigate]);

    // Listen for menu Export Case event -- only triggers when case is unlocked
    useEffect(() => {
        const cleanup = EventsOn('menu:export-case', () => {
            if (pageState === 'unlocked' && caseId) {
                setShowExportDialog(true);
            }
        });
        return cleanup;
    }, [pageState, caseId]);

    // Listen for menu Lock Case event
    useEffect(() => {
        const cleanup = EventsOn('menu:lock-case', () => {
            if (pageState === 'unlocked' && caseId) {
                void requestLock();
            }
        });
        return cleanup;
    }, [pageState, caseId, isPasswordless]);

    if (pageState === 'loading') {
        return (
            <div className="flex items-center justify-center min-h-screen">
                <div className="animate-spin rounded-full h-12 w-12 border-b-2 border-blue-400"></div>
            </div>
        );
    }

    const sortedEvidenceItems = [...evidenceItems].sort((a, b) =>
        a.created_at.localeCompare(b.created_at)
    );
    const evidenceTabs = sortedEvidenceItems.map((item) => ({
        id: `evidence-notes-${item.evidence_item_id}`,
        label: item.item_number,
    }));

    const tabs: { id: string; label: string }[] = [
        { id: 'overview', label: 'Case Overview' },
        { id: 'facts', label: 'Case Facts' },
        { id: 'notes', label: 'Master Notes' },
        ...evidenceTabs,
        { id: 'iocs', label: 'IOC Summary' },
        { id: 'timeline', label: 'Timeline' },
        { id: 'tasks', label: 'Tasks' },
        { id: 'evidence', label: 'Evidence' },
        { id: 'verify', label: 'Chain Verification' },
    ];

    const header = (
                <div className="mb-6">
                    <button
                        onClick={() => void requestLeave()}
                        className="text-sm text-gray-400 hover:text-gray-200 mb-4 inline-flex items-center gap-1 transition-colors"
                    >
                        <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" strokeWidth={2} stroke="currentColor">
                            <path strokeLinecap="round" strokeLinejoin="round" d="M15.75 19.5L8.25 12l7.5-7.5" />
                        </svg>
                        Back to Cases
                    </button>

                    {caseData && (
                        <div className="flex items-start justify-between">
                            <div>
                                <div className="flex items-center gap-3 mb-1">
                                    <h1 className="text-2xl font-bold text-gray-100">{caseData.title}</h1>
                                    <ClassificationBadge level={caseData.classification} />
                                </div>
                                <p className="text-sm text-gray-400 font-mono">{caseData.case_number}</p>
                            </div>
                            {pageState === 'unlocked' && (
                                <button
                                    onClick={() => void requestLock()}
                                    className="flex items-center gap-1.5 text-sm text-gray-400 hover:text-red-400 transition-colors"
                                >
                                    <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" strokeWidth={2} stroke="currentColor">
                                        <path strokeLinecap="round" strokeLinejoin="round" d="M16.5 10.5V6.75a4.5 4.5 0 10-9 0v3.75m-.75 11.25h10.5a2.25 2.25 0 002.25-2.25v-6.75a2.25 2.25 0 00-2.25-2.25H6.75a2.25 2.25 0 00-2.25 2.25v6.75a2.25 2.25 0 002.25 2.25z" />
                                    </svg>
                                    Lock Case
                                </button>
                            )}
                        </div>
                    )}
                </div>
    );

    const errorBanner = pageState !== 'unlock-failed' && (
        <ErrorMessage message={error} onDismiss={() => setError('')} />
    );

    return (
        <>
        {unsavedDraftAction && (
            <ConfirmDialog
                title="Draft not saved"
                message={`Unsaved note text could not be saved as a draft. If you ${unsavedDraftAction === 'lock' ? 'lock the case' : 'leave the case'} now, text typed since the last draft save is lost.`}
                confirmLabel={unsavedDraftAction === 'lock' ? 'Lock anyway' : 'Leave anyway'}
                cancelLabel="Stay"
                destructive
                onConfirm={async () => {
                    const action = unsavedDraftAction;
                    setUnsavedDraftAction(null);
                    if (action === 'lock') {
                        await handleLock();
                    } else {
                        navigate('/');
                    }
                }}
                onCancel={() => setUnsavedDraftAction(null)}
            />
        )}
        <div className="min-h-screen p-6">
            <div>
                {showStickyBar ? (
                    // Negative margins pull the bar into the page padding so
                    // scrolled content never shows above or beside it.
                    <div
                        ref={stickyBarRef}
                        className="sticky top-0 z-10 -mx-6 -mt-6 px-6 pt-6 pb-3 mb-3 bg-[var(--bg-primary)] border-b border-[var(--border-color)]"
                    >
                        {header}
                        {errorBanner}
                        <nav className="flex flex-wrap gap-2">
                            {tabs.map((tab) => (
                                <button
                                    key={tab.id}
                                    onClick={() => {
                                        setActiveTab(tab.id);
                                        if (tab.id === 'evidence') fetchEvidenceItems();
                                    }}
                                    className={`px-4 py-2 text-sm font-medium rounded border transition-colors ${
                                        activeTab === tab.id
                                            ? 'border-[var(--border-accent-bright)] bg-[var(--bg-accent)] text-gray-100'
                                            : 'border-gray-700 bg-gray-800 text-gray-400 hover:text-gray-100 hover:border-[var(--border-accent-bright)]'
                                    }`}
                                >
                                    {tab.label}
                                </button>
                            ))}
                        </nav>
                    </div>
                ) : (
                    <>
                        {header}
                        {errorBanner}
                    </>
                )}

                {/* Passwordless unlock failed: never fall back to the password prompt */}
                {pageState === 'unlock-failed' && (
                    <div className="flex justify-center py-16">
                        <div className="w-full max-w-sm text-center space-y-4">
                            <h2 className="text-lg font-semibold text-gray-200">Unable to open this case</h2>
                            <p className="text-sm text-gray-400 break-words">{error}</p>
                            <button
                                onClick={() => navigate('/')}
                                className="w-full bg-blue-600 hover:bg-blue-700 text-white py-2 px-4 rounded transition-colors"
                            >
                                Back to dashboard
                            </button>
                        </div>
                    </div>
                )}

                {/* Locked State */}
                {pageState === 'locked' && !isPasswordless && (
                    <div className="flex justify-center py-16">
                        <div className="w-full max-w-sm">
                            <div className="text-center mb-6">
                                <svg className="w-12 h-12 mx-auto text-gray-500 mb-3" fill="none" viewBox="0 0 24 24" strokeWidth={1.5} stroke="currentColor">
                                    <path strokeLinecap="round" strokeLinejoin="round" d="M16.5 10.5V6.75a4.5 4.5 0 10-9 0v3.75m-.75 11.25h10.5a2.25 2.25 0 002.25-2.25v-6.75a2.25 2.25 0 00-2.25-2.25H6.75a2.25 2.25 0 00-2.25 2.25v6.75a2.25 2.25 0 002.25 2.25z" />
                                </svg>
                                <h2 className="text-lg font-semibold text-gray-200">Case Locked</h2>
                                <p className="text-sm text-gray-400 mt-1">Enter the case password to unlock</p>
                            </div>
                            <div className="space-y-4">
                                <PasswordInput
                                    value={password}
                                    onChange={(e) => setPassword(e.target.value)}
                                    onKeyDown={handlePasswordKeyDown}
                                    placeholder="Case password"
                                    className="w-full px-3 py-2 bg-gray-800 border border-gray-700 rounded text-gray-100 focus:outline-none focus:border-blue-500 placeholder-gray-600"
                                    autoFocus
                                    showPaste
                                />
                                <button
                                    onClick={handleUnlock}
                                    disabled={unlocking || !password}
                                    className="w-full bg-blue-600 hover:bg-blue-700 disabled:bg-gray-700 disabled:text-gray-500 text-white py-2 px-4 rounded transition-colors"
                                >
                                    {unlocking ? 'Unlocking...' : 'Unlock Case'}
                                </button>
                            </div>
                        </div>
                    </div>
                )}

                {/* Unlocked State */}
                {pageState === 'unlocked' && caseData && (
                    <>
                        {reminderPaused && (
                            <DocReminderPausedBanner onResume={() => setReminderPaused(false)} />
                        )}

                        {/* Tab Content */}
                        {activeTab === 'overview' && (
                            <CaseOverviewTab
                                caseData={caseData}
                                onClassificationChanged={(level) =>
                                    setCaseData((prev) => prev ? { ...prev, classification: level } : prev)
                                }
                                onPrivilegeChanged={(value) =>
                                    setCaseData((prev) => prev ? { ...prev, attorney_client_privilege: value } : prev)
                                }
                            />
                        )}
                        {activeTab === 'facts' && (
                            <CaseFactsTab
                                caseId={caseData.case_id}
                                evidenceItems={evidenceItems}
                                onNavigateToBlock={handleNavigateToBlock}
                                iocVersion={iocVersion}
                                preAddValue={caseFactPreFill}
                                onPreAddConsumed={() => setCaseFactPreFill('')}
                            />
                        )}
                        {activeTab === 'evidence' && <EvidenceTab caseId={caseData.case_id} onEvidenceChanged={fetchEvidenceItems} />}
                        {activeTab.startsWith('evidence-notes-') && (
                            <EvidenceNotesTab
                                // One instance per evidence item: a different item's
                                // editor must share nothing with this one.
                                key={activeTab}
                                caseId={caseData.case_id}
                                evidenceItemId={activeTab.replace('evidence-notes-', '')}
                                evidenceItems={evidenceItems}
                                onEvidenceClick={handleEvidenceClick}
                                onNavigateToTask={(taskId) => handleNavigate('tasks', taskId)}
                                iocVersion={iocVersion}
                                onIocStatusChange={incrementIocVersion}
                                onAddAsCaseFact={handleAddAsCaseFact}
                            />
                        )}
                        {activeTab === 'iocs' && (
                            <IOCSummaryTab
                                caseId={caseData.case_id}
                                evidenceItems={evidenceItems}
                                onNavigate={handleNavigate}
                                onIocStatusChange={incrementIocVersion}
                                iocVersion={iocVersion}
                            />
                        )}
                        {activeTab === 'timeline' && (
                            <TimelineTab
                                caseId={caseData.case_id}
                                evidenceItems={evidenceItems}
                                onNavigate={handleNavigate}
                            />
                        )}
                        {activeTab === 'tasks' && (
                            <TaskListTab
                                caseId={caseData.case_id}
                                evidenceItems={evidenceItems}
                                onNavigate={handleNavigate}
                            />
                        )}
                        {activeTab === 'verify' && (
                            <ChainVerificationTab
                                caseId={caseData.case_id}
                                onNavigateToBlock={handleNavigateToBlock}
                            />
                        )}
                        {activeTab === 'notes' && (
                            <MasterNotesTab
                                key={caseData.case_id}
                                caseId={caseData.case_id}
                                evidenceItems={evidenceItems}
                                onEvidenceClick={handleEvidenceClick}
                                onNavigateToTask={(taskId) => handleNavigate('tasks', taskId)}
                                iocVersion={iocVersion}
                                onIocStatusChange={incrementIocVersion}
                                onAddAsCaseFact={handleAddAsCaseFact}
                            />
                        )}
                    </>
                )}
            </div>
        </div>

        {showExportDialog && caseId && caseData && (
            <ExportDialog
                caseID={caseId}
                caseNumber={caseData.case_number}
                onClose={() => setShowExportDialog(false)}
            />
        )}

        {reminderVisible && (
            <DocReminderModal
                minutesElapsed={minutesElapsed}
                onClose={() => {
                    setReminderVisible(false);
                    if (!activeTab.startsWith('evidence-notes-')) {
                        setActiveTab('notes');
                    }
                }}
                onPause={() => setReminderPaused(true)}
            />
        )}
        </>
    );
}
