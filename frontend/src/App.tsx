import { useEffect, useRef, useState } from 'react';
import { HashRouter, Routes, Route } from 'react-router-dom';
import { EventsOn } from '../wailsjs/runtime/runtime';
import { AuthProvider, useAuth } from './context/AuthContext';
import { ThemeProvider } from './context/ThemeContext';
import LoadingSpinner from './components/LoadingSpinner';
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

function AppRouter() {
    const { appState } = useAuth();
    const [showThemePicker, setShowThemePicker] = useState(false);
    const [showHelpDialog, setShowHelpDialog] = useState(false);
    const [settingsOpen, setSettingsOpen] = useState(false);

    // Settings and the theme picker are only shown after login. A menu click
    // before that is ignored; remembering it would open the window by itself
    // right after login.
    const authenticatedRef = useRef(false);
    useEffect(() => {
        authenticatedRef.current = appState === 'authenticated';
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
        return <LoadingSpinner />;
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
