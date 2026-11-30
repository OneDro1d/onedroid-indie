package attrib

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/transcript"
)

// ---------- which worktree a path is in ----------

// Resolver maps a path to the checkout (a repository's main worktree or a linked one) it is
// in, by the file system: the nearest folder upwards holding a .git entry. Answers are
// NormPath'd and cached per folder. Paths under Claude Code's own home are neutral.
type Resolver struct {
	cache   map[string]string
	real    map[string]string // a path as the file system takes it -> its real path (symlinks resolved)
	byInput map[string]string // a path as given (NormPath) -> its answer, before any resolving
	neutral []string
	// Exists reports whether a .git entry is in a folder (a test can replace it).
	Exists func(dir string) bool
}

// NewResolver builds a resolver; neutral are folders whose paths name no repository (Claude
// Code's home and $CLAUDE_CONFIG_DIR, by default).
func NewResolver(neutral ...string) *Resolver {
	r := &Resolver{cache: map[string]string{}, real: map[string]string{}, byInput: map[string]string{}, Exists: hasGit}
	if len(neutral) == 0 {
		if d := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); d != "" {
			neutral = append(neutral, d)
		}
		if h, err := os.UserHomeDir(); err == nil {
			neutral = append(neutral, filepath.Join(h, ".claude"))
		}
	}
	for _, n := range neutral {
		if n = NormPath(n); n != "" {
			r.neutral = append(r.neutral, n)
		}
	}
	return r
}

// remote: on Windows, a path that is a network (UNC) name, \\host\share or //host/share. The
// path pattern finds such strings in any text (a regex "\\p", a "//" comment, "\\n\\n"), and
// asking the file system about one is a network lookup that blocks for seconds (measured
// 5.7 to 6.0 s each on the laptop, 2026-10-23), past any time budget. Valor never asks: a
// repository on a network share is not attributed by path.
func remote(p string) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	p = strings.TrimSpace(p)
	return len(p) >= 2 && (p[0] == '\\' || p[0] == '/') && (p[1] == '\\' || p[1] == '/')
}

