// SPDX-License-Identifier: Apache-2.0

// Package checkpoint is the worktree checkpoint. At a Claude
// Code session's start the kit snapshots the worktree, untracked files included, as git objects
// in the repository's own object store under the kit's own ref, so `onedroid restore` can bring back
// any file the agent then changed. Claude Code's /rewind does not track files that only Bash
// changed, and untracked files are nobody's.
//
// How: a copy of the repository's index takes the changed, deleted and untracked (not ignored)
// files with `git add -A`; `git write-tree` and `git commit-tree` turn it into a commit;
// refs/valor/checkpoints/<session>/<n> keeps it alive through gc. The developer's own index,
// HEAD, branches and stash are never touched. Unchanged files are already objects, so they cost
// nothing (git deduplicates by content). The content of a changed or untracked file that not everybody could read, or that
// holds a credential, is kept in the kit's own home instead (private.go, credential.go): everybody who can enter the
// repository can read its objects, and they stay when the file is deleted.
//
// What it does not do: take ignored files (build output, .env files listed in .gitignore),
// nested repositories or submodules, or files over the caps (listed in Skipped). It runs none of the
// repository's own programs (hooks, filters): git works in a folder of the kit's own (gitx.Own), without the
// repository's settings. So a changed file that a filter would convert (Git LFS) is taken as it is on disk. The ref is not
// pushed by a plain `git push`, but `git push --mirror` would push it.
package checkpoint

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
)

// ErrNotRepo: the folder is not inside a git worktree, so there is nothing to checkpoint.
var ErrNotRepo = errors.New("not inside a git worktree")

// showToplevel is Take's first git call, which finds the worktree; a test replaces it to make that call run out of time.
var showToplevel = gitx.RunTimeout

// Limits caps what one checkpoint takes and how long it may run.
type Limits struct {
	MaxFile  int64         // a changed or untracked file larger than this is skipped
	MaxTotal int64         // changed and untracked files are taken until their sizes reach this
	Budget   time.Duration // the whole checkpoint, every git call included
	// Own says whether text holds a key that the person registered, or whether that could not be found out; nil when there is
	// none. The recorder knows them.
	Own func(text string) bool
}

// Default: 5 MiB a file, 100 MiB in all, 20 s (the SessionStart hook waits for it).
var Default = Limits{MaxFile: 5 << 20, MaxTotal: 100 << 20, Budget: 20 * time.Second}

// Skipped is a file the checkpoint did not take, and why.
type Skipped struct {
	Path   Name   `json:"path"`
	Size   int64  `json:"size,omitempty"`
	Reason string `json:"reason"`
}

// Checkpoint is one snapshot, as kept in the kit's store (checkpoints.jsonl).
type Checkpoint struct {
	SessionID string    `json:"session_id"`
	N         int       `json:"n"` // 0 for the session's first start, 1 for its first resume, …
	Ref       string    `json:"ref"`
	Commit    string    `json:"commit"`
	Tree      string    `json:"tree"`
	Head      string    `json:"head,omitempty"` // the HEAD it was taken on; empty in a repository with no commit
	Worktree  string    `json:"worktree"`
	GitDir    string    `json:"git_dir"`
	At        time.Time `json:"at"`
	Files     int       `json:"files"`     // files in the snapshot
	Changed   int       `json:"changed"`   // changed, deleted and untracked files taken on top of the index
	NewBytes  int64     `json:"new_bytes"` // file content that was not kept yet, before compression
	Skipped   []Skipped `json:"skipped,omitempty"`
	// PrivateList names the list of the files and folders that were not open to all, in the kit's home (private.go);
	// empty when all were.
	PrivateList string `json:"private_list,omitempty"`
	TookMS      int64  `json:"took_ms"`
}

// leastTime is what a git call gets when the budget is nearly used up; a test takes it away.
var leastTime = 100 * time.Millisecond

