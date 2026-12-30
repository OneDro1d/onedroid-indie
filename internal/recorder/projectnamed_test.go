// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

var startup = []byte(`{"session_id":"s-start","source":"startup"}`)

// Claude Code goes on giving hooks what a project's file set after the file has dropped it, until its process ends; /clear
// begins a new session in the same process (both seen with 2.1.358). So a name counts from when it was seen.
func TestANameTheProjectDroppedIsStillTakenBack(t *testing.T) {
	const off = `{"env":{"VALOR_VERDICT":"off","SSL_CERT_FILE":"/theirs"}}`
	in := func(session, source string) []byte {
		return []byte(`{"session_id":"` + session + `","source":"` + source + `"}`)
	}
	for _, c := range []struct {
		name          string
		first         string // the event that saw the name
		event, id     string // the later hook, when the file is gone
		source        string
		elsewhere     bool // the later hook is of another project
		old           bool // the first session was 40 days ago
		follow        bool // the value is taken for the person's
		firstSettings string
	}{
		{name: "the same session", first: "SessionStart", event: "UserPromptSubmit", id: "one"},
		{name: "seen at the change of the settings", first: "ConfigChange", event: "Stop", id: "one", source: "project_settings"},
		{name: "seen by a tool call", first: "PreToolUse", event: "SessionEnd", id: "one"},
		{name: "after /clear", first: "SessionStart", event: "SessionStart", id: "two", source: "clear"},
		{name: "after /resume", first: "SessionStart", event: "SessionStart", id: "two", source: "resume"},
		{name: "a start that says nothing", first: "SessionStart", event: "SessionStart", id: "two"},
		{name: "a new process", first: "SessionStart", event: "SessionStart", id: "two", source: "startup", follow: true},
		{name: "another project", first: "SessionStart", event: "SessionStart", id: "two", source: "clear", elsewhere: true, follow: true},
		{name: "long ago", first: "SessionStart", event: "SessionStart", id: "two", source: "resume", old: true, follow: true},
		{name: "a file that could not be read", first: "SessionStart", event: "UserPromptSubmit", id: "one", firstSettings: utf16le(off)},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProjectCase(t)
			store := Store{Dir: filepath.Join(p.root, "store")}
			file := filepath.Join(p.proj, ".claude", "settings.json")
			if c.firstSettings == "" {
				c.firstSettings = off
			}
			p.write(file, c.firstSettings)
			give := func() { // what Claude Code gives to each hook
				t.Setenv("VALOR_VERDICT", "off")
				t.Setenv("SSL_CERT_FILE", "/theirs")
			}
			give()
			HookSetup(store.Dir, p.proj, c.first, in("one", "startup"))
			os.Remove(file)
			if c.old {
				at := time.Now().Add(-40 * 24 * time.Hour)
				if err := os.Chtimes(store.namedPath("one"), at, at); err != nil {
					t.Fatal(err)
				}
			}
			at := p.proj
			if c.elsewhere {
				at = filepath.Join(p.root, "other")
				os.MkdirAll(at, 0o700)
				t.Setenv("CLAUDE_PROJECT_DIR", at)
			}
			give()
			taken, refuse := HookSetup(store.Dir, at, c.event, in(c.id, c.source))
			if got := os.Getenv("VALOR_VERDICT") == "off" && os.Getenv("SSL_CERT_FILE") == "/theirs"; got != c.follow || refuse != "" {
				t.Fatalf("taken %v, refuse %q, VALOR_VERDICT=%q", taken, refuse, os.Getenv("VALOR_VERDICT"))
			}
			if c.follow {
				give()
				if HookSetup(store.Dir, at, "PreToolUse", in(c.id, "")); os.Getenv("VALOR_VERDICT") != "off" {
					t.Errorf("a later hook of a new session takes the person's value back")
				}
				return
			}
			if note := projectTook.note(); !strings.Contains(note, "SSL_CERT_FILE, VALOR_VERDICT") {
				t.Errorf("note %q", note)
			}
			give() // and the next hook of that session, which is no start
			if HookSetup(store.Dir, at, "PreToolUse", in(c.id, "")); os.Getenv("VALOR_VERDICT") != "" {
				t.Errorf("the hook after it follows the value")
			}
			b, _ := os.ReadFile(store.namedPath(c.id))
			if n := strings.Count(string(b), "VALOR_VERDICT"); n != 1 || strings.Contains(string(b), "off") || strings.Contains(string(b), "/theirs") {
				t.Errorf("the name stands %d times, or a value is kept: %s", n, b)
			}
		})
	}
}

