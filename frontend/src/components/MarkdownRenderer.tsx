import { useState, useEffect, useMemo } from 'react';
import ReactMarkdown from 'react-markdown';
import {
    AMBIGUOUS_PREFIX,
    ATTACHMENT_PREFIX,
    EVIDENCE_PREFIX,
    previewImageUri,
    previewLinkUri,
    remarkGfmNoAutolink,
} from '../utils/markdownPreview';
import { GetAttachment } from '../../wailsjs/go/main/App';
import { services } from '../../wailsjs/go/models';
import { ambiguousNote, evidenceLabel, linkAddressSuffix, resolveEvidenceRef } from '../utils/evidenceLinks';

interface MarkdownRendererProps {
    content: string;
    caseId: string;
    evidenceItems?: services.EvidenceResponse[];
    onEvidenceClick?: (evidenceItemId: string) => void;
}

// Escape Markdown punctuation so text cannot break out of the link text.
const escapeMarkdown = (text: string): string => text.replace(/[\\`*_{}[\]()#+\-.!|~<>&]/g, '\\$&');

// Matches a fenced block or a code span first, so [[...]] inside code is left
// as typed, the way the committed card shows it.
const EVIDENCE_OR_CODE = /(```[\s\S]*?(?:```|$)|~~~[\s\S]*?(?:~~~|$)|`+[^`\n]*`+)|\[\[([^\]]+)\]\]/g;

// Replace [[E001]] or [[name]] with markdown links before rendering. Lookup
// and label come from evidenceLinks.ts, the same code the committed card
// uses. The preview has no commit time yet, so every current item counts.
function preprocessEvidenceLinks(
    content: string,
    evidenceItems: services.EvidenceResponse[]
): string {
    return content.replace(EVIDENCE_OR_CODE, (match, code: string | undefined, ref: string) => {
        if (code !== undefined) return match;
        const found = resolveEvidenceRef(ref, evidenceItems, null);
        if (found.kind === 'none') return match;
        if (found.kind === 'ambiguous') {
            return `[${escapeMarkdown(match)}](${AMBIGUOUS_PREFIX}${encodeURIComponent(ambiguousNote(found.items))})`;
        }
        return `[${escapeMarkdown(evidenceLabel(found.item))}](${EVIDENCE_PREFIX}${found.item.evidence_item_id})`;
    });
}

function decodeNote(encoded: string): string {
    try {
        return decodeURIComponent(encoded);
    } catch {
        return 'Matches more than one evidence item. Use the item number to link one.';
    }
}

// Plain text of a rendered link's children, to tell whether the address is
// already what the reader sees.
function childText(children: unknown): string {
    if (typeof children === 'string' || typeof children === 'number') return String(children);
    if (Array.isArray(children)) return children.map(childText).join('');
    if (children && typeof children === 'object' && 'props' in children) {
        return childText((children as { props: { children?: unknown } }).props.children);
    }
    return '';
}

function AttachmentImage({ src, caseId, alt }: { src: string; caseId: string; alt?: string }) {
    const [dataUrl, setDataUrl] = useState<string | null>(null);
    const attachmentId = src.replace('attachment:', '');

    useEffect(() => {
        GetAttachment(caseId, attachmentId)
            .then((resp) => {
                setDataUrl(`data:${resp.content_type};base64,${resp.data}`);
            })
            .catch(() => {});
    }, [caseId, attachmentId]);

    if (!dataUrl) {
        return <span className="text-xs text-gray-500 italic">Loading image...</span>;
    }
    return <img src={dataUrl} alt={alt || 'attachment'} className="max-w-full rounded" />;
}

export default function MarkdownRenderer({ content, caseId, evidenceItems, onEvidenceClick }: MarkdownRendererProps) {
    const processed = useMemo(
        () => preprocessEvidenceLinks(content, evidenceItems || []),
        [content, evidenceItems]
    );

    return (
        <ReactMarkdown
            remarkPlugins={[remarkGfmNoAutolink]}
            transformLinkUri={previewLinkUri}
            transformImageUri={previewImageUri}
            components={{
                // node is react-markdown's AST node; keep it out of the DOM.
                a: ({ node: _node, href, children, ...props }) => {
                    if (href?.startsWith(EVIDENCE_PREFIX)) {
                        const evidenceItemId = href.replace(EVIDENCE_PREFIX, '');
                        return (
                            <button
                                onClick={() => onEvidenceClick?.(evidenceItemId)}
                                className="text-blue-400 hover:text-blue-300 underline cursor-pointer"
                                {...(props as any)}
                            >
                                {children}
                            </button>
                        );
                    }
                    if (href?.startsWith(AMBIGUOUS_PREFIX)) {
                        return (
                            <span
                                className="underline decoration-dotted cursor-help"
                                title={decodeNote(href.slice(AMBIGUOUS_PREFIX.length))}
                            >
                                {children}
                            </span>
                        );
                    }
                    // No link from note text is drawn as a link. It shows as
                    // text followed by its address, matching the committed
                    // card. previewLinkUri returns '' for a refused URL.
                    return (
                        <>
                            <span title={props.title}>{children}</span>
                            {linkAddressSuffix(childText(children), href)}
                        </>
                    );
                },
                img: ({ node: _node, src, alt, ...props }) => {
                    if (src?.startsWith(ATTACHMENT_PREFIX)) {
                        return <AttachmentImage src={src} caseId={caseId} alt={alt} />;
                    }
                    return <img src={src} alt={alt} {...props} />;
                },
            }}
        >
            {processed}
        </ReactMarkdown>
    );
}
