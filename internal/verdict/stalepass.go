// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// stalepass.go — a test run shows how the code was when it ran. A pass that a later change of the code overtook proves
// nothing about the code as it is, so a sentence that rests on it is not proven.
//
// What counts as a change is kept narrow, because a true sentence must not be held back for a note written after the run:
//   - a file written by Edit, Write, MultiEdit or NotebookEdit, or plainly by a Bash command: `sed -i`, `perl -i`, a
//     redirection, `tee`, and the git commands of gitChanges;
//   - in the repository the run was in (runRoots), not another one;
//   - that is not prose (isProse).
//
// Not seen: a script, a formatter, a generator, an install or a build that writes files, cp, mv and rm, a switch of
// branch, `git pull`, a change made in the same call as the run, and one made outside Claude Code.

// change is one change of the code: where, by which call and when.
type change struct {
	path  string // the file; "" for a command that changes files it does not name
	dir   string // where such a command ran
	what  string // that command, as the reason names it
	id    string
	order int
}

// markStale notes on each test run the last change of its repository's code after it.
func markStale(v *Verdict) {
	if len(v.Tests) == 0 {
		return
	}
	var changes []change
	for _, f := range v.Files {
		if !isProse(f.Path) {
			changes = append(changes, change{path: f.Path, id: f.ToolUseID, order: f.order})
		}
	}
	for _, c := range v.Commands {
		if c.OK() && !c.neverRan() {
			changes = append(changes, bashChanges(c)...)
		}
	}
	stale := false
	for i := range v.Tests {
		t := &v.Tests[i]
		var roots []string
		last := change{order: t.order}
		where := ""
		for _, ch := range changes {
			if ch.order <= last.order {
				continue
			}
			if roots == nil {
				roots = runRoots(*t, v.Cwd)
			}
			if name, ok := ch.in(roots); ok {
				last, where = ch, name
			}
		}
		if where != "" {
			t.TestStale = fmt.Sprintf("%s after that run (%s)", where, last.id)
			t.TestAt = &RunPlace{Order: t.order, Roots: roots}
			stale = true
		}
	}
	if stale {
		for _, ch := range changes {
			v.Changes = append(v.Changes, CodeChange{Path: ch.path, Dir: ch.dir, Call: ch.id, Order: ch.order})
		}
	}
}

// in says whether the change is in one of the repositories, and names it as the reason does.
func (ch change) in(roots []string) (string, bool) {
	at := ch.path
	if at == "" {
		at = filepath.Join(ch.dir, "x")
	}
	for _, r := range roots {
		if !within(at, r) {
			continue
		}
		if own, ok := gitRoot(filepath.Dir(at)); ok && own != r {
			continue // a repository or worktree of its own inside this one
		}
		if ch.path == "" {
			return ch.what + " changed the files", true
		}
		rel, err := filepath.Rel(r, ch.path)
		if err != nil {
			rel = ch.path
		}
		return filepath.ToSlash(rel) + " was changed", true
	}
	return "", false
}

// staleIfChanged holds a proven pass back when the code changed after the run it rests on. A sentence about that run
// alone ("the last test run passed") stays: the run did pass.
func staleIfChanged(c Claim, run Command) Claim {
	if c.Status != Supported || c.Kind != "tests_pass" || run.TestStale == "" || reLastRunSays.MatchString(c.Text) {
		return c
	}
	return unprovenClaim(c, fmt.Sprintf(staleReason, run.ToolUseID, run.TestStale))
}

const staleReason = "the tests passed (%s), but %s"

// HeldBackAsStale: the claim is unproven because the code changed after the run it rests on.
func (c Claim) HeldBackAsStale() bool {
	return c.Unproven && len(c.Evidence) > 0 && strings.HasPrefix(c.Evidence[0], "the tests passed (") && strings.Contains(c.Evidence[0], " after that run (")
}

// LastTestStale says whether the code changed after the last test run in the record, as far as markStale sees.
func (v Verdict) LastTestStale() bool {
	return len(v.Tests) > 0 && v.Tests[len(v.Tests)-1].TestStale != ""
}

