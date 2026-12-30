// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/skills"
)

func initRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, nil, &out, &errb)
	return code, out.String(), errb.String()
}

func TestInitClaudeInstallsTheClaimsProcess(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	cfg := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	project := t.TempDir()
	old, _ := os.Getwd()
	os.Chdir(project)
	defer os.Chdir(old)

	code, out, errs := initRun(t, "init", "--claude", "--no-claims-ask", "--details")
	if code != 0 {
		t.Fatalf("init --claude: %d %s", code, errs)
	}
	for _, want := range []string{"Skill installed: " + filepath.Join(cfg, "skills", "onedroid-claims", "SKILL.md"),
		"Skill installed: " + filepath.Join(cfg, "skills", "onedroid-witness", "SKILL.md"), "Claims ask: off", "onedroid claims ask on --session"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "WARNING") {
		t.Errorf("a warning with no project hooks:\n%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(cfg, "skills", "onedroid-claims", "SKILL.md")); !bytes.Equal(b, skills.Claims()) {
		t.Fatal("the claims skill on disk is not the kit's")
	}
	// --no-claims-ask leaves the ask off
	if recorder.LoadConfig(recorder.Store{Dir: home}).ClaimsAsk {
		t.Fatal("the ask is on after init --claude --no-claims-ask")
	}
	// again: nothing to write; --claims-ask turns the ask on for every session
	_, out, _ = initRun(t, "init", "--claude", "--claims-ask")
	if strings.Contains(out, "Skill installed") || !strings.Contains(out, "Claims ask: on") {
		t.Fatalf("second init:\n%s", out)
	}
	if !recorder.LoadConfig(recorder.Store{Dir: home}).ClaimsAsk {
		t.Fatal("--claims-ask left the ask off")
	}

	// a person edits the claims skill: uninstall keeps it, removes the witness skill
	os.WriteFile(filepath.Join(cfg, "skills", "onedroid-claims", "SKILL.md"), []byte("my own version\n"), 0o644)
	code, out, errs = initRun(t, "uninstall", "--claude")
	if code != 0 {
		t.Fatalf("uninstall --claude: %d %s", code, errs)
	}
	if !strings.Contains(out, "Skill removed: "+filepath.Join(cfg, "skills", "onedroid-witness", "SKILL.md")) ||
		!strings.Contains(out, "Skill kept: "+filepath.Join(cfg, "skills", "onedroid-claims", "SKILL.md")+" (changed since") {
		t.Fatalf("uninstall:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(cfg, "skills", "onedroid-witness")); !os.IsNotExist(err) {
		t.Error("the witness skill's folder is still there")
	}
	if b, _ := os.ReadFile(filepath.Join(cfg, "skills", "onedroid-claims", "SKILL.md")); string(b) != "my own version\n" {
		t.Error("uninstall touched a skill the person changed")
	}
}

func TestInitClaudeLeavesAForeignSkillAndWarnsOfDoubleHooks(t *testing.T) {
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	foreign := filepath.Join(cfg, "skills", "onedroid-witness", "SKILL.md")
	os.MkdirAll(filepath.Dir(foreign), 0o755)
	os.WriteFile(foreign, []byte("someone else's skill\n"), 0o644)
	project := t.TempDir()
	os.MkdirAll(filepath.Join(project, ".claude"), 0o755)
	os.WriteFile(filepath.Join(project, ".claude", "settings.local.json"),
		[]byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/opt/other/onedroid hook claude Stop"}]}]}}`), 0o600)
	old, _ := os.Getwd()
	os.Chdir(project)
	defer os.Chdir(old)

	code, out, errs := initRun(t, "init", "--claude")
	if code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	if !strings.Contains(out, "Skill not installed: "+foreign) || !strings.Contains(out, "WARNING: this project's own Claude Code settings also run recording hooks") ||
		!strings.Contains(out, "settings.local.json: Stop") {
		t.Fatalf("init:\n%s", out)
	}
	if b, _ := os.ReadFile(foreign); string(b) != "someone else's skill\n" {
		t.Fatal("a foreign skill was overwritten")
	}
	// uninstall never removes what it did not write
	initRun(t, "uninstall", "--claude")
	if b, _ := os.ReadFile(foreign); string(b) != "someone else's skill\n" {
		t.Fatal("uninstall removed a foreign skill")
	}
}
