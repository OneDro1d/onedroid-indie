// SPDX-License-Identifier: Apache-2.0

package checkpoint

// private.go: what the repository's object store must not hold or cannot say. git's objects are readable by everybody who
// can enter the repository, and git keeps of a file's permission bits only whether it is executable. So the content
// of a changed or untracked file that not everybody could read, or that holds a credential (credential.go), goes to the kit's own home (<store>/checkpoint-files,
// 0700, each file 0600 and named by its sha256), and so does a list of the bits of the files and folders that were not open
// to all. Restore reads both.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// PrivateDir is the folder of the kit's home with the content of private files.
const PrivateDir = "checkpoint-files"

// Name is a path as git gives it: bytes, not always UTF-8. In JSON one that is not UTF-8 is base64 after a NUL, which no path
// holds.
type Name string

func (n Name) MarshalText() ([]byte, error) {
	if utf8.ValidString(string(n)) {
		return []byte(n), nil
	}
	return []byte("\x00" + base64.StdEncoding.EncodeToString([]byte(n))), nil
}

func (n *Name) UnmarshalText(b []byte) error {
	if enc, ok := strings.CutPrefix(string(b), "\x00"); ok {
		raw, err := base64.StdEncoding.DecodeString(enc)
		*n = Name(raw)
		return err
	}
	*n = Name(b)
	return nil
}

// bits are the permission bits a file or folder had.
type bits struct {
	Path Name        `json:"path"`
	Perm fs.FileMode `json:"perm"`
	// SHA256 is set when the content is in the kit's home; else git has it.
	SHA256 string `json:"sha256,omitempty"`
	// Link: it is a symbolic link, and that content is where it leads.
	Link bool `json:"link,omitempty"`
}

// private is what one checkpoint keeps of the files and folders that were not open to all.
type private struct {
	Files   []bits `json:"files,omitempty"`
	Folders []bits `json:"folders,omitempty"`
}

// lacking is the classes (0o070 the group, 0o007 the others) that do not have bit in perm.
func lacking(perm, bit fs.FileMode) (classes fs.FileMode) {
	if perm&(bit<<3) == 0 {
		classes |= 0o070
	}
	if perm&bit == 0 {
		classes |= 0o007
	}
	return classes
}

const mayRead, mayEnter = fs.FileMode(0o004), fs.FileMode(0o001)

// keeper collects a checkpoint's private files while Take runs.
type keeper struct {
	store string
	top   *os.Root
	max   int64
	all   bool                   // the worktree, or a folder above it, is closed and does not hold the git folder: nothing in it was open to all
	shut  map[string]fs.FileMode // a folder: the classes that cannot get below it
	kept  map[string]bool        // the files whose content is in the kit's home
	list  private
	fresh int64             // bytes of content the home did not hold yet
	look  time.Duration     // what is left for the search for credentials (credential.go)
	own   func(string) bool // Limits.Own
	late  []Skipped         // files that were written after they were looked at and could not be kept
}

func newKeeper(store, top, gitDir string, lim Limits) (*keeper, error) {
	root, err := os.OpenRoot(top)
	if err != nil {
		return nil, err
	}
	k := &keeper{store: store, top: root, max: lim.MaxFile, look: lookFor(lim.Budget), own: lim.Own, shut: map[string]fs.FileMode{".": 0}, kept: map[string]bool{}}
	if fi, err := root.Stat("."); err == nil {
		k.folder(".", fi)
	}
	git := realPath(gitDir)
	for dir := realPath(top); !k.all; dir = filepath.Dir(dir) {
		if _, holds := inside(dir, git); holds || dir == filepath.Dir(dir) {
			break // who cannot enter this one cannot reach the repository either
		}
		fi, err := os.Stat(dir)
		k.all = err == nil && lacking(fi.Mode().Perm(), mayEnter) != 0
	}
	return k, nil
}

func (k *keeper) folder(dir string, fi fs.FileInfo) {
	if perm := fi.Mode().Perm(); lacking(perm, mayRead)|lacking(perm, mayEnter) != 0 {
		k.list.Folders = append(k.list.Folders, bits{Path: Name(dir), Perm: perm})
	}
}

// closed is the classes that a folder on the way to dir (the worktree's own apart) does not let through.
func (k *keeper) closed(dir string) fs.FileMode {
	if c, ok := k.shut[dir]; ok {
		return c
	}
	c := k.closed(path.Dir(dir))
	if fi, err := k.top.Lstat(filepath.FromSlash(dir)); err == nil && fi.IsDir() {
		k.folder(dir, fi)
		c |= lacking(fi.Mode().Perm(), mayEnter)
	}
	k.shut[dir] = c
	return c
}

// private says whether somebody could not read the file at p, which has the bits perm.
func (k *keeper) private(p string, perm fs.FileMode) bool {
	return k.closed(path.Dir(p)) != 0 || k.all || lacking(perm, mayRead) != 0
}

// keep puts the file at p into the kit's home. why is set when the file cannot be taken.
func (k *keeper) keep(p string) (size int64, why string, err error) {
	f, err := k.top.Open(filepath.FromSlash(p))
	if err != nil {
		return 0, "could not be read", nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return 0, "could not be read", nil
	}
	b, err := io.ReadAll(io.LimitReader(f, k.max+1))
	switch {
	case err != nil:
		return 0, "could not be read", nil
	case int64(len(b)) > k.max:
		return 0, "larger than the per-file cap of " + Human(k.max), nil
	}
	sum, fresh, err := put(k.store, b)
	if err != nil {
		return 0, "", fmt.Errorf("a private file could not be kept in %s: %w", filepath.Join(k.store, PrivateDir), err)
	}
	if fresh {
		k.fresh += int64(len(b))
	}
	k.kept[p] = true
	k.list.Files = append(k.list.Files, bits{Path: Name(p), Perm: fi.Mode().Perm(), SHA256: sum})
	return int64(len(b)), "", nil
}

