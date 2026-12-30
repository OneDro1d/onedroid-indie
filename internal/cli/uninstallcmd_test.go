// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/install"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

// `onedroid uninstall` removes everything the kit installed and prints each thing it removed;
// `--purge` also deletes the record, only the files the kit itself writes, and says what it kept.
func TestUninstallRemovesEverythingAndSaysWhat(t *testing.T) {
	w := newWorld(t)
	vhome := filepath.Join(w.base, "vhome")
	t.Setenv("VALOR_HOME", vhome)
	a := w.repo("repo-a") // git hooks in this clone
	w.valor(a, "init", "--global")
	w.valor(a, "init", "--claude")
	settings := recorder.ClaudeSettingsPath()
	if b, _ := os.ReadFile(settings); !strings.Contains(string(b), "hook claude") {
		t.Fatalf("setup: no recording hooks in %s", settings)
	}
	valorIn(w)("keys", "add", "mine") // a key, so keys.json exists
	os.WriteFile(filepath.Join(vhome, "egress.jsonl"), []byte("{}\n"), 0o600)
	os.MkdirAll(filepath.Join(vhome, "sessions"), 0o700)
	os.WriteFile(filepath.Join(vhome, "sessions", "s1.jsonl"), []byte("{}\n"), 0o600)
	os.WriteFile(filepath.Join(vhome, "notes.txt"), []byte("mine, not Valor's"), 0o600)
	os.MkdirAll(filepath.Join(vhome, "plane"), 0o700) // a plane connection: its credential goes too
	os.WriteFile(filepath.Join(vhome, "plane", "credential"), []byte("odent_x\n"), 0o600)
	chdir(t, a)

	code, out, errs := call("uninstall")
	if code != 0 {
		t.Fatalf("uninstall: %d %s", code, errs)
	}
	for _, want := range []string{"Removed:", "PreToolUse", settings, filepath.Join(".git", "hooks", "commit-msg"), "core.hooksPath", "The record stays in " + vhome, "onedroid uninstall --purge", "delete it yourself"} {
		if !strings.Contains(out, want) {
			t.Errorf("uninstall output lacks %q:\n%s", want, out)
		}
	}
	if b, _ := os.ReadFile(settings); strings.Contains(string(b), "hook claude") {
		t.Errorf("recording hooks still in %s:\n%s", settings, b)
	}
	for _, h := range install.ValorHooks {
		if install.IsValorHook(filepath.Join(a, ".git", "hooks", h)) {
			t.Errorf("git hook %s still Valor's", h)
		}
	}
	if hp, _ := w.gitErr(a, "config", "--global", "core.hooksPath"); hp != "" {
		t.Errorf("core.hooksPath still %q", hp)
	}
	if _, err := os.Stat(filepath.Join(vhome, "keys.json")); err != nil {
		t.Errorf("uninstall without --purge removed the record: %v", err)
	}

	code, out, errs = call("uninstall", "--purge", "--yes")
	if code != 0 {
		t.Fatalf("uninstall --purge: %d %s", code, errs)
	}
	for _, want := range []string{"the record in " + vhome, "sessions/", "keys.json", "egress.jsonl", "notes.txt", "not onedroid's"} {
		if !strings.Contains(out, want) {
			t.Errorf("purge output lacks %q:\n%s", want, out)
		}
	}
	for _, gone := range []string{"keys.json", "egress.jsonl", "sessions", "plane"} {
		if _, err := os.Stat(filepath.Join(vhome, gone)); err == nil {
			t.Errorf("%s survived the purge", gone)
		}
	}
	if b, err := os.ReadFile(filepath.Join(vhome, "notes.txt")); err != nil || string(b) != "mine, not Valor's" {
		t.Errorf("the purge touched a file that is not Valor's: %q %v", b, err)
	}

	code, out, _ = call("uninstall", "--purge", "--yes")
	if code != 0 || !strings.Contains(out, "Nothing of onedroid's") {
		t.Errorf("second purge: %d\n%s", code, out)
	}
}

// `uninstall --claude --purge` is `uninstall --claude` plus the record (docs/PRODUCT.md P3): the
// Claude Code hooks and the record go, the global and this clone's git hooks stay.
func TestUninstallClaudePurgeLeavesGitHooks(t *testing.T) {
	w := newWorld(t)
	vhome := filepath.Join(w.base, "vhome")
	t.Setenv("VALOR_HOME", vhome)
	a := w.repo("repo-a")
	w.valor(a, "init", "--global")
	w.valor(a, "init", "--claude")
	hooksPath, _ := w.gitErr(a, "config", "--global", "core.hooksPath")
	if hooksPath == "" {
		t.Fatalf("setup: init --global set no core.hooksPath")
	}
	valorIn(w)("keys", "add", "mine")
	settings := recorder.ClaudeSettingsPath()
	chdir(t, a)

	code, out, errs := call("uninstall", "--claude", "--purge", "--yes")
	if code != 0 {
		t.Fatalf("uninstall --claude --purge: %d %s", code, errs)
	}
	if b, _ := os.ReadFile(settings); strings.Contains(string(b), "hook claude") {
		t.Errorf("recording hooks still in %s:\n%s", settings, b)
	}
	if _, err := os.Stat(filepath.Join(vhome, "keys.json")); err == nil {
		t.Errorf("keys.json survived --claude --purge")
	}
	if hp, _ := w.gitErr(a, "config", "--global", "core.hooksPath"); hp != hooksPath {
		t.Errorf("core.hooksPath changed from %q to %q:\n%s", hooksPath, hp, out)
	}
	for _, h := range install.ValorHooks {
		if !install.IsValorHook(filepath.Join(hooksPath, h)) {
			t.Errorf("global git hook %s removed by --claude --purge:\n%s", h, out)
		}
	}
	if strings.Contains(out, "global git hook") {
		t.Errorf("output names git hooks as removed:\n%s", out)
	}

	// A second run finds nothing of Claude Code's left, and must not claim the git hooks are gone.
	code, out, _ = call("uninstall", "--claude", "--purge", "--yes")
	if code != 0 || !strings.Contains(out, "Nothing of onedroid's") || strings.Contains(out, "no git hooks") {
		t.Errorf("second --claude --purge: %d\n%s", code, out)
	}
}

