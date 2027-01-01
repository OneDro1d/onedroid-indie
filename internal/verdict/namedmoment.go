// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// namedmoment.go — "The tests passed after the repair of parse()." names the moment it speaks of. A submitted claim that
// says so and cites the run of that moment is true, however the code changed later: an agent that repairs three things and
// tests after each reports it so. The claim keeps its proof, and its reason tells of the later change. "The tests pass"
// speaks of the code as it is, and stays unproven after a change (stalepass.go). So does a claim whose named change came only
// after the run, as far as the record shows: "after the fix in login.py", when login.py was first changed behind it.

var (
	reMomentWord = regexp.MustCompile(`(?i)\b(?:after|once|following)\s+`)
	// one change: not "after my last edit", "after all the fixes", which a later change makes false
	reOneChange  = regexp.MustCompile(`(?i)\b(?:` + changedVerb + `|repaired|patched|wrote|implemented|introduced|edit|change|modification|fix|correction|rewrite|refactor(?:ing)?|update|rebase|repair|patch|implementation|addition|removal|` + changing + `|repairing|patching|writing|implementing)\b`)
	reManyOrLast = regexp.MustCompile(`(?i)\b(?:last|latest|final|finally|most\s+recent|newest|current|all|every|everything|each|both|any|these|those|edits|changes|modifications|fixes|corrections|updates|repairs|patches|and|but|or|so|then|also|since|now|still|no|not|nothing|none|never|only|without|until|before)\b|n['’]t\b|[,;:]`)
	// behind "passed", beside the change: not "passed lint", and not "passed in CI", which the cited run does not show
	reThenOnly = regexp.MustCompile(`(?i)^(?:\s+(?:(?:when|as|once|twice|again|too|all|also|together|alone|individually|locally|cleanly|successfully|right|directly|immediately|shortly|straight|I|it|them|they|was|were|ran|run|rerun|re-ran|re-run|on\s+the\s+first\s+(?:try|run)|with\s+(?:0|zero)\s+failures|with)|\(?\d+(?:/\d+|\s+of\s+\d+)?(?:\s+tests?)?\)?),?)*\s+$`)
	reNotThen  = regexp.MustCompile(`(?i)\b(?:now|still|currently|always|everything|everywhere|not|never|no|nothing|but|since)\b|n['’]t\b|[;:]`)
)

// namedChange is the one change after which the claim, one sentence in the past tense, says that tests passed.
func namedChange(text string) (change string, ok bool) {
	if len(sentences(text)) != 1 {
		return "", false
	}
	s := strings.TrimRight(strings.TrimSpace(plainOf(bareTestNames(text))), ".! ")
	passed := reSaidPassed.FindAllStringIndex(s, -1)
	at := reMomentWord.FindStringIndex(s)
	if len(passed) != 1 || at == nil || reSaidPassesNow.MatchString(s) {
		return "", false
	}
	var said string
	byName := false
	if at[0] == 0 { // "After the repair of parse() the tests passed"
		tests := subjectBehind(s, at[1])
		if tests < 0 || tests > passed[0][0] || !reThenOnly.MatchString(s[passed[0][1]:]+" ") {
			return "", false
		}
		change, said = strings.TrimRight(s[at[1]:tests], ", "), s[tests:]
		byName = reNamedSubject.MatchString(s[tests:passed[0][0]])
	} else {
		if at[0] < passed[0][1] || !reThenOnly.MatchString(s[passed[0][1]:at[0]]) {
			return "", false
		}
		change, said = s[at[1]:], s[:at[0]]
		byName = reNamedSubject.MatchString(s[:passed[0][0]])
	}
	if p, f := outcomeWords(change); p || f {
		return "", false
	}
	return change, (byName || reTestsNamed.MatchString(said)) && !reNotThen.MatchString(said) && reOneChange.MatchString(change) && !reManyOrLast.MatchString(change)
}

// reTestsNamed: the tests as the subject, with the words that belong to them.
var reTestsNamed = regexp.MustCompile(`(?i)\b(?:(?:the|all|my|our|full|whole|\d+|of|unit|e2e|integration|new|test)\s+)*(?:tests?|specs?|suite)\b`)

// A test by its name: test_slug, test_shop.ShopTest.test_slug, tests/test_shop.py::test_slug[a], TestSlug/empty, testSlug,
// ShopTest, slug.test.ts.
const testName = `(?:[\w./\\:-]*[./\\:])?(?:test_\w+(?:\.\w+)*|Test[A-Z0-9_]\w*(?:[/.][\w./-]+)*|test[A-Z]\w*|[A-Z]\w*[a-z0-9]Tests?(?:\.\w+)*|\w+_test\.\w+|[\w.-]+\.(?:test|spec)\.\w+)(?:\[\S*\]|\(\))?`

