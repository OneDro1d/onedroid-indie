// SPDX-License-Identifier: Apache-2.0

package cli

// The builder's cases for init --claude, beside the reviewer's withheld ones
// (cli_withheld_w3_gate_test.go, carried unchanged): a symlink of a kit skill's name is never written through,
// and a deliberate claims-ask choice survives a plain re-run of init --claude.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/skills"
)

func gateEnv(t *testing.T) (home, cfg string) {
	t.Helper()
	home = filepath.Join(t.TempDir(), "valor")
	cfg = t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	old, _ := os.Getwd()
	os.Chdir(t.TempDir())
	t.Cleanup(func() { os.Chdir(old) })
	return home, cfg
}

func TestInitNeverWritesThroughASkillSymlink(t *testing.T) {
	_, cfg := gateEnv(t)
	dir := filepath.Join(cfg, "skills")
	os.MkdirAll(dir, 0o755)
	// a folder link into another repository, with no SKILL.md inside
	foreignDir := t.TempDir()
	if err := os.Symlink(foreignDir, filepath.Join(dir, "onedroid-claims")); err != nil {
		t.Skip("no symlinks here")
	}
	// a plain folder whose SKILL.md is a link to a file elsewhere, holding the kit's own bytes
	foreignFile := filepath.Join(t.TempDir(), "SKILL.md")
	os.WriteFile(foreignFile, skills.All()["onedroid-witness"], 0o644)
	os.MkdirAll(filepath.Join(dir, "onedroid-witness"), 0o755)
	os.Symlink(foreignFile, filepath.Join(dir, "onedroid-witness", "SKILL.md"))

	code, out, errs := initRun(t, "init", "--claude")
	if code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	if _, err := os.Stat(filepath.Join(foreignDir, "SKILL.md")); err == nil {
		t.Fatal("init wrote SKILL.md into the folder a symlink points at")
	}
	for _, want := range []string{
		"Skill not installed: " + filepath.Join(dir, "onedroid-claims", "SKILL.md") + " (" + filepath.Join(dir, "onedroid-claims") + " is a symlink",
		"Skill not installed: " + filepath.Join(dir, "onedroid-witness", "SKILL.md") + " (" + filepath.Join(dir, "onedroid-witness", "SKILL.md") + " is a symlink",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Skill installed") {
		t.Errorf("a skill installed through a link:\n%s", out)
	}
	// uninstall leaves both links and what they point at
	if code, out, errs := initRun(t, "uninstall", "--claude"); code != 0 {
		t.Fatalf("uninstall: %d %s%s", code, out, errs)
	}
	if fi, err := os.Lstat(filepath.Join(dir, "onedroid-claims")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("uninstall removed the folder link")
	}
	if _, err := os.Stat(foreignFile); err != nil {
		t.Error("uninstall removed the file a link points at")
	}
}

// A file the kit wrote, replaced later by a link (even to identical bytes), is not removed by uninstall.
func TestUninstallLeavesASkillReplacedByALink(t *testing.T) {
	_, cfg := gateEnv(t)
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	p := filepath.Join(cfg, "skills", "onedroid-claims", "SKILL.md")
	elsewhere := filepath.Join(t.TempDir(), "SKILL.md")
	os.WriteFile(elsewhere, skills.All()["onedroid-claims"], 0o644)
	os.Remove(p)
	if err := os.Symlink(elsewhere, p); err != nil {
		t.Skip("no symlinks here")
	}
	_, out, _ := initRun(t, "uninstall", "--claude")
	if !strings.Contains(out, "Skill kept: "+p+" ("+p+" is a symlink now") {
		t.Errorf("uninstall:\n%s", out)
	}
	if _, err := os.Lstat(p); err != nil {
		t.Error("uninstall removed a link it did not write")
	}
}

func TestClaimsAskChoiceSurvivesReinit(t *testing.T) {
	home, _ := gateEnv(t)
	s := recorder.Store{Dir: home}
	ask := func() bool { return recorder.LoadConfig(s).ClaimsAsk }
	steps := []struct {
		args []string
		want bool
		say  string
	}{
		{[]string{"init", "--claude"}, true, "Claims ask: on"},                      // first install: the default (on, B12)
		{[]string{"init", "--claude", "--no-claims-ask"}, false, "Claims ask: off"}, // chosen off
		{[]string{"init", "--claude"}, false, "kept as you set it"},                 // upgrade keeps it
		{[]string{"init", "--claude", "--claims-ask"}, true, "Claims ask: on"},      // chosen on
		{[]string{"init", "--claude"}, true, "kept as you set it"},
	}
	for i, st := range steps {
		code, out, errs := initRun(t, st.args...)
		if code != 0 || ask() != st.want || !strings.Contains(out, st.say) {
			t.Fatalf("step %d %v: exit %d, ask %v (want %v), output %q %s", i, st.args, code, ask(), st.want, firstLine(out, "Claims ask"), errs)
		}
	}
	// both flags: refused, nothing changed
	initRun(t, "init", "--claude", "--no-claims-ask")
	if code, _, errs := initRun(t, "init", "--claude", "--claims-ask", "--no-claims-ask"); code != 2 || !strings.Contains(errs, "give one") {
		t.Errorf("both flags: %d %s", code, errs)
	}
	if ask() {
		t.Error("a refused init changed the ask")
	}
}

// `onedroid claims ask on` after a default install is a choice too: a plain re-init keeps it.
func TestClaimsAskCommandIsAChoice(t *testing.T) {
	home, _ := gateEnv(t)
	s := recorder.Store{Dir: home}
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 || recorder.LoadConfig(s).ClaimsAskSet {
		t.Fatalf("first init: %d %s, set %v", code, errs, recorder.LoadConfig(s).ClaimsAskSet)
	}
	if code, _, errs := initRun(t, "claims", "ask", "on"); code != 0 {
		t.Fatalf("claims ask on: %d %s", code, errs)
	}
	if _, out, _ := initRun(t, "init", "--claude"); !recorder.LoadConfig(s).ClaimsAsk || !strings.Contains(out, "kept as you set it") {
		t.Errorf("a plain init turned off an ask set on with `onedroid claims ask on`: %q", firstLine(out, "Claims ask"))
	}
}

// An install made before the default became off has claims_ask on (the old default) without claims_ask_set: it is not a choice, so a
// plain re-init gives init's default (off now).
func TestUnchosenAskGetsTheDefault(t *testing.T) {
	home, _ := gateEnv(t)
	s := recorder.Store{Dir: home}
	if err := recorder.SaveConfig(s, recorder.Config{ClaimsAsk: false}); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := initRun(t, "init", "--claude"); code != 0 || !recorder.LoadConfig(s).ClaimsAsk || strings.Contains(out, "kept as you set it") {
		t.Fatalf("exit %d, ask %v\n%s%s", code, recorder.LoadConfig(s).ClaimsAsk, out, errs)
	}
	if recorder.LoadConfig(s).ClaimsAskSet {
		t.Error("init's default was recorded as the developer's choice")
	}
}
