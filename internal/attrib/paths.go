// Package attrib decides which checkout (a repository's main worktree or a linked one) owns
// a turn's tokens.
//
// The owner rules (owner.go): each turn has one owner, or is split
// evenly, decided in this order: the checkouts the turn's tool calls name (edits beat reads),
// then the last owner in the transcript (sticky), then the session's cwd, then its branch.
// Checkouts are found by the file system (Resolver), so a turn is split the same way from
// every repository's hook and an org total never counts it twice.
//
// It also keeps the per-repository evaluators ported from the earlier JavaScript implementation
// of this costing logic, with its test vectors: Matcher (does a tool input name this
// repository, another place, or nothing), Sticky, FolderRule, BranchRule, worktree adds.
//
// Path matching has two parts: a repository under /tmp, /var, /mnt or /Volumes is found by
// its own name, and the absolute-path pattern that spots a path elsewhere knows those roots
// too (otherwise a session moving from a repository on /Volumes to another one there would
// keep counting for the first). The Resolver takes any absolute path, so it knows every root.
package attrib

import (
	"encoding/json"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
)

var (
	reBackslashes = regexp.MustCompile(`\\+`)
	reBashDrive   = regexp.MustCompile(`^/([a-z])/`)
	reBashDriveIn = regexp.MustCompile(`(^|[^a-z0-9])/([a-z])/`)
	reDrive       = regexp.MustCompile(`^[a-zA-Z]:[\\/]`)
	reTrailing    = regexp.MustCompile(`/+$`)
	// Temporary folders and Claude Code's own home are neither this repository nor another.
	reNeutral = regexp.MustCompile(`(^|/)(appdata/local/temp|tmp|temp|\.claude)(/|$)|^/dev/null$`)
	// An absolute path as a tool input names it: a drive (c:/...) or a Unix root among the
	// common ones, up to a delimiter.
	reAbsolute   = regexp.MustCompile("(?:[a-z]:/|(?:^|[\\s\"'=(:])/(?:[a-z]/|home/|users/|root/|workspace/|srv/|opt/|tmp/|var/|mnt/|volumes/))[^\\s\"'`;|&<>(){}\\]\\[,]*")
	reLeadDelim  = regexp.MustCompile(`^[\s"'=(:]`)
	reTrailPunct = regexp.MustCompile(`[.:]+$`)
	reAbsTarget  = regexp.MustCompile(`^([a-zA-Z]:[\\/]|/)`)
	// reAbsoluteAny is reAbsolute on text that keeps its case, for paths looked up on disk.
	reAbsoluteAny = regexp.MustCompile("(?i)" + reAbsolute.String())
)

// NormPath is a path as compared: forward slashes, lower case, a Git Bash drive (/c/...)
// as c:/..., no trailing slash.
func NormPath(p string) string {
	s := strings.ToLower(strings.TrimSpace(reBackslashes.ReplaceAllString(p, "/")))
	s = reBashDrive.ReplaceAllString(s, "${1}:/")
	return reTrailing.ReplaceAllString(s, "")
}

// RealKey is NormPath of the path with its symbolic links resolved (the real folder, as git
// prints a checkout's top), or NormPath of the path as given when it cannot be resolved.
func RealKey(p string) string {
	if real, err := filepath.EvalSymlinks(osPath(p)); err == nil {
		return NormPath(real)
	}
	return NormPath(p)
}

func under(p, root string) bool { return p == root || strings.HasPrefix(p, root+"/") }

// Ref is what a tool call's input says about a repository.
type Ref int

const (
	RefNone  Ref = iota // names no path, or only neutral ones
	RefOther            // names an absolute path elsewhere
	RefThis             // names a path inside the repository
)

// Matcher tells, for one repository's folders, what a tool input names.
type Matcher struct {
	roots []string
	named *regexp.Regexp

	mu    sync.Mutex
	links map[string]string // a path as a tool named it -> NormPath of it with its links resolved
}

// NewMatcher builds a matcher for a repository's folders (its checkout and worktrees).
func NewMatcher(roots []string) *Matcher {
	seen := map[string]bool{}
	var rs []string
	for _, r := range roots {
		n := NormPath(r)
		if n != "" && !seen[n] {
			seen[n] = true
			rs = append(rs, n)
		}
	}
	// Longest first, so a nested root wins.
	for i := 1; i < len(rs); i++ {
		for j := i; j > 0 && len(rs[j]) > len(rs[j-1]); j-- {
			rs[j], rs[j-1] = rs[j-1], rs[j]
		}
	}
	m := &Matcher{roots: rs}
	if len(rs) > 0 {
		// PR #146: a root is looked for as itself, not only among the absolute prefixes.
		q := make([]string, len(rs))
		for i, r := range rs {
			q[i] = regexp.QuoteMeta(r)
		}
		m.named = regexp.MustCompile("(?:^|[\\s\"'=(])(?:" + strings.Join(q, "|") + ")(?:[/\\s\"'`;|&<>(){}\\],]|$)")
	}
	return m
}

