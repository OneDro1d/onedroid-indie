// SPDX-License-Identifier: Apache-2.0

package gitx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrReftable: the repository keeps its refs as a reftable, which only git itself can change.
var ErrReftable = errors.New("this repository keeps its refs as a reftable: delete it there with git update-ref -d")

// DropRef deletes the ref name, if it still is sha, from the repository whose git folder is common. A ref or a repository that
// is not there is no error. As in NewRef git is not asked, because it would run the repository's hooks: the ref goes the way
// git deletes one, under the same lock files, first from packed-refs and then as a file.
func DropRef(common, name, sha string) error {
	parts := strings.Split(name, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, "\\\x00") {
			return fmt.Errorf("%q is no name of a ref", name)
		}
	}
	if parts[0] != "refs" || len(parts) < 3 || !filepath.IsAbs(common) {
		return fmt.Errorf("%q is no name of a ref", name)
	}
	if _, err := os.Stat(common); errors.Is(err, fs.ErrNotExist) {
		return nil // the repository is gone, and the ref with it
	}
	if fi, err := os.Stat(filepath.Join(common, "reftable")); err == nil && fi.IsDir() {
		return ErrReftable
	}
	dir := common
	for _, p := range parts[:len(parts)-1] {
		dir = filepath.Join(dir, p)
		fi, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return dropPacked(common, name, sha) // git removes an empty folder when it packs its refs
		}
		if err != nil || !fi.IsDir() {
			return fmt.Errorf("%s is not a folder", dir) // a link could lead out of the repository
		}
	}
	ref := filepath.Join(dir, parts[len(parts)-1])
	unlock, err := lockRef(ref)
	if err != nil {
		return err
	}
	defer unlock()
	b, err := os.ReadFile(ref)
	loose := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if loose && strings.TrimSpace(string(b)) != sha {
		return fmt.Errorf("the ref %s is another commit now", name)
	}
	if err := dropPacked(common, name, sha); err != nil {
		return err
	}
	if loose {
		return os.Remove(ref)
	}
	return nil
}

func lockRef(path string) (func(), error) {
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return nil, fmt.Errorf("git is at work on it, or left a lock behind: %w", err)
	}
	f.Close()
	return func() { os.Remove(path + ".lock") }, nil
}

// dropPacked takes the ref out of packed-refs, where git gc puts them: its line, and the line after it that peels a tag.
func dropPacked(common, name, sha string) error {
	p := filepath.Join(common, "packed-refs")
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", p)
	}
	b, err := os.ReadFile(p)
	if err != nil || !strings.Contains(string(b), " "+name+"\n") {
		return err
	}
	f, err := os.OpenFile(p+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return fmt.Errorf("git is at work on it, or left a lock behind: %w", err)
	}
	b, err = os.ReadFile(p) // under the lock
	var out strings.Builder
	mine := false
	for _, l := range strings.SplitAfter(string(b), "\n") {
		if mine && strings.HasPrefix(l, "^") {
			continue
		}
		at, ref, _ := strings.Cut(strings.TrimSuffix(l, "\n"), " ")
		if mine = ref == name; mine {
			if at != sha && err == nil {
				err = fmt.Errorf("the ref %s is another commit now", name)
			}
			continue
		}
		out.WriteString(l)
	}
	if err == nil {
		_, err = f.WriteString(out.String())
	}
	if err == nil {
		err = f.Chmod(fi.Mode().Perm())
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(p+".lock", p)
	}
	if err != nil {
		os.Remove(p + ".lock")
	}
	return err
}