// Take snapshots the worktree that dir is in; store is the kit's home. It returns ErrNotRepo outside a git worktree.
func Take(store, dir, session string, now time.Time, lim Limits) (_ *Checkpoint, err error) {
	defer func() {
		if errors.Is(err, gitx.ErrTimeout) { // whichever git call it was: a slow git is the budget running out
			err = fmt.Errorf("checkpoint took longer than %s", lim.Budget)
		}
	}()
	start := time.Now()
	deadline := start.Add(lim.Budget)
	left := func() time.Duration {
		return max(time.Until(deadline), leastTime)
	}
	top, err := showToplevel(left(), dir, "rev-parse", "--show-toplevel")
	if errors.Is(err, gitx.ErrTimeout) { // not a folder outside a worktree (#110)
		return nil, err
	}
	if err != nil || top == "" {
		return nil, ErrNotRepo
	}
	top = filepath.Clean(filepath.FromSlash(top))
	own, err := gitx.OpenOwn(top, left) // this runs at every session start, in whatever folder it is
	if err != nil {
		return nil, err
	}
	defer own.Close()
	g := func(env []string, stdin []byte, args ...string) ([]byte, error) {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("checkpoint took longer than %s", lim.Budget)
		}
		return own.Run(env, stdin, args...)
	}
	str := func(env []string, stdin []byte, args ...string) (string, error) {
		b, err := g(env, stdin, args...)
		return strings.TrimRight(string(b), "\r\n"), err
	}
	head, _ := own.Ask("rev-parse", "--verify", "-q", "HEAD^{commit}") // empty before the first commit

	// own's index is a copy of the developer's: its stat cache makes the scan fast, and the copy is the
	// only index this package ever writes.
	out, err := g(nil, nil, "ls-files", "-z", "--modified", "--others", "--deleted", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	cp := &Checkpoint{SessionID: session, Head: head, Worktree: top, GitDir: own.Common, At: now.UTC()}
	keep, err := newKeeper(store, top, own.Common, lim)
	if err != nil {
		return nil, err
	}
	defer keep.top.Close()
	kitDir, inTop := inside(realPath(top), realPath(filepath.Join(store, PrivateDir)))
	var take, regular []string
	size := map[string]int64{}
	looked := map[string]fs.FileInfo{} // as each file or link was when it was looked at; none for one that was gone
	var total int64
	for _, p := range uniq(splitNul(out)) {
		if strings.Contains("/"+p, "/"+filepath.Base(own.Dir)+"/") {
			continue // the folder for temporary files is in the worktree, and own with it
		}
		if inTop && strings.HasPrefix(p, kitDir+"/") {
			continue // the kit's home is in the worktree: what earlier checkpoints kept is not taken again
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("checkpoint took longer than %s", lim.Budget)
		}
		fi, err := os.Lstat(filepath.Join(top, filepath.FromSlash(strings.TrimSuffix(p, "/"))))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			take = append(take, p) // deleted since the index: the snapshot records it as gone
		case err != nil:
			cp.Skipped = append(cp.Skipped, Skipped{Path: Name(p), Reason: "could not be read"})
		case fi.IsDir():
			cp.Skipped = append(cp.Skipped, Skipped{Path: Name(strings.TrimSuffix(p, "/")), Reason: "a nested repository, not taken"})
		case fi.Mode()&fs.ModeSymlink != 0 && keep.private(p, 0o777): // a link's own bits say nothing
			why, err := keep.keepLink(p)
			if err != nil {
				return nil, err
			}
			if why != "" {
				cp.Skipped = append(cp.Skipped, Skipped{Path: Name(p), Reason: why})
			}
		case fi.Mode()&fs.ModeSymlink != 0:
			looked[p] = fi
			take = append(take, p)
		case !fi.Mode().IsRegular():
			cp.Skipped = append(cp.Skipped, Skipped{Path: Name(p), Reason: "not a regular file"})
		case fi.Size() > lim.MaxFile:
			cp.Skipped = append(cp.Skipped, Skipped{Path: Name(p), Size: fi.Size(),
				Reason: "larger than the per-file cap of " + Human(lim.MaxFile)})
		case total+fi.Size() > lim.MaxTotal:
			cp.Skipped = append(cp.Skipped, Skipped{Path: Name(p), Size: fi.Size(),
				Reason: "the total cap of " + Human(lim.MaxTotal) + " was reached"})
		case keep.private(p, fi.Mode().Perm()) || keep.credential(p):
			n, why, err := keep.keep(p)
			if err != nil {
				return nil, err
			}
			if why != "" {
				cp.Skipped = append(cp.Skipped, Skipped{Path: Name(p), Reason: why})
			}
			total += n
		default:
			total += fi.Size()
			looked[p] = fi
			take = append(take, p)
			regular = append(regular, p)
			size[p] = fi.Size()
		}
	}
	var known map[string]bool // what git's index has
	still := func() error {   // take is what git may read now
		var gone []string
		var err error
		if take, gone, err = keep.changedSince(take, looked); err != nil || len(gone) == 0 {
			return err
		}
		if known == nil {
			b, err := g(nil, nil, "ls-files", "-z")
			if err != nil {
				return err
			}
			known = map[string]bool{}
			for _, p := range splitNul(b) {
				known[p] = true
			}
		}
		for _, p := range gone { // git records one that its index has as gone, and takes no list with a name that it does not know
			if known[p] {
				take = append(take, p)
			}
		}
		return nil
	}
	if len(take) > 0 {
		lookedAll()
		if err := still(); err != nil {
			return nil, err
		}
		cp.NewBytes = newBytes(g, regular, take, size)
		// Files come and go while a session starts, and git ends at one that it cannot open: look again, and leave that one out.
		for try := 1; len(take) > 0; try++ {
			if err := still(); err != nil {
				return nil, err
			}
			if len(take) == 0 {
				break
			}
			beforeAdd()
			_, err := g(nil, []byte(strings.Join(take, "\x00")+"\x00"), "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul")
			if err == nil {
				break
			}
			if try == 5 {
				return nil, err
			}
		}
		cp.Skipped = append(cp.Skipped, keep.late...)
	}
	cp.Changed = len(take) + len(keep.kept)
	tree, err := str(nil, nil, "write-tree", "--missing-ok") // a partial clone's index names objects that are not here
	if err != nil {
		return nil, err
	}
	files, err := g(nil, nil, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	cp.Tree, cp.Files = tree, bytes.Count(files, []byte{0})+len(keep.kept)
	for _, p := range uniq(splitNul(files)) {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("checkpoint took longer than %s", lim.Budget)
		}
		if keep.kept[p] {
			cp.Files-- // git's index has it too
		}
		keep.note(p)
	}
	cp.NewBytes += keep.fresh
	if cp.PrivateList, err = keep.save(); err != nil {
		return nil, err
	}

	key := refKey(session)
	existing, err := own.Ask("for-each-ref", "--format=%(refname)", "refs/valor/checkpoints/"+key+"/")
	if err != nil {
		return nil, err
	}
	cp.N = nextN(store, session, own.Common, len(gitx.Lines(existing)))
	cp.Ref = fmt.Sprintf("refs/valor/checkpoints/%s/%d", key, cp.N)

	date := now.UTC().Format(time.RFC3339)
	who := []string{"GIT_AUTHOR_NAME=OneDroid Valor", "GIT_AUTHOR_EMAIL=valor@localhost", "GIT_AUTHOR_DATE=" + date,
		"GIT_COMMITTER_NAME=OneDroid Valor", "GIT_COMMITTER_EMAIL=valor@localhost", "GIT_COMMITTER_DATE=" + date}
	args := []string{"commit-tree", "--no-gpg-sign", tree}
	if head != "" {
		args = append(args, "-p", head)
	}
	msg := fmt.Sprintf("valor checkpoint: session %s, start %d\n\nThe worktree when the session started, untracked files included.\nBring a file back with: onedroid restore %s <path>\n", session, cp.N, session)
	args = append(args, "-m", msg)
	if cp.Commit, err = str(who, nil, args...); err != nil {
		return nil, err
	}
	// The ref must not exist yet, so a checkpoint never replaces another.
	if err := own.NewRef(cp.Ref, cp.Commit); err != nil {
		return nil, err
	}
	cp.TookMS = time.Since(start).Milliseconds()
	return cp, nil
}

