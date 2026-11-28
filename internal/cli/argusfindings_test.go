package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// productSection is the part of docs/PRODUCT.md from the heading that starts with head to the next "### ".
func productSection(t *testing.T, head string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "PRODUCT.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, head)
	if i < 0 {
		t.Fatalf("PRODUCT.md has no %q", head)
	}
	s = s[i+len(head):]
	if j := strings.Index(s, "\n### "); j >= 0 {
		s = s[:j]
	}
	return s
}

// Argus I-1: PRODUCT.md P3 shows the line `onedroid uninstall --claude` prints, word for word, and the other form
// it takes when init saved a settings backup ("deletes both").
func TestProductP3ShowsWhatUninstallClaudePrints(t *testing.T) {
	p3 := productSection(t, "### P3.") // before chdir: the path is relative to the package
	w := newWorld(t)
	vhome := filepath.Join(w.base, "vhome")
	t.Setenv("VALOR_HOME", vhome)
	a := w.repo("repo-a")
	w.valor(a, "init", "--claude")
	chdir(t, a)
	code, out, errs := call("uninstall", "--claude")
	if code != 0 {
		t.Fatalf("uninstall --claude: %d %s", code, errs)
	}
	var line string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "The record already written stays in ") {
			line = strings.ReplaceAll(l, vhome, "<scratch>/valor")
		}
	}
	if line == "" {
		t.Fatalf("uninstall --claude printed no \"The record already written stays in\" line:\n%s", out)
	}
	if !strings.Contains(p3, line) {
		t.Errorf("PRODUCT.md P3 does not show the line uninstall --claude prints:\n  %s\nP3:\n%s", line, p3)
	}
	if !strings.Contains(p3, "deletes both") || !strings.Contains(p3, "claude-settings.backup-") {
		t.Errorf("PRODUCT.md P3 does not say what the line says when init saved a settings backup (\"deletes both\")")
	}
}

// Argus I-3: PRODUCT.md P2 (what stays on the machine, and how private it is) names the settings backup init makes,
// that it holds secrets, its mode, and that --purge deletes it.
func TestProductP2NamesTheSettingsBackup(t *testing.T) {
	p2 := productSection(t, "### P2.")
	for _, want := range []string{"claude-settings.backup-", "secrets", "-rw-------", "--purge"} {
		if !strings.Contains(p2, want) {
			t.Errorf("PRODUCT.md P2 does not say %q about init's settings backup", want)
		}
	}
}

// Argus I-2: `witness --key` given this machine's pass-list key file itself (no .pub beside it: that key is a hex seed,
// not an SSH key) is refused for what it is, VR-I11, not for a missing .pub. A copy of the file elsewhere too.
func TestWitnessRefusesThePassListKeyFileItself(t *testing.T) {
	home, dir := witnessSetup(t)
	if _, _, err := passlist.LoadOrCreateKey(home); err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(home, "passlist.key")
	b, _ := os.ReadFile(keyFile)
	cp := filepath.Join(t.TempDir(), "copied.key")
	os.WriteFile(cp, b, 0o600)
	for _, k := range []string{keyFile, cp} {
		code, _, errs := witnessRun(t, "", "--dir", dir, "--name", "agent", "--decisions", signedDecisions(t), "--key", k, "--identity", "agent")
		if code != 1 || !strings.Contains(errs, "the witness is never the auditor (VR-I11)") || strings.Contains(errs, ".pub") {
			t.Errorf("--key %s: want the VR-I11 refusal, not a missing .pub: %d %s", k, code, errs)
		}
	}
	if files, _ := filepath.Glob(filepath.Join(home, "witness", "*", "agent.jsonl")); len(files) != 0 {
		t.Fatal("a refused witness was written")
	}
}

// Argus I-2, the same for `record witness`: the machine's pass-list key file is the runner's enrolled key.
func TestRecordWitnessRefusesThePassListKeyFileItself(t *testing.T) {
	part := recPart(t, "--identity", "ci-fleet", "--key", sshKeyFor(t))
	if _, _, err := passlist.LoadOrCreateKey(recorder.Home()); err != nil {
		t.Fatal(err)
	}
	k := filepath.Join(recorder.Home(), "passlist.key")
	code, out, errs := recCLI(t, "witness", "--part", part, "--method", "read", "--name", "ci", "--decisions", decisions(t, allEvidenced...), "--key", k, "--identity", "someone-else")
	if code != 1 || !strings.Contains(errs, "the witness is never the runner (VR-I11)") || strings.Contains(errs, ".pub") {
		t.Fatalf("want the VR-I11 refusal, not a missing .pub: %d %s %s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(part, "witness", "ci.jsonl")); err == nil {
		t.Fatal("a refused witness was written")
	}
}
