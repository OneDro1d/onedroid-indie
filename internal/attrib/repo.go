package attrib

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
)

// commonBranches are too common to tell one repository from another.
var commonBranches = map[string]bool{"main": true, "master": true, "dev": true, "develop": true, "trunk": true, "HEAD": true}

// Repo is a repository as the rules see it.
type Repo struct {
	Top       string          // the top level of the folder asked about
	GitDir    string          // that worktree's own git directory
	Common    string          // the git common directory (NormPath), shared by all worktrees
	Roots     []string        // the checkout and every worktree (git worktree list)
	Linked    bool            // the folder asked about is a linked worktree, not the main checkout
	Branches  map[string]bool // local and remote branches, less the common ones and the current one
	Current   string
	Main      string            // the main checkout (the first of git worktree list)
	byBranch  map[string]string // branch -> the checkout it is checked out in
	known     map[string]bool   // every local and remote branch but the common ones
	cwdCache  map[string]bool
	gitCommon func(dir string) string
}

func isDir(p string) bool {
	if remote(p) {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// Open reads the repository a folder is in.
func Open(folder string) (*Repo, error) {
	dir, err := filepath.Abs(folder)
	if err != nil || !isDir(dir) {
		return nil, errors.New(folder + " is not a folder on this computer")
	}
	top, err1 := gitx.Run(dir, "rev-parse", "--show-toplevel")
	common, err2 := gitx.Run(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	gitDir, err3 := gitx.Run(dir, "rev-parse", "--path-format=absolute", "--git-dir")
	if err1 != nil || err2 != nil || err3 != nil || top == "" || common == "" {
		return nil, errors.New(dir + " is not in a git repository")
	}
	r := &Repo{Top: top, GitDir: gitDir, Common: NormPath(common), cwdCache: map[string]bool{}, gitCommon: commonDirOf}
	r.Linked = NormPath(gitDir) != r.Common
	roots := []string{top}
	r.byBranch = map[string]string{}
	if wl, err := gitx.Run(dir, "worktree", "list", "--porcelain"); err == nil {
		cur := ""
		for _, l := range gitx.Lines(wl) {
			if strings.HasPrefix(l, "worktree ") {
				cur = strings.TrimSpace(l[len("worktree "):])
				roots = append(roots, cur)
				if r.Main == "" {
					r.Main = cur
				}
			} else if strings.HasPrefix(l, "branch refs/heads/") && cur != "" {
				r.byBranch[strings.TrimPrefix(l, "branch refs/heads/")] = cur
			}
		}
	}
	if r.Main == "" {
		r.Main = top
	}
	seen := map[string]bool{}
	for _, p := range roots {
		if n := NormPath(p); !seen[n] {
			seen[n] = true
			r.Roots = append(r.Roots, p)
		}
	}
	r.Current, _ = gitx.Run(dir, "rev-parse", "--abbrev-ref", "HEAD")
	r.Branches = map[string]bool{}
	r.known = map[string]bool{}
	if refs, err := gitx.Run(dir, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes"); err == nil {
		for _, ref := range gitx.Lines(refs) {
			b := strings.TrimPrefix(ref, "refs/heads/")
			if strings.HasPrefix(b, "refs/remotes/") {
				b = strings.TrimPrefix(b, "refs/remotes/")
				if i := strings.Index(b, "/"); i >= 0 {
					b = b[i+1:]
				}
			}
			if b != "" && !commonBranches[b] {
				r.known[b] = true
				if b != r.Current {
					r.Branches[b] = true
				}
			}
		}
	}
	return r, nil
}

func commonDirOf(dir string) string {
	c, err := gitx.RunTimeout(gitx.Timeout/2, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ""
	}
	return NormPath(c)
}

// WorktreeOf is the root (checkout or worktree) a path is in, the most specific one, or ""
// (to prefer the turns of the worktree being committed, analysis S6).
func (r *Repo) WorktreeOf(p string) string {
	// git lists the real folders; the path may reach one through a symbolic link.
	for _, n := range pathForms(p) {
		best := ""
		for _, root := range r.Roots {
			rn := NormPath(root)
			if under(n, rn) && len(rn) > len(NormPath(best)) {
				best = root
			}
		}
		if best != "" {
			return best
		}
	}
	return ""
}

// pathForms is NormPath of a path as written, then, when it differs, of the path with its
// symbolic links resolved (a missing tail kept): the forms a path is compared in against the
// real folders git prints.
func pathForms(p string) []string {
	n := NormPath(p)
	if strings.TrimSpace(p) == "" || remote(p) {
		return []string{n}
	}
	if real := NormPath(gitx.ResolveLinks(osPath(p))); real != n {
		return []string{n, real}
	}
	return []string{n}
}

// FolderRule (rule 1): a cwd inside one of the repository's folders, or a folder whose git
// common directory is the repository's (a worktree made elsewhere, still there).
func (r *Repo) FolderRule(cwd string) bool {
	if cwd == "" {
		return false
	}
	n := NormPath(cwd)
	for _, f := range pathForms(cwd) {
		for _, root := range r.Roots {
			if under(f, NormPath(root)) {
				return true
			}
		}
	}
	if v, ok := r.cwdCache[n]; ok {
		return v
	}
	v := isDir(cwd) && r.gitCommon != nil && r.gitCommon(cwd) == r.Common
	r.cwdCache[n] = v
	return v
}

// BranchRule (rule 2): the session's folder is gone and its branch is one of the
// repository's, not a common one.
func (r *Repo) BranchRule(cwd, branch string) bool {
	return cwd != "" && !isDir(cwd) && branch != "" && r.Branches[branch]
}

// Verdicts are every per-repository rule's answer for one turn (the evaluators'); the
// owner of a turn is decided by Tracker.Owners (owner.go).
type Verdicts struct {
	Folder bool
	Branch bool
	Paths  bool // after the sticky rule
	Ref    Ref  // what the turn's own tool calls named
}

// Evaluate answers every rule for one turn. The Sticky belongs to the turn's transcript
// file and must be stepped in file order.
//
// The owner is decided by Tracker.Owners (owner.go).
func (r *Repo) Evaluate(m *Matcher, sticky *Sticky, cwd, branch string, inputs []json.RawMessage) Verdicts {
	ref := m.MatchAll(inputs)
	return Verdicts{
		Folder: r.FolderRule(cwd),
		Branch: r.BranchRule(cwd, branch),
		Paths:  sticky.Step(ref),
		Ref:    ref,
	}
}

// BranchOwner (owner rule 4): the session's folder is gone and its branch is one of the
// repository's (not main, master, dev, develop or trunk). The checkout that has the branch
// checked out owns the turn, else the main checkout, so exactly one checkout of the
// repository claims it. "" when the rule does not apply.
func (r *Repo) BranchOwner(cwd, branch string) string {
	if cwd == "" || branch == "" || isDir(osPath(cwd)) || commonBranches[branch] || !r.known[branch] {
		return ""
	}
	if w := r.byBranch[branch]; w != "" {
		return w
	}
	return r.Main
}
