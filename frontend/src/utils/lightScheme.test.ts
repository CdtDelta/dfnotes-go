import { describe, expect, it } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

// Components use Tailwind status colors picked for dark backgrounds. index.css
// replaces each of them under data-scheme="light". This fails when a
// component starts using such a class that has no light rule yet, which would
// be hard to read in the default theme.

const SRC = join(__dirname, '..');

function tsxFiles(dir: string): string[] {
    return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
        const p = join(dir, e.name);
        if (e.isDirectory()) return tsxFiles(p);
        return e.name.endsWith('.tsx') ? [p] : [];
    });
}

const HUES = 'green|red|amber|yellow|blue|purple|violet|cyan|teal|orange|emerald|indigo|pink|sky|lime|rose|fuchsia';
const CLASS = new RegExp(`(?<![\\w:/-])((?:hover:)?(?:text|bg)-(?:${HUES})-\\d{3}(?:/\\d+)?)(?![\\w/-])`, 'g');

// Pale text that only ever sits on a solid badge or button.
const ON_SOLID = new Set([
    'text-green-100', 'text-blue-100', 'text-yellow-100', 'text-orange-100', 'text-amber-100', 'text-red-100',
]);

function needsLightRule(cls: string): boolean {
    const core = cls.replace(/^hover:/, '');
    const m = /^(text|bg)-([a-z]+)-(\d{3})(?:\/(\d+))?$/.exec(core);
    if (!m) return false;
    const [, kind, , shadeText, alpha] = m;
    const shade = Number(shadeText);
    if (kind === 'text') return shade <= 500 && !ON_SOLID.has(core);
    // Dark tints, and any see-through dark fill.
    return shade >= 900 || (shade >= 800 && alpha !== undefined) || core === 'bg-amber-800';
}

function selector(cls: string): string {
    const escaped = cls.replace(/:/g, '\\:').replace(/\//g, '\\/');
    return `[data-scheme="light"] .${escaped}${cls.startsWith('hover:') ? ':hover' : ''} {`;
}

describe('light scheme status colors', () => {
    const css = readFileSync(join(SRC, 'index.css'), 'utf8');
    const used = new Set<string>();
    for (const file of tsxFiles(SRC)) {
        for (const m of readFileSync(file, 'utf8').matchAll(CLASS)) used.add(m[1]);
    }

    it('finds the classes it is meant to guard', () => {
        expect(used.has('text-green-400')).toBe(true);
        expect(used.has('bg-red-900/50')).toBe(true);
    });

    it('has a light rule for every dark-background status color in use', () => {
        const missing = [...used].filter(needsLightRule).filter((c) => !css.includes(selector(c))).sort();
        expect(missing).toEqual([]);
    });
});
