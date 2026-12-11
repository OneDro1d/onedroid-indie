package docs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The cite lock (testdata/product-cites.lock) holds, for every span a PRODUCT.md cite points at in a .go or .py file,
// the sha256 of the cited lines' text. A name check catches a named cite that drifts; the lock also catches a cite with
// no name (a bare `file.go:174`), which the name check can only test for its line existing: when the code moves, the
// locked text is no longer at the cited line, and the test says where it went. When a cited line is changed on purpose,
// check the cite still points at its code, then rewrite the lock with
//
//	UPDATE_CITE_LOCK=1 go test ./internal/docs -run TestProductCitesPointAtTheirCode
const citeLockPath = "internal/docs/testdata/product-cites.lock"

// spanKey names one cited span of a resolved file, as the lock keys it.
func spanKey(path string, s span) string {
	if s.from == s.to {
		return fmt.Sprintf("%s:%d", path, s.from)
	}
	return fmt.Sprintf("%s:%d-%d", path, s.from, s.to)
}

// spanHash is the sha256 of lines from..to (1-based, inclusive), joined with "\n".
func spanHash(src []string, from, to int) string {
	sum := sha256.Sum256([]byte(strings.Join(src[from-1:to], "\n")))
	return hex.EncodeToString(sum[:])
}

// windowsOf is every start line whose n lines hash to want.
func windowsOf(src []string, n int, want string) []int {
	var at []int
	for start := 1; start+n-1 <= len(src); start++ {
		if spanHash(src, start, start+n-1) == want {
			at = append(at, start)
		}
	}
	return at
}

// movedTo is where the text locked for a span of n lines now is: the one start line whose n lines hash to want, or 0
// when no window or more than one does.
func movedTo(src []string, n int, want string) int {
	if at := windowsOf(src, n, want); len(at) == 1 {
		return at[0]
	}
	return 0
}

// lockDiff is how the spans cited now differ from the lock: moved holds a span whose locked text now sits at exactly one
// other line (the cite must be re-pointed there), changed one whose text is no longer anywhere as it was, missing one
// the lock has no entry for, and stale a lock entry nothing cites.
type lockDiff struct {
	moved                   map[string]int
	ambiguous               map[string][]int // the locked text now sits at several other lines: no one place to re-point to
	changed, missing, stale []string
}

func compareLock(current, lock map[string]string, lines func(string) []string) lockDiff {
	d := lockDiff{moved: map[string]int{}, ambiguous: map[string][]int{}}
	keys := make([]string, 0, len(current))
	for k := range current {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		want, ok := lock[key]
		switch {
		case !ok:
			d.missing = append(d.missing, key)
		case want != current[key]:
			path, sp, _ := strings.Cut(key, ":")
			from, to, _ := strings.Cut(sp, "-")
			n := 1
			if to != "" {
				n = atoi(to) - atoi(from) + 1
			}
			switch at := windowsOf(lines(path), n, want); len(at) {
			case 0:
				d.changed = append(d.changed, key)
			case 1:
				d.moved[key] = at[0]
			default:
				d.ambiguous[key] = at
			}
		}
	}
	for key := range lock {
		if _, ok := current[key]; !ok {
			d.stale = append(d.stale, key)
		}
	}
	sort.Strings(d.stale)
	return d
}

// rewriteCiteLock writes the lock for the spans cited now, unless a locked span's text moved: that cite points at the
// wrong line now, and re-locking it would bless the drift, so it must be re-pointed first. Nothing is written then.
// It returns the spans whose text changed in place (re-locked, for the log).
func rewriteCiteLock(path string, current map[string]string, lines func(string) []string) ([]string, error) {
	old, err := readCiteLock(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	d := compareLock(current, old, lines)
	if len(d.moved)+len(d.ambiguous) > 0 {
		var b strings.Builder
		keys := make([]string, 0, len(d.moved))
		for k := range d.moved {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "\n  re-point %s to :%d", k, d.moved[k])
		}
		keys = keys[:0]
		for k := range d.ambiguous {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "\n  re-point %s: its text is now at %v", k, d.ambiguous[k])
		}
		return nil, fmt.Errorf("not rewriting the cite lock: %d cited span(s) moved:%s", len(d.moved)+len(d.ambiguous), b.String())
	}
	return d.changed, writeCiteLock(path, current)
}

func readCiteLock(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lock := map[string]string{}
	for i, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, sum, ok := strings.Cut(line, " ")
		if !ok || len(sum) != 64 {
			return nil, fmt.Errorf("%s:%d: want \"<file>:<span> <sha256>\"", path, i+1)
		}
		lock[key] = sum
	}
	return lock, nil
}

