package exportcheck

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// clean makes text taken from an export or a key file safe to print in a
// terminal, a dialog or a report: it replaces control characters, line
// breaks and the Unicode characters that reorder or hide text, and cuts the
// result to max characters. Everything the program prints that it did not
// write itself goes through here.
func clean(s string, max int) string {
	var b strings.Builder
	n := 0
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		s = s[size:]
		if n >= max {
			b.WriteString("...")
			break
		}
		n++
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteByte('?')
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), unicode.Is(unicode.Zl, r), unicode.Is(unicode.Zp, r), unicode.Is(unicode.Co, r):
			b.WriteByte('?')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
