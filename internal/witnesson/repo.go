// SPDX-License-Identifier: Apache-2.0

package witnesson

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// This file reads a repository's refs from plain files, for the hook (PRODUCT.md B12): no git program is run, no
// connection is opened. Everything it reads is bounded, and any error leaves a field empty.

// The bounds: no more than this many bytes of one file, files of refs/tags, tags and folder levels.
const (
	maxRefBytes    = 64 << 10 // HEAD, a loose ref, a .git file, commondir
	maxPackedBytes = 4 << 20  // packed-refs
	MaxRefFiles    = 2000     // loose files looked at under refs/tags
	MaxTags        = 5000     // names kept in RepoInfo.Tags
	maxTagDepth    = 8
	maxUp          = 64 // folders climbed looking for .git
)

// ReadRepo reads the repository that holds dir: CurrentBranch from HEAD ("" when detached), DefaultBranch from
// refs/remotes/origin/HEAD, else main, else master (a loose ref or a line of packed-refs, in the branches or in
// origin's), else "", and the tag names (loose and packed). A worktree's .git file (`gitdir: path`) is followed to
// its folder and its commondir. A symbolic link is never followed. It returns the zero RepoInfo when dir is not in a
// repository or nothing can be read.
func ReadRepo(dir string) (info RepoInfo) {
	defer func() {
		if recover() != nil {
			info = RepoInfo{}
		}
	}()
	gitDir, ok := findGitDir(dir)
	if !ok {
		return RepoInfo{}
	}
	common := gitDir
	if b, ok := readSmall(filepath.Join(gitDir, "commondir"), maxRefBytes); ok {
		if p := strings.TrimSpace(string(b)); p != "" && !strings.ContainsAny(p, "\x00\n") {
			common = resolve(gitDir, p)
		}
	}
	info.Tags = map[string]bool{}
	if b, ok := readSmall(filepath.Join(gitDir, "HEAD"), maxRefBytes); ok {
		if ref, ok := symbolicRef(string(b)); ok && strings.HasPrefix(ref, "refs/heads/") {
			info.CurrentBranch = strings.TrimPrefix(ref, "refs/heads/")
		}
	}
	packed := readPacked(common, info.Tags)
	info.DefaultBranch = defaultBranch(common, packed)
	readLooseTags(filepath.Join(common, "refs", "tags"), "", 0, info.Tags, new(int))
	return info
}