func hasGit(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// osPath turns a path as a transcript writes it into one the file system takes: on Windows a
// Git Bash drive (/c/x) becomes C:/x.
func osPath(p string) string {
	p = strings.TrimSpace(p)
	if runtime.GOOS == "windows" {
		p = strings.ReplaceAll(p, `\`, "/")
		if m := reBashDrive.FindStringSubmatch(strings.ToLower(p)); m != nil && len(p) >= 3 {
			p = strings.ToUpper(m[1]) + ":/" + p[3:]
		}
	}
	return filepath.Clean(filepath.FromSlash(p))
}

// Worktree is the checkout a path is in (NormPath of its top folder), or "".
func (r *Resolver) Worktree(p string) string {
	if strings.TrimSpace(p) == "" {
		return ""
	}
	n := NormPath(p)
	if v, ok := r.byInput[n]; ok {
		return v
	}
	for _, z := range r.neutral {
		if under(n, z) {
			return ""
		}
	}
	dir := osPath(p)
	if remote(p) || remote(dir) {
		return ""
	}
	// Walk up from where the path really is: a link inside a repository that points outside it
	// is not that repository, and a link from anywhere into a repository's folder is.
	dir = r.realPath(dir)
	if rn := NormPath(dir); rn != n {
		for _, z := range r.neutral {
			if under(rn, z) {
				return ""
			}
		}
	}
	var walked []string
	found := ""
	for i := 0; i < 64; i++ {
		key := NormPath(dir)
		if v, ok := r.cache[key]; ok {
			found = v
			break
		}
		walked = append(walked, key)
		if r.Exists(dir) {
			// dir is the real folder (realPath above), as git prints the checkout's top: a path
			// through a symbolic link (macOS /tmp and /var, a linked ~/code) names the same owner.
			found = key
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	for _, w := range walked {
		r.cache[w] = found
	}
	r.byInput[n] = found
	return found
}

// shortName says whether a path's last name may be a Windows short (8.3) name, as in C:\Users\RUNNER~1: not a link,
// yet git prints the folder by its long name, which EvalSymlinks gives.
func shortName(p string) bool {
	return runtime.GOOS == "windows" && strings.Contains(filepath.Base(p), "~")
}

// realPath is dir with its symbolic links resolved. A path that does not exist (a file not yet
// written) keeps its missing tail under its deepest existing folder, resolved. Answers are
// cached per path, so the folders of many files cost one lookup each.
func (r *Resolver) realPath(dir string) string {
	key := dir // osPath'd already: cleaned, the file system's form
	if v, ok := r.real[key]; ok {
		return v
	}
	out := dir
	if parent := filepath.Dir(dir); parent != dir {
		// One lstat per new path; its folders are resolved once and cached.
		out = filepath.Join(r.realPath(parent), filepath.Base(dir))
		if fi, err := os.Lstat(out); err == nil && (fi.Mode()&os.ModeSymlink != 0 || shortName(out)) {
			if real, err := filepath.EvalSymlinks(out); err == nil {
				out = real
			}
		}
	}
	r.real[key] = out
	return out
}

// ---------- the paths a tool call names, and whether it edits ----------

var (
	// An absolute path in a string: a drive (C:\ or C:/), or a slash after a delimiter (any
	// Unix root, so /tmp, /var, /mnt and /Volumes too).
	reAnyAbs = regexp.MustCompile("(?i)(?:\\b[a-z]:[\\\\/]|(?:^|[\\s\"'=(:])/)[^\\s\"'`;|&<>(){}\\[\\],]*")
	reURL    = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://\S*`)
	// git -C <folder> with a relative folder, resolved against the session's cwd.
	reGitC = regexp.MustCompile(`\bgit\s+(?:-[a-z]\s+\S+\s+)*-C\s+("[^"]+"|'[^']+'|\S+)`)
	// An absolute path in quotes, taken whole: a quoted path may hold spaces.
	reQuotedAbs = regexp.MustCompile(`(?i)"((?:[a-z]:[\\/]|/)[^"]*)"|'((?:[a-z]:[\\/]|/)[^']*)'`)
)

// pathFields: the tools that name their paths in fields of their own, and those fields. Such a
// tool names exactly those paths, each taken whole (it may hold spaces), and nothing else of its
// input is read: the text an edit tool writes is not a path.
var pathFields = map[string][]string{
	"Edit": {"file_path"}, "Write": {"file_path"}, "MultiEdit": {"file_path"},
	"NotebookEdit": {"notebook_path"}, "Read": {"file_path"}, "NotebookRead": {"notebook_path"},
	"Grep": {"path"}, "Glob": {"path"}, "LS": {"path"},
}

// CallPaths are the paths one tool call names: its path fields for the tools that have them
// (a relative one resolved against cwd), every absolute path in its input for the others.
func CallPaths(c transcript.ToolCall, cwd string) []string {
	fields, ok := pathFields[c.Name]
	if !ok {
		return Paths(c.Input, cwd)
	}
	var v map[string]any
	if json.Unmarshal(c.Input, &v) != nil {
		return nil
	}
	var out []string
	for _, k := range fields {
		p, _ := v[k].(string)
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if !reAbsTarget.MatchString(p) {
			if cwd == "" {
				continue
			}
			p = filepath.Join(osPath(cwd), filepath.FromSlash(p))
		}
		out = append(out, p)
	}
	return out
}

// strings collects every string value in a JSON value.
func stringsOf(raw json.RawMessage) []string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	var out []string
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case string:
			out = append(out, t)
		case []any:
			for _, e := range t {
				walk(e)
			}
		case map[string]any:
			for _, e := range t {
				walk(e)
			}
		}
	}
	walk(v)
	return out
}

// Paths are the absolute paths a tool call's input names, as written (case kept, so the
// file system finds them), plus a relative `git -C` folder resolved against cwd.
func Paths(input json.RawMessage, cwd string) []string {
	var out []string
	for _, s := range stringsOf(input) {
		s = reURL.ReplaceAllString(s, " ")
		for _, q := range reQuotedAbs.FindAllStringSubmatch(s, -1) {
			if p := q[1] + q[2]; len(p) > 1 {
				out = append(out, p)
			}
		}
		s = reQuotedAbs.ReplaceAllString(s, " ")
		for _, hit := range reAnyAbs.FindAllString(s, -1) {
			hit = strings.TrimLeft(hit, " \t\r\n\"'=(:")
			hit = reTrailPunct.ReplaceAllString(hit, "")
			if len(hit) > 1 {
				out = append(out, hit)
			}
		}
		if cwd != "" {
			for _, m := range reGitC.FindAllStringSubmatch(s, -1) {
				d := unquote(m[1])
				if d != "" && !reAbsTarget.MatchString(d) && !reShellVar.MatchString(d) {
					out = append(out, filepath.Join(osPath(cwd), filepath.FromSlash(d)))
				}
			}
		}
	}
	return out
}

