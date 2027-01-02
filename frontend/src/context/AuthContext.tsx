import { createContext, useContext, useEffect, useState, ReactNode } from 'react';
import { CheckFirstLaunch, GetStartupStatus, GetUserInfo } from '../../wailsjs/go/app/App';
import { services } from '../../wailsjs/go/models';

type AppState = 'loading' | 'setup' | 'login' | 'authenticated' | 'db-missing' | 'startup-error';

/** How often the wait screen asks the backend whether startup has finished. */
const STARTUP_POLL_MS = 250;

interface AuthContextType {
    appState: AppState;
    user: services.LoginResponse | null;
    loginScreenInfo: services.LoginScreenInfo | null;
    missingPath: string;
    /** The backend's startup phase while appState is 'loading': 'starting', 'opening', 'upgrading' or 'ready'. */
    startupPhase: string;
    /** Why the app could not work out what to show at startup; set with appState 'startup-error'. */
    startupError: string;
    setAuthenticated: (user: services.LoginResponse) => void;
    setSetupComplete: (user: services.LoginResponse) => void;
    resetToLogin: () => Promise<void>;
    /** Why the login page is showing after a lock: 'manual', 'idle' or ''. */
    lockReason: string;
    /** The backend has locked the session: drop the user and show the login page. */
    sessionLocked: (reason: string) => Promise<void>;
}

const AuthContext = createContext<AuthContextType | undefined>(undefined);

export function AuthProvider({ children }: { children: ReactNode }) {
    const [appState, setAppState] = useState<AppState>('loading');
    const [user, setUser] = useState<services.LoginResponse | null>(null);
    const [loginScreenInfo, setLoginScreenInfo] = useState<services.LoginScreenInfo | null>(null);
    const [missingPath, setMissingPath] = useState('');
    const [startupPhase, setStartupPhase] = useState('starting');
    const [startupError, setStartupError] = useState('');
    const [lockReason, setLockReason] = useState('');

    const fetchLoginInfo = async () => {
        try {
            setLoginScreenInfo(await GetUserInfo());
        } catch {
            // Login screen renders without user info if the DB is unavailable
        }
    };

    useEffect(() => {
        let cancelled = false;

        // The backend opens the database beside the page, and an upgrade can
        // take minutes. Nothing is asked of it until it says it is ready;
        // until then the wait screen shows what it is doing.
        const waitForStartup = async () => {
            for (;;) {
                let phase = 'ready';
                try {
                    phase = await GetStartupStatus();
                } catch {
                    // Without a status to wait on, go on: CheckFirstLaunch
                    // waits for startup itself.
                }
                if (cancelled) return;
                setStartupPhase(phase);
                if (phase === 'ready') return;
                await new Promise((resolve) => window.setTimeout(resolve, STARTUP_POLL_MS));
                if (cancelled) return;
            }
        };

        const start = async () => {
            await waitForStartup();
            if (cancelled) return;
            try {
                const isFirstLaunch = await CheckFirstLaunch();
                if (cancelled) return;
                if (isFirstLaunch) {
                    setAppState('setup');
                } else {
                    await fetchLoginInfo();
                    if (cancelled) return;
                    setAppState('login');
                }
            } catch (err: unknown) {
                if (cancelled) return;
                const msg = String(err);
                if (msg.includes('database file not found')) {
                    const afterAt = msg.split(' at ')[1] ?? '';
                    setMissingPath(afterAt.split(' --')[0].trim());
                    setAppState('db-missing');
                } else {
                    // Not the setup wizard: an error here does not mean there
                    // is no database, and the wizard would offer to create a
                    // new one beside a database that exists.
                    setStartupError(msg);
                    setAppState('startup-error');
                }
            }
        };
        void start();
        return () => {
            cancelled = true;
        };
    }, []);

    const setAuthenticated = (loginUser: services.LoginResponse) => {
        setLockReason('');
        setUser(loginUser);
        setAppState('authenticated');
    };

    const setSetupComplete = (loginUser: services.LoginResponse) => {
        setUser(loginUser);
        setAppState('authenticated');
    };

    const resetToLogin = async () => {
        setUser(null);
        setAppState('loading');
        await fetchLoginInfo();
        setAppState('login');
    };

    const sessionLocked = async (reason: string) => {
        setLockReason(reason);
        await resetToLogin();
    };

    return (
        <AuthContext.Provider value={{ appState, user, loginScreenInfo, missingPath, startupPhase, startupError, setAuthenticated, setSetupComplete, resetToLogin, lockReason, sessionLocked }}>
            {children}
        </AuthContext.Provider>
    );
}

export function useAuth() {
    const ctx = useContext(AuthContext);
    if (!ctx) throw new Error('useAuth must be inside AuthProvider');
    return ctx;
}
