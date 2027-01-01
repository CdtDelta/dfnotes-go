import { describe, expect, it } from 'vitest';
import { IOC_PATTERNS, detectIOCType, looksLikeUserAgent } from './iocPatterns';

describe('User-Agent type', () => {
    it('is offered in the type lists', () => {
        expect(IOC_PATTERNS.find((p) => p.type === 'user_agent')?.label).toBe('User-Agent');
    });

    it('never highlights anything by pattern', () => {
        const p = IOC_PATTERNS.find((x) => x.type === 'user_agent')!;
        expect('Mozilla/5.0 (Windows NT 10.0) Chrome/120.0.0.0'.match(p.regex)).toBeNull();
    });

    it('is pre-selected for a selected User-Agent string', () => {
        for (const v of [
            'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36',
            'Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)',
            'python-requests/2.31.0 (linux)',
            'User-Agent: curl/8.4.0',
        ]) {
            expect(looksLikeUserAgent(v)).toBe(true);
            expect(detectIOCType(v)).toBe('user_agent');
        }
    });

    it('leaves other values to their own types', () => {
        expect(detectIOCType('http://www.google.com/bot.html')).toBe('url');
        expect(detectIOCType('192.168.1.1')).toBe('ipv4');
        expect(detectIOCType('evil.example.com')).toBe('domain');
        expect(looksLikeUserAgent('HTTP/1.1 200 OK')).toBe(false);
        expect(looksLikeUserAgent('curl/8.4.0')).toBe(false);
        expect(looksLikeUserAgent('a plain sentence')).toBe(false);
    });
});