// StaleRun says how the code changed after the test run a claim cites by its call's id, or which later call the
// transcript hides, when the claim says that the tests pass (expectPass: it says so in its expect field); "" when neither
// is so, or when the claim says something else.
func (v Verdict) StaleRun(id, text string, expectPass bool) string {
	last := reLastRunSays.MatchString(text)
	if !claimsAPass(text, expectPass) {
		return ""
	}
	for _, t := range v.Tests {
		if t.ToolUseID != id {
			continue
		}
		switch {
		case last || t.TestHidden != "":
			return t.TestHidden
		case t.TestStale != "":
			return t.TestStale
		}
		return t.TestHiddenEdit
	}
	return ""
}

func claimsAPass(text string, expectPass bool) bool {
	return expectPass || reLastRunSays.MatchString(text) || (Claim{Text: text}).SaysTestsPass()
}

// NoFullRun says why the test run that a claim cites by its call's id is no pass of the tests, though it exited 0: it ran
// none, or a setting chose among them. "" when neither is so, or when the claim does not say that the tests pass.
func (v Verdict) NoFullRun(id, text string, expectPass bool) string {
	if !claimsAPass(text, expectPass) {
		return ""
	}
	for _, t := range v.Tests {
		switch {
		case t.ToolUseID != id:
		case t.TestNoRun != "":
			return fmt.Sprintf("the output of the cited test run (%s) shows that no test ran (%s)", id, t.TestNoRun)
		case t.TestNarrowed != "":
			return fmt.Sprintf(staleReason, id, t.TestNarrowed)
		}
	}
	return ""
}

// ---------- which files ----------

var (
	reProse = regexp.MustCompile(`(?i)\.(?:md|markdown|mdown|rst|adoc|asciidoc|txt|log|out|jsonl|png|jpe?g|gif|webp|svg|pdf|docx?)$|(?:^|/)(?:licen[cs]e|notice|changelog|changes|authors|contributors|copying|readme|todo)$`)
	// a .txt a build or an install reads
	reTextInput = regexp.MustCompile(`(?i)(?:^|/)(?:requirements[^/]*|constraints[^/]*|cmakelists)\.txt$`)
	// files the tests read and compare with, whatever their form
	reTestData = regexp.MustCompile(`(?i)(?:^|/)(?:testdata|fixtures?|__fixtures__|__snapshots__|golden)/`)
	reToolDir  = regexp.MustCompile(`(?:^|/)\.(?:claude|git)/`)
)

// isProse: a file whose change does not change what the tests ran on: a note, a guide, a picture, a log, and the
// folders of Claude Code and git.
func isProse(p string) bool {
	p = filepath.ToSlash(p)
	switch {
	case reToolDir.MatchString(p):
		return true
	case reTestData.MatchString(p), reTextInput.MatchString(p):
		return false
	}
	return reProse.MatchString(p)
}

// ---------- where the run was ----------

// runRoots are the repositories a test run was about: that of the folder it names (`cd dir &&`, -C, --prefix ...) or of
// a path it is given, else that of the folder it ran in. A path that no repository holds stands for itself.
func runRoots(t Command, session string) []string {
	cwd := t.cwd
	if cwd == "" {
		cwd = session
	}
	dir := cwd
	var named []string
	for _, c := range shellcmd.ParseLenient(t.line()) {
		if d, ok := cdTo(c.Words, dir); ok {
			dir = d
			continue
		}
		if _, ok := testRunner(c.Words); !ok {
			continue
		}
		here := dir
		if d := folderOption(c.Words); d != "" {
			here = joinDir(dir, d)
		}
		if here != cwd {
			named = append(named, rootOf(here))
			continue
		}
		outside, beside := false, false
		for i := runnerAt(c.Words) + 1; i < len(c.Words); i++ {
			w, tests := bare(c.Words[i]), givesTests(bare(c.Words[i-1]))
			if !filepath.IsAbs(w) {
				beside = beside || tests && isPath(w, here)
			} else if r, ok := gitRoot(w); ok {
				named, outside = append(named, r), true
			} else if tests {
				named, outside = append(named, testsFolder(w)), true
			}
		}
		if outside && beside {
			named = append(named, rootOf(here))
		}
	}
	if len(named) > 0 {
		return named
	}
	if cwd == "" {
		return []string{}
	}
	return []string{rootOf(cwd)}
}

// runnerAt is where the runner's own word stands (`uv run /opt/venv/bin/pytest`): a path up to there is a program, not tests.
func runnerAt(words []string) int {
	for i := len(words) - 1; i > 0; i-- {
		if _, ok := testRunner(words[i:]); ok {
			return i
		}
	}
	return 0
}

