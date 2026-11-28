// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/agentkey"
)

// `onedroid claims remote agent-key init` makes the agent's own key (SPEC M-20261128-SIGNER-KEYS A2, 28 Nov 2026:
// "as a user, I can ask my agent to generate and save a
// private key ... this is optional"). It prints the public line and where to add it, never the private key.
func TestAgentKeyInitPrintsOnlyThePublicLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))

	code, out, errs := rcRun(t, "", "agent-key", "init")
	if code != 0 {
		t.Fatalf("init: %d %s %s", code, out, errs)
	}
	p := filepath.Join(home, ".config", "onedroid", "agent_ed25519")
	k, err := agentkey.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{p, k.PublicLine(), "https://evidence.onedroid.ai/account/agent-keys", "optional"} {
		if !strings.Contains(out, want) {
			t.Errorf("init output lacks %q:\n%s", want, out)
		}
	}
	// exactly three lines: where the key is, where to add it, the public line (the private file holds the public key
	// too, so "no substring of the file" is not a test; nothing but these lines is)
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 3 || lines[2] != k.PublicLine() || errs != "" {
		t.Fatalf("init printed more than the path, the page and the public line:\n%s%s", out, errs)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", fi.Mode().Perm())
		}
	}

	// a second init changes nothing and says how to replace it
	before, _ := os.ReadFile(p)
	code, _, errs = rcRun(t, "", "agent-key", "init")
	if code != 1 || !strings.Contains(errs, "--force") {
		t.Fatalf("second init: want exit 1 naming --force, got %d %q", code, errs)
	}
	if after, _ := os.ReadFile(p); string(after) != string(before) {
		t.Fatal("a refused init changed the key")
	}

	// agent-key alone shows the same public line and the page for the address in use
	code, out, errs = rcRun(t, "", "agent-key")
	if code != 0 || !strings.Contains(out, k.PublicLine()) || !strings.Contains(out, "https://evidence.onedroid.ai/account/agent-keys") {
		t.Fatalf("agent-key: %d\n%s%s", code, out, errs)
	}
}

func TestAgentKeyPageFollowsTheAddress(t *testing.T) {
	for url, want := range map[string]string{
		"https://evidence.onedroid.ai/mcp":     "https://evidence.onedroid.ai/account/agent-keys",
		"https://evidence-dev.onedroid.ai/mcp": "https://evidence-dev.onedroid.ai/account/agent-keys",
		"":                                     "https://evidence.onedroid.ai/account/agent-keys",
		"http://127.0.0.1:8080/mcp":            "",
	} {
		if got := agentKeyPage(url); got != want {
			t.Errorf("%q: page %q, want %q", url, got, want)
		}
	}
}

func TestNoAgentKeyChangesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	code, out, errs := rcRun(t, "", "agent-key")
	if code != 0 || !strings.Contains(out, "No agent key") || !strings.Contains(out, "agent-key init") {
		t.Fatalf("agent-key with none: %d\n%s%s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "onedroid")); err == nil {
		t.Fatal("showing made a folder")
	}
	if _, out, _ := rcRun(t, "", "status"); !strings.Contains(out, "agent key: none") {
		t.Errorf("status should say there is no agent key:\n%s", out)
	}
}
