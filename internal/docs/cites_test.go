package docs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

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
	fail := func(c cite, why string) {
		bad++
		t.Errorf("PRODUCT.md:%d: %s: %s", c.line, c, why)
	}
	for _, c := range parseCites(text) {
		if c.cont && c.file == "" {
			fail(c, "continuation with no earlier file")
			continue
		}
		ext := strings.ToLower(filepath.Ext(c.file))
		if ext != ".go" && ext != ".py" {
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
		for _, why := range checkCite(c, lines(path), path, ext) {
			fail(c, why)
		}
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
