package ioc

import "testing"

func urlsIn(content string) []string {
	var out []string
	for _, m := range DetectIOCs(content) {
		if m.Type == IOCTypeURL {
			out = append(out, m.Value)
		}
	}
	return out
}

func TestDetectIOCs_URLDropsSurroundingPunctuation(t *testing.T) {
	cases := []struct {
		content string
		want    []string
	}{
		{"[vendor advisory](http://example.test/x)", []string{"http://example.test/x"}},
		{"See http://example.test/a.", []string{"http://example.test/a"}},
		{"(see http://example.test/a, and https://example.test/b)", []string{"http://example.test/a", "https://example.test/b"}},
		{"**http://example.test/bold**", []string{"http://example.test/bold"}},
		{"*http://example.test/em* and ~~http://example.test/s~~ and see http://example.test/u_", []string{"http://example.test/em", "http://example.test/s", "http://example.test/u"}},
		{"Is it http://example.test/q?x=1? Yes: http://example.test/y!", []string{"http://example.test/q?x=1", "http://example.test/y"}},
		{"[ref]: [http://example.test/r]", []string{"http://example.test/r"}},
		{"ends a list (http://example.test/z).", []string{"http://example.test/z"}},
		{"<http://example.test/auto>", []string{"http://example.test/auto"}},
		// Code spans and code blocks: the backticks are not part of the URL.
		{"`http://example.test/code`", []string{"http://example.test/code"}},
		{"``http://example.test/two`` then `curl http://example.test/arg`", []string{"http://example.test/two", "http://example.test/arg"}},
		{"```\nwget http://example.test/block\n```", []string{"http://example.test/block"}},
		{"```\nhttp://example.test/last```", []string{"http://example.test/last"}},
		{"`http://example.test/c`.", []string{"http://example.test/c"}},
		{"**`http://example.test/bc`** and ~~http://example.test/st~~", []string{"http://example.test/bc", "http://example.test/st"}},
		{"***http://example.test/bi***, __http://example.test/u__", []string{"http://example.test/bi"}},
		{"| http://example.test/cell | x |", []string{"http://example.test/cell"}},
		{"> http://example.test/quote", []string{"http://example.test/quote"}},
		{"![alt](http://example.test/img.png \"title\")", []string{"http://example.test/img.png"}},
		// Links with no space between them are separate URLs.
		{"[a](http://one.test/x)[b](http://two.test/y)", []string{"http://one.test/x", "http://two.test/y"}},
		{"[http://a.test/x](http://a.test/x)", []string{"http://a.test/x"}},
		{"[http://a.test/x](http://b.test/y)", []string{"http://a.test/x", "http://b.test/y"}},
		{"(http://one.test/x)(http://two.test/y)", []string{"http://one.test/x", "http://two.test/y"}},
		// A URL carried inside another URL is still one URL.
		{"http://example.test/r?u=http://other.test/p", []string{"http://example.test/r?u=http://other.test/p"}},
		// Typographic punctuation from pasted text.
		{"\u201chttp://example.test/q\u201d and \u2018http://example.test/s\u2019.", []string{"http://example.test/q", "http://example.test/s"}},
		{"see http://example.test/e\u2026 or http://example.test/f\u3002", []string{"http://example.test/e", "http://example.test/f"}},
		{"http://example.test/caf\u00e9", []string{"http://example.test/caf\u00e9"}},
		// Nothing after the scheme is not a URL.
		{"starts with http://... or https://", nil},
		{"http://[::1]:8080/x", []string{"http://[::1]:8080/x"}},
		// Brackets that belong to the URL stay.
		{"https://en.wikipedia.org/wiki/Foo_(bar)", []string{"https://en.wikipedia.org/wiki/Foo_(bar)"}},
		{"(https://en.wikipedia.org/wiki/Foo_(bar))", []string{"https://en.wikipedia.org/wiki/Foo_(bar)"}},
		{"http://example.test/a[1]/b{2}", []string{"http://example.test/a[1]/b{2}"}},
		// Punctuation inside the URL stays.
		{"http://example.test/a.b,c;d:e/f_g~h", []string{"http://example.test/a.b,c;d:e/f_g~h"}},
		{"ftp://example.test/file.txt", []string{"ftp://example.test/file.txt"}},
	}
	for _, c := range cases {
		got := urlsIn(c.content)
		if len(got) != len(c.want) {
			t.Errorf("%q: got %q, want %q", c.content, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%q: got %q, want %q", c.content, got, c.want)
			}
		}
	}
}

// The domain inside a URL is still not reported a second time as a domain.
func TestDetectIOCs_TrimmedURLStillSuppressesItsDomain(t *testing.T) {
	for _, m := range DetectIOCs("[x](http://example.test/x) and see http://other.test.") {
		if m.Type == IOCTypeDomain {
			t.Errorf("domain %q reported beside its URL", m.Value)
		}
	}
}
