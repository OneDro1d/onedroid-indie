// SPDX-License-Identifier: Apache-2.0

// Package plugins carries the Claude Code plugins that ship inside the onedroid binary. Today that is argus-claims:
// the run skill, its four agents, its hooks and the Python 3.12 standard-library toolkit that the plugin's MCP server
// and hooks start. The tree under plugins/argus-claims is the same one a person gets from
// "/plugin marketplace add OneDro1d/onedroid-indie"; the binary embeds it so "onedroid audit" can write it to a folder
// and start Claude Code with --plugin-dir there.
//
// A Go embed cannot reach a parent folder, so this file sits in plugins/, beside the tree it embeds. Only what the
// plugin runs is embedded: its manifest, skill, agents, hooks, prompts, schemas and the toolkit's modules. The
// toolkit's tests stay in the repository.
package plugins

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// Name is the plugin's name, as its plugin.json gives it. The MCP tool names the run depends on are
// mcp__plugin_argus-claims_tools__*.
const Name = "argus-claims"

// StampName is the file Extract writes last. It says which version was written; Extract does not take its word for what the
// folder holds.
const StampName = ".onedroid-plugin-stamp"

// Embedded is the plugin tree, rooted at argus-claims/. The "all:" prefix keeps .claude-plugin, which a plain
// pattern would skip because its name starts with a dot.
//
//go:embed all:argus-claims/.claude-plugin argus-claims/agents argus-claims/hooks argus-claims/prompts argus-claims/schemas argus-claims/skills argus-claims/toolkit/*.py argus-claims/toolkit/prompts
var Embedded embed.FS

// Tree returns the embedded plugin with the argus-claims/ prefix removed: .claude-plugin/plugin.json, skills/run/SKILL.md,
// toolkit/plugin_launch.py and so on.
func Tree() fs.FS {
	sub, err := fs.Sub(Embedded, Name)
	if err != nil { // only a malformed name fails, and Name is a constant
		panic(err)
	}
	return sub
}

// Stamp is what Extract writes into the stamp file for a version of onedroid: the version and a hash of every embedded
// path and byte, so a build with the same version text but another plugin tree is not mistaken for this one.
func Stamp(fsys fs.FS, version string) (string, error) {
	h := sha256.New()
	files, err := listFiles(fsys)
	if err != nil {
		return "", err
	}
	for _, name := range files {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", name, len(b))
		h.Write(b)
	}
	return "onedroid " + strings.TrimSpace(version) + "\nsha256 " + hex.EncodeToString(h.Sum(nil)) + "\n", nil
}

// Install writes the embedded plugin to dir; see Extract.
func Install(dir, version string) (written bool, err error) {
	return Extract(Tree(), dir, version)
}

// Extract makes dir hold the files of fsys (0644, folders 0755), the stamp file, and nothing else, and says whether it
// changed anything. It compares every file with fsys on every call: a stamp says which version was written, not what is
// there now. Only what differs is written, so a running Claude Code session's plugin folder is not rewritten under it. dir
// is the kit's own folder: what fsys does not hold is removed from it, because Python and Claude Code would load it.
//
// It changes only what is below dir. It refuses, with an error that names the path, a path that would leave dir, and a
// folder, dir too, that is a symbolic link or belongs to another account (root's is fine). A link above dir is followed.
// Another program of the same account can still change a file after this check.
//
// Several may run at once. Windows does not replace a file that another one has open: then this one compares again, until
// the other is done, and gives up after busyWait.
func Extract(fsys fs.FS, dir, version string) (written bool, err error) {
	for end := time.Now().Add(busyWait); ; time.Sleep(20 * time.Millisecond) {
		w, err := extract(fsys, dir, version)
		written = written || w
		if err == nil || !busy(err) || time.Now().After(end) {
			return written, err
		}
	}
}

// busyWait is how long Extract goes on while files are in use; a var so a test can lower it.
var busyWait = 10 * time.Second

