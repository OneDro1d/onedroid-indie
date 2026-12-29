// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What `onedroid sessions verify` says it proves goes with its answer: a record that does not verify proves nothing.
func TestSessionsVerifySaysOnlyWhatItProves(t *testing.T) {
	const proves, not = "What this proves:", "Not verified:"
	for name, c := range map[string]struct {
		change func(t *testing.T, base string)
		args   []string
		ok     bool
	}{
		"as written": {func(*testing.T, string) {}, nil, true},
		"one word changed": {func(t *testing.T, base string) {
			b, err := os.ReadFile(base + ".jsonl")
			if err != nil || !bytes.Contains(b, []byte("hello")) {
				t.Fatalf("the record: %v %s", err, b)
			}
			os.WriteFile(base+".jsonl", bytes.Replace(b, []byte("hello"), []byte("jello"), 1), 0o600)
		}, nil, false},
		"the signatures gone": {func(t *testing.T, base string) {
			if err := os.Remove(base + ".sigs"); err != nil {
				t.Fatal(err)
			}
		}, nil, false},
		"another key asked for": {func(*testing.T, string) {},
			[]string{"--key", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}, false},
	} {
		home := textHome(t)
		cliHook(t, "SessionStart", map[string]any{"source": "startup"})
		cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "hello there"})
		sigs, _ := filepath.Glob(filepath.Join(home, "sessions", "*.sigs"))
		if len(sigs) != 1 {
			t.Fatalf("%s: signature files %v", name, sigs)
		}
		c.change(t, strings.TrimSuffix(sigs[0], ".sigs"))
		code, out, errs := cliRun(t, append([]string{"sessions", "verify", cliSession}, c.args...)...)
		if (code == 0) != c.ok || strings.Contains(out, proves) != c.ok || strings.Contains(out, not) == c.ok {
			t.Errorf("%s: exit %d\n%s%s", name, code, out, errs)
		}
		if c.ok && !strings.Contains(out, "an end that was cut off") {
			t.Errorf("%s: it does not say that a cut-off end does not show:\n%s", name, out)
		}
	}
}