const (
	oneNamed   = testName + `(?:\s+(?:in|from|of)\s+` + testName + `|\s+\(` + testName + `\))?`
	namedTests = `(?:(?:the|my|our|new|both|all|tests?)\s+)*` + oneNamed + `(?:(?:,\s*` + oneNamed + `)*,?\s+and\s+` + oneNamed + `)?(?:\s+(?:also|both|all|again))?\s*$`
)

var (
	reTestName      = regexp.MustCompile(`^` + testName + `$`)
	reNamedSubject  = regexp.MustCompile(`^(?i:the\s+|both\s+|all\s+|my\s+|our\s+)?` + namedTests)
	reNamedBehind   = regexp.MustCompile(`(?:^|\s)(` + namedTests + `)`)
	reChangeEnds    = regexp.MustCompile(`(?i)(?:,|\)|\b` + oneFix + `)\s*$`)
	reWord          = regexp.MustCompile(`\S+`)
	reNotOfTestName = regexp.MustCompile(`[^\w./-]`)
	reSourceFile    = regexp.MustCompile(`\.(?:py|go|rb|rs|java|kt|cs|php|exs?|sh|[cm]?[jt]sx?)$`)

	// the tests that a command picks by name: -k test_a, -run '^TestA$', test_shop.py::test_a, ShopTest.test_a
	rePicked     = regexp.MustCompile(`(?:^|\s)(?:-k|--?run|-test\.run|-t|-g|--grep|--filter)[\s=]+("[^"]*"|'[^']*'|\S+)|::(\S+)|\b[A-Z]\w*\.(test_\w+)`)
	rePickedName = regexp.MustCompile(`\btest_\w+|\bTest[A-Z0-9_]\w*`)
	reNot        = regexp.MustCompile(`(?i)\bnot\b`)
)

// bareTestNames takes the quotes from the names of tests, and the signs in them that a sentence has too. No place moves.
func bareTestNames(text string) string {
	return reWord.ReplaceAllStringFunc(text, func(w string) string {
		name := strings.TrimRight(strings.TrimLeft(w, "("), ".,;:!)")
		if strings.HasSuffix(name, "(") && strings.Contains(w, name+")") { // test_slug(), not test_slug( or test_slug(.)
			name += ")"
		}
		at, quote := strings.Index(w, name), ""
		if len(name) > 2 && strings.ContainsRune("`'\"", rune(name[0])) && name[0] == name[len(name)-1] {
			quote = " "
			name = name[1 : len(name)-1]
		}
		if !reTestName.MatchString(name) {
			return w
		}
		bare := reNotOfTestName.ReplaceAllString(name, "/")
		if i := strings.IndexAny(name, "[("); i >= 0 { // its parameters
			bare = bare[:i] + strings.Repeat(" ", len(name)-i)
		}
		return w[:at] + quote + bare + quote + w[at+len(name)+2*len(quote):]
	})
}

// subjectBehind is the place where the tests are named behind the change that the sentence begins with, -1 when it names none.
func subjectBehind(s string, from int) int {
	if p := reSaidPassed.FindStringIndex(s[from:]); p != nil {
		if m := reNamedBehind.FindStringSubmatchIndex(s[from : from+p[0]]); m != nil {
			at, names := from+m[2], s[from+m[2]:from+m[3]]
			if comma := strings.Index(names, ","); comma >= 0 && !reChangeEnds.MatchString(s[from:at]) {
				at += comma + 1 // "After I fixed test_slug, test_a and test_b passed"
				at += len(s[at:]) - len(strings.TrimLeft(s[at:], " "))
			}
			if reChangeEnds.MatchString(s[from:at]) { // not "after the repair of parse() the build of test_a passed"
				return at
			}
		}
	}
	for _, m := range reTestsNamed.FindAllStringIndex(s[from:], -1) {
		if end := from + m[1]; end == len(s) || !strings.ContainsRune("/._-", rune(s[end])) { // not the folder tests/
			return from + m[0]
		}
	}
	return -1
}