func extract(fsys fs.FS, dir, version string) (written bool, err error) {
	if strings.TrimSpace(dir) == "" {
		return false, errors.New("plugins: no folder to write to")
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return false, err
	}
	stamp, err := Stamp(fsys, version)
	if err != nil {
		return false, err
	}
	files, err := listFiles(fsys)
	if err != nil {
		return false, err
	}
	if err := mkdirBelow(root, root); err != nil {
		return false, err
	}
	keep := map[string]bool{StampName: false} // true: a folder
	for _, name := range files {
		keep[name] = false
		for p := path.Dir(name); p != "."; p = path.Dir(p) {
			keep[p] = true
		}
	}
	if written, err = removeOthers(root, "", keep); err != nil {
		return written, err
	}
	stampPath := filepath.Join(root, StampName)
	stamped := holds(stampPath, []byte(stamp))
	if !stamped { // a run that stops half way leaves no stamp of another version
		if err := os.Remove(stampPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return written, err
		}
	}
	for _, name := range files {
		target, err := safeJoin(root, name)
		if err != nil {
			return written, err
		}
		if err := mkdirBelow(root, filepath.Dir(target)); err != nil {
			return written, err
		}
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return written, err
		}
		if holds(target, b) {
			continue
		}
		if err := writeFile(target, b); err != nil {
			return written, err
		}
		written = true
	}
	if stamped {
		return written, nil
	}
	return true, writeFile(stampPath, []byte(stamp))
}

// reTemp is the name safefile.WriteAtomic gives a file while it writes it: another onedroid may be writing one here now.
// Nothing loads a file of that name.
var reTemp = regexp.MustCompile(`^\..+\.[0-9]+\.tmp$`)

// removeOthers removes what is in root's folder rel and not in keep (slash paths, and whether each is a folder). It
// follows no link. A folder where a file goes is an error. A link or a file where a folder goes is left for mkdirBelow
// to refuse.
func removeOthers(root, rel string, keep map[string]bool) (removed bool, err error) {
	dir := filepath.Join(root, filepath.FromSlash(rel))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		name := path.Join(rel, e.Name())
		folder, kept := keep[name]
		switch {
		case kept && e.IsDir() && !folder:
			return removed, fmt.Errorf("plugins: %s is a folder where a file goes: remove it and start again", filepath.Join(dir, e.Name()))
		case kept && e.IsDir():
			below, err := removeOthers(root, name, keep)
			removed = removed || below
			if err != nil {
				return removed, err
			}
		case kept, reTemp.MatchString(e.Name()) && e.Type().IsRegular():
		default:
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				return removed, err
			}
			removed = true
		}
	}
	return removed, nil
}

// holds says whether target is a regular file, no link, with exactly the bytes b, that no other account but root owns or
// may write to (Windows has neither that owner nor those bits).
func holds(target string, b []byte) bool {
	info, err := os.Lstat(target)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(b)) || othersMayWrite(info) || foreign(info) {
		return false
	}
	got, err := os.ReadFile(target)
	return err == nil && bytes.Equal(got, b)
}

func othersMayWrite(info fs.FileInfo) bool {
	return runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0
}

// listFiles is every regular file of fsys, as a slash path, sorted.
func listFiles(fsys fs.FS) ([]string, error) {
	var files []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("plugins: %s is not a regular file", p)
		}
		files = append(files, p)
		return nil
	})
	sort.Strings(files)
	return files, err
}

// safeJoin is root joined with the slash path name, or an error when name is not a plain relative path that stays
// below root.
func safeJoin(root, name string) (string, error) {
	if name == "" || name == "." || path.IsAbs(name) || strings.ContainsRune(name, '\\') || strings.ContainsRune(name, 0) ||
		!fs.ValidPath(name) {
		return "", fmt.Errorf("plugins: %q is not a path below the plugin folder", name)
	}
	target := filepath.Join(root, filepath.FromSlash(name))
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("plugins: %q leaves the plugin folder", name)
	}
	return target, nil
}

// mkdirBelow creates dir and every missing folder between root and it (0755), and refuses one on the way, root too, that
// is a symbolic link, not a folder, or another account's. dir must be root or below it.
func mkdirBelow(root, dir string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("plugins: %s is not below %s", dir, root)
	}
	if err := ensureDir(root); err != nil {
		return err
	}
	if rel == "." {
		return nil
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		if err := ensureDir(cur); err != nil {
			return err
		}
	}
	return nil
}

func ensureDir(p string) error {
	info, err := os.Lstat(p)
	switch {
	case err == nil:
		if !info.IsDir() {
			return fmt.Errorf("plugins: %s is not a folder (a symbolic link or a file is in the way): remove it and start again", p)
		}
		if foreign(info) {
			return fmt.Errorf("plugins: %s belongs to another account: remove it and start again", p)
		}
		if othersMayWrite(info) {
			return os.Chmod(p, 0o755)
		}
		return nil
	case errors.Is(err, fs.ErrNotExist):
		if err := os.Mkdir(p, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		return os.Chmod(p, 0o755)
	default:
		return err
	}
}

// writeFile replaces target with b through safefile.WriteAtomic, which never writes through a link. The file has its mode
// before it gets its name: after that another start may remove it (the stamp), so nothing more is done with it.
func writeFile(target string, b []byte) error { return safefile.WriteAtomic(target, b, 0o644) }
