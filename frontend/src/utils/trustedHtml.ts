/*
 * Note HTML reaches the page through one named Trusted Types policy. Where
 * the WebView supports Trusted Types, the policy lets the page's security
 * policy tell these two known writes (the inert parsing document and the
 * note card) apart from any other text-to-HTML write. Where it does not,
 * the string is passed through unchanged.
 */
interface NotePolicy {
    createHTML(input: string): string;
}

let policy: NotePolicy | null | undefined;

function notePolicy(): NotePolicy | null {
    if (policy !== undefined) return policy;
    policy = null;
    try {
        const factory = (globalThis as { trustedTypes?: { createPolicy(name: string, rules: { createHTML(s: string): string }): NotePolicy } }).trustedTypes;
        if (factory) policy = factory.createPolicy('dfnotes-note', { createHTML: (s) => s });
    } catch {
        policy = null;
    }
    return policy;
}

// The input must already be safe: micromark output with raw HTML off, or the
// serialized result of renderNoteHtml.
export function noteHtml(html: string): string {
    const p = notePolicy();
    return p ? p.createHTML(html) : html;
}