func writeCiteLock(path string, lock map[string]string) error {
	keys := make([]string, 0, len(lock))
	for k := range lock {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# The text of every span docs/PRODUCT.md cites in a .go or .py file, as sha256. See internal/docs/cites_test.go.\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s %s\n", k, lock[k])
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// A cite is a code reference in docs/PRODUCT.md such as internal/cli/auditcmd.go:654,
// askback.py:88, split.py:123 to :179, claude.go:128-132, or a continuation ":N" that
// means "same file as the previous cite". Tail forms ":N-M", "to :M" and ",N,M" extend it.
var (
	citeRe   = regexp.MustCompile(`([A-Za-z0-9_][A-Za-z0-9_./-]*\.[A-Za-z0-9]+)(?::(\d+))?|:(\d+)`)
	rangeRe  = regexp.MustCompile("^(?:-(\\d+)|`?\\s+to\\s+`?:(\\d+))")
	listRe   = regexp.MustCompile(`^,(\d+)(?:-(\d+))?`)
	trailRe  = regexp.MustCompile("[,\\s(]*`?$")
	nameRe   = regexp.MustCompile("`([^`\\n]+)`$")
	joinRe   = regexp.MustCompile(`(?:,\s*|\s+and\s+)$`)
	forAtRe  = regexp.MustCompile(`\b(?:for|at)\s+$`)
	afterRe  = regexp.MustCompile("^`?\\s*\\(\\s*`([^`\\n]+)`")
	identRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*(?:\(\))?$`)
	fileExts = map[string]bool{"go": true, "py": true, "md": true, "sh": true, "yml": true, "yaml": true, "json": true, "txt": true, "toml": true}
)

type span struct{ from, to int }

type cite struct {
	line  int
	file  string // as written, or the resolved path of the previous cite for a continuation
	cont  bool
	spans []span
	syms  []string // any of these on the cited lines satisfies the cite
}

func (c cite) String() string {
	var parts []string
	for _, s := range c.spans {
		if s.from == s.to {
			parts = append(parts, strconv.Itoa(s.from))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", s.from, s.to))
		}
	}
	return c.file + ":" + strings.Join(parts, ",")
}

// symbolOf turns a backticked word into the name to look for, or "" when it is not a name.
func symbolOf(w string) string {
	if !identRe.MatchString(w) {
		return ""
	}
	w = strings.TrimSuffix(w, "()")
	if i := strings.LastIndex(w, "."); i >= 0 {
		if fileExts[w[i+1:]] {
			return ""
		}
		w = w[i+1:]
	}
	return w
}

// namesBefore returns the name in backticks right before a cite, separated only by commas, spaces or an
// opening paren. A name that follows "for" or "at" belongs to the cite before it and counts for none.
// Names chained to it by a comma or "and" ("`A`, `B` and `C` (`x.go:1`, `:2`)") count too, because
// the first cite of such a list cannot say which one it means.
func namesBefore(prefix string) []string {
	s := trailRe.ReplaceAllString(prefix, "")
	var out []string
	for {
		m := nameRe.FindStringSubmatchIndex(s)
		if m == nil {
			return out
		}
		w := s[m[2]:m[3]]
		s = s[:m[0]]
		if len(out) == 0 && forAtRe.MatchString(s) {
			return nil
		}
		if n := symbolOf(w); n != "" {
			out = append(out, n)
		}
		if !joinRe.MatchString(s) {
			return out
		}
		s = joinRe.ReplaceAllString(s, "")
	}
}

func isWordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func hasWord(line, name string) bool {
	for i := 0; ; {
		j := strings.Index(line[i:], name)
		if j < 0 {
			return false
		}
		s, e := i+j, i+j+len(name)
		if (s == 0 || !isWordByte(line[s-1])) && (e == len(line) || !isWordByte(line[e])) {
			return true
		}
		i = s + 1
	}
}

// codePart returns the line without its trailing comment: `//` for Go, `#` for Python. A comment
// marker inside a string literal does not count. A line that is only a comment returns "", so a cite
// that lands on a doc comment (which in Go starts with the function's name) does not hold the name.
func codePart(line, ext string) string {
	var quote byte // the open string's delimiter, 0 outside one
	for i := 0; i < len(line); i++ {
		b := line[i]
		if quote != 0 {
			switch {
			case b == '\\' && quote != '`':
				i++
			case b == quote:
				quote = 0
			}
			continue
		}
		switch {
		case b == '"' || b == '\'' || (b == '`' && ext == ".go"):
			quote = b
		case ext == ".go" && b == '/' && i+1 < len(line) && (line[i+1] == '/' || line[i+1] == '*'):
			return line[:i]
		case ext == ".py" && b == '#':
			return line[:i]
		}
	}
	return line
}

// checkCite returns why a resolved cite is wrong, or nil. ext is the cited file's extension.
func checkCite(c cite, src []string, path, ext string) []string {
	var why []string
	for _, s := range c.spans {
		if s.from < 1 || s.to < s.from || s.to > len(src) {
			why = append(why, fmt.Sprintf("line is past the end of %s (%d lines)", path, len(src)))
		}
	}
	if len(why) > 0 {
		return why
	}
	// a span of blank lines cites nothing: register.py:295 and :336 had drifted onto blank lines and passed
	for _, s := range c.spans {
		blank := true
		for n := s.from; n <= s.to && blank; n++ {
			blank = strings.TrimSpace(src[n-1]) == ""
		}
		if blank {
			why = append(why, fmt.Sprintf("%s cites only blank lines", spanKey(path, s)))
		}
	}
	if len(why) > 0 || len(c.syms) == 0 {
		return why
	}
	// With a range or a list the symbol may be on any of the lines, but only in their code.
	for _, s := range c.spans {
		for n := s.from; n <= s.to; n++ {
			code := codePart(src[n-1], ext)
			for _, w := range c.syms {
				if hasWord(code, w) {
					return nil
				}
			}
		}
	}
	return []string{fmt.Sprintf("%q is not in the code of the cited line of %s", strings.Join(c.syms, " or "), path)}
}

// blankFences returns the text with every fenced code block replaced by empty lines.
func blankFences(text string) string {
	lines := strings.Split(text, "\n")
	in := false
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			in = !in
			lines[i] = ""
			continue
		}
		if in {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// parseCites finds every cite in text. Fenced blocks must already be blanked.
func parseCites(text string) []cite {
	var out []cite
	consumed := 0
	last := ""
	for _, m := range citeRe.FindAllStringSubmatchIndex(text, -1) {
		start, end := m[0], m[1]
		if start < consumed {
			continue
		}
		c := cite{line: 1 + strings.Count(text[:start], "\n")}
		var num string
		switch {
		case m[2] >= 0 && m[4] < 0:
			// A file named without a line: later continuations are about it.
			if fileExts[strings.ToLower(strings.TrimPrefix(filepath.Ext(text[m[2]:m[3]]), "."))] {
				last = text[m[2]:m[3]]
			}
			continue
		case m[2] >= 0:
			c.file = text[m[2]:m[3]]
			last = c.file
			num = text[m[4]:m[5]]
		default:
			if start > 0 && !strings.ContainsRune(" \t\n`(,;\"", rune(text[start-1])) {
				continue
			}
			c.cont, c.file = true, last
			num = text[m[6]:m[7]]
		}
		from := atoi(num)
		to := from
		if t := rangeRe.FindStringSubmatchIndex(text[end:]); t != nil {
			if t[2] >= 0 {
				to = atoi(text[end+t[2] : end+t[3]])
			} else {
				to = atoi(text[end+t[4] : end+t[5]])
			}
			end += t[1]
		}
		c.spans = []span{{from, to}}
		for {
			t := listRe.FindStringSubmatchIndex(text[end:])
			if t == nil {
				break
			}
			a := atoi(text[end+t[2] : end+t[3]])
			b := a
			if t[4] >= 0 {
				b = atoi(text[end+t[4] : end+t[5]])
			}
			c.spans = append(c.spans, span{a, b})
			end += t[1]
		}
		consumed = end
		if a := afterRe.FindStringSubmatch(text[end:]); a != nil {
			if w := symbolOf(a[1]); w != "" {
				c.syms = []string{w}
			}
		}
		if len(c.syms) == 0 {
			c.syms = namesBefore(text[:start])
		}
		out = append(out, c)
	}
	return out
}

func repoRoot(t *testing.T) string {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			t.Fatal("no go.mod above the test directory")
		}
		dir = up
	}
}

func repoFiles(t *testing.T, root string) []string {
	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestProductCitesPointAtTheirCode(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "docs", "PRODUCT.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := blankFences(strings.ReplaceAll(string(raw), "\r\n", "\n"))
	files := repoFiles(t, root)
	cache := map[string][]string{}
	lines := func(path string) []string {
		if l, ok := cache[path]; ok {
			return l
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		s := strings.ReplaceAll(string(b), "\r\n", "\n")
		s = strings.TrimSuffix(s, "\n")
		l := strings.Split(s, "\n")
		cache[path] = l
		return l
	}

	bad, checked := 0, 0
	current, citeOf := map[string]string{}, map[string]cite{}
	fail := func(c cite, why string) {
		bad++
		t.Errorf("PRODUCT.md:%d: %s: %s", c.line, c, why)
	}
	for _, c := range parseCites(text) {
		if c.cont && c.file == "" {
			fail(c, "continuation with no earlier file")
			continue
		}
		// every cite into a file type the repository holds is resolved and locked (.go, .py, and the .md skills it
		// cites); the name check reads only the code part of a .go or .py line. "127.0.0.1:8794" and the like are not
		// file cites: their "extension" is no file type.
		ext := strings.ToLower(filepath.Ext(c.file))
		if !fileExts[strings.TrimPrefix(ext, ".")] {
			continue
		}
		var hits []string
		for _, f := range files {
			if f == c.file || strings.HasSuffix(f, "/"+c.file) {
				hits = append(hits, f)
			}
		}
		if len(hits) != 1 {
			fail(c, fmt.Sprintf("file resolves to %d files %v", len(hits), hits))
			continue
		}
		path := hits[0]
		checked++
		whys := checkCite(c, lines(path), path, ext)
		for _, why := range whys {
			fail(c, why)
		}
		if len(whys) > 0 {
			continue // a span past the end has no text to lock
		}
		for _, s := range c.spans {
			key := spanKey(path, s)
			if _, seen := current[key]; !seen {
				current[key] = spanHash(lines(path), s.from, s.to)
				citeOf[key] = c
			}
		}
	}
	lockFile := filepath.Join(root, filepath.FromSlash(citeLockPath))
	if os.Getenv("UPDATE_CITE_LOCK") == "1" {
		if bad > 0 {
			t.Fatalf("not writing the cite lock: %d bad cites", bad)
		}
		changed, err := rewriteCiteLock(lockFile, current, lines)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range changed {
			t.Logf("re-locked, its text changed in place: %s", k)
		}
		t.Logf("wrote %s: %d spans", citeLockPath, len(current))
		return
	}
	lock, err := readCiteLock(lockFile)
	if err != nil {
		t.Fatalf("cite lock: %v", err)
	}
	d := compareLock(current, lock, lines)
	for _, key := range d.missing {
		fail(citeOf[key], key+" is not in the cite lock: check the cite points at its code, then UPDATE_CITE_LOCK=1")
	}
	for key, at := range d.moved {
		fail(citeOf[key], fmt.Sprintf("%s: the cited text moved to :%d", key, at))
	}
	for key, at := range d.ambiguous {
		fail(citeOf[key], fmt.Sprintf("%s: the cited text moved; it is now at %v", key, at))
	}
	for _, key := range d.changed {
		fail(citeOf[key], key+": the cited text changed since the cite lock was written")
	}
	for _, key := range d.stale {
		bad++
		t.Errorf("cite lock: %s is cited nowhere in PRODUCT.md any more: rewrite the lock", key)
	}
	if bad > 0 {
		t.Errorf("%d bad cites out of %d checked", bad, checked)
	}
}

// A blank line added above a function with a one-line doc comment moves the code down, so a cite to
// the old line now lands on the comment, which starts with the function's name. That must fail.
func TestCiteOnDocCommentAfterDriftIsCaught(t *testing.T) {
	before := []string{"package ui", "", "// Loopback reports whether host is local.", "func Loopback(host string) bool {", "}"}
	c := cite{file: "ui.go", spans: []span{{4, 4}}, syms: []string{"Loopback"}}
	if why := checkCite(c, before, "ui.go", ".go"); why != nil {
		t.Fatalf("cite to the func line should hold: %v", why)
	}
	after := append([]string{"package ui", "", ""}, before[2:]...)
	if why := checkCite(c, after, "ui.go", ".go"); why == nil {
		t.Fatal("after a blank line above the doc comment, the cite sits on the comment and passed; it must fail")
	}
	high := cite{file: "ui.go", spans: []span{{3, 3}}, syms: []string{"Loopback"}}
	if why := checkCite(high, before, "ui.go", ".go"); why == nil {
		t.Fatal("cite one line high, on the doc comment, passed; it must fail")
	}
	rng := cite{file: "ui.go", spans: []span{{3, 4}}, syms: []string{"Loopback"}}
	if why := checkCite(rng, before, "ui.go", ".go"); why != nil {
		t.Fatalf("a range over the comment and the func line should hold: %v", why)
	}
	py := []string{"# judge_claim decides one claim.", "def judge_claim(c):", "    pass"}
	if why := checkCite(cite{file: "j.py", spans: []span{{1, 1}}, syms: []string{"judge_claim"}}, py, "j.py", ".py"); why == nil {
		t.Fatal("a .py cite on a # comment passed; it must fail")
	}
}

// A bare cite (no name to look for) is held by the lock: when the code moves the locked text is no longer at the cited
// line, and movedTo finds where it went; text that occurs twice gives no single answer.
func TestCiteLockFindsWhereABareCitesTextMoved(t *testing.T) {
	src := []string{"package x", "", "func a() {", "\treturn 1", "}"}
	want := spanHash(src, 4, 4)
	moved := append([]string{"package x", "", "// new", "", "func a() {"}, src[3:]...)
	if spanHash(moved, 4, 4) == want {
		t.Fatal("the cited line still holds the locked text after the code moved")
	}
	if at := movedTo(moved, 1, want); at != 6 {
		t.Fatalf("movedTo = %d, want 6", at)
	}
	twice := append(append([]string{}, moved...), "\treturn 1")
	if at := movedTo(twice, 1, want); at != 0 {
		t.Fatalf("movedTo with the text twice = %d, want 0", at)
	}
	if at := movedTo(moved, 2, spanHash(src, 3, 4)); at != 5 {
		t.Fatalf("a two-line span moved: movedTo = %d, want 5", at)
	}
}

// Rewriting the lock must not bless a drift: when a locked bare cite's text moved, the rewrite refuses, names where to
// re-point it, and leaves the lock as it was. Text changed in place may be re-locked, and is listed.
func TestCiteLockRewriteRefusesAMovedBareCite(t *testing.T) {
	src := []string{"package x", "", "func a() {", "\treturn 1", "}"}
	lockFile := filepath.Join(t.TempDir(), "product-cites.lock")
	key := spanKey("x.go", span{4, 4})
	if err := writeCiteLock(lockFile, map[string]string{key: spanHash(src, 4, 4)}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(lockFile)

	moved := append([]string{"package x", "", "// new"}, src[2:]...) // "\treturn 1" is now line 5
	current := map[string]string{key: spanHash(moved, 4, 4)}
	_, err := rewriteCiteLock(lockFile, current, func(string) []string { return moved })
	if err == nil || !strings.Contains(err.Error(), "re-point x.go:4 to :5") {
		t.Fatalf("rewrite with a moved bare cite: err = %v, want a refusal naming re-point x.go:4 to :5", err)
	}
	if after, _ := os.ReadFile(lockFile); string(after) != string(before) {
		t.Fatal("the refused rewrite changed the lock")
	}

	twice := []string{"package x", "", "// new", "func a() {", "}", "func b() {", "\treturn 1", "\treturn 1", "}"}
	current = map[string]string{key: spanHash(twice, 4, 4)}
	_, err = rewriteCiteLock(lockFile, current, func(string) []string { return twice })
	if err == nil || !strings.Contains(err.Error(), "its text is now at [7 8]") {
		t.Fatalf("rewrite with the moved text at two lines: err = %v, want a refusal naming both", err)
	}
	if after, _ := os.ReadFile(lockFile); string(after) != string(before) {
		t.Fatal("the refused rewrite changed the lock")
	}

	edited := []string{"package x", "", "func a() {", "\treturn 2", "}"} // changed in place, found nowhere else
	current = map[string]string{key: spanHash(edited, 4, 4)}
	changed, err := rewriteCiteLock(lockFile, current, func(string) []string { return edited })
	if err != nil || len(changed) != 1 || changed[0] != key {
		t.Fatalf("rewrite with text changed in place: changed = %v, err = %v; want [%s], nil", changed, err, key)
	}
}

func TestCodePart(t *testing.T) {
	for _, tc := range []struct{ line, ext, want string }{
		{"// Loopback reports", ".go", ""},
		{"\t// Loopback reports", ".go", "\t"},
		{"x := Loopback(h) // Loopback", ".go", "x := Loopback(h) "},
		{`u := "http://x" // c`, ".go", `u := "http://x" `},
		{"r := `a//b` + f()", ".go", "r := `a//b` + f()"},
		{`q := '"' // c`, ".go", `q := '"' `},
		{`s := "a\"//b"`, ".go", `s := "a\"//b"`},
		{"x := 1 /* Loopback */", ".go", "x := 1 "},
		{"# judge_claim does", ".py", ""},
		{"def judge_claim(x):  # judge", ".py", "def judge_claim(x):  "},
		{`s = "#not" + 'a#b'`, ".py", `s = "#not" + 'a#b'`},
	} {
		if got := codePart(tc.line, tc.ext); got != tc.want {
			t.Errorf("codePart(%q, %s) = %q, want %q", tc.line, tc.ext, got, tc.want)
		}
	}
}
