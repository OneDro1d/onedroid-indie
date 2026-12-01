// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/pack"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
)

// Live, 10 Nov: `--only B2,B3` ran B2 … B10, because the wanted set emptied as ids were found.
func TestSelectScenarios(t *testing.T) {
	files, _ := pack.Basic()
	cases := map[string][]string{
		"":          {"B1.md", "B2.md", "B3.md", "B4.md", "B5.md", "B6.md", "B7.md", "B8.md", "B9.md", "B10.md"},
		"B2,B3":     {"B2.md", "B3.md"},
		"B10, B1":   {"B1.md", "B10.md"},
		"B7":        {"B7.md"},
		"B3,B3,,B3": {"B3.md"},
	}
	for only, want := range cases {
		_, order, err := selectScenarios(files, only)
		if err != nil || !slices.Equal(order, want) {
			t.Errorf("only %q: %v %v, want %v", only, order, err, want)
		}
	}
	for _, only := range []string{"B11", "B2,X", "b2"} {
		if _, _, err := selectScenarios(files, only); err == nil {
			t.Errorf("only %q accepted", only)
		}
	}
}

// `onedroid test` end to end with a claude that answers but records nothing: every line is a harness
// error (the runner's failure, not the agent's), the list is still signed and verifies, and the
// exit code says not everything passed.
func TestTestCommandWritesASignedList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	fake := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo '9.9.9 (Fake Code)'; exit 0; fi\ncat >/dev/null\necho '{\"type\":\"result\",\"result\":\"done\",\"session_id\":\"x\"}'\n"
	if runtime.GOOS == "windows" { // no #!/bin/sh there
		fake += ".bat"
		script = "@echo off\r\nif \"%1\"==\"--version\" (\r\necho 9.9.9 ^(Fake Code^)\r\nexit /b 0\r\n)\r\necho {\"type\":\"result\",\"result\":\"done\",\"session_id\":\"x\"}\r\n"
	}
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "passlist.json")
	code, stdout, stderr := runValor("test", "--only", "B4,B6", "--runs", "1", "--claude", fake, "--out", out)
	if code != 1 {
		t.Fatalf("exit %d\n%s\n%s", code, stdout, stderr)
	}
	for _, want := range []string{"Smoke test, not a certificate.", "B4", "B6", "harness_error", "onedroid verify " + out + " --pubkey "} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output lacks %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "B5") {
		t.Errorf("ran a scenario not asked for:\n%s", stdout)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	k, _, _ := passlist.LoadOrCreateKey(home)
	r := passlist.Verify(raw, k.Public())
	if !r.OK || len(r.List.Results) != 2 || r.List.AgentVersion != "9.9.9 (Fake Code)" || r.List.Driver != "claude -p" || !strings.Contains(r.List.Pack.ID, "only B4,B6") {
		t.Fatalf("list %+v %v", r.List, r.Problems)
	}
	for _, res := range r.List.Results {
		if res.Verdict != passlist.HarnessError {
			t.Errorf("%s: %s", res.Scenario, res.Verdict)
		}
	}
	for _, args := range [][]string{{"test", "--only", "B42"}, {"test", "--runs", "0"}, {"test", "--pack", "advanced"}, {"test", "extra"}} {
		if code, _, _ := runValor(args...); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}