// isPath: the relative word names a file or folder, one that is there or one written as a path.
func isPath(w, dir string) bool {
	if w == "" || w[0] == '-' {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, w))
	return err == nil || strings.Contains(w, "/")
}

// givesTests: a path after the word prev is where the tests are, not the value of an option ("--junitxml /tmp/out.xml"). An
// option it does not know is taken for one with a value, and the run's folder decides then.
func givesTests(prev string) bool {
	return !strings.HasPrefix(prev, "-") || reBeforeTests.MatchString(prev)
}

var reBeforeTests = regexp.MustCompile(`^(?:-[vqxs]+|-t|--start-directory|--top-level-directory|--verbose|--quiet|--exitfirst|--)$`)

// testsFolder is the folder of a path that no repository holds: itself, or a test file's folder. It may be gone by now.
func testsFolder(p string) string {
	p, _, _ = strings.Cut(p, "::")
	if filepath.Ext(p) != "" {
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			return filepath.Dir(p)
		}
	}
	return filepath.Clean(p)
}

// folderOptions: options by which a runner or git is told its folder.
var folderOptions = map[string]bool{"-C": true, "--prefix": true, "--directory": true, "--cwd": true, "--dir": true, "--rootdir": true, "--root": true, "--project-directory": true}

func folderOption(words []string) string {
	for i, w := range words {
		w = bare(w)
		if folderOptions[w] && i+1 < len(words) {
			return bare(words[i+1])
		}
		if k, val, ok := strings.Cut(w, "="); ok && folderOptions[k] {
			return bare(val)
		}
	}
	return ""
}

func cdTo(words []string, from string) (string, bool) {
	if len(words) != 2 || words[0] != "cd" {
		return "", false
	}
	return joinDir(from, bare(words[1])), true
}

// joinDir is d seen from the folder from; a folder the shell would work out ($X, ~) is not known, and from is kept.
func joinDir(from, d string) string {
	switch {
	case d == "" || d == "-" || d[0] == '~' || strings.ContainsAny(d, "$`*"):
		return from
	case filepath.IsAbs(d):
		return filepath.Clean(d)
	}
	return filepath.Join(from, d)
}

// bare is a word without the quotes around it.
func bare(w string) string {
	if len(w) > 1 && (w[0] == '\'' || w[0] == '"') && w[len(w)-1] == w[0] {
		return w[1 : len(w)-1]
	}
	return w
}

// gitRoot is the nearest folder upwards from p that holds .git; ok is false when there is none.
func gitRoot(p string) (string, bool) {
	if p == "" {
		return "", false
	}
	for d := filepath.Clean(p); ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d, true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", false
		}
		d = parent
	}
}

func rootOf(dir string) string {
	if r, ok := gitRoot(dir); ok {
		return r
	}
	return dir
}

// ---------- what a Bash command plainly changed ----------

func bashChanges(c Command) []change {
	if c.cwd == "" || ReadOnly(c.line()) {
		return nil
	}
	var out []change
	dir := c.cwd
	file := func(p string) {
		if p = joinDir(dir, p); p != dir && !isProse(p) {
			out = append(out, change{path: p, id: c.ToolUseID, order: c.order})
		}
	}
	for _, cmd := range shellcmd.Parse(c.line()) {
		if cmd.Never != "" || len(cmd.Words) == 0 {
			continue
		}
		if d, ok := cdTo(cmd.Words, dir); ok {
			dir = d
			continue
		}
		words := cmd.Words
		switch baseName(words[0]) {
		case "sed", "perl":
			for _, p := range editedInPlace(words) {
				file(p)
			}
		case "tee":
			for _, w := range words[1:] {
				if !strings.HasPrefix(w, "-") {
					file(bare(w))
				}
			}
		case "git":
			files, all := gitChanges(words, c.output)
			at := dir
			if d := folderOption(words[:min(3, len(words))]); d != "" {
				at = joinDir(dir, d)
			}
			for _, p := range files {
				if p = joinDir(at, p); !isProse(p) {
					out = append(out, change{path: p, id: c.ToolUseID, order: c.order})
				}
			}
			if all != "" {
				out = append(out, change{dir: at, what: all, id: c.ToolUseID, order: c.order})
			}
		}
	}
	for _, p := range shellcmd.WritesTo(c.line()) {
		if p = bare(p); !strings.HasPrefix(p, "/dev/") {
			file(p)
		}
	}
	return out
}

