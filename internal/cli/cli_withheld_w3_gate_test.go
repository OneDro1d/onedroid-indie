package cli

// Withheld cases for the claims skills install (#44), written by the reviewing session.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

func w3Env(t *testing.T) (home, cfg string) {
	home = filepath.Join(t.TempDir(), "valor")
	cfg = t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	project := t.TempDir()
	old, _ := os.Getwd()
	os.Chdir(project)
	t.Cleanup(func() { os.Chdir(old) })
	return home, cfg
}

// TestWithheldReinitFlipsADeliberateOffBackOn: a developer who chose --no-claims-ask and later re-runs a plain
// `init --claude` (the upgrade path) gets the ask turned back on without having asked for it.
func TestWithheldReinitFlipsADeliberateOffBackOn(t *testing.T) {
	home, _ := w3Env(t)
	if code, _, errs := initRun(t, "init", "--claude", "--no-claims-ask"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	if recorder.LoadConfig(recorder.Store{Dir: home}).ClaimsAsk {
		t.Fatal("--no-claims-ask left the ask on")
	}
	_, out, _ := initRun(t, "init", "--claude")
	if recorder.LoadConfig(recorder.Store{Dir: home}).ClaimsAsk {
		t.Errorf("WITHHELD CAVEAT: a plain re-run of init --claude turned a deliberate --no-claims-ask back on (output: %q)", firstLine(out, "Claims ask"))
	}
}

// TestWithheldUninstallWithoutSkillsState: an install made before the skills were added has no claude-skills.json. Uninstall must still
// remove the hooks and say nothing wrong about skills.
func TestWithheldUninstallWithoutSkillsState(t *testing.T) {
	home, cfg := w3Env(t)
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	os.Remove(filepath.Join(home, "claude-skills.json")) // as if installed before the skills record existed
	code, out, errs := initRun(t, "uninstall", "--claude")
	t.Logf("uninstall without skills state: exit %d\n%s%s", code, out, errs)
	if code != 0 {
		t.Errorf("WITHHELD FINDING: uninstall failed without claude-skills.json: %s", errs)
	}
	if _, err := os.Stat(filepath.Join(cfg, "skills", "onedroid-claims", "SKILL.md")); err == nil {
		t.Logf("note: the kit's skill files stay when the state file is gone (expected: nothing to prove they are the kit's)")
	}
}

// TestWithheldSymlinkedSkillFolder: ~/.claude/skills on a developer machine mixes plain folders and symlinks to other
// repositories. A symlink named onedroid-claims that points at a foreign folder must not be written into.
func TestWithheldSymlinkedSkillFolder(t *testing.T) {
	_, cfg := w3Env(t)
	foreign := t.TempDir()
	os.MkdirAll(filepath.Join(cfg, "skills"), 0o755)
	if err := os.Symlink(foreign, filepath.Join(cfg, "skills", "onedroid-claims")); err != nil {
		t.Skip("no symlinks here")
	}
	code, out, errs := initRun(t, "init", "--claude")
	t.Logf("init with a symlinked skill folder (no SKILL.md inside): exit %d\n%s%s", code, out, errs)
	if _, err := os.Stat(filepath.Join(foreign, "SKILL.md")); err == nil {
		t.Errorf("WITHHELD FINDING: init wrote SKILL.md into the foreign folder the symlink points at (%s)", foreign)
	}
}

func firstLine(s, contains string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, contains) {
			return l
		}
	}
	return ""
}
