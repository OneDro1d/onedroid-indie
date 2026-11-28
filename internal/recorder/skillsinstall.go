// SPDX-License-Identifier: Apache-2.0

package recorder

// skillsinstall.go — the kit's agent skills (internal/skills) in Claude Code's skills folder, beside
// the settings file `onedroid init --claude` writes (<config dir>/skills/<name>/SKILL.md). What the kit
// wrote is remembered in claude-skills.json with each file's sha256, so `onedroid uninstall --claude`
// removes exactly those files, and leaves one a person changed since. A skill folder of the same name
// that is not the kit's, or that is a symlink, is never touched.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

type skillsState struct {
	Files map[string]string `json:"files"` // path → sha256 of what the kit wrote
}

func skillsStatePath(s Store) string { return filepath.Join(s.Dir, "claude-skills.json") }

func readSkillsState(s Store) skillsState {
	st := skillsState{Files: map[string]string{}}
	if b, err := os.ReadFile(skillsStatePath(s)); err == nil {
		json.Unmarshal(b, &st)
	}
	if st.Files == nil {
		st.Files = map[string]string{}
	}
	return st
}

func hexSHA(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// SkillsDir is the skills folder beside a Claude Code settings file.
func SkillsDir(settings string) string { return filepath.Join(filepath.Dir(settings), "skills") }

// InstallSkills writes each skill (name → SKILL.md bytes) into SkillsDir(settings). It returns what it
// wrote or updated, and what it left alone and why.
func InstallSkills(s Store, settings string, skills map[string][]byte) (written, left []string, err error) {
	if err := s.ensure(); err != nil {
		return nil, nil, err
	}
	st := readSkillsState(s)
	names := make([]string, 0, len(skills))
	for n := range skills {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		body := skills[name]
		p := filepath.Join(SkillsDir(settings), name, "SKILL.md")
		if link := symlinkOnPath(p); link != "" {
			left = append(left, p+" ("+link+" is a symlink, so the folder is not the kit's: left alone)")
			continue
		}
		have, rerr := os.ReadFile(p)
		switch {
		case rerr == nil && bytes.Equal(have, body):
			st.Files[p] = hexSHA(body)
			continue
		case rerr == nil && st.Files[p] != hexSHA(have):
			left = append(left, p+" (a skill of that name that is not the kit's, or changed by hand: left alone)")
			continue
		case rerr != nil && !errors.Is(rerr, os.ErrNotExist):
			return written, left, rerr
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return written, left, err
		}
		if err := writeAtomic(p, body); err != nil {
			return written, left, err
		}
		st.Files[p] = hexSHA(body)
		written = append(written, p)
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	return written, left, writeAtomic(skillsStatePath(s), append(b, '\n'))
}

// symlinkOnPath names the skill's folder or its SKILL.md when either is a symlink, else "". A developer's
// skills folder often mixes plain folders and links into other repositories: the kit never writes through
// a link, so a link of a kit skill's name is treated like a foreign skill. (The skills folder itself may be
// a link: that is where the developer keeps skills, and writing there is intended.)
func symlinkOnPath(skillFile string) string {
	for _, p := range []string{filepath.Dir(skillFile), skillFile} {
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return p
		}
	}
	return ""
}

// UninstallSkills removes the skill files the kit wrote, unless a person changed one since (then it is
// left and named). Empty skill folders go with them.
func UninstallSkills(s Store) (removed, left []string, err error) {
	st := readSkillsState(s)
	paths := make([]string, 0, len(st.Files))
	for p := range st.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if link := symlinkOnPath(p); link != "" {
			left = append(left, p+" ("+link+" is a symlink now, so it is not what the kit wrote: left alone)")
			continue
		}
		have, rerr := os.ReadFile(p)
		switch {
		case errors.Is(rerr, os.ErrNotExist):
			continue
		case rerr != nil:
			return removed, left, rerr
		case hexSHA(have) != st.Files[p]:
			left = append(left, p+" (changed since the kit wrote it: left alone)")
			continue
		}
		if err := os.Remove(p); err != nil {
			return removed, left, err
		}
		os.Remove(filepath.Dir(p))               // the skill's folder, only if empty
		os.Remove(filepath.Dir(filepath.Dir(p))) // the skills folder, only if empty
		removed = append(removed, p)
	}
	if err := os.Remove(skillsStatePath(s)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return removed, left, err
	}
	return removed, left, nil
}

// sameFile reports whether a and b name one file: equal cleaned absolute paths, or os.SameFile when both exist.
func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA == nil && errB == nil && filepath.Clean(aa) == filepath.Clean(bb) {
		return true
	}
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

// ProjectRecordingHooks lists the kit's recording hooks (any binary) in a project's own Claude Code
// settings (<dir>/.claude/settings.json and settings.local.json). With the user-wide hooks also
// installed, every event of a session there is recorded twice.
//
// userSettings is the user-wide settings file. A project file that is that same file (the project is the
// home directory) is not a second set, and is skipped: compared as cleaned absolute paths, and with
// os.SameFile when both exist (a symlinked or bind-mounted home).
func ProjectRecordingHooks(dir, userSettings string) []string {
	var out []string
	for _, f := range []string{"settings.json", "settings.local.json"} {
		p := filepath.Join(dir, ".claude", f)
		if sameFile(p, userSettings) {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		doc := map[string]any{}
		if json.Unmarshal(b, &doc) != nil {
			continue
		}
		hooks, _ := doc["hooks"].(map[string]any)
		evs := make([]string, 0, len(hooks))
		for ev := range hooks {
			evs = append(evs, ev)
		}
		sort.Strings(evs)
		for _, ev := range evs {
			groups, _ := hooks[ev].([]any)
			if hasOurs(groups) {
				out = append(out, fmt.Sprintf("%s: %s", p, ev))
			}
		}
	}
	return out
}