// lookedAll and beforeAdd do nothing; a test replaces them to change files after they were looked at, and right before git
// reads them.
var lookedAll, beforeAdd = func() {}, func() {}

// newBytes: the content of the regular files in take that the object store does not hold yet. The files are hashed without
// writing (the same filters as git add), then looked up. It is a figure for people: when git cannot say it, because a file
// went away meanwhile, all of them count as new.
func newBytes(g func([]string, []byte, ...string) ([]byte, error), regular, take []string, size map[string]int64) int64 {
	taken := map[string]bool{}
	for _, p := range take {
		taken[p] = true
	}
	var paths []string
	var n, all int64
	for _, p := range regular {
		if !taken[p] {
			continue
		}
		all += size[p]
		if strings.ContainsAny(p, "\n\r") {
			n += size[p] // a name --stdin-paths cannot carry: counted as new
			continue
		}
		paths = append(paths, p)
	}
	if len(paths) == 0 {
		return n
	}
	out, err := g(nil, []byte(strings.Join(paths, "\n")+"\n"), "hash-object", "--stdin-paths")
	shas := gitx.Lines(string(out))
	if err != nil || len(shas) != len(paths) {
		return all
	}
	check, err := g(nil, []byte(strings.Join(shas, "\n")+"\n"), "cat-file", "--batch-check")
	if err != nil {
		return all
	}
	seen := map[string]bool{}
	for i, line := range gitx.Lines(string(check)) {
		if i < len(paths) && strings.HasSuffix(line, " missing") && !seen[shas[i]] {
			seen[shas[i]] = true
			n += size[paths[i]]
		}
	}
	return n
}

