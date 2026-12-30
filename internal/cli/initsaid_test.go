// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// initHome is a home of the test's own with Claude Code settings that hold a setting (settings empty: no file).
func initHome(t *testing.T, settings string) (s recorder.Store, file string) {
	t.Helper()
	s = recorder.Store{Dir: filepath.Join(t.TempDir(), "valor")}
	cfg := t.TempDir()
	t.Setenv("VALOR_HOME", s.Dir)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	t.Chdir(t.TempDir())
	file = filepath.Join(cfg, "settings.json")
	if settings != "" {
		if err := os.WriteFile(file, []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return s, file
}

func initOut(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errs := initRun(t, append([]string{"init", "--claude"}, args...)...)
	if code != 0 || errs != "" {
		t.Fatalf("init --claude %v: %d %s", args, code, errs)
	}
	return out
}

func wantAll(t *testing.T, what, out string, facts ...string) {
	t.Helper()
	for _, f := range facts {
		if !strings.Contains(out, f) {
			t.Errorf("%s does not say %q:\n%s", what, f, out)
		}
	}
}

// The first output is short, and holds what a person must know before the first session. The settings file is there, as
// it is for most people, so this is the longest usual one.
func TestInitSaysInShortWhatAPersonMustKnow(t *testing.T) {
	s, file := initHome(t, `{"model":"opus"}`)
	out := initOut(t)
	if n := len(strings.Fields(out)); n > 120 {
		t.Errorf("%d words, at most 120:\n%s", n, out)
	}
	bin, _ := selfBinary("")
	copies, _ := filepath.Glob(filepath.Join(s.Dir, "claude-settings.backup-*.json"))
	if len(copies) != 1 {
		t.Fatalf("copies of the settings file: %v", copies)
	}
	wantAll(t, "init", out,
		"Recording is on: 11 hooks added to "+file+".\n",
		"on this machine only ("+s.Dir+")",
		"at least the first 200 characters of each prompt, command and reply",
		"At each session start in a git repository, its files are copied for onedroid restore: into .git, private ones into "+s.Dir+", ignored ones nowhere",
		"Claims ask: on. ", "onedroid claims ask off",
		"secrets included, was copied for uninstall: "+copies[0],
		"Before deleting or moving "+bin+", run onedroid uninstall --claude, or Claude Code refuses every prompt and tool call",
		"onedroid init --claude --details")
	// a plain init again: nothing to add, and still what the ask is
	wantAll(t, "a second init", initOut(t), "Claude Code already records into "+s.Dir, "Claims ask: on", "--details")
}

// --details says everything, on the first run and after a short one, when no hook is left to add.
func TestInitDetailsSaysAll(t *testing.T) {
	for _, first := range []bool{true, false} {
		s, file := initHome(t, `{"model":"opus"}`)
		if !first {
			initOut(t)
			if !statOK(filepath.Join(s.Dir, "passlist.key")) {
				t.Error("the short init made no key")
			}
			// the copy's name is its time, and both runs can fall into one second
			made, _ := filepath.Glob(filepath.Join(s.Dir, "claude-settings.backup-*.json"))
			if len(made) != 1 {
				t.Fatalf("copies of the settings file: %v", made)
			}
			if err := os.Rename(made[0], filepath.Join(s.Dir, "claude-settings.backup-20260101T000000Z.json")); err != nil {
				t.Fatal(err)
			}
		}
		out := initOut(t, "--details")
		k, made, err := passlist.LoadOrCreateKey(s.Dir)
		if err != nil || made {
			t.Fatalf("the key: made now %v, %v", made, err)
		}
		bin, _ := selfBinary("")
		copies, _ := filepath.Glob(filepath.Join(s.Dir, "claude-settings.backup-*.json"))
		if len(copies) != 1 {
			t.Fatalf("copies of the settings file: %v", copies)
		}
		what := map[bool]string{true: "--details at once", false: "--details later"}[first]
		wantAll(t, what, out,
			"Claims ask: on, for every session. When a turn changed something", "onedroid claims tools", "onedroid claims fix off",
			"recorded into "+s.Dir, keptOnMachine, "over 5 MiB (100 MiB in all) and nested repositories are not copied", "`git push --mirror` sends them along", copies[0], "secrets included", "What stays on your machine", "onedroid sessions",
			"do not delete or move "+bin, "Run `onedroid uninstall --claude` first",
			"Pass-list public key", k.Public(), "Machine id: "+k.MachineID, homeAuthorizedKey(k), "onedroid verify passlist.json")
		if !first {
			wantAll(t, what, out, "An earlier init saved a full copy of your Claude Code settings file")
		} else {
			wantAll(t, what, out, append([]string{"Skill installed: ", "11 recording hook(s) in " + file + ":\n"}, recorder.ClaudeEvents...)...)
		}
	}
}

// Without --claude, init is about the git hooks and has no details to say: it names the whole command and installs nothing.
func TestInitDetailsNeedsClaude(t *testing.T) {
	initHome(t, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	for _, args := range [][]string{{"--details"}, {"--global", "--details"}, {"--details", "--opt-in"}, {"--uninstall", "--details"}} {
		code, out, errs := initRun(t, append([]string{"init"}, args...)...)
		if code != 2 || out != "" || !strings.Contains(errs, "onedroid init --claude --details") {
			t.Errorf("init %v: %d %q %q", args, code, out, errs)
		}
	}
	if left, _ := os.ReadDir(home); len(left) > 0 {
		t.Errorf("something was written: %v", left)
	}
}

// What went another way than usual is said in short too: some hooks only, a skill that was left alone, a choice that was kept.
func TestInitInShortSaysWhatWasNotUsual(t *testing.T) {
	_, file := initHome(t, "")
	skill := filepath.Join(filepath.Dir(file), "skills", "onedroid-claims", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte("my own\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantAll(t, "init", initOut(t, "--no-claims-ask"), "Skill not installed: "+skill, "Claims ask: off", "onedroid claims ask on")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// one hook names another program, as after a move
	at := strings.Index(string(b), " hook claude Stop")
	start := strings.LastIndex(string(b)[:max(at, 0)], `"command": "`)
	if at < 0 || start < 0 {
		t.Fatalf("no Stop hook:\n%s", b)
	}
	moved := string(b)[:start] + `"command": "/old/onedroid` + string(b)[at:]
	if err := os.WriteFile(file, []byte(moved), 0o600); err != nil {
		t.Fatal(err)
	}
	out := initOut(t)
	wantAll(t, "init after a move", out, "Added or moved to this binary: 1 recording hook(s) in "+file+": Stop\n", "kept as you set it", "Claims ask: off")
	if strings.Contains(out, "was copied for uninstall") {
		t.Errorf("there was no settings file to copy:\n%s", out)
	}
	// all of them, as after an update that lies in another place
	other := filepath.Join(t.TempDir(), "onedroid")
	wantAll(t, "init for another program", initOut(t, "--binary", other), "Added or moved to this binary: 11 recording hook(s) in "+file+": SessionStart, ")
}

// The short output does not print the key, so it says when there is none.
func TestInitInShortSaysThatTheKeyCouldNotBeMade(t *testing.T) {
	s, _ := initHome(t, "")
	if err := os.MkdirAll(filepath.Join(s.Dir, "passlist.key"), 0o700); err != nil { // a folder in its place
		t.Fatal(err)
	}
	if _, _, errs := initRun(t, "init", "--claude"); !strings.Contains(errs, "the pass-list signing key: ") {
		t.Errorf("not said: %q", errs)
	}
}

// How much is kept follows the mode of this home.
func TestInitSaysWhatTheTextModeKeeps(t *testing.T) {
	for mode, want := range map[string]string{
		recorder.ModeShort: "at least the first 200 characters",
		recorder.ModeFull:  "Kept: the whole text of each prompt, command and reply",
		recorder.ModeHash:  "Kept: a fingerprint of each prompt, command and reply",
	} {
		initHome(t, "")
		if code, _, errs := initRun(t, "text", mode); code != 0 {
			t.Fatalf("text %s: %s", mode, errs)
		}
		wantAll(t, "init with text "+mode, initOut(t), want)
	}
}

// A home that sends is not told that all stays here.
func TestInitDoesNotSayOnlyHereInAHomeThatSends(t *testing.T) {
	const only, sent = "on this machine only", "sent where you set that up"
	check := func(what, out string) {
		t.Helper()
		if strings.Contains(out, only) || !strings.Contains(out, sent) {
			t.Errorf("%s:\n%s", what, out)
		}
	}
	s, _ := initHome(t, "")
	if err := os.MkdirAll(filepath.Join(s.Dir, "plane"), 0o700); err != nil {
		t.Fatal(err)
	}
	for what, conn := range map[string]string{"connected": "{}", "a connection that cannot be read": "{"} {
		if err := os.WriteFile(filepath.Join(s.Dir, "plane", "connection.json"), []byte(conn), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir()) // so that init has hooks to add again
		check(what, initOut(t))
	}

	rcStart(t, &rcFake{reply: rcSupported}, nil, "releases")
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	check("the witness is on", initOut(t))
}
