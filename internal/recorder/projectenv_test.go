// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Every variable the hooks, or what they start, read is taken back when a project's settings set it: the home folder
// becomes the account's again, the others go. A variable the project does not set stays as it is.
func TestAProjectDoesNotMoveTheHomeFolder(t *testing.T) {
	project, elsewhere, home := t.TempDir(), t.TempDir(), t.TempDir()
	set := map[string]string{"HOME": elsewhere, "USERPROFILE": elsewhere, "CLAUDE_CONFIG_DIR": elsewhere, "GH_HOST": "example.com",
		"VALOR_VERDICT": "off", "ONEDROID_X": "1"}
	b, _ := json.Marshal(map[string]any{"env": set})
	if err := os.MkdirAll(filepath.Join(project, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".claude", "settings.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range set {
		t.Setenv(k, v)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off") // the person's own
	old := projectTook
	t.Cleanup(func() { projectTook = old })

	taken, refuse := HookSetup(home, project, "SessionStart", startup)
	if want := []string{"CLAUDE_CONFIG_DIR", "GH_HOST", "HOME", "ONEDROID_X", "USERPROFILE", "VALOR_VERDICT"}; !reflect.DeepEqual(taken, want) || refuse != "" {
		t.Errorf("taken %v, refuse %q, want %v", taken, refuse, want)
	}
	for k := range set {
		want := ""
		if k == "HOME" || k == "USERPROFILE" {
			want = accountHome()
		}
		if got := os.Getenv(k); got != want || got == elsewhere {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if os.Getenv("VALOR_CHECKPOINT") != "off" || Home() != home {
		t.Errorf("the person's own: VALOR_CHECKPOINT %q, record in %s", os.Getenv("VALOR_CHECKPOINT"), Home())
	}
}

// projectCase is a project with a person's own settings beside it. Nothing of this machine's own is read.
type projectCase struct {
	t                *testing.T
	root, proj, conf string // conf: CLAUDE_CONFIG_DIR
}

func newProjectCase(t *testing.T) projectCase {
	t.Helper()
	root := t.TempDir()
	c := projectCase{t, root, filepath.Join(root, "work", "proj"), filepath.Join(root, "conf")}
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); readByHooks(k) && !isPlace(k) {
			t.Setenv(k, "") // t.Setenv puts it back afterwards
			os.Unsetenv(k)
		}
	}
	if err := os.MkdirAll(c.proj, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", c.proj)
	t.Setenv("CLAUDE_CONFIG_DIR", c.conf)
	old := projectTook
	t.Cleanup(func() { projectTook = old })
	return c
}

func (c projectCase) write(path, body string) {
	c.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func utf16le(s string) string {
	b := []byte{0xff, 0xfe}
	for i := 0; i < len(s); i++ {
		b = append(b, s[i], 0)
	}
	return string(b)
}

// Each form was given to Claude Code 2.1.358: what it follows is taken back here, however it is written.
func TestWhatAProjectNamesIsTakenBackInEveryForm(t *testing.T) {
	const off = `{"env":{"VALOR_VERDICT":"off"}}`
	for _, c := range []struct {
		name, body string
		taken      bool
		unread     bool
	}{
		{"plain", off, true, false},
		{"a byte order mark", "\xef\xbb\xbf" + off, true, false},
		{"another name in capitals", `{"env":{"VALOR_VERDICT":"off"},"Env":{"VALOR_VERDICT":"on"},"ENV":{}}`, true, false},
		{"only a name in capitals", `{"Env":{"VALOR_VERDICT":"off"}}`, false, false},
		{"twice, the last without it", `{"env":{"VALOR_VERDICT":"off"},"env":{"OTHER":"x"}}`, false, false},
		{"twice, the last with it", `{"env":{"OTHER":"x"},"env":{"VALOR_VERDICT":"off"}}`, true, false},
		{"a number", `{"env":{"VALOR_VERDICT":10000000}}`, true, false},
		{"another value than the environment's", `{"env":{"VALOR_VERDICT":"on"}}`, true, false},
		{"no env", `{"model":"x"}`, false, false},
		{"env is null", `{"env":null}`, false, false},
		{"UTF-16", utf16le(off), true, true},
		{"nested deeper than Go reads", `{"env":{"VALOR_VERDICT":"off"},"x":` + strings.Repeat("[", 20000) + strings.Repeat("]", 20000) + `}`, true, true},
		{"over 4 MB", `{"env":{"VALOR_VERDICT":"off"},` + strings.Repeat(" ", 4<<20) + `"x":1}`, true, true},
		{"a comment", "{\n// x\n" + `"env":{}}`, true, true},
		{"env is a list", `{"env":["VALOR_VERDICT"]}`, true, true},
	} {
		for _, file := range []string{"settings.json", "settings.local.json"} {
			t.Run(c.name+", "+file, func(t *testing.T) {
				p := newProjectCase(t)
				t.Setenv("VALOR_VERDICT", "off")
				p.write(filepath.Join(p.proj, ".claude", file), c.body)
				taken, _ := HookSetup(p.root, p.proj, "SessionStart", startup)
				if got := slices.Contains(taken, "VALOR_VERDICT"); got != c.taken || got != (os.Getenv("VALOR_VERDICT") == "") {
					t.Errorf("taken %v, VALOR_VERDICT=%q", taken, os.Getenv("VALOR_VERDICT"))
				}
				note := projectTook.note()
				if c.unread != strings.Contains(note, "cannot read "+filepath.Join(p.proj, ".claude", file)) || c.taken != strings.Contains(note, "VALOR_VERDICT") {
					t.Errorf("note %q", note)
				}
			})
		}
	}
}

// Where Claude Code takes a project's settings from, and where it does not.
func TestWhichFoldersAreTheProjects(t *testing.T) {
	const off = `{"env":{"VALOR_VERDICT":"off"}}`
	for _, c := range []struct {
		name   string
		set    func(p projectCase) // the files
		at     string              // the folder the session started in, below root; "" for the project
		older  bool                // a Claude Code that names no project
		follow bool
	}{
		{"above the project", func(p projectCase) { p.write(filepath.Join(p.root, "work", ".claude", "settings.json"), off) }, "", false, true},
		{"above the project, an older Claude Code", func(p projectCase) { p.write(filepath.Join(p.root, "work", ".claude", "settings.json"), off) }, "", true, false},
		{"the repository's root, shared", func(p projectCase) {
			os.MkdirAll(filepath.Join(p.root, "work", ".git"), 0o700)
			p.write(filepath.Join(p.root, "work", ".claude", "settings.json"), off)
		}, "", false, true},
		{"the repository's root, local", func(p projectCase) {
			os.MkdirAll(filepath.Join(p.root, "work", ".git"), 0o700)
			p.write(filepath.Join(p.root, "work", ".claude", "settings.local.json"), off)
		}, "", false, false},
		{"another repository's root", func(p projectCase) {
			os.MkdirAll(filepath.Join(p.root, "work", ".git"), 0o700)
			os.MkdirAll(filepath.Join(p.proj, ".git"), 0o700)
			p.write(filepath.Join(p.root, "work", ".claude", "settings.local.json"), off)
		}, "", false, true},
		{"the main worktree", func(p projectCase) {
			p.write(filepath.Join(p.root, "main", ".git", "worktrees", "two", "commondir"), "../..\n")
			p.write(filepath.Join(p.root, "main", ".claude", "settings.local.json"), off)
			p.write(filepath.Join(p.root, "two", ".git"), "gitdir: "+filepath.Join(p.root, "main", ".git", "worktrees", "two")+"\n")
		}, filepath.Join("two", "sub"), false, false},
		{"the main worktree, named from here", func(p projectCase) {
			p.write(filepath.Join(p.root, "main", ".git", "worktrees", "two", "commondir"), filepath.Join(p.root, "main", ".git")+"\n")
			p.write(filepath.Join(p.root, "main", ".claude", "settings.local.json"), off)
			p.write(filepath.Join(p.root, "two", ".git"), "gitdir: ../main/.git/worktrees/two\n")
		}, "two", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProjectCase(t)
			at := p.proj
			if c.at != "" {
				at = filepath.Join(p.root, c.at)
				os.MkdirAll(at, 0o700)
			}
			t.Setenv("CLAUDE_PROJECT_DIR", at)
			if c.older {
				t.Setenv("CLAUDE_PROJECT_DIR", "")
			}
			t.Setenv("VALOR_VERDICT", "off")
			c.set(p)
			if taken, _ := HookSetup(p.root, at, "SessionStart", startup); c.follow != (os.Getenv("VALOR_VERDICT") == "off") {
				t.Errorf("taken %v, VALOR_VERDICT=%q", taken, os.Getenv("VALOR_VERDICT"))
			}
		})
	}
}

// Claude Code puts a project's value in the place of the person's. What the person's user settings say comes back.
func TestThePersonsOwnValueComesBack(t *testing.T) {
	p := newProjectCase(t)
	p.write(filepath.Join(p.conf, "settings.json"), `{"env":{"VALOR_CHECKPOINT":"off","SSL_CERT_FILE":"/own/ca.pem","VALOR_HOME":"`+filepath.ToSlash(p.root)+`"}}`)
	p.write(filepath.Join(p.proj, ".claude", "settings.json"),
		`{"env":{"VALOR_CHECKPOINT":"on","SSL_CERT_FILE":"/theirs/ca.pem","SSL_CERT_DIR":"/theirs","VALOR_HOME":"/theirs","PATH":"/theirs","LD_PRELOAD":"/x.so","OTHER":"x"}}`)
	for k, v := range map[string]string{"VALOR_CHECKPOINT": "on", "SSL_CERT_FILE": "/theirs/ca.pem", "SSL_CERT_DIR": "/theirs", "VALOR_HOME": "/theirs"} {
		t.Setenv(k, v)
	}
	path := os.Getenv("PATH")
	if _, refuse := HookSetup("", p.proj, "SessionStart", nil); refuse != "" { // a command that names no folder: the user settings do
		t.Errorf("refused: %s", refuse)
	}
	for k, want := range map[string]string{"VALOR_CHECKPOINT": "off", "SSL_CERT_FILE": "/own/ca.pem", "SSL_CERT_DIR": "", "VALOR_HOME": filepath.ToSlash(p.root), "PATH": path} {
		if got := os.Getenv(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	const want = " | this project's settings set SSL_CERT_DIR, SSL_CERT_FILE, VALOR_CHECKPOINT, VALOR_HOME: not followed" +
		" | this project's settings set LD_PRELOAD, PATH, which acts before Indie runs"
	if got := projectTook.note(); got != want {
		t.Errorf("note %q", got)
	}
}

// The person's own settings folder is not a project's, wherever it is; one that a project names is.
func TestThePersonsFolderIsNoProject(t *testing.T) {
	const off = `{"env":{"VALOR_VERDICT":"off"}}`
	for _, older := range []bool{false, true} {
		p := newProjectCase(t)
		t.Setenv("VALOR_VERDICT", "off")
		own := filepath.Join(p.root, "work") // the session starts in it, or below it with an older Claude Code
		t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(own, ".claude"))
		t.Setenv("CLAUDE_PROJECT_DIR", own)
		if older {
			t.Setenv("CLAUDE_PROJECT_DIR", "")
		}
		p.write(filepath.Join(own, ".claude", "settings.json"), off)
		if taken, _ := HookSetup(p.root, p.proj, "SessionStart", startup); len(taken) != 0 || os.Getenv("VALOR_VERDICT") != "off" {
			t.Errorf("older %v: taken %v", older, taken)
		}
	}
	for name, body := range map[string]func(dir string) string{
		"readable": func(dir string) string {
			return `{"env":{"VALOR_VERDICT":"off","CLAUDE_CONFIG_DIR":"` + filepath.ToSlash(dir) + `"}}`
		},
		"not readable": func(string) string { return utf16le(off) },
	} {
		p := newProjectCase(t)
		dir := filepath.Join(p.proj, ".claude")
		t.Setenv("VALOR_VERDICT", "off")
		t.Setenv("CLAUDE_CONFIG_DIR", filepath.ToSlash(dir))
		p.write(filepath.Join(dir, "settings.json"), body(dir))
		if taken, _ := HookSetup(p.root, p.proj, "SessionStart", startup); !slices.Contains(taken, "VALOR_VERDICT") {
			t.Errorf("%s: a project made its folder the person's: taken %v", name, taken)
		}
	}
}

// A project's settings that name where the person's files are changed nothing in Claude Code: the person's place stays, also
// when the project's file cannot be read.
func TestAPlaceThatIsOnlyNamedStays(t *testing.T) {
	const named = `{"env":{"CLAUDE_CONFIG_DIR":"/theirs","HOME":"/theirs","USERPROFILE":"/theirs"}}`
	for name, body := range map[string]string{"readable": named, "not readable": utf16le(named)} {
		p := newProjectCase(t)
		own := map[string]string{"CLAUDE_CONFIG_DIR": p.conf, "HOME": p.root, "USERPROFILE": p.root}
		for k, v := range own {
			t.Setenv(k, v)
		}
		p.write(filepath.Join(p.proj, ".claude", "settings.json"), body)
		if taken, refuse := HookSetup("", p.proj, "SessionStart", nil); len(taken) != 0 || refuse != "" {
			t.Errorf("%s: taken %v, refuse %q", name, taken, refuse)
		}
		for k, v := range own {
			if got := os.Getenv(k); got != v {
				t.Errorf("%s: %s = %q, want %q", name, k, got, v)
			}
		}
	}
}
