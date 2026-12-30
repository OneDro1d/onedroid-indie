// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// uninstallEnv is a temp HOME, VALOR_HOME and CLAUDE_CONFIG_DIR, and a project as the working directory.
func uninstallEnv(t *testing.T) (vhome, cfg string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return w3Env(t)
}

// A stranger's run: init --claude installs the skills; uninstall --claude removes those the kit
// recorded, and never a skill of the same name that is the user's own.
func TestUninstallClaudeRemovesOnlyTheSkillsItInstalled(t *testing.T) {
	_, cfg := uninstallEnv(t)
	own := filepath.Join(cfg, "skills", "onedroid-witness", "SKILL.md")
	os.MkdirAll(filepath.Dir(own), 0o755)
	os.WriteFile(own, []byte("my own witness skill\n"), 0o644)
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	kit := filepath.Join(cfg, "skills", "onedroid-claims", "SKILL.md")
	if _, err := os.Stat(kit); err != nil {
		t.Fatalf("setup: the kit's skill is not installed: %v", err)
	}
	code, out, errs := initRun(t, "uninstall", "--claude")
	if code != 0 {
		t.Fatalf("uninstall --claude: %d %s", code, errs)
	}
	if _, err := os.Stat(kit); err == nil {
		t.Errorf("the kit's own skill survived uninstall --claude:\n%s", out)
	}
	if b, err := os.ReadFile(own); err != nil || string(b) != "my own witness skill\n" {
		t.Errorf("the user's own skill was touched: %q %v", b, err)
	}
}

// Plain `uninstall` (no flag) removes the installed skills too, and keeps a user's own.
func TestUninstallRemovesTheSkillsItInstalled(t *testing.T) {
	_, cfg := uninstallEnv(t)
	own := filepath.Join(cfg, "skills", "onedroid-witness", "SKILL.md")
	os.MkdirAll(filepath.Dir(own), 0o755)
	os.WriteFile(own, []byte("my own witness skill\n"), 0o644)
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	kit := filepath.Join(cfg, "skills", "onedroid-claims", "SKILL.md")
	code, out, errs := initRun(t, "uninstall")
	if code != 0 {
		t.Fatalf("uninstall: %d %s", code, errs)
	}
	if _, err := os.Stat(kit); err == nil {
		t.Errorf("the kit's skill survived uninstall:\n%s", out)
	}
	if b, err := os.ReadFile(own); err != nil || string(b) != "my own witness skill\n" {
		t.Errorf("the user's own skill was touched: %q %v", b, err)
	}
}

// --purge deletes what the kit itself writes in its folder: claims/, usage/, claims-ask/ and
// claude-skills.json, and still leaves and names a file the kit did not write.
func TestPurgeRemovesWhatTheKitWrote(t *testing.T) {
	vhome, cfg := uninstallEnv(t)
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	for _, d := range []string{"claims", "usage", "claims-ask", "audits"} {
		os.MkdirAll(filepath.Join(vhome, d), 0o700)
		os.WriteFile(filepath.Join(vhome, d, "x.jsonl"), []byte("{}\n"), 0o600)
	}
	// the turn audits and the dashboard's own files (seen left behind by a live purge, 20 Nov)
	for _, f := range []string{"ui.json", "ui.lock", "ui.log", "ui.start.lock"} {
		os.WriteFile(filepath.Join(vhome, f), []byte("x"), 0o600)
	}
	os.WriteFile(filepath.Join(vhome, "notes.txt"), []byte("mine"), 0o600)
	code, out, errs := initRun(t, "uninstall", "--purge", "--yes")
	if code != 0 {
		t.Fatalf("uninstall --purge: %d %s", code, errs)
	}
	for _, gone := range []string{"claims", "usage", "claims-ask", "claude-skills.json", "audits", "ui.json", "ui.lock",
		"ui.log", "ui.start.lock"} {
		if _, err := os.Stat(filepath.Join(vhome, gone)); err == nil {
			t.Errorf("%s survived --purge:\n%s", gone, out)
		}
	}
	for _, s := range []string{"onedroid-claims", "onedroid-witness"} {
		if _, err := os.Stat(filepath.Join(cfg, "skills", s, "SKILL.md")); err == nil {
			t.Errorf("skill %s survived --purge:\n%s", s, out)
		}
	}
	if _, err := os.Stat(filepath.Join(vhome, "notes.txt")); err != nil {
		t.Errorf("--purge removed a file the kit did not write: %v", err)
	}
	if !strings.Contains(out, "notes.txt") || !strings.Contains(out, "not onedroid's") {
		t.Errorf("--purge did not name the file it left:\n%s", out)
	}
}

// Init in $HOME: the project's settings file is the user's settings file, so there is no second set.
func TestInitClaudeInHomeDoesNotWarnOfTwiceRecorded(t *testing.T) {
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	chdir(t, home)
	code, out, errs := initRun(t, "init", "--claude")
	if code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	if strings.Contains(out, "recorded twice") {
		t.Errorf("warned of a second set of hooks when there is none:\n%s", out)
	}
}

// A project with its own recording hooks still gets the warning.
func TestInitClaudeStillWarnsForAProjectsOwnHooks(t *testing.T) {
	_, cfg := uninstallEnv(t)
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	b, err := os.ReadFile(filepath.Join(cfg, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	cwd, _ := os.Getwd()
	os.MkdirAll(filepath.Join(cwd, ".claude"), 0o755)
	os.WriteFile(filepath.Join(cwd, ".claude", "settings.json"), b, 0o644)
	_, out, _ := initRun(t, "init", "--claude")
	if !strings.Contains(out, "recorded twice") {
		t.Errorf("no warning for a project's own recording hooks:\n%s", out)
	}
}

// The public init text names no skill the kit does not install.
func TestInitClaudeNamesNoUninstalledSkill(t *testing.T) {
	uninstallEnv(t)
	_, out, _ := initRun(t, "init", "--claude")
	if strings.Contains(out, "dark-factory") {
		t.Errorf("init names a skill the kit does not install:\n%s", out)
	}
}
