// Package ticket finds the ticket key a commit belongs to. Order:
// the branch name, then the commit message, then the session's first prompt, then the PR
// title (the PR title only in `onedroid post`).
//
// The default pattern is [A-Z][A-Z0-9]+-\d+ with a deny list of look-alikes (UTF-8,
// SHA-256, ISO-8601, a name with a year ...), as the earlier JavaScript implementation of this
// logic did. A team adds patterns of its own in .github/valor.yml (ticket.patterns: e.g.
// PROJ-B28, or a long numeric id); they are tried beside the default, without the deny list. A team can
// also replace the default (ticket.pattern). GitHub's #n is opt-in, because GitHub appends
// (#145), the PR number, to a squash commit's subject.
//
// Privacy: a prompt is read for the patterns only. Its text is never kept or written; only
// the key found leaves this package.
package ticket

import (
	"regexp"
	"strings"
)

// DefaultPattern is the key pattern used when none is set.
const DefaultPattern = `[A-Z][A-Z0-9]+-\d+`

// maxKey bounds a key's length.
const maxKey = 64

// notATicket: words that look like a key and are not one.
var notATicket = regexp.MustCompile(`^(UTF|SHA|ISO|RFC|GPT|HTTP|HTTPS|TLS|SSL|AES|RSA|MD|CP|WIN|IPV|UTC|GMT|ECMA|ES|X|PEP|CVE|CWE|ADR|TBD|TODO|NOTE)-|-(19|20)\d\d$`)

var (
	defaultRe = regexp.MustCompile(`\b` + DefaultPattern + `\b`)
	// hashRe: #n not glued to a word, an HTML entity (&#123;) or a path.
	hashRe = regexp.MustCompile(`(?:^|[^\w&/#])(#\d+)\b`)
	// squashSuffix: GitHub's " (#145)" at the end of a squash commit's subject line.
	squashSuffix = regexp.MustCompile(`(?m)\s\(#\d+\)\s*$`)
	// keyChars: what a key may hold, so it fits a Valor line (no space, no '=').
	keyChars = regexp.MustCompile(`^[^\s=]+$`)
)

// Options steer the search.
type Options struct {
	// Pattern replaces the default pattern (and its deny list) when set.
	Pattern string
	// Extra patterns are tried beside the default (or Pattern), without the deny list.
	Extra []string
	// HashNumbers also takes GitHub's #n (opt-in: .github/valor.yml ticket.hash_numbers).
	HashNumbers bool
}

// Finder finds keys with one set of options.
type Finder struct {
	re     *regexp.Regexp
	custom bool
	extra  []*regexp.Regexp
	hash   bool
}

// New compiles the options. An unreadable pattern is left out (the default stays) and the
// error says which.
func New(o Options) (*Finder, error) {
	f := &Finder{re: defaultRe, hash: o.HashNumbers}
	var bad error
	if p := strings.TrimSpace(o.Pattern); p != "" {
		re, err := regexp.Compile(p)
		if err != nil {
			bad = err
		} else {
			f.re, f.custom = re, true
		}
	}
	for _, x := range o.Extra {
		if x = strings.TrimSpace(x); x == "" {
			continue
		}
		re, err := regexp.Compile(`\b(?:` + x + `)\b`)
		if err != nil {
			bad = err
			continue
		}
		f.extra = append(f.extra, re)
	}
	return f, bad
}

// Keys are the keys named in a text, in order.
func (f *Finder) Keys(text string) []string {
	if text == "" {
		return nil
	}
	type at struct {
		pos int
		key string
	}
	var found []at
	take := func(pos int, k string, deny bool) {
		if len(k) > maxKey {
			k = k[:maxKey]
		}
		if k == "" || !keyChars.MatchString(k) || (deny && notATicket.MatchString(k)) {
			return
		}
		found = append(found, at{pos, k})
	}
	for _, ix := range f.re.FindAllStringIndex(text, -1) {
		take(ix[0], text[ix[0]:ix[1]], !f.custom)
	}
	for _, re := range f.extra {
		for _, ix := range re.FindAllStringIndex(text, -1) {
			take(ix[0], text[ix[0]:ix[1]], false)
		}
	}
	if f.hash {
		clean := squashSuffix.ReplaceAllStringFunc(text, func(s string) string { return strings.Repeat(" ", len(s)) })
		for _, ix := range hashRe.FindAllStringSubmatchIndex(clean, -1) {
			take(ix[2], clean[ix[2]:ix[3]], false)
		}
	}
	// In the order they are named; at one position the longer key first.
	for i := 1; i < len(found); i++ {
		for j := i; j > 0 && (found[j].pos < found[j-1].pos || (found[j].pos == found[j-1].pos && len(found[j].key) > len(found[j-1].key))); j-- {
			found[j], found[j-1] = found[j-1], found[j]
		}
	}
	var out []string
	for i, a := range found {
		if i > 0 && found[i-1] == a {
			continue // the same key found by two patterns at one place
		}
		out = append(out, a.key)
	}
	return out
}

// Key is the first key in a text, or "".
func (f *Finder) Key(text string) string {
	if ks := f.Keys(text); len(ks) > 0 {
		return ks[0]
	}
	return ""
}

// From says where a key was found.
type From string

const (
	FromBranch  From = "branch"
	FromMessage From = "message"
	FromPrompt  From = "first prompt"
	FromPRTitle From = "PR title"
	FromNone    From = ""
)

// Of is the commit's key: the branch's first, else the message's first, else the key
// already found in the session's first prompt (promptKey; see the package comment).
func (f *Finder) Of(branch, message, promptKey string) (string, From) {
	if k := f.Key(branch); k != "" {
		return k, FromBranch
	}
	if k := f.Key(message); k != "" {
		return k, FromMessage
	}
	if promptKey != "" {
		return promptKey, FromPrompt
	}
	return "", FromNone
}
