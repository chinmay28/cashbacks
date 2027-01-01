package merchant

import (
	"strings"
	"unicode"
)

// Normalize reduces a merchant name to the form names are matched on: lower
// case, apostrophes dropped, every other run of characters that are not
// letters or digits turned into one space, ends trimmed. "Macy's" and "MACYS"
// both give "macys".
func Normalize(name string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r == '\'' || r == '’' || r == '‘' || r == '`':
			// Dropped, so that a possessive joins its word.
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		default:
			space = true
		}
	}
	return b.String()
}

// NormalizeDomain reduces a site host to the form domains are matched on:
// lower case, no port, no leading "www.".
func NormalizeDomain(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if i := strings.LastIndexByte(host, ':'); i >= 0 && !strings.Contains(host[i:], "]") {
		host = host[:i]
	}
	host = strings.TrimSuffix(host, ".")
	return strings.TrimPrefix(host, "www.")
}

// Slug turns a name into lower-case words joined by hyphens, for a link.
func Slug(name string) string {
	return strings.ReplaceAll(Normalize(name), " ", "-")
}