// Match reads one tool input (raw JSON).
func (m *Matcher) Match(input json.RawMessage) Ref {
	if len(input) == 0 || string(input) == "null" {
		return RefNone
	}
	raw := strings.ReplaceAll(string(input), `\\`, "/")
	s := NormPath(raw)
	s = reBashDriveIn.ReplaceAllString(s, "${1}${2}:/")
	if m.named != nil && m.named.MatchString(s) {
		return RefThis
	}
	other := false
	for _, hit := range reAbsolute.FindAllString(s, -1) {
		p := reTrailPunct.ReplaceAllString(reLeadDelim.ReplaceAllString(hit, ""), "")
		for _, r := range m.roots {
			if under(p, r) {
				return RefThis
			}
		}
		if !reNeutral.MatchString(p) {
			other = true
		}
	}
	// git names the real folders; a tool may name one through a symbolic link (macOS: /var is
	// /private/var). The text is read again, with its case, for the paths that are links.
	if len(m.roots) > 0 {
		for _, hit := range reAbsoluteAny.FindAllString(raw, -1) {
			p := reTrailPunct.ReplaceAllString(reLeadDelim.ReplaceAllString(hit, ""), "")
			if !strings.HasPrefix(p, "/") && !(runtime.GOOS == "windows" && reDrive.MatchString(p)) || remote(p) {
				continue // on Windows a drive path too: it may name the repository through a link or a short (8.3) name
			}
			real := m.resolve(p)
			for _, r := range m.roots {
				if under(real, r) {
					return RefThis
				}
			}
		}
	}
	if other {
		return RefOther
	}
	return RefNone
}

// resolve is NormPath of a path with its symbolic links resolved, remembered.
func (m *Matcher) resolve(p string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.links[p]; ok {
		return v
	}
	if m.links == nil || len(m.links) > 4096 {
		m.links = map[string]string{}
	}
	v := NormPath(gitx.ResolveLinks(osPath(p)))
	m.links[p] = v
	return v
}

// MatchAll reads every tool input of a turn: one naming the repository wins over one
// naming elsewhere.
func (m *Matcher) MatchAll(inputs []json.RawMessage) Ref {
	best := RefNone
	for _, in := range inputs {
		if r := m.Match(in); r > best {
			best = r
		}
	}
	return best
}

// Sticky is the paths rule's state within one transcript file: a turn naming no path
// keeps the last verdict, a path elsewhere ends it.
type Sticky struct{ on bool }

// Step folds one turn's reference in and says whether the turn counts for the repository.
func (s *Sticky) Step(r Ref) bool {
	switch r {
	case RefThis:
		s.on = true
	case RefOther:
		s.on = false
	}
	return s.on
}

// ---------- worktrees made in a session ----------

var reWorktreeAdd = regexp.MustCompile(`git\s+(?:-C\s+("[^"]+"|'[^']+'|\S+)\s+)?worktree\s+add\s+([^\n;&|]*)`)
var reShellVar = regexp.MustCompile("[$%`]")

// Add is a worktree a session made: from a folder, at a path.
type Add struct {
	From string
	Path string
}

func unquote(s string) string { return strings.Trim(s, `"'`) }

// WorktreeAdds reads `git [-C <folder>] worktree add [options] <path>` from a command.
// The option values git takes (-b, -B, --orphan, --reason) are skipped; a path written
// with a shell variable cannot be read and is left out.
func WorktreeAdds(command, cwd string) []Add {
	var out []Add
	for _, m := range reWorktreeAdd.FindAllStringSubmatch(command, -1) {
		from := cwd
		if m[1] != "" {
			from = unquote(m[1])
		}
		toks := strings.Fields(m[2])
		target := ""
		for i := 0; i < len(toks); i++ {
			t := toks[i]
			if t == "-b" || t == "-B" || t == "--orphan" || t == "--reason" {
				i++
				continue
			}
			if strings.HasPrefix(t, "-") {
				continue
			}
			target = unquote(t)
			break
		}
		if target == "" || from == "" || reShellVar.MatchString(target) || reShellVar.MatchString(from) {
			continue
		}
		abs := target
		if !reAbsTarget.MatchString(target) {
			abs = path.Join(strings.ReplaceAll(from, `\`, "/"), strings.ReplaceAll(target, `\`, "/"))
		}
		out = append(out, Add{From: from, Path: abs})
	}
	return out
}

// AddsFromInputs reads the worktree adds of a turn's tool inputs (their "command").
func AddsFromInputs(inputs []json.RawMessage, cwd string) []Add {
	var out []Add
	for _, in := range inputs {
		var v struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(in, &v) == nil && strings.Contains(v.Command, "worktree add") {
			out = append(out, WorktreeAdds(v.Command, cwd)...)
		}
	}
	return out
}

// LearnRoots adds to a repository's folders every worktree made from one of them, to a
// fixed point (a worktree made from a worktree counts too).
func LearnRoots(adds []Add, roots []string) []string {
	set := map[string]bool{}
	out := append([]string(nil), roots...)
	for _, r := range roots {
		set[NormPath(r)] = true
	}
	for grew := true; grew; {
		grew = false
		for _, a := range adds {
			p := NormPath(a.Path)
			if set[p] {
				continue
			}
			from := pathForms(a.From)
			for r := range set {
				if under(from[0], r) || len(from) > 1 && under(from[1], r) {
					set[p] = true
					out = append(out, a.Path)
					grew = true
					break
				}
			}
		}
	}
	return out
}