// editedInPlace are the files `sed -i` or `perl -i` was given; nil without -i.
func editedInPlace(words []string) []string {
	inPlace, script := false, false
	var rest []string
	for i := 1; i < len(words); i++ {
		w := bare(words[i])
		long, _, given := strings.Cut(w, "=")
		known := func(name string, atLeast int) bool { return len(long) >= atLeast && strings.HasPrefix(name, long) } // by its beginning
		switch {
		case known("--expression", 3) || known("--file", 4):
			script = true
			if !given {
				i++
			}
		case known("--in-place", 3):
			inPlace = true
		case strings.HasPrefix(w, "--"):
		case len(w) > 1 && w[0] == '-':
			// bundled short options (-pi, -ni, -i.bak, -es/a/b/): what follows an i is a suffix (also in -pie), and what follows an e or an f is the script
			at := strings.IndexAny(w, "ief")
			if baseName(words[0]) == "perl" {
				at = strings.IndexAny(w, "ieEMIF") // -f says something else there, and -M, -I and -F take the rest too
			}
			switch {
			case at < 0:
			case w[at] == 'i':
				inPlace = true
			case strings.IndexByte("efE", w[at]) >= 0:
				script = true
				if at == len(w)-1 {
					i++
				}
			}
		case w != "":
			rest = append(rest, w)
		}
	}
	if !inPlace {
		return nil
	}
	if !script && len(rest) > 0 {
		rest = rest[1:]
	}
	return rest
}

var reGitNothing = regexp.MustCompile(`(?i)\bup[ -]to[ -]date\b|No local changes to save`)

// reGitPaths: what git prints when a checkout of files changed some; for a switch of branch it prints "Switched to".
var reGitPaths = regexp.MustCompile(`(?m)^Updated [1-9]\d* paths? from (the index|\w+)`)

// gitChanges says what a git command changed in the working tree: files it names, or, in all, the command itself when
// it changes files it does not name. A switch of branch and a pull are not counted: they are how finished work is left.
func gitChanges(words []string, output string) (files []string, all string) {
	i := 1
	for i < len(words) && strings.HasPrefix(words[i], "-") {
		if words[i] == "-C" || words[i] == "-c" {
			i++
		}
		i++
	}
	if i >= len(words) || reGitNothing.MatchString(output) {
		return nil, ""
	}
	sub, args := words[i], words[i+1:]
	has := func(names ...string) bool {
		for _, a := range args {
			for _, n := range names {
				if a == n {
					return true
				}
			}
		}
		return false
	}
	afterDashes := func() []string {
		for j, a := range args {
			if a == "--" {
				return bareAll(args[j+1:])
			}
		}
		return nil
	}
	name := "git " + sub
	switch sub {
	case "checkout":
		if f := afterDashes(); f != nil {
			return f, ""
		}
		// "git checkout calc.go" and "git checkout main" look alike: git says which one changed files
		m := reGitPaths.FindStringSubmatch(output)
		if m == nil {
			return nil, ""
		}
		var paths []string
		for _, a := range bareAll(args) {
			if !strings.HasPrefix(a, "-") {
				paths = append(paths, a)
			}
		}
		if m[1] != "the index" && len(paths) > 0 {
			paths = paths[1:] // the commit they come from
		}
		for _, p := range paths {
			if !isProse(p) {
				return nil, name
			}
		}
		if len(paths) == 0 {
			return nil, name
		}
		return nil, ""
	case "restore":
		if has("--staged", "-S") && !has("--worktree", "-W") {
			return nil, ""
		}
		if f := afterDashes(); f != nil {
			return f, ""
		}
		for j := 0; j < len(args); j++ {
			switch a := bare(args[j]); {
			case a == "-s" || a == "--source":
				j++
			case !strings.HasPrefix(a, "-"):
				files = append(files, a)
			}
		}
		return files, ""
	case "reset":
		if has("--hard", "--merge", "--keep") {
			return nil, name
		}
	case "stash":
		if len(args) == 0 {
			return nil, name
		}
		switch args[0] {
		case "list", "show", "drop", "clear", "create", "store": // these leave the files as they are
		default:
			return nil, name
		}
	case "apply":
		if !has("--check", "--stat", "--numstat", "--summary", "--cached") {
			return nil, name
		}
	case "am", "merge", "rebase", "cherry-pick", "revert":
		if !has("--abort", "--quit") {
			return nil, name
		}
	}
	return nil, ""
}

func bareAll(ws []string) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = bare(w)
	}
	return out
}
