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