// findGitDir climbs from dir and returns the folder of the repository's data: a real .git folder, or the folder a
// .git file names.
func findGitDir(dir string) (string, bool) {
	if dir == "" || !filepath.IsAbs(dir) {
		return "", false
	}
	d := filepath.Clean(dir)
	for i := 0; i < maxUp; i++ {
		g := filepath.Join(d, ".git")
		if fi, err := os.Lstat(g); err == nil {
			switch {
			case fi.IsDir():
				return g, true
			case fi.Mode().IsRegular():
				b, ok := readSmall(g, maxRefBytes)
				if !ok {
					return "", false
				}
				line := strings.TrimSpace(string(b))
				p, found := strings.CutPrefix(line, "gitdir:")
				p = strings.TrimSpace(p)
				if !found || p == "" || strings.ContainsAny(p, "\x00\n") {
					return "", false
				}
				return resolve(d, p), true
			}
			return "", false // a link or something else: not used
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return "", false
}

func resolve(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(base, p)
}

// readSmall reads a regular file (never a link) of at most max bytes; a bigger one is not read at all.
func readSmall(path string, max int64) ([]byte, bool) {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > max {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(b)) > max {
		return nil, false
	}
	return b, true
}

// symbolicRef reads "ref: refs/heads/x" (one line).
func symbolicRef(s string) (string, bool) {
	ref, ok := strings.CutPrefix(strings.TrimSpace(s), "ref:")
	ref = strings.TrimSpace(ref)
	if !ok || ref == "" || !cleanRefName(ref) {
		return "", false
	}
	return ref, true
}

func cleanRefName(s string) bool {
	if len(s) > 255 {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == ' ' {
			return false
		}
	}
	return !strings.Contains(s, "..")
}

// readPacked reads packed-refs: the tag names go into tags, and the other refs the default branch can come from are
// returned. Only the first maxPackedBytes are read.
func readPacked(common string, tags map[string]bool) map[string]bool {
	seen := map[string]bool{}
	f, err := os.Open(filepath.Join(common, "packed-refs"))
	if err != nil {
		return seen
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return seen
	}
	b, _ := io.ReadAll(io.LimitReader(f, maxPackedBytes))
	for _, line := range strings.Split(string(b), "\n") {
		if line == "" || line[0] == '#' || line[0] == '^' {
			continue
		}
		_, name, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || !cleanRefName(name) {
			continue
		}
		if t, ok := strings.CutPrefix(name, "refs/tags/"); ok {
			if len(tags) < MaxTags {
				tags[t] = true
			}
			continue
		}
		seen[name] = true
	}
	return seen
}

func defaultBranch(common string, packed map[string]bool) string {
	if b, ok := readSmall(filepath.Join(common, "refs", "remotes", "origin", "HEAD"), maxRefBytes); ok {
		if ref, ok := symbolicRef(string(b)); ok {
			if name, ok := strings.CutPrefix(ref, "refs/remotes/origin/"); ok && name != "" {
				return name
			}
		}
	}
	for _, name := range []string{"main", "master"} {
		for _, ref := range []string{"refs/heads/" + name, "refs/remotes/origin/" + name} {
			if packed[ref] {
				return name
			}
			if fi, err := os.Lstat(filepath.Join(common, filepath.FromSlash(ref))); err == nil && fi.Mode().IsRegular() {
				return name
			}
		}
	}
	return ""
}

// readLooseTags walks refs/tags: names are relative to it (rel/v2). It looks at no more than MaxRefFiles entries.
func readLooseTags(dir, prefix string, depth int, tags map[string]bool, looked *int) {
	if depth > maxTagDepth {
		return
	}
	f, err := os.Open(dir)
	if err != nil {
		return
	}
	defer f.Close()
	for {
		ents, err := f.ReadDir(64)
		for _, e := range ents {
			if *looked >= MaxRefFiles || len(tags) >= MaxTags {
				return
			}
			*looked++
			switch {
			case e.Type().IsRegular():
				if n := prefix + e.Name(); cleanRefName(n) {
					tags[n] = true
				}
			case e.IsDir():
				readLooseTags(filepath.Join(dir, e.Name()), prefix+e.Name()+"/", depth+1, tags, looked)
			}
		}
		if err != nil {
			return
		}
	}
}

// CommandDirs are the folders a Bash command's simple commands run in, in order and without repeats: the call's folder
// (cwd) as changed by a `cd X` that is a literal path, and for a `git -C X`, X. A path from a variable, `~` or `-` is
// not read: the folder before it stays. A caller reads the repository of each and takes the first that makes the
// command count.
func CommandDirs(command, cwd string) []string {
	cmds := shellcmd.Parse(command)
	sort.SliceStable(cmds, func(i, j int) bool {
		if cmds[i].Group != cmds[j].Group {
			return cmds[i].Group < cmds[j].Group
		}
		return cmds[i].Seq < cmds[j].Seq
	})
	var out []string
	add := func(d string) {
		for _, x := range out {
			if x == d {
				return
			}
		}
		out = append(out, d)
	}
	dir := cwd
	for _, c := range cmds {
		w := c.Words
		if len(w) == 0 {
			continue
		}
		switch {
		case w[0] == "cd":
			if len(w) == 2 {
				if p, ok := literalDir(dir, w[1]); ok {
					dir = p
				}
			}
		case baseName(w[0]) == "git" && len(w) > 2 && w[1] == "-C":
			if p, ok := literalDir(dir, w[2]); ok {
				add(p)
			} else {
				add(dir)
			}
		default:
			add(dir)
		}
	}
	return out
}

// literalDir joins a literal folder name to base. A name the shell would change (a variable, ~, a command, -) is not.
func literalDir(base, p string) (string, bool) {
	if p == "" || p == "-" || strings.ContainsAny(p, "$`*?[{(\\\n") || strings.HasPrefix(p, "-") || strings.HasPrefix(p, "~") { // ~ is Bash's only at the start: RUNNER~1 is a name
		return "", false
	}
	if b, ok := bashAbsOnWindows(p); ok { // /c/x is C:\x to Git Bash, as submittedFile reads it (claimsubmit.go)
		return filepath.Clean(b), true
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p), true
	}
	if base == "" {
		return "", false
	}
	return filepath.Join(base, p), true
}

// Builtin lists, as the rules `witness-on` shows and changes. A command's Match is its key as `witness-on add` writes
// it ("buildctl ... push=true").

// BuiltinCommands are the built-in command prefixes with their kinds.
func BuiltinCommands() []Rule {
	out := make([]Rule, 0, len(builtinRules))
	for _, r := range builtinRules {
		out = append(out, Rule{Match: r.key, Kind: r.kind})
	}
	return out
}

// BuiltinTools are the built-in tool names and words of other tools: the tools that write a page are documents, an MCP
// tool with the word publish or release is a release, and one with pull_request and create or merge is a pull request.
func BuiltinTools() []Rule {
	var out []Rule
	for _, d := range docTools {
		out = append(out, Rule{Match: d, Kind: KindDoc})
	}
	for _, w := range releaseWords {
		out = append(out, Rule{Match: w, Kind: KindRelease})
	}
	out = append(out, Rule{Match: "pull_request", Kind: KindPR})
	for _, w := range prCreateWords {
		out = append(out, Rule{Match: w, Kind: KindPR})
	}
	return out
}

// BuiltinPaths are what counts as a document by default: an ending (".md"), a folder at any depth ("docs/").
func BuiltinPaths() []string { return append([]string(nil), docPaths...) }

// BuiltinExcluded are the agent's own working files, which never count.
func BuiltinExcluded() []string { return append([]string(nil), workingFiles...) }