// Restored is one file restore wrote, or left alone.
type Restored struct {
	Path      string `json:"path"`             // relative to the worktree
	Backup    string `json:"backup,omitempty"` // where the file that was there is now
	Unchanged bool   `json:"unchanged,omitempty"`
	Skipped   string `json:"skipped,omitempty"` // why this file was not written
}

// Restore brings target (a file or a folder) back to how it was in cp. A file that is there and
// differs is kept beside it as <name>.valor-bak-<time>. It never writes outside cp's worktree, and a file it writes is
// never readable by more people than the one taken, or the one it replaces. store is the kit's home.
func Restore(store string, cp *Checkpoint, target string, now time.Time) ([]Restored, error) {
	root := realPath(cp.Worktree)
	full, err := filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	rel, ok := inside(root, realPath(full))
	if !ok {
		return nil, fmt.Errorf("%s is outside the worktree this checkpoint was taken in (%s)", target, cp.Worktree)
	}
	skipped := map[string]string{}
	for _, s := range cp.Skipped {
		skipped[string(s.Path)] = s.Reason
	}
	if why, ok := skipped[rel]; ok {
		return nil, fmt.Errorf("%s was not captured at session start: %s", rel, why)
	}
	then, err := cp.private(store)
	if err != nil {
		return nil, err
	}
	args := []string{"ls-tree", "-r", "-z", "--full-tree", cp.Commit}
	if rel != "." {
		args = append(args, "--", rel)
	}
	own, err := gitx.OpenOwn(root, func() time.Duration { return time.Minute })
	if err != nil {
		return nil, err
	}
	defer own.Close()
	below, err := os.OpenRoot(root) // files are made through it: a folder swapped for a link cannot lead them out
	if err != nil {
		return nil, err
	}
	defer below.Close()
	out, err := own.Run(nil, nil, args...)
	if err != nil {
		return nil, err
	}
	type entry struct{ mode, typ, sha, path string }
	wanted := func(p string) bool { return rel == "." || p == rel || strings.HasPrefix(p, rel+"/") }
	var es []entry
	for _, rec := range splitNul(out) {
		meta, path, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			continue
		}
		if wanted(path) && then.files[path].SHA256 == "" {
			es = append(es, entry{f[0], f[1], f[2], path})
		}
	}
	for p, f := range then.files {
		if f.SHA256 != "" && wanted(p) { // its content is in the kit's home
			mode := "100644"
			if f.Link {
				mode = "120000"
			} else if f.Perm&0o100 != 0 {
				mode = "100755"
			}
			es = append(es, entry{mode, "blob", "", p})
		}
	}
	sort.Slice(es, func(i, j int) bool { return es[i].path < es[j].path })
	if len(es) == 0 {
		return nil, fmt.Errorf("%s is not in the checkpoint of session %s: it was ignored by .gitignore, deleted before the session started, or never there", rel, cp.SessionID)
	}
	stamp := now.Local().Format("20060102T150405")
	var res []Restored
	for _, e := range es {
		r := Restored{Path: e.path}
		if why, ok := skipped[e.path]; ok {
			r.Skipped = "not captured at session start: " + why
			res = append(res, r)
			continue
		}
		if e.typ != "blob" {
			r.Skipped = "a submodule, not restored"
			res = append(res, r)
			continue
		}
		dest := filepath.Join(root, filepath.FromSlash(e.path))
		dir, ok := inside(root, realPath(filepath.Dir(dest)))
		if !ok {
			r.Skipped = "its folder now leads outside the worktree"
			res = append(res, r)
			continue
		}
		file, private := then.files[e.path]
		var body []byte
		if file.SHA256 != "" {
			if body, err = get(store, file.SHA256); err != nil {
				err = fmt.Errorf("%s: what the checkpoint kept of it cannot be read: %w", e.path, err)
			}
		} else {
			body, err = own.Run(nil, nil, "cat-file", "blob", e.sha)
		}
		if err != nil {
			return res, err
		}
		link, exec := e.mode == "120000", e.mode == "100755"
		perm, known := os.FileMode(0o644), false // not known: less the umask, as git writes it
		if exec {
			perm = 0o755
		}
		if private {
			perm, known = file.Perm, true
		}
		had := perm // its own bits, whatever its folders let through
		perm &^= then.opened(below, e.path)
		name := filepath.Join(filepath.FromSlash(dir), filepath.Base(dest)) // below the worktree
		if fi, err := below.Lstat(name); err == nil {
			if same(below, name, fi, body, link, exec) {
				now := fi.Mode().Perm()
				if narrow := noWider(now, had); !link && narrow != now { // the same bytes, open to more people since
					err = chmod(below, name, narrow)
				} else {
					r.Unchanged = true
				}
				if err != nil {
					return res, err
				}
				res = append(res, r)
				continue
			}
			if fi.IsDir() {
				r.Skipped = "a folder is there now"
				res = append(res, r)
				continue
			}
			if fi.Mode().IsRegular() {
				perm, known = noWider(perm, fi.Mode().Perm()), true
			}
			r.Backup = dest + ".valor-bak-" + stamp
			if err := os.Rename(dest, r.Backup); err != nil {
				return res, err
			}
		}
		if err := then.makeFolders(below, dir); err != nil {
			return res, err
		}
		if link {
			err = os.Symlink(string(body), dest)
		} else {
			betweenCheckAndWrite()
			err = writeNew(below, name, body, perm, known)
		}
		if err != nil {
			return res, err
		}
		res = append(res, r)
	}
	return res, nil
}

