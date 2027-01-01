import { createContext, useContext, useEffect, useState, useCallback, ReactNode } from 'react';
import { GetConfig, SaveConfig } from '../../wailsjs/go/app/App';
import { DEFAULT_THEME, THEMES, lightThemes } from '../themes';

interface ThemeContextValue {
    activeTheme: string;
    setTheme: (key: string) => void;
}

const ThemeContext = createContext<ThemeContextValue>({
    activeTheme: DEFAULT_THEME,
    setTheme: () => {},
});

export function useTheme() {
    return useContext(ThemeContext);
}

function applyTheme(key: string) {
    const theme = THEMES.find((t) => t.key === key) ?? THEMES.find((t) => t.key === DEFAULT_THEME) ?? THEMES[0];
    const root = document.documentElement;
    Object.entries(theme.vars).forEach(([prop, value]) => {
        root.style.setProperty(prop, value as string);
    });
    const scheme = lightThemes.has(theme.key) ? 'light' : 'dark';
    root.style.setProperty('--color-scheme', scheme);
    // index.css keys its light-theme status colors on this attribute.
    root.dataset.scheme = scheme;
}

export function ThemeProvider({ children }: { children: ReactNode }) {
    const [activeTheme, setActiveTheme] = useState(DEFAULT_THEME);

    useEffect(() => {
        GetConfig()
            .then((cfg) => {
                const key = cfg.theme || DEFAULT_THEME;
                setActiveTheme(key);
                applyTheme(key);
            })
            .catch(() => {
                applyTheme(DEFAULT_THEME);
            });
    }, []);

    const setTheme = useCallback((key: string) => {
        setActiveTheme(key);
        applyTheme(key);
        GetConfig()
            .then((cfg) => SaveConfig({ ...cfg, theme: key }))
            .catch(() => {});
    }, []);

    return (
        <ThemeContext.Provider value={{ activeTheme, setTheme }}>
            {children}
        </ThemeContext.Provider>
    );
}