// editTools change files; shellTools run commands, which edit when they look like it.
var (
	editTools  = map[string]bool{"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true}
	shellTools = map[string]bool{"Bash": true, "PowerShell": true}
	// A command that changes files or the repository: git's writing subcommands, a
	// redirection into a file, the common file commands, PowerShell's.
	reEditCmd = regexp.MustCompile(`(?i)\bgit\b(?:\s+-[cC]\s+\S+|\s+--?[a-z-]+(?:=\S+)?)*\s+(?:commit|add|rm|mv|apply|am|checkout|switch|restore|reset|merge|rebase|cherry-pick|revert|stash|tag|push|pull|worktree|init|clone|commit-tree|update-ref|notes)\b` +
		`|\bsed\b[^|;&]*\s-i|\b(?:tee|mv|cp|rm|rmdir|mkdir|touch|chmod|chown|ln|patch|truncate|rsync|unzip|gofmt\s+-w|Set-Content|Add-Content|Out-File|New-Item|Remove-Item|Copy-Item|Move-Item|Rename-Item)\b` +
		`|\bgo\s+(?:mod\s+tidy|generate|fmt|get)\b|\bnpm\s+(?:install|i|ci|uninstall|version)\b`)
	reRedirect = regexp.MustCompile(`(?:^|[^0-9&<>])>>?\s*([^\s&|;>]+)`)
)

// IsEdit says whether a tool call changes files: an edit or write tool, or a shell command
// that looks like it writes (see reEditCmd; an approximation, documented in the README).
func IsEdit(c transcript.ToolCall) bool {
	if editTools[c.Name] {
		return true
	}
	if !shellTools[c.Name] {
		return false
	}
	var v struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(c.Input, &v) != nil || v.Command == "" {
		return false
	}
	if reEditCmd.MatchString(v.Command) {
		return true
	}
	for _, m := range reRedirect.FindAllStringSubmatch(v.Command, -1) {
		if t := strings.ToLower(m[1]); t != "/dev/null" && t != "nul" && t != "$null" {
			return true
		}
	}
	return false
}

// ---------- the owner of a turn ----------

// Tracker is the transcript.Observer that keeps, per file, which checkouts each turn named
// (edited, or only read) and the sticky owner. Rule order:
//  1. named paths: the checkouts the turn edited, or when it edited none, those it read;
//     two or more split evenly;
//  2. sticky: a turn naming none keeps the last owner in that transcript;
//  3. cwd: the session's folder is in a checkout;
//  4. branch: the folder is gone and the branch is one of the repository's.
//
// The sticky owner is the last owner decided by rule 1 or 2: a turn owned by its cwd or
// branch does not carry over (the next turn's own cwd says the same).
type Tracker struct {
	Res *Resolver
}

func turnOf(st *transcript.FileState, n int) *transcript.TurnInfo {
	for i := range st.Turns {
		if st.Turns[i].N == n {
			return &st.Turns[i]
		}
	}
	return nil
}

func addTurn(st *transcript.FileState, n int) *transcript.TurnInfo {
	st.Turns = append(st.Turns, transcript.TurnInfo{N: n})
	return &st.Turns[len(st.Turns)-1]
}

// PruneTurns drops the turns no message can still need, once a read's messages are attributed:
// every turn before the file's current one and before its oldest message still open. Every turn
// read since the mark keeps its own owner until then, however many follow it.
func PruneTurns(st *transcript.FileState) {
	keep := st.Turn
	for _, m := range st.Open {
		if m != nil && m.Turn < keep {
			keep = m.Turn
		}
	}
	i := 0
	for i < len(st.Turns) && st.Turns[i].N < keep {
		i++
	}
	if i > 0 {
		st.Turns = append([]transcript.TurnInfo(nil), st.Turns[i:]...)
	}
}

// named is rule 1 for a turn: edited checkouts, else read ones.
func named(ti *transcript.TurnInfo) []string {
	if len(ti.Edit) > 0 {
		return ti.Edit
	}
	return ti.Read
}

// Prompt ends the previous turn (its owner is decided and becomes sticky) and opens the next.
func (t *Tracker) Prompt(st *transcript.FileState, f transcript.File, text string) {
	for i := range st.Turns {
		ti := &st.Turns[i]
		if ti.Ended || ti.N >= st.Turn {
			continue
		}
		ti.Ended = true
		if o := named(ti); len(o) > 0 {
			ti.Owners = o
			st.Sticky = o
		} else {
			ti.Owners = st.Sticky
		}
	}
	if turnOf(st, st.Turn) == nil {
		addTurn(st, st.Turn)
	}
}

// Tools records the checkouts a line's tool calls name.
func (t *Tracker) Tools(st *transcript.FileState, f transcript.File, cwd, branch string, calls []transcript.ToolCall) {
	ti := turnOf(st, st.Turn)
	if ti == nil {
		ti = addTurn(st, st.Turn)
	}
	for _, c := range calls {
		edit := IsEdit(c)
		for _, p := range CallPaths(c, cwd) {
			w := t.Res.Worktree(p)
			if w == "" {
				continue
			}
			if edit {
				ti.Edit = addUnique(ti.Edit, w)
			} else {
				ti.Read = addUnique(ti.Read, w)
			}
		}
	}
}

func addUnique(xs []string, x string) []string {
	for _, y := range xs {
		if y == x {
			return xs
		}
	}
	xs = append(xs, x)
	sort.Strings(xs)
	return xs
}

// Rule says which rule decided an owner.
type Rule string

const (
	RulePaths  Rule = "paths"
	RuleSticky Rule = "sticky"
	RuleCWD    Rule = "cwd"
	RuleBranch Rule = "branch"
	RuleNone   Rule = "none"
)

// Owners are the checkouts (NormPath'd, sorted) that own a message's turn, and the rule that
// decided. branchOwner answers rule 4 for the repository asking (or "").
func (t *Tracker) Owners(st *transcript.FileState, m transcript.Message, branchOwner func(cwd, branch string) string) ([]string, Rule) {
	if ti := turnOf(st, m.Turn); ti != nil {
		if o := named(ti); len(o) > 0 {
			return o, RulePaths
		}
		if ti.Ended {
			if len(ti.Owners) > 0 {
				return ti.Owners, RuleSticky
			}
		} else if len(st.Sticky) > 0 && m.Turn == st.Turn {
			return st.Sticky, RuleSticky
		}
	} else if len(st.Sticky) > 0 && m.Turn == st.Turn {
		return st.Sticky, RuleSticky
	}
	if m.CWD != "" && isDir(osPath(m.CWD)) {
		if w := t.Res.Worktree(m.CWD); w != "" {
			return []string{w}, RuleCWD
		}
		return nil, RuleNone
	}
	if branchOwner != nil {
		if w := branchOwner(m.CWD, m.Branch); w != "" {
			return []string{NormPath(w)}, RuleBranch
		}
	}
	return nil, RuleNone
}

// Share is the part of tokens a checkout gets of a turn its owners split evenly: each owner
// (in sorted order) gets the quotient, and the first ones one more token each of the
// remainder, so the owners' shares add up to the whole exactly.
func Share(t transcript.Tokens, owners []string, self string) (transcript.Tokens, bool) {
	idx := -1
	for i, o := range owners {
		if o == self {
			idx = i
		}
	}
	if idx < 0 {
		return transcript.Tokens{}, false
	}
	n := int64(len(owners))
	part := func(v int64) int64 {
		q, r := v/n, v%n
		if int64(idx) < r {
			q++
		}
		return q
	}
	return transcript.Tokens{
		Input: part(t.Input), Output: part(t.Output), CacheRead: part(t.CacheRead),
		CacheWrite5m: part(t.CacheWrite5m), CacheWrite1h: part(t.CacheWrite1h),
	}, true
}
