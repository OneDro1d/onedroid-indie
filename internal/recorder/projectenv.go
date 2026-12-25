// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strings"
)

// projectenv.go: whose settings the hooks follow. Claude Code gives the "env" of a project's .claude/settings.json and
// settings.local.json to every hook, also to those in the person's own settings (seen live on 25 Dec 2026). Those files
// come with a repository, or from the agent. So a variable of theirs never decides where the hooks keep the record, or
// what they check.

// homeFlag is what `init --claude` ends each hook's command with: where the record is, by the person's word and not by the
// environment's.
const homeFlag = " --home "

// readByHooks says whether the hooks, or what they start, read the variable.
func readByHooks(name string) bool {
	switch name {
	case "HOME", "USERPROFILE", "CLAUDE_CONFIG_DIR", "GH_HOST":
		return true
	}
	return strings.HasPrefix(name, "VALOR_") || strings.HasPrefix(name, "ONEDROID_")
}

// projectEnv are the variables the hooks read that a project's settings set: name to the file that does. The folders are
// the project Claude Code names, and dir with every folder above it. The person's own settings folder is not a project's.
func projectEnv(dir string) map[string]string {
	own := filepath.Dir(personSettings())
	dirs := []string{os.Getenv("CLAUDE_PROJECT_DIR")}
	for d := dir; d != ""; d = filepath.Dir(d) {
		dirs = append(dirs, d)
		if d == filepath.Dir(d) {
			break
		}
	}
	out := map[string]string{}
	for _, d := range dirs {
		if d == "" || !filepath.IsAbs(d) || sameFile(filepath.Join(d, ".claude"), own) {
			continue
		}
		for _, name := range []string{"settings.json", "settings.local.json"} {
			p := filepath.Join(d, ".claude", name)
			for k, v := range settingsEnv(p) {
				if readByHooks(k) && out[k] == "" && os.Getenv(k) == v {
					out[k] = p
				}
			}
		}
	}
	return out
}

// settingsEnv is the "env" of a settings file; nil when there is none that can be read.
func settingsEnv(path string) map[string]string {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4<<20))
	if err != nil {
		return nil
	}
	var doc struct {
		Env map[string]any `json:"env"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return nil
	}
	out := map[string]string{}
	for k, v := range doc.Env {
		out[k] = fmt.Sprint(v) // Claude Code gives a number or a boolean as its text
	}
	return out
}

// accountHome is the home folder of the account, from the system and not from the environment when the system knows it.
func accountHome() string {
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		return u.HomeDir
	}
	h, _ := os.UserHomeDir()
	return h
}

// personSettings is the person's own settings file, whatever a project says of HOME.
func personSettings() string { return filepath.Join(accountHome(), ".claude", "settings.json") }

// projectTook is what HookSetup took back in this process: the session's start says it in the record.
var projectTook []string

// HookSetup makes this process, a Claude Code hook, follow the person's settings only: home is the folder its command
// names ("" for a command written before there was one). It takes back every variable a project set, and returns them.
// refuse is why the prompt and tool-call hooks cannot do their check: a project moved the record, and the command does not
// say where it really is.
func HookSetup(home, dir string) (taken []string, refuse string) {
	from := projectEnv(dir)
	for k := range from {
		taken = append(taken, k)
		switch k {
		case "HOME", "USERPROFILE":
			os.Setenv(k, accountHome())
		default:
			os.Unsetenv(k)
		}
	}
	sort.Strings(taken)
	projectTook = taken
	if home != "" {
		os.Setenv("VALOR_HOME", home)
		return taken, ""
	}
	for _, k := range []string{"VALOR_HOME", "HOME", "USERPROFILE"} {
		if from[k] == "" {
			continue
		}
		// the usual place, when the hooks were installed for it
		if _, err := os.Stat(statePath(Store{Dir: Home()})); err == nil {
			return taken, ""
		}
		return taken, fmt.Sprintf("%s sets %s, so it is not known which record is yours. In a terminal, run `onedroid init --claude` once more; the hooks then keep to it.", from[k], k)
	}
	return taken, ""
}

// noteProjectEnv writes into the record, at a session's start, what a project tried to set.
func noteProjectEnv(taken []string) string {
	if len(taken) == 0 {
		return ""
	}
	return " | this project's settings set " + strings.Join(taken, ", ") + ": not followed"
}