// An open session after `--claude --purge` is told to run the same command again, not the plain
// `--purge`, which would also remove the git hooks the person chose to keep.
func TestClaudePurgeOpenSessionAdvice(t *testing.T) {
	w := newWorld(t)
	vhome := filepath.Join(w.base, "vhome")
	t.Setenv("VALOR_HOME", vhome)
	s := recorder.Store{Dir: vhome}
	s.Append("open-1", []record.Entry{{Agent: "claude-code", SessionID: "open-1", Kind: record.KindSessionStart, Summary: "start", TSAgent: time.Now().UTC()}}, nil)
	chdir(t, w.base)
	code, out, errs := call("uninstall", "--claude", "--purge", "--yes")
	if code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	if !strings.Contains(out, "Still open when purged: open-1.") || !strings.Contains(out, "`onedroid uninstall --claude --purge` again") {
		t.Errorf("advice after --claude --purge:\n%s", out)
	}
}

// A session still open when the record is purged is named: if it is still running, it keeps the
// hooks it started with and writes a new record (a review question on #27).
func TestPurgeNamesOpenSessions(t *testing.T) {
	w := newWorld(t)
	vhome := filepath.Join(w.base, "vhome")
	t.Setenv("VALOR_HOME", vhome)
	s := recorder.Store{Dir: vhome}
	now := time.Now().UTC()
	s.Append("open-1", []record.Entry{{Agent: "claude-code", SessionID: "open-1", Kind: record.KindSessionStart, Summary: "start", TSAgent: now}}, nil)
	s.Append("done-1", []record.Entry{
		{Agent: "claude-code", SessionID: "done-1", Kind: record.KindSessionStart, Summary: "start", TSAgent: now},
		{Agent: "claude-code", SessionID: "done-1", Kind: record.KindSessionEnd, Summary: "end", TSAgent: now},
	}, nil)
	chdir(t, w.base)
	code, out, errs := call("uninstall", "--purge", "--yes")
	if code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	if !strings.Contains(out, "Still open when purged: open-1.") || strings.Contains(out, "done-1.") {
		t.Errorf("open sessions not named right:\n%s", out)
	}
	code, out, _ = call("uninstall", "--purge", "--yes")
	if code != 0 || strings.Contains(out, "Still open") {
		t.Errorf("second purge: %d\n%s", code, out)
	}
}

// A purge of a home that holds only someone else's files deletes nothing and removes no folder.
func TestPurgeLeavesAForeignFolderAlone(t *testing.T) {
	w := newWorld(t)
	vhome := filepath.Join(w.base, "not-valor")
	os.MkdirAll(filepath.Join(vhome, "src"), 0o755)
	os.WriteFile(filepath.Join(vhome, "main.go"), []byte("package main"), 0o644)
	os.WriteFile(filepath.Join(vhome, "src", "x.go"), []byte("package src"), 0o644)
	t.Setenv("VALOR_HOME", vhome)
	chdir(t, w.base)
	code, out, errs := call("uninstall", "--purge", "--yes")
	if code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	if _, err := os.Stat(filepath.Join(vhome, "main.go")); err != nil {
		t.Errorf("deleted main.go: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(vhome, "src", "x.go")); err != nil {
		t.Errorf("deleted src/x.go: %v\n%s", err, out)
	}
}

// The purge refuses while Claude Code's hooks are still in place: they would write the record again.
func TestPurgeNeedsTheHooksGone(t *testing.T) {
	w := newWorld(t)
	vhome := filepath.Join(w.base, "vhome")
	t.Setenv("VALOR_HOME", vhome)
	settings := recorder.ClaudeSettingsPath()
	os.MkdirAll(filepath.Dir(settings), 0o755)
	os.WriteFile(settings, []byte("{not json"), 0o600) // the hooks cannot be removed from this
	os.MkdirAll(vhome, 0o700)
	os.WriteFile(filepath.Join(vhome, "keys.json"), []byte("{}"), 0o600)
	chdir(t, w.base)
	code, _, errs := call("uninstall", "--purge", "--yes")
	if code == 0 {
		t.Fatalf("purge went ahead with Claude Code's settings unreadable")
	}
	if _, err := os.Stat(filepath.Join(vhome, "keys.json")); err != nil {
		t.Errorf("purged although the hooks may still be there: %v (%s)", err, errs)
	}
}

// valorIn runs valor in-process with a key on stdin (for `keys add`).
func valorIn(w *world) func(args ...string) {
	return func(args ...string) {
		w.t.Helper()
		var errs strings.Builder
		if code := run(args, strings.NewReader("sk-test-0123456789abcdefghijklmnop"), discard{}, &errs); code != 0 {
			w.t.Fatalf("valor %v: %d %s", args, code, errs.String())
		}
	}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