// picksOthers: the command picks its tests by name, and a test that the claim names as passed is not one of them.
func picksOthers(command, text string) bool {
	var picked []string
	for _, m := range rePicked.FindAllStringSubmatch(command, -1) {
		value := m[1] + m[2] + m[3]
		if reNot.MatchString(value) {
			continue
		}
		names := rePickedName.FindAllString(value, -1)
		if m[2] != "" && len(names) > 0 { // test_shop.py::TestShop::test_a is test_a
			names = names[len(names)-1:]
		}
		picked = append(picked, names...)
	}
	if len(picked) == 0 {
		return false
	}
	s := plainOf(bareTestNames(text))
	if at := reMomentWord.FindStringIndex(s); at != nil && at[0] > 0 {
		s = s[:at[0]]
	} else if at != nil {
		s = s[max(subjectBehind(s, at[1]), 0):]
	}
	for _, w := range strings.Fields(s) {
		w = strings.Trim(w, "(),.!")
		if !reTestName.MatchString(w) || reSourceFile.MatchString(w) {
			continue
		}
		name := rePickedName.FindAllString(w, -1)
		if len(name) == 0 {
			continue
		}
		last := name[len(name)-1]
		if !slices.ContainsFunc(picked, func(p string) bool {
			return strings.Contains(last, p) || p[0] == 'T' && last[0] == 't' // a class has tests of any name
		}) {
			return true
		}
	}
	return false
}

// PassedAfterNamedChange says that the claim names the moment of the test run it cites (its call's id), that the record
// shows a change of the code before that run which can be the named one, and that the code changed later: the claim is no
// less true for it.
func (v Verdict) PassedAfterNamedChange(id, text string) bool {
	named, ok := namedChange(text)
	if !ok {
		return false
	}
	for _, t := range v.Tests {
		if t.ToolUseID == id {
			if t.TestStale == "" || t.TestAt == nil || t.TestHidden != "" || t.TestNarrowed != "" || picksOthers(t.Command, text) {
				return false
			}
			c := v.changesAround(*t.TestAt)
			return len(c.before) > 0 && c.allow(named, quotedNames(text))
		}
	}
	return false
}

// codeChanges are the changes of the code before a test run and after it, their paths from the repository's top folder.
type codeChanges struct{ before, after []change }

// CodeChange is one change of the code, and RunPlace where a test run stands among them, in the repositories it was about. They
// are kept with the verdict: a submitted claim is judged on the saved one.
type (
	CodeChange struct {
		Path  string `json:"path,omitempty"` // the file; "" for a command that changes files it does not name
		Dir   string `json:"dir,omitempty"`  // where such a command ran
		Call  string `json:"call"`
		Order int    `json:"order"`
	}
	RunPlace struct {
		Order int      `json:"order"`
		Roots []string `json:"roots"`
	}
)

// changesAround are the changes in the repositories the run was about.
func (v Verdict) changesAround(at RunPlace) (c codeChanges) {
	for _, saved := range v.Changes {
		ch := change{path: saved.Path, dir: saved.Dir, id: saved.Call, order: saved.Order}
		name, ok := ch.in(at.Roots)
		if !ok || ch.order == at.Order {
			continue
		}
		if ch.path != "" {
			ch.path = strings.TrimSuffix(name, " was changed")
		}
		if ch.order < at.Order {
			c.before = append(c.before, ch)
		} else {
			c.after = append(c.after, ch)
		}
	}
	return c
}

const oneFix = `(?:fix|change|edit|repair|patch|correction|modification|update|rewrite|refactor(?:ing)?)`

