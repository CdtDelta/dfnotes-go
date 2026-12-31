import { services } from '../../wailsjs/go/models';

/*
 * Resolves the text inside [[...]] to an evidence item. Used by both the
 * committed card (markdownToHtml.ts) and the editor preview
 * (MarkdownRenderer.tsx) so the two can never disagree.
 *
 * An item number match wins. Otherwise the text is matched against item
 * names, counting only items that existed when the note was committed
 * (asOf); the preview passes null, meaning now. When more than one item
 * matches, nothing is picked: the caller shows the text as typed with a flag.
 * No result ever depends on list order.
 */
export type EvidenceRef =
    | { kind: 'none' }
    | { kind: 'item'; item: services.EvidenceResponse }
    | { kind: 'ambiguous'; items: services.EvidenceResponse[] };

// Timestamps are compared as instants, never as strings. A value that does
// not parse is treated as unknown, and an unknown time never excludes an item.
function instant(value: string | null | undefined): number | null {
    if (!value) return null;
    const ms = Date.parse(value);
    return Number.isNaN(ms) ? null : ms;
}

function existedBy(item: services.EvidenceResponse, asOf: number | null): boolean {
    if (asOf === null) return true;
    const created = instant(item.created_at);
    return created === null || created <= asOf;
}

function pick(matches: services.EvidenceResponse[]): EvidenceRef {
    if (matches.length === 0) return { kind: 'none' };
    if (matches.length === 1) return { kind: 'item', item: matches[0] };
    return { kind: 'ambiguous', items: matches };
}

export function resolveEvidenceRef(
    ref: string,
    evidenceItems: services.EvidenceResponse[],
    asOf: string | null,
): EvidenceRef {
    const wanted = ref.trim().toLowerCase();
    if (!wanted) return { kind: 'none' };

    const byNumber = evidenceItems.filter((e) => e.item_number.toLowerCase() === wanted);
    if (byNumber.length > 0) return pick(byNumber);

    const at = instant(asOf);
    return pick(evidenceItems.filter((e) => e.name.toLowerCase() === wanted && existedBy(e, at)));
}

export function evidenceLabel(item: services.EvidenceResponse): string {
    return `${item.item_number}: ${item.name}`;
}

export function ambiguousNote(items: services.EvidenceResponse[]): string {
    // Sorted so the note reads the same whatever order the list arrived in.
    const numbers = items
        .map((e) => e.item_number)
        .sort((a, b) => a.localeCompare(b, undefined, { numeric: true }))
        .join(', ');
    return `Matches more than one evidence item (${numbers}). Use the item number to link one.`;
}

// Text shown after a link so the reader sees where it points. Empty when the
// link text already is the address.
export function linkAddressSuffix(text: string, href: string | null | undefined): string {
    if (href === null || href === undefined) return '';
    if (href === '') return ' (address not shown)';
    return text.trim() === href ? '' : ` (${href})`;
}