// keepLink keeps where the symbolic link at p leads.
func (k *keeper) keepLink(p string) (why string, err error) {
	to, err := os.Readlink(filepath.Join(k.top.Name(), filepath.FromSlash(p)))
	if err != nil {
		return "could not be read", nil
	}
	sum, fresh, err := put(k.store, []byte(to))
	if err != nil {
		return "", fmt.Errorf("a private link could not be kept in %s: %w", filepath.Join(k.store, PrivateDir), err)
	}
	if fresh {
		k.fresh += int64(len(to))
	}
	k.kept[p] = true
	k.list.Files = append(k.list.Files, bits{Path: Name(p), Perm: 0o777, SHA256: sum, Link: true})
	return "", nil
}

// note keeps the bits of a file whose content git has, when somebody could not read it, and of its folders.
func (k *keeper) note(p string) {
	k.closed(path.Dir(p))
	if k.kept[p] {
		return
	}
	if fi, err := k.top.Lstat(filepath.FromSlash(p)); err == nil && fi.Mode().IsRegular() && lacking(fi.Mode().Perm(), mayRead) != 0 {
		k.list.Files = append(k.list.Files, bits{Path: Name(p), Perm: fi.Mode().Perm()})
	}
}

// save keeps the list, and returns its name: "" when everything was open to all.
func (k *keeper) save() (string, error) {
	if len(k.list.Files)+len(k.list.Folders) == 0 {
		return "", nil
	}
	b, err := json.Marshal(k.list)
	if err != nil {
		return "", err
	}
	sum, _, err := put(k.store, b)
	return sum, err
}

// put keeps b under its sha256; fresh is false when it was there.
func put(store string, b []byte) (sum string, fresh bool, err error) {
	h := sha256.Sum256(b)
	sum = hex.EncodeToString(h[:])
	dir := filepath.Join(store, PrivateDir, sum[:2])
	p := filepath.Join(dir, sum)
	if had, err := get(store, sum); err == nil && len(had) == len(b) {
		now := time.Now()
		os.Chtimes(p, now, now) // in use again: Prune leaves it alone until this checkpoint is listed
		return sum, false, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, err
	}
	f, err := os.CreateTemp(dir, ".new-*") // 0600
	if err != nil {
		return "", false, err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return sum, true, err
}

// get reads what put kept, and checks that it is that.
func get(store, sum string) ([]byte, error) {
	if raw, err := hex.DecodeString(sum); err != nil || len(raw) != sha256.Size {
		return nil, fmt.Errorf("%q is no sha256", sum)
	}
	p := filepath.Join(store, PrivateDir, sum[:2], sum)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	if h := sha256.Sum256(b); hex.EncodeToString(h[:]) != sum {
		return nil, fmt.Errorf("%s is not what the checkpoint kept there", p)
	}
	return b, nil
}

// was is how the files and folders of a checkpoint were, by path: those that were not open to all.
type was struct{ files, folders map[string]bits }

// private reads the checkpoint's list. Without it nobody knows which files were private, so that is an error.
func (cp *Checkpoint) private(store string) (was, error) {
	w := was{map[string]bits{}, map[string]bits{}}
	if cp.PrivateList == "" {
		return w, nil
	}
	var l private
	b, err := get(store, cp.PrivateList)
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	if err != nil {
		return w, fmt.Errorf("the list of this checkpoint's private files cannot be read, so nothing was restored: %w", err)
	}
	for _, f := range l.Files {
		w.files[string(f.Path)] = f
	}
	for _, f := range l.Folders {
		w.folders[string(f.Path)] = f
	}
	return w, nil
}

// opened is the classes that a folder on the way to p kept out then and lets through now. A folder that is gone is made again
// as it was, so it opens nothing.
func (w was) opened(root *os.Root, p string) (classes fs.FileMode) {
	for dir := path.Dir(p); ; dir = path.Dir(dir) {
		if f, ok := w.folders[dir]; ok {
			if fi, err := root.Stat(filepath.FromSlash(dir)); err == nil {
				classes |= lacking(f.Perm, mayEnter) &^ lacking(fi.Mode().Perm(), mayEnter)
			}
		}
		if dir == "." || dir == "/" {
			if classes&0o070 != 0 { // what the group may not read is not for the others either
				classes |= 0o007
			}
			return classes
		}
	}
}

// makeFolders makes dir and what is missing above it, below root: a folder that was not open to all gets its bits again, any
// other one what the umask leaves of 0755.
func (w was) makeFolders(root *os.Root, dir string) error {
	if dir == "." {
		return nil
	}
	if err := w.makeFolders(root, path.Dir(dir)); err != nil {
		return err
	}
	name := filepath.FromSlash(dir)
	f, known := w.folders[dir]
	perm := fs.FileMode(0o755)
	if known {
		perm = 0o700 // until it has its own
	}
	if err := root.Mkdir(name, perm); errors.Is(err, fs.ErrExist) {
		return nil
	} else if err != nil || !known {
		return err
	}
	return chmod(root, name, f.Perm|0o700)
}

// chmod gives the file or folder at name, below root, exactly the bits perm.
func chmod(root *os.Root, name string, perm fs.FileMode) error {
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Chmod(perm)
}

// sameBytes says whether the regular file at name, below root, holds body.
func sameBytes(root *os.Root, name string, body []byte) bool {
	f, err := root.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(len(body))+1))
	return err == nil && bytes.Equal(b, body)
}