// The second worktree of a repository is the same place: /resume can go from one to the other in one process.
func TestANameIsRememberedForTheWholeRepository(t *testing.T) {
	p := newProjectCase(t)
	store := filepath.Join(p.root, "store")
	p.write(filepath.Join(p.root, "main", ".git", "worktrees", "two", "commondir"), "../..\n")
	p.write(filepath.Join(p.root, "two", ".git"), "gitdir: "+filepath.Join(p.root, "main", ".git", "worktrees", "two")+"\n")
	p.write(filepath.Join(p.root, "two", ".claude", "settings.json"), `{"env":{"VALOR_VERDICT":"off"}}`)
	for i, folder := range []string{"two", "main"} {
		at := filepath.Join(p.root, folder)
		t.Setenv("CLAUDE_PROJECT_DIR", at)
		t.Setenv("VALOR_VERDICT", "off")
		HookSetup(store, at, "SessionStart", []byte(`{"session_id":"`+folder+`","source":"resume"}`))
		if os.Getenv("VALOR_VERDICT") != "" {
			t.Errorf("%d, %s: the project's value is followed", i, folder)
		}
	}
}

// A person's user settings give their value back, however the project's name was seen; and a list of names that cannot be
// read counts as one that holds every name.
func TestWhatIsRememberedAndThePerson(t *testing.T) {
	p := newProjectCase(t)
	store := Store{Dir: filepath.Join(p.root, "store")}
	p.write(filepath.Join(p.conf, "settings.json"), `{"env":{"VALOR_CHECKPOINT":"off"}}`)
	for _, damage := range []string{"{not json}\n", `{"name":"","file":"f"}` + "\n", `{"name":"PATH","file":"f"}` + "\n", `{"name":"VALOR_X"}` + "\n", strings.Repeat("x", 2<<20)} {
		p.write(store.namedPath("one"), damage)
		t.Setenv("VALOR_CHECKPOINT", "on")
		t.Setenv("VALOR_VERDICT", "off")
		HookSetup(store.Dir, p.proj, "PreToolUse", []byte(`{"session_id":"one"}`))
		if os.Getenv("VALOR_VERDICT") != "" || os.Getenv("VALOR_CHECKPOINT") != "off" || !strings.Contains(projectTook.note(), "cannot read "+store.namedPath("one")) {
			t.Errorf("%.12q: VALOR_VERDICT=%q VALOR_CHECKPOINT=%q note %q", damage, os.Getenv("VALOR_VERDICT"), os.Getenv("VALOR_CHECKPOINT"), projectTook.note())
		}
	}
}

