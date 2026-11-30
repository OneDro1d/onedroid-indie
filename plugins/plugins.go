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
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// Name is the plugin's name, as its plugin.json gives it. The MCP tool names the run depends on are
// mcp__plugin_argus-claims_tools__*.
const Name = "argus-claims"

// StampName is the file Extract writes last. A folder that holds it with the same content already holds this version.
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

// Extract writes every file of fsys under dir (files 0644, folders 0755) and then the stamp file, and says whether it
// wrote. A dir that already holds the stamp for this version and this tree is left alone (written is false), so a
// running Claude Code session's plugin folder is not rewritten under it. When the stamp is missing or different, the
// old stamp is removed first, so a run that stops half way leaves no stamp and the next call writes it all again.
//
// It writes only below dir: a path that would leave it, and a folder or file in the way that is a symbolic link, are
// refused with an error and nothing is written through them.
func Extract(fsys fs.FS, dir, version string) (written bool, err error) {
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
	stampPath := filepath.Join(root, StampName)
	if old, err := os.ReadFile(stampPath); err == nil && string(old) == stamp {
		return false, nil
	}
	if err := mkdirBelow(root, root); err != nil {
		return false, err
	}
	if err := os.Remove(stampPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	files, err := listFiles(fsys)
	if err != nil {
		return false, err
	}
	for _, name := range files {
		target, err := safeJoin(root, name)
		if err != nil {
			return false, err
		}
		if err := mkdirBelow(root, filepath.Dir(target)); err != nil {
			return false, err
		}
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return false, err
		}
		if err := writeFile(target, b); err != nil {
			return false, err
		}
	}
	if err := writeFile(stampPath, []byte(stamp)); err != nil {
		return false, err
	}
	return true, nil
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

// mkdirBelow creates dir and every missing folder between root and it (0755), and refuses a folder on the way that is a
// symbolic link or not a folder. dir must be root or below it. root itself may be reached through a link: it is the
// folder the caller chose.
func mkdirBelow(root, dir string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("plugins: %s is not below %s", dir, root)
	}
	if err := ensureDir(root, true); err != nil {
		return err
	}
	if rel == "." {
		return nil
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		if err := ensureDir(cur, false); err != nil {
			return err
		}
	}
	return nil
}

func ensureDir(p string, followLink bool) error {
	info, err := os.Lstat(p)
	switch {
	case err == nil:
		if followLink && info.Mode()&os.ModeSymlink != 0 {
			info, err = os.Stat(p)
			if err != nil {
				return err
			}
		}
		if !info.IsDir() {
			return fmt.Errorf("plugins: %s is not a folder (a symbolic link or a file is in the way)", p)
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

// writeFile replaces target with b through safefile.WriteAtomic, which never writes through a link, and sets 0644.
func writeFile(target string, b []byte) error {
	if err := safefile.WriteAtomic(target, b, 0o644); err != nil {
		return err
	}
	return os.Chmod(target, 0o644)
}
