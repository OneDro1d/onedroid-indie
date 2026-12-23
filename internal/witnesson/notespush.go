// SPDX-License-Identifier: Apache-2.0

package witnesson

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// This file takes back one answer of BashKind: a push to the default branch is no release when the agent's own working files
// (NOTES.md, memory/ …) are all it changes (PRODUCT.md B12). It is asked after the push, with what git printed, and it
// compares the two commits git names by reading the repository's loose objects, as repo.go reads its refs: no git program
// is run. Whatever cannot be read, or is not exactly one plain push, stays a release.

const (
	maxObjectBytes = 4 << 20 // one object, as stored and unpacked
	maxObjects     = 2000    // objects read for one push
	maxTreeDepth   = 64
	maxObjectNames = 20000 // names looked at in one folder of objects
)

var (
	reRefLine = regexp.MustCompile(`^ {3}([0-9a-f]{7,40})\.\.([0-9a-f]{7,40}) +\S+ -> (\S+)$`)
	reSHA     = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// OnlyWorkingFilesPushed says whether command, which ran in the repository of dir and printed output, did nothing that
// counts but push commits to origin's default branch that change working files only.
func (c Config) OnlyWorkingFilesPushed(command, output, dir string) (only bool) {
	defer func() {
		if recover() != nil {
			only = false
		}
	}()
	repo := ReadRepo(dir)
	if repo.DefaultBranch == "" || !c.onePush(command, repo) {
		return false
	}
	from, to, ok := pushedRange(output, repo.DefaultBranch)
	if !ok {
		return false
	}
	gitDir, ok := findGitDir(dir)
	if !ok {
		return false
	}
	o := &objects{common: commonDir(gitDir)}
	// after the push git keeps what origin has: it is the commit the output names, in full
	b, ok := readSmall(filepath.Join(o.common, "refs", "remotes", "origin", filepath.FromSlash(repo.DefaultBranch)), maxRefBytes)
	head := strings.TrimSpace(string(b))
	if !ok || !reSHA.MatchString(head) || !strings.HasPrefix(head, to) {
		return false
	}
	base, ok := o.full(from)
	if !ok {
		return false
	}
	oldTree, ok1 := o.treeOf(base)
	newTree, ok2 := o.treeOf(head)
	if !ok1 || !ok2 {
		return false
	}
	changed := 0
	// the claims file and Indie's home are not files of the repository, so only the lists are asked
	ok = o.diff(oldTree, newTree, "", 0, func(path, mode string) bool {
		changed++
		return (mode == "100644" || mode == "100755") && !strings.Contains(path, `\`) && c.pushedNote(path)
	})
	return ok && changed > 0 // a push of an empty commit is how people start a deploy
}

// onePush: the command holds one git push, whose output is whole or only cut at the top (tail), and nothing else that
// counts.
func (c Config) onePush(command string, repo RepoInfo) bool {
	pushes := 0
	for _, cmd := range shellcmd.Parse(command) {
		if _, ok := matchRule(cmd.Words, parseRule(gitPush, KindRelease)); !ok {
			continue
		}
		pushes++
		for _, stage := range cmd.PipeRest {
			if len(stage) == 0 || baseName(stage[0]) != "tail" {
				return false
			}
		}
	}
	rest := c
	rest.Extra.RemoveCommands = append(append([]string(nil), c.Extra.RemoveCommands...), gitPush)
	kind, _ := rest.BashKind(command, repo)
	return pushes == 1 && kind == KindNone
}

// pushedRange reads git push's output: the line "To <remote>" and right after it one updated ref, a fast-forward of branch.
func pushedRange(output, branch string) (from, to string, ok bool) {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	refs := 0
	for i, l := range lines {
		if !strings.Contains(l, " -> ") {
			continue
		}
		refs++
		if m := reRefLine.FindStringSubmatch(l); m != nil && m[3] == branch && i > 0 && strings.HasPrefix(lines[i-1], "To ") {
			from, to = m[1], m[2]
		}
	}
	return from, to, refs == 1 && from != ""
}

func commonDir(gitDir string) string {
	if b, ok := readSmall(filepath.Join(gitDir, "commondir"), maxRefBytes); ok {
		if p := strings.TrimSpace(string(b)); p != "" && !strings.ContainsAny(p, "\x00\n") {
			return resolve(gitDir, p)
		}
	}
	return gitDir
}

// objects reads loose objects, at most maxObjects of them. A packed one is not found.
type objects struct {
	common string
	read   int
}

// full finds the one loose object whose name starts with short.
func (o *objects) full(short string) (string, bool) {
	f, err := os.Open(filepath.Join(o.common, "objects", short[:2]))
	if err != nil {
		return "", false
	}
	defer f.Close()
	names, err := f.Readdirnames(maxObjectNames)
	if err != nil || len(names) == maxObjectNames {
		return "", false
	}
	found := ""
	for _, n := range names {
		if sha := short[:2] + n; reSHA.MatchString(sha) && strings.HasPrefix(sha, short) {
			if found != "" {
				return "", false
			}
			found = sha
		}
	}
	return found, found != ""
}

// object returns the content of a loose object of that kind.
func (o *objects) object(sha, kind string) ([]byte, bool) {
	if o.read++; o.read > maxObjects || !reSHA.MatchString(sha) {
		return nil, false
	}
	b, ok := readSmall(filepath.Join(o.common, "objects", sha[:2], sha[2:]), maxObjectBytes)
	if !ok {
		return nil, false
	}
	z, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, false
	}
	defer z.Close()
	r := bufio.NewReader(io.LimitReader(z, maxObjectBytes))
	head, err := r.ReadString(0)
	if err != nil {
		return nil, false
	}
	body, err := io.ReadAll(r)
	if err != nil || head != kind+" "+strconv.Itoa(len(body))+"\x00" {
		return nil, false
	}
	return body, true
}

func (o *objects) treeOf(commit string) (string, bool) {
	b, ok := o.object(commit, "commit")
	line, _, _ := strings.Cut(string(b), "\n")
	tree, found := strings.CutPrefix(line, "tree ")
	return tree, ok && found && reSHA.MatchString(tree)
}

type treeEntry struct{ mode, sha string }

const treeMode = "40000"

// tree lists a tree's entries; the empty name is a tree with none.
func (o *objects) tree(sha string) (map[string]treeEntry, bool) {
	out := map[string]treeEntry{}
	if sha == "" {
		return out, true
	}
	b, ok := o.object(sha, "tree")
	if !ok {
		return nil, false
	}
	for len(b) > 0 {
		mode, rest, ok1 := bytes.Cut(b, []byte(" "))
		name, rest, ok2 := bytes.Cut(rest, []byte{0})
		if !ok1 || !ok2 || len(name) == 0 || len(rest) < 20 {
			return nil, false
		}
		out[string(name)] = treeEntry{string(mode), hex.EncodeToString(rest[:20])}
		b = rest[20:]
	}
	return out, true
}

// diff calls file with the path and the mode of every file that is not the same in both trees (once for each side it is
// on), and says whether all of it was read and file agreed each time.
func (o *objects) diff(a, b, prefix string, depth int, file func(path, mode string) bool) bool {
	if a == b {
		return true
	}
	if depth > maxTreeDepth {
		return false
	}
	was, ok1 := o.tree(a)
	is, ok2 := o.tree(b)
	if !ok1 || !ok2 {
		return false
	}
	names := map[string]bool{}
	for n := range was {
		names[n] = true
	}
	for n := range is {
		names[n] = true
	}
	for n := range names {
		x, y := was[n], is[n]
		if x == y {
			continue
		}
		var subA, subB string
		for _, side := range []struct {
			e   treeEntry
			sub *string
		}{{x, &subA}, {y, &subB}} {
			switch side.e.mode {
			case "": // not on this side
			case treeMode:
				*side.sub = side.e.sha
			default:
				if !file(prefix+n, side.e.mode) {
					return false
				}
			}
		}
		if !o.diff(subA, subB, prefix+n+"/", depth+1, file) {
			return false
		}
	}
	return true
}

// noteEndings: what a file is called when it is a note, and not source or settings. The built-in names all have one.
var noteEndings = []string{".md", ".mdx", ".rst", ".adoc", ".txt"}

// pushedNote says whether a pushed file is one of the agent's own notes. WorkingFile takes anything below memory/,
// handoffs/ or .claude/, which is enough to say that a document is none; here it would let src/memory/pool.go through. A
// path that the person added counts as it is.
func (c Config) pushedNote(p string) bool {
	matches := func(pats []string) bool {
		return slices.ContainsFunc(pats, func(pat string) bool { return pathMatches(p, pat) })
	}
	return matches(withExtra(nil, c.Extra.AddExcluded, c.Extra.RemoveExcluded)) ||
		matches(noteEndings) && matches(withExtra(workingFiles, nil, c.Extra.RemoveExcluded))
}