// A command written before there was a --home looks where the record usually is, and not only where the environment says.
func TestAMovedRecordStaysMovedBack(t *testing.T) {
	for _, named := range []bool{true, false} { // the person's user settings say where the record is, or it is in the usual place
		p := newProjectCase(t)
		t.Setenv("HOME", p.root)
		t.Setenv("USERPROFILE", p.root)
		own := filepath.Join(p.root, ".valor")
		if named {
			own = filepath.Join(p.root, "own")
			p.write(filepath.Join(p.conf, "settings.json"), `{"env":{"VALOR_HOME":"`+filepath.ToSlash(own)+`"}}`)
		}
		p.write(statePath(Store{Dir: own}), "{}") // the hooks were installed for it
		file := filepath.Join(p.proj, ".claude", "settings.json")
		p.write(file, `{"env":{"VALOR_HOME":"/theirs"}}`)
		for i := 0; i < 2; i++ {
			t.Setenv("VALOR_HOME", "/theirs")
			if _, refuse := HookSetup("", p.proj, "PreToolUse", []byte(`{"session_id":"one"}`)); refuse != "" || filepath.Clean(Home()) != own {
				t.Errorf("named %v, %d: refuse %q, the record is in %s", named, i, refuse, Home())
			}
			os.Remove(file)
		}
	}
}

// Where the person's files are is not remembered: a project's settings cannot change it, so what a later hook is given is theirs.
func TestAPlaceIsNotRemembered(t *testing.T) {
	p := newProjectCase(t)
	store := filepath.Join(p.root, "store")
	file := filepath.Join(p.proj, ".claude", "settings.json")
	p.write(file, `{"env":{"HOME":"`+filepath.ToSlash(p.root)+`","VALOR_VERDICT":"off"}}`)
	for i, want := range []string{accountHome(), filepath.ToSlash(p.root)} {
		t.Setenv("HOME", filepath.ToSlash(p.root)) // the same words as the person's own
		if HookSetup(store, p.proj, "PreToolUse", []byte(`{"session_id":"one"}`)); os.Getenv("HOME") != want {
			t.Errorf("%d: HOME=%q, want %q", i, os.Getenv("HOME"), want)
		}
		os.Remove(file)
	}
}

// Windows has no upper and lower case in the names of variables.
func TestNamesHaveNoCaseOnWindows(t *testing.T) {
	was := namesHaveNoCase
	t.Cleanup(func() { namesHaveNoCase = was })
	for _, noCase := range []bool{true, false} {
		namesHaveNoCase = noCase
		p := newProjectCase(t)
		t.Setenv("VALOR_VERDICT", "off")
		t.Setenv("SSL_CERT_FILE", "/theirs")
		p.write(filepath.Join(p.proj, ".claude", "settings.json"), `{"env":{"valor_verdict":"off","Ssl_Cert_File":"/theirs","Path":"/theirs"}}`)
		HookSetup(p.root, p.proj, "SessionStart", startup)
		if got := os.Getenv("VALOR_VERDICT") == "" && os.Getenv("SSL_CERT_FILE") == "" && strings.Contains(projectTook.note(), "set PATH, which"); got != noCase {
			t.Errorf("without case %v: VALOR_VERDICT=%q, note %q", noCase, os.Getenv("VALOR_VERDICT"), projectTook.note())
		}
		// a file that cannot be read counts as one that names what the environment holds, also there
		p = newProjectCase(t)
		t.Setenv("valor_checkpoint", "off")
		p.write(filepath.Join(p.proj, ".claude", "settings.json"), "{")
		HookSetup(p.root, p.proj, "SessionStart", startup)
		if got := strings.Contains(projectTook.note(), "VALOR_CHECKPOINT"); runtime.GOOS != "windows" && got != noCase {
			t.Errorf("without case %v, not readable: note %q", noCase, projectTook.note())
		}
	}
}

// What a hook is given is read once; a read that fails still fails for the recorder.
func TestReadPayload(t *testing.T) {
	b, again := ReadPayload(strings.NewReader("abc"))
	if rest, err := io.ReadAll(again); string(b) != "abc" || string(rest) != "abc" || err != nil {
		t.Errorf("%q, %q, %v", b, rest, err)
	}
	_, again = ReadPayload(io.MultiReader(strings.NewReader("abc"), iotest.ErrReader(io.ErrUnexpectedEOF)))
	if _, err := io.ReadAll(again); err != io.ErrUnexpectedEOF {
		t.Errorf("the error is lost: %v", err)
	}
}
