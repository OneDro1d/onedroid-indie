// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path"
	"regexp"
	"strings"
	"sync"
)

// fitsPattern: name is like this pattern of a shell, or of find's -name and -path. Go's filepath.Match reads the sets of a shell otherwise: [!x] is one
// of two letters to it, and [[:alpha:]] and []x] are mistakes. slash: * and ? and a set stand for a / too, as in find's -path.
func fitsPattern(pattern, name string, slash bool) bool {
	if !slash && !strings.Contains(pattern, "[") {
		ok, _ := path.Match(pattern, name) // not filepath.Match: on Windows a \ is no escape to it
		return ok
	}
	re, known := patternsRead.Load(pattern)
	if !known {
		re, _ = patternsRead.LoadOrStore(pattern, [2]*regexp.Regexp{patternRegexp(pattern, false), patternRegexp(pattern, true)})
	}
	which := re.([2]*regexp.Regexp)[0]
	if slash {
		which = re.([2]*regexp.Regexp)[1]
	}
	return which != nil && which.MatchString(name)
}

var patternsRead sync.Map // pattern: how it is read without and with a / in its signs

// mostOpen: behind so many [ without an end each further one is taken for that letter, since the rest of the pattern is read for each.
const mostOpen = 100

// patternRegexp is the pattern as a regular expression, or nil when it fits nothing (a range that ends before it begins, a class nobody knows).
func patternRegexp(pattern string, slash bool) *regexp.Regexp {
	one := `[^/]`
	if slash {
		one = `.`
	}
	var b strings.Builder
	b.WriteString(`(?s)^`)
	last, open := strings.LastIndexByte(pattern, ']'), 0 // where the last set may end, and how many [ had no end
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; {
		case c == '*':
			b.WriteString(one + `*`)
		case c == '?':
			b.WriteString(one)
		case c == '\\' && i+1 < len(pattern):
			i++
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		case c == '[' && i < last && open < mostOpen:
			set, n := patternSet(pattern[i:], slash)
			if n == 1 {
				open++
			}
			b.WriteString(set)
			i += n - 1
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	b.WriteString(`$`)
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}

// patternSet reads the set that s begins with, and how long it is. A [ that no ] ends is that letter.
func patternSet(s string, slash bool) (set string, n int) {
	var b strings.Builder
	b.WriteString(`[`)
	i := 1
	if i < len(s) && (s[i] == '!' || s[i] == '^') {
		b.WriteString(`^`)
		if !slash {
			b.WriteString(`/`)
		}
		i++
	}
	for first := true; i < len(s); first = false {
		switch c := s[i]; {
		case c == ']' && !first:
			return b.String() + `]`, i + 1
		case c == '[' && i+1 < len(s) && s[i+1] == ':' && strings.Contains(s[i+2:min(i+12, len(s))], ":]"): // the longest name is xdigit
			end := i + 2 + strings.Index(s[i+2:], ":]") + 2
			b.WriteString(s[i:end])
			i = end
		case c == '-' && !first: // a range, or that letter at the end
			b.WriteString(`-`)
			i++
		default:
			if c == '\\' && i+1 < len(s) {
				i++
			}
			if strings.IndexByte(`\]-[^&~`, s[i]) >= 0 {
				b.WriteString(`\`)
			}
			b.WriteByte(s[i])
			i++
		}
	}
	return `\[`, 1
}
