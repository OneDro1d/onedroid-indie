// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// Patterns as bash and find read them. Each row was asked of bash 5 (case NAME in PATTERN) and, with a / in the name, of find's -path.
func TestFitsPatternAsTheShellReadsIt(t *testing.T) {
	for _, c := range []struct {
		pattern, name string
		slash, want   bool
	}{
		{"[!.]*", "me", false, true},
		{"[!m]*", "me", false, false},
		{"[^m]*", "me", false, false},
		{"[^x]*", "me", false, true},
		{".[!.]*", ".valor", false, true},
		{".[!v]*", ".valor", false, false},
		{"[[:alpha:]]*", "me", false, true},
		{"[[:digit:]]*", "me", false, false},
		{"[![:digit:]]*", "me", false, true},
		{"[[:digit:]m]e", "me", false, true},
		{"[]m]e", "me", false, true},
		{"[!]m]e", "me", false, false},
		{"[l-n]e", "me", false, true},
		{"[!l-n]e", "me", false, false},
		{"[n-l]e", "me", false, false},
		{"[m-]e", "me", false, true},
		{"[a-]e", "-e", false, true},
		{"[-a]e", "-e", false, true},
		{"[!-a]e", "Be", false, true},
		{"[!-a]e", "-e", false, false},
		{"[l-n-p]e", "oe", false, false},
		{"[l-n-p]e", "-e", false, true},
		{"[me", "[me", false, true},
		{"[me", "me", false, false},
		{"[!me", "[!me", false, true},
		{"[[:alpha:]", "[a", false, true},
		{"[[:alpha:]", "[m", false, false},
		{"[[:m]e", "me", false, true},
		{"[][m]e", "me", false, true},
		{`\[m]e`, "[m]e", false, true},
		{`[\]]e`, "]e", false, true},
		{`[\\]e`, `\e`, false, true},
		{`m\e`, "me", false, true},
		{"[a^]e", "^e", false, true},
		{"[a&&b]e", "&e", false, true},
		{"m.", "me", false, false},
		{"[m].", "me", false, false},
		{"[m]?", "me", false, true},
		{"[m]*", "m", false, true},
		{"[[:none:]]*", "me", false, false},
		{"[!x]*", "me/a", false, false},
		{"m[!x]a", "m/a", false, false},
		{"m[!x]a", "m/a", true, true},
		{"[m]*", "me/a", false, false},
		{"[m]*", "me/a", true, true},
		{"*/[!x]*/.valor", "/home/me/.valor", true, true},
		{"*/.[!v]*", "/home/me/.valor", true, false},
	} {
		if got := fitsPattern(c.pattern, c.name, c.slash); got != c.want {
			t.Errorf("%s and %s (slash %t): %t, want %t", c.pattern, c.name, c.slash, got, c.want)
		}
	}
}

// A pattern with fewer parts than our folder's path is the folder above ours that the shell makes of it, or itself.
func TestMatchedAbove(t *testing.T) {
	const ours = "/srv/.homes/me/.valor"
	for pattern, want := range map[string]string{
		"/srv/.h*/m?":     "/srv/.homes/me",
		"/srv/.[!x]*":     "/srv/.homes",
		"/*":              "/srv",
		"/s*/.homes/*":    "/srv/.homes/me",
		"/srv/*":          "/srv/*", // no dot in front
		"/srv/*/me":       "/srv/*/me",
		"/srv/[.]homes":   "/srv/[.]homes",
		"/x*/.homes/me":   "/x*/.homes/me",
		"/srv/.homes/x*":  "/srv/.homes/x*",
		"/srv/.homes/*/*": "/srv/.homes/*/*", // as deep as ours
	} {
		if got := matchedAbove(pattern, ours); got != want {
			t.Errorf("%s: %s, want %s", pattern, got, want)
		}
	}
}

// On a Mac the parts that are no pattern name a folder in any letters: /USERS/* is what stands in /Users.
func TestMatchedAboveWithoutACase(t *testing.T) {
	was := shellcmd.NamesHaveNoCase
	t.Cleanup(func() { shellcmd.NamesHaveNoCase = was })
	for noCase, want := range map[bool]string{false: "/USERS/*", true: "/Users/me"} {
		shellcmd.NamesHaveNoCase = noCase
		if got := matchedAbove("/USERS/*", "/Users/me/.valor"); got != want {
			t.Errorf("no case %t: %s, want %s", noCase, got, want)
		}
	}
}

// The rest of a pattern is not read again for each [ that nothing ends: 128 KB of them took minutes.
func TestManyOpenBrackets(t *testing.T) {
	for _, open := range []string{"[", "[:", "[[:a:]"} {
		pattern := strings.Repeat(open, 128*1024/len(open))
		start := time.Now()
		if fitsPattern(pattern, "me", false) {
			t.Errorf("%s: fits", open)
		}
		if took := time.Since(start); took > 20*time.Second {
			t.Errorf("%s: took %s", open, took)
		}
	}
}
