import { useEffect, useState } from 'react';

/** How long a plain spinner is shown before any text, so a normal start does not flash a message. */
const MESSAGE_DELAY_MS = 600;

interface StartupScreenProps {
    /** The backend's startup phase: 'starting', 'opening', 'upgrading' or 'ready'. */
    phase: string;
}

/**
 * Shown while the backend reads the settings and opens the database. The
 * page must not ask "is this a first launch?" before that is done: the answer
 * would be yes for a user whose database is still being upgraded.
 */
export default function StartupScreen({ phase }: StartupScreenProps) {
    const [showMessage, setShowMessage] = useState(false);

    useEffect(() => {
        const timer = window.setTimeout(() => setShowMessage(true), MESSAGE_DELAY_MS);
        return () => window.clearTimeout(timer);
    }, []);

    const upgrading = phase === 'upgrading';
    const waiting = phase !== 'ready';

    return (
        <div className="flex flex-col items-center justify-center min-h-screen p-4 text-center" role="status" aria-live="polite">
            <div className="animate-spin rounded-full h-12 w-12 border-b-2 border-blue-400"></div>
            {upgrading && (
                <div className="mt-6 max-w-md space-y-2">
                    <p className="text-lg font-semibold">Upgrading your database...</p>
                    <p className="text-sm text-gray-400">
                        This version of dfnotes-go uses a newer database format. A snapshot of your
                        database is being saved next to it first, then the database is upgraded.
                    </p>
                    <p className="text-sm text-gray-400">
                        This can take a few minutes for a large database. Please keep dfnotes-go open
                        until the login page appears.
                    </p>
                </div>
            )}
            {!upgrading && waiting && showMessage && (
                <p className="mt-6 text-sm text-gray-400">Opening your database...</p>
            )}
        </div>
    );
}
