import { describe, expect, it } from 'vitest';
import type { services } from '../../wailsjs/go/models';
import { linkAddressSuffix, resolveEvidenceRef } from './evidenceLinks';

const item = (id: string, number: string, name: string, created: string) =>
    ({ evidence_item_id: id, item_number: number, name, created_at: created }) as services.EvidenceResponse;

const first = item('a', 'E001', 'Laptop', '2026-01-10T09:00:00Z');
const second = item('b', 'E002', 'Laptop', '2026-01-20T09:00:00Z');
const phone = item('c', 'E003', 'Phone', '2026-01-21T09:00:00Z');
// Newest first on purpose: no result may depend on list order.
const items = [phone, second, first];

describe('resolveEvidenceRef', () => {
    it('links an item number whatever the commit time', () => {
        const r = resolveEvidenceRef(' e002 ', items, '2026-01-01T00:00:00Z');
        expect(r).toEqual({ kind: 'item', item: second });
    });

    it('links a unique name', () => {
        expect(resolveEvidenceRef('phone', items, null)).toEqual({ kind: 'item', item: phone });
    });

    it('keeps the link of a note committed before a second item took the name', () => {
        const r = resolveEvidenceRef('Laptop', items, '2026-01-15T00:00:00Z');
        expect(r).toEqual({ kind: 'item', item: first });
    });

    it('does not pick when two items with the name existed at commit time', () => {
        const r = resolveEvidenceRef('Laptop', items, '2026-02-01T00:00:00Z');
        expect(r.kind).toBe('ambiguous');
        expect(resolveEvidenceRef('Laptop', [first, second], '2026-02-01T00:00:00Z').kind).toBe('ambiguous');
    });

    it('treats the preview (no commit time) as now', () => {
        expect(resolveEvidenceRef('Laptop', items, null).kind).toBe('ambiguous');
    });

    it('does not link a name that did not exist yet', () => {
        expect(resolveEvidenceRef('Phone', items, '2026-01-15T00:00:00Z')).toEqual({ kind: 'none' });
    });

    it('compares times as instants, not as text', () => {
        // 10:30+02:00 is 08:30Z, before the 09:00Z item, though it sorts after it as text.
        expect(resolveEvidenceRef('Laptop', [first], '2026-01-10T10:30:00+02:00')).toEqual({ kind: 'none' });
        expect(resolveEvidenceRef('Laptop', [first], '2026-01-10T09:00:00.000Z')).toEqual({ kind: 'item', item: first });
    });

    it('never excludes an item over a time it cannot read', () => {
        const odd = item('d', 'E004', 'Laptop', 'not a time');
        expect(resolveEvidenceRef('Laptop', [first, odd], '2026-01-15T00:00:00Z').kind).toBe('ambiguous');
        expect(resolveEvidenceRef('Laptop', [first, second], 'not a time').kind).toBe('ambiguous');
    });

    it('does not pick between two items that share an item number', () => {
        const dup = item('e', 'E001', 'Other', '2026-01-11T09:00:00Z');
        expect(resolveEvidenceRef('E001', [first, dup], null).kind).toBe('ambiguous');
    });
});

describe('linkAddressSuffix', () => {
    it('shows the address, says when it was refused, and does not repeat it', () => {
        expect(linkAddressSuffix('advisory', 'http://example.test/x')).toBe(' (http://example.test/x)');
        expect(linkAddressSuffix('click', '')).toBe(' (address not shown)');
        expect(linkAddressSuffix('http://example.test/x', 'http://example.test/x')).toBe('');
        expect(linkAddressSuffix('plain', undefined)).toBe('');
    });
});
