import { describe, expect, it } from 'vitest';
import type { services } from '../../wailsjs/go/models';
import { renderNoteHtml } from './markdownToHtml';
import type { BlockIOC } from './iocTypes';

const item = (id: string, number: string, name: string, created: string) =>
    ({ evidence_item_id: id, item_number: number, name, created_at: created }) as services.EvidenceResponse;

const items = [
    item('id-2', 'E002', 'Laptop', '2026-01-20T09:00:00Z'),
    item('id-1', 'E001', 'Laptop', '2026-01-10T09:00:00Z'),
];

function render(content: string, committedAt: string | null = '2026-02-01T00:00:00Z'): HTMLElement {
    const host = document.createElement('div');
    host.innerHTML = renderNoteHtml(content, items, [], committedAt);
    return host;
}

describe('links in a committed note', () => {
    it('draws a link as text plus its address, with no anchor left', () => {
        const el = render('See [vendor advisory](http://example.test/x) today.');
        expect(el.querySelector('a')).toBeNull();
        expect(el.querySelector('[href]')).toBeNull();
        expect(el.textContent).toContain('See vendor advisory (http://example.test/x) today.');
    });

    it('keeps no address from a refused scheme', () => {
        for (const url of ['javascript:alert(1)', 'data:text/html,x', 'file:///etc/passwd']) {
            const el = render(`[click](${url})`);
            expect(el.querySelector('a')).toBeNull();
            expect(el.innerHTML).not.toContain(url.split(':')[0] + ':');
            expect(el.textContent).toContain('click (address not shown)');
        }
    });

    it('does not repeat an address that is already the text', () => {
        const el = render('<http://example.test/x>');
        expect(el.querySelector('a')).toBeNull();
        expect(el.textContent!.trim()).toBe('http://example.test/x');
    });

    it('still renders no raw HTML and loads no remote image', () => {
        const el = render('<a href="http://example.test">x</a> ![p](http://example.test/p.png)');
        expect(el.querySelector('a')).toBeNull();
        expect(el.querySelector('img')!.getAttribute('src')).toBe('');
    });
});

describe('evidence links in a committed note', () => {
    it('links an item number', () => {
        const el = render('Imaged [[E002]].');
        const link = el.querySelector('[data-evidence-id]')!;
        expect(link.getAttribute('data-evidence-id')).toBe('id-2');
        expect(link.textContent).toBe('E002: Laptop');
    });

    it('keeps a name link from before the second item existed', () => {
        const el = render('Imaged [[Laptop]].', '2026-01-15T00:00:00Z');
        expect(el.querySelector('[data-evidence-id]')!.getAttribute('data-evidence-id')).toBe('id-1');
    });

    it('flags a shared name and links nothing', () => {
        const el = render('Imaged [[Laptop]].');
        expect(el.querySelector('[data-evidence-id]')).toBeNull();
        const flag = el.querySelector('[data-evidence-ambiguous]')!;
        expect(flag.textContent).toBe('[[Laptop]]');
        expect(flag.getAttribute('title')).toContain('(E001, E002)');
    });

    it('shows the text as typed inside code', () => {
        const el = render('`[[Laptop]]` and `[[E001]]`');
        expect(el.querySelector('[data-evidence-ambiguous], [data-evidence-id]')).toBeNull();
        expect(el.textContent).toContain('[[Laptop]] and [[E001]]');
    });
});

describe('URL indicators are highlighted where the URL is shown', () => {
    const ioc = (value: string) =>
        ({ indicator_id: 'i-' + value, type: 'url', value, raw_value: value, status: 'detected' }) as unknown as BlockIOC;
    const marks = (content: string, values: string[]) => {
        const host = document.createElement('div');
        host.innerHTML = renderNoteHtml(content, [], values.map(ioc), null);
        return Array.from(host.querySelectorAll('.ioc-highlight')).map((e) => e.textContent);
    };

    it('in a code span, a code block, a link address and emphasis', () => {
        const url = 'http://example.test/x';
        expect(marks('`' + url + '`', [url])).toEqual([url]);
        expect(marks('```\nwget ' + url + '\n```', [url])).toEqual([url]);
        expect(marks('[advisory](' + url + ')', [url])).toEqual([url]);
        expect(marks('**' + url + '** and ~~' + url + '~~.', [url])).toEqual([url, url]);
    });
});