// betweenCheckAndWrite does nothing; a test replaces it to put a link in the way at the worst moment.
var betweenCheckAndWrite = func() {}

// writeNew writes a file that must not be there (a link at its name is refused, not followed), below root, with exactly
// the bits perm, or (exactly false) with those the umask leaves of them.
func writeNew(root *os.Root, name string, body []byte, perm os.FileMode, exactly bool) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if exactly {
		if err := f.Chmod(perm); err != nil {
			f.Close()
			return err
		}
	}
	_, werr := f.Write(body)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// noWider is perm without what now does not let the group or others read.
func noWider(perm, now os.FileMode) os.FileMode {
	if now&0o040 == 0 {
		perm &^= 0o070
	}
	if now&0o004 == 0 {
		perm &^= 0o007
	}
	return perm
}

func same(root *os.Root, name string, fi fs.FileInfo, body []byte, link, exec bool) bool {
	if link {
		t, err := os.Readlink(filepath.Join(root.Name(), name))
		return err == nil && fi.Mode()&fs.ModeSymlink != 0 && t == string(body)
	}
	return fi.Mode().IsRegular() && (fi.Mode().Perm()&0o100 != 0) == exec && sameBytes(root, name, body)
}

// inside reports p's path relative to root (slash-separated) when p is root or below it.
func inside(root, p string) (string, bool) {
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// realPath resolves symbolic links in the longest part of p that exists (/tmp on macOS is a link).
func realPath(p string) string {
	p = filepath.Clean(p)
	var tail []string
	for {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(append([]string{r}, tail...)...)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return filepath.Join(append([]string{p}, tail...)...)
		}
		tail = append([]string{filepath.Base(p)}, tail...)
		p = parent
	}
}

var reKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// refKey is the ref component for a session id: the id when it is a plain name (Claude Code's are
// UUIDs), else a hash, so no id can name a ref outside refs/valor/checkpoints/.
func refKey(session string) string {
	if reKey.MatchString(session) {
		return session
	}
	sum := sha256.Sum256([]byte(session))
	return "h-" + hex.EncodeToString(sum[:12])
}

func splitNul(b []byte) []string {
	var out []string
	for _, s := range strings.Split(string(b), "\x00") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func uniq(ss []string) []string {
	sort.Strings(ss)
	out := ss[:0]
	for i, s := range ss {
		if i == 0 || s != ss[i-1] {
			out = append(out, s)
		}
	}
	return out
}

// Human is a byte count for people: 0 B, 812 B, 4.0 KiB, 12.3 MiB.
func Human(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	case n < 1<<30:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
}

// The store: one JSON line per checkpoint in <store>/checkpoints.jsonl, 0600.

const storeFile = "checkpoints.jsonl"

// Append adds cp to the store's list.
func Append(store string, cp *Checkpoint) error {
	if err := os.MkdirAll(store, 0o700); err != nil {
		return err
	}
	return appendLine(store, cp)
}

// List returns every checkpoint in the store that was not deleted, oldest first. A line that cannot be read is skipped.
func List(store string) ([]Checkpoint, error) {
	all, closed, _, err := lines(store)
	return open(all, closed), err
}

// unread is a line of the list that is neither a checkpoint nor the end of one.
type unread struct {
	line int
	text string
}

// lines is every checkpoint that was ever listed, which of them a closing line ends (prune.go), and the lines that cannot be
// read.
func lines(store string) (all []Checkpoint, closed map[string]bool, bad []unread, err error) {
	closed = map[string]bool{}
	f, err := os.Open(filepath.Join(store, storeFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, closed, nil, nil
	}
	if err != nil {
		return nil, closed, nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for n := 1; sc.Scan(); n++ {
		var c Checkpoint
		if json.Unmarshal(sc.Bytes(), &c) == nil && c.Commit != "" {
			all = append(all, c)
			continue
		}
		var e closing
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Pruned != "" {
			closed[key(e.GitDir, e.Ref, e.Pruned)] = true
		} else if text := strings.TrimSpace(sc.Text()); text != "" {
			bad = append(bad, unread{n, text})
		}
	}
	return all, closed, bad, sc.Err()
}

// Find returns the session's checkpoint number n, or number 0 (the session's start) when n < 0.
// session may be the start of an id, as long as it names one session.
func Find(store, session string, n int) (*Checkpoint, error) {
	all, err := List(store)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, c := range all {
		if strings.HasPrefix(c.SessionID, session) {
			ids[c.SessionID] = true
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("no checkpoint for a session starting %q (onedroid checkpoints lists them)", session)
	}
	if len(ids) > 1 {
		return nil, fmt.Errorf("%q names %d sessions; give more of the id", session, len(ids))
	}
	var best *Checkpoint
	for i := range all {
		c := &all[i]
		if !ids[c.SessionID] {
			continue
		}
		if n >= 0 && c.N == n {
			return c.usable()
		}
		if n < 0 && (best == nil || c.N < best.N) {
			best = c
		}
	}
	if best == nil {
		return nil, fmt.Errorf("session has no checkpoint number %d", n)
	}
	return best.start()
}
