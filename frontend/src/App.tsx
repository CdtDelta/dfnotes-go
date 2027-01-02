import { useCallback, useEffect, useRef, useState } from 'react';
import { HashRouter, Routes, Route } from 'react-router-dom';
import { EventsOn } from '../wailsjs/runtime/runtime';
import { CancelClose, CloseAfterFlush, LockSession, ReportActivity } from '../wailsjs/go/app/App';
import { flushAllDrafts } from './hooks/useNoteDraft';
import ConfirmDialog from './components/ConfirmDialog';
import Modal, { MODAL_BUTTON_PRIMARY } from './components/Modal';
import { AuthProvider, useAuth } from './context/AuthContext';
import { ThemeProvider } from './context/ThemeContext';
import StartupScreen from './components/StartupScreen';
import ThemePicker from './components/ThemePicker';
import HelpDialog from './components/HelpDialog';
import BackupNotification from './components/BackupNotification';
import SetupWizard from './pages/SetupWizard';
import DBMissingPage from './pages/DBMissingPage';
import LoginPage from './pages/LoginPage';
import DashboardPage from './pages/DashboardPage';
import CaseCreatePage from './pages/CaseCreatePage';
import CaseDetailPage from './pages/CaseDetailPage';
import SettingsPage from './pages/SettingsPage';

const ACTIVITY_REPORT_MS = 15000;