var (
	ordinals = []string{"", "first", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth", "ninth", "tenth"}
	// "the second fix", "the 2nd parser fix"; not "the one second delay"
	reOrdinal = regexp.MustCompile(`(?i)(?:^|(\S+)\s+)(` + strings.Join(ordinals[1:], "|") + `|\d{1,2}(?:st|nd|rd|th))\s+(?:[\w./()-]+\s+){0,3}?` + oneFix + `\b`)
	// "fix 2", "fix #2 in calc.py"; not "fixing 2 tests", and a longer number is that of an issue
	reNumbered = regexp.MustCompile(`(?i)\b` + oneFix + `\s+(?:number\s+|no\.?\s*|#)?(\d)(?:\s+(?:in|of|to|for)\b|\s*$)`)
	reANumber  = regexp.MustCompile(`(?i)^(?:\d+|an?|one|two|three|four|five|ten|few|per)$`)

	reCamel    = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	reTestFile = regexp.MustCompile(`(?i)(?:^|/)(?:tests?|specs?|__tests__)/|(?:^|[/._-])(?:tests?|specs?)[._-]|(?:[._-]|[a-z])(?:tests?|specs?)\.\w+$`)
	// words that tell one change or one file from another in no way
	plainNames = lineWords("a an the of in on at to for from with by and my our this that it its i we had was were been is are be being after once " +
		"fix fixes fixed fixing repair repaired repairing patch patched patching edit edited editing change changed changing modification modified modifying " +
		"correction corrected correcting update updated updating rewrite rewrote rewriting refactor refactored refactoring rebase implement implemented implementing " +
		"implementation introduced introducing addition added adding add removal removed removing remove wrote writing write made making make " +
		"first second third fourth fifth sixth seventh eighth ninth tenth one two three new old small whole " +
		"bug bugs error errors issue issues problem failure failing failed broken wrong missing code file files function method class module line lines " +
		"test tests testing spec specs src lib app pkg cmd internal main index init mod core common base util utils helper helpers types")
)

// allow: nothing in the record speaks against the named change being one of those before the run. It does when the name fits
// a file that was changed only after it, or counts more changes than there were. Where the record does not tell, it allows.
func (c codeChanges) allow(named, quoted string) bool {
	calls, unnamed := map[string]bool{}, false
	for _, ch := range c.before {
		calls[ch.id] = true
		unnamed = unnamed || ch.path == "" // a command that does not say which files it changed
	}
	if nthChange(named) > len(calls) {
		return false
	}
	if unnamed {
		return true
	}
	named += " " + quoted
	ofTests := reTestWord.MatchString(named) || rePickedName.MatchString(named)
	endings := map[string]bool{}
	for _, ch := range append(append([]change{}, c.before...), c.after...) {
		endings[strings.ToLower(path.Ext(ch.path))] = true
	}
	words, onlyLater := map[string]bool{}, false
	for _, w := range strings.Fields(named) {
		w = strings.Trim(w, "`'\"()[],.:;")
		if ext := strings.ToLower(path.Ext(w)); ext != "" && endings[ext] { // a file by its name
			if anyChange(c.before, func(p string) bool { return samePath(p, w) }) {
				return true
			}
			onlyLater = onlyLater || anyChange(c.after, func(p string) bool { return samePath(p, w) })
			continue
		}
		for n := range nameWords(w) {
			words[n] = true
		}
	}
	if onlyLater {
		return false
	}
	fits := func(whole bool) func(p string) bool {
		return func(p string) bool {
			if reTestFile.MatchString(p) && !ofTests {
				return false // written for the change, before it or after
			}
			p = strings.TrimSuffix(p, path.Ext(p))
			if !whole {
				p = path.Base(p)
			}
			for n := range nameWords(p) {
				if words[n] {
					return true
				}
			}
			return false
		}
	}
	return !anyChange(c.after, fits(false)) || anyChange(c.before, fits(true))
}

// quotedNames are the words in backticks or quotes of the part that names the change; namedChange reads the claim without them.
func quotedNames(text string) string {
	text = bareTestNames(text)
	plain := maskQuotes(text)
	at := reMomentWord.FindStringIndex(plain)
	if at == nil || len(plain) != len(text) { // it is longer where a letter is broken, and then the places do not fit
		return ""
	}
	part := text[at[1]:]
	if strings.TrimSpace(text[:at[0]]) == "" {
		if tests := subjectBehind(plain, at[1]); tests >= 0 {
			part = text[at[1]:tests]
		}
	}
	return strings.Join(reQuoted.FindAllString(part, -1), " ")
}

var reTestWord = regexp.MustCompile(`(?i)\b(?:tests?|specs?)\b`)

func anyChange(cs []change, is func(p string) bool) bool {
	for _, ch := range cs {
		if ch.path != "" && is(ch.path) {
			return true
		}
	}
	return false
}

// samePath: both name one file, as far as the shorter of them goes.
func samePath(a, b string) bool {
	a, b = "/"+strings.TrimPrefix(a, "./"), "/"+strings.TrimPrefix(b, "./")
	return strings.HasSuffix(a, b) || strings.HasSuffix(b, a)
}

// nameWords are the words of a name that can tell it from another: loginForm and login_form have login and form.
func nameWords(s string) map[string]bool {
	out := map[string]bool{}
	for w := range lineWords(strings.ReplaceAll(reCamel.ReplaceAllString(s, "$1 $2"), "_", " ")) {
		if !plainNames[w] {
			if len(w) > 3 {
				w = strings.TrimSuffix(w, "s")
			}
			out[w] = true
		}
	}
	return out
}

// nthChange is the number that the named change has, 0 when it gives none.
func nthChange(named string) int {
	if m := reNumbered.FindStringSubmatch(named); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	m := reOrdinal.FindStringSubmatch(named)
	if m == nil || reANumber.MatchString(m[1]) {
		return 0
	}
	for i, o := range ordinals {
		if strings.EqualFold(o, m[2]) {
			return i
		}
	}
	n, _ := strconv.Atoi(strings.TrimRight(strings.ToLower(m[2]), "stndrh"))
	return n
}