function AppRouter() {
    const { appState, sessionLocked, startupPhase, startupError } = useAuth();
    const [showThemePicker, setShowThemePicker] = useState(false);
    const [showHelpDialog, setShowHelpDialog] = useState(false);
    const [settingsOpen, setSettingsOpen] = useState(false);

    // Settings and the theme picker are only shown after login. A menu click
    // before that is ignored; remembering it would open the window by itself
    // right after login.
    const authenticatedRef = useRef(false);
    useEffect(() => {
        authenticatedRef.current = appState === 'authenticated';
        if (appState !== 'authenticated') {
            // Nothing opened in one session may still be open in the next.
            setSettingsOpen(false);
            setShowThemePicker(false);
            setLockDraftWarning(false);
            setQuitDraftWarning(false);
            setLockError('');
        }
    }, [appState]);

    // Lock. The backend wipes the keys and then says so; the page follows by
    // showing the login page, which unmounts everything that held case data.
    const [lockDraftWarning, setLockDraftWarning] = useState(false);
    const [lockError, setLockError] = useState('');

    const sessionLockedRef = useRef(sessionLocked);
    sessionLockedRef.current = sessionLocked;
    useEffect(() => {
        const cleanup = EventsOn('session:locked', (data: { reason?: string } | undefined) => {
            void sessionLockedRef.current(data?.reason ?? 'manual');
        });
        return cleanup;
    }, []);

    const lockNow = useCallback(async () => {
        setLockDraftWarning(false);
        try {
            await LockSession();
        } catch (err: unknown) {
            setLockError(err instanceof Error ? err.message : String(err));
        }
    }, []);

    useEffect(() => {
        const cleanup = EventsOn('menu:lock-app', () => {
            if (!authenticatedRef.current) return;
            // Save every open editor first, so a lock never costs typed text.
            void flushAllDrafts().then((saved) => {
                if (saved) {
                    void lockNow();
                } else {
                    setLockDraftWarning(true);
                }
            });
        });
        return cleanup;
    }, [lockNow]);

    // Closing the window or File > Quit. The backend holds the close back
    // and asks here first, so text typed in the last few seconds is saved as
    // a draft. If it cannot be saved the user decides.
    const [quitDraftWarning, setQuitDraftWarning] = useState(false);
    useEffect(() => {
        const cleanup = EventsOn('app:before-close', () => {
            void flushAllDrafts().then((saved) => {
                if (saved) {
                    void CloseAfterFlush();
                } else {
                    void CancelClose();
                    setQuitDraftWarning(true);
                }
            });
        });
        return cleanup;
    }, []);

    // Tell the backend there is someone here, at most every 15 seconds. The
    // idle timer itself runs in the backend.
    useEffect(() => {
        if (appState !== 'authenticated') return;
        let last = 0;
        const report = () => {
            const now = Date.now();
            if (now - last < ACTIVITY_REPORT_MS) return;
            last = now;
            ReportActivity().catch(() => {});
        };
        const events = ['keydown', 'mousedown', 'mousemove', 'wheel', 'touchstart'] as const;
        events.forEach((e) => window.addEventListener(e, report, { passive: true }));
        return () => events.forEach((e) => window.removeEventListener(e, report));
    }, [appState]);

    useEffect(() => {
        const cleanup = EventsOn('menu:settings', () => {
            if (authenticatedRef.current) setSettingsOpen(true);
        });
        return cleanup;
    }, []);

    useEffect(() => {
        const cleanup = EventsOn('menu:theme', () => {
            if (authenticatedRef.current) setShowThemePicker(true);
        });
        return cleanup;
    }, []);

    useEffect(() => {
        const cleanup = EventsOn('menu:user-guide', () => setShowHelpDialog(true));
        return cleanup;
    }, []);

    if (appState === 'loading') {
        return <StartupScreen phase={startupPhase} />;
    }

    if (appState === 'startup-error') {
        return (
            <div className="min-h-screen flex items-center justify-center p-4">
                <div className="w-full max-w-md space-y-4">
                    <h1 className="text-lg font-semibold">dfnotes-go could not start</h1>
                    <p className="text-sm text-gray-400">
                        The database could not be checked. Nothing was changed. Close dfnotes-go and
                        start it again; if this keeps happening, the message below says why.
                    </p>
                    <p className="text-sm font-mono break-all bg-gray-800 border border-gray-700 rounded-lg p-3">
                        {startupError}
                    </p>
                    <button
                        onClick={() => window.location.reload()}
                        className="w-full px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded text-sm font-medium transition-colors"
                    >
                        Try Again
                    </button>
                </div>
            </div>
        );
    }

    if (appState === 'setup') {
        return <SetupWizard />;
    }

    if (appState === 'db-missing') {
        return <DBMissingPage />;
    }

    if (appState === 'login') {
        return <LoginPage />;
    }

    return (
        <HashRouter>
            <BackupNotification />
            {showThemePicker && <ThemePicker onClose={() => setShowThemePicker(false)} />}
            {showHelpDialog && <HelpDialog onClose={() => setShowHelpDialog(false)} />}
            {settingsOpen && <SettingsPage onClose={() => setSettingsOpen(false)} />}
            {lockDraftWarning && (
                <ConfirmDialog
                    title="Draft not saved"
                    message="Unsaved note text could not be saved as a draft. If you lock now, text typed since the last draft save is lost."
                    confirmLabel="Lock anyway"
                    cancelLabel="Stay unlocked"
                    destructive
                    onConfirm={lockNow}
                    onCancel={() => setLockDraftWarning(false)}
                />
            )}
            {quitDraftWarning && (
                <ConfirmDialog
                    title="Draft not saved"
                    message="Unsaved note text could not be saved as a draft. If you quit now, text typed since the last draft save is lost."
                    confirmLabel="Quit anyway"
                    cancelLabel="Stay"
                    destructive
                    onConfirm={() => { void CloseAfterFlush(); }}
                    onCancel={() => setQuitDraftWarning(false)}
                />
            )}
            {lockError && (
                <Modal title="Cannot lock yet" onClose={() => setLockError('')}>
                    <p className="text-sm mb-4">{lockError}</p>
                    <button className={MODAL_BUTTON_PRIMARY} onClick={() => setLockError('')}>OK</button>
                </Modal>
            )}
            <Routes>
                <Route path="/" element={<DashboardPage />} />
                <Route path="/cases/new" element={<CaseCreatePage />} />
                <Route path="/cases/:caseId" element={<CaseDetailPage />} />
            </Routes>
        </HashRouter>
    );
}

export default function App() {
    return (
        <ThemeProvider>
            <AuthProvider>
                <AppRouter />
            </AuthProvider>
        </ThemeProvider>
    );
}
