// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
)

func runValor(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

// `onedroid key` makes the key once and prints it; `onedroid verify` checks a list signed with it,
// offline, and refuses a changed one or one checked against another key.
func TestKeyAndVerify(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	code, out, _ := runValor("key")
	if code != 0 || !strings.Contains(out, "(made now)") {
		t.Fatalf("key: %d %q", code, out)
	}
	k, created, err := passlist.LoadOrCreateKey(home)
	if err != nil || created || !strings.Contains(out, k.Public()) || !strings.Contains(out, k.MachineID) {
		t.Fatalf("key printed %q, store has %s %v %v", out, k.Public(), created, err)
	}
	if _, out2, _ := runValor("key"); strings.Contains(out2, "made now") || !strings.Contains(out2, k.Public()) {
		t.Fatalf("second key: %q", out2)
	}

	l := passlist.List{Pack: passlist.Pack{ID: "basic", Version: "1", SHA256: strings.Repeat("ab", 32)}, KitVersion: "t",
		Driver: "claude -p", AgentVersion: "2.1.321", CreatedAt: time.Now().UTC(),
		Results: []passlist.Result{{Scenario: "B1", Version: "1", Verdict: passlist.Fail, Runs: 3, Passed: 2,
			KOfN: passlist.KOfN(2, 3), CostUSD: "0.01", Label: passlist.Label}}}
	b, err := passlist.Sign(l, k)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "passlist.json")
	os.WriteFile(p, b, 0o600)

	code, out, _ = runValor("verify", p, "--pubkey", k.Public())
	if code != 0 || !strings.Contains(out, "VERIFIED") || !strings.Contains(out, "B1") || !strings.Contains(out, "2 of 3") ||
		!strings.Contains(out, "smoke test, not a certificate") || !strings.Contains(out, "does not prove the checks ran") {
		t.Fatalf("verify: %d %q", code, out)
	}
	code, out, _ = runValor("verify", p)
	if code != 0 || !strings.Contains(out, "came from the list itself") {
		t.Fatalf("verify without --pubkey: %d %q", code, out)
	}

	other, _, _ := passlist.LoadOrCreateKey(t.TempDir())
	if code, out, _ = runValor("verify", p, "--pubkey", other.Public()); code != 1 || !strings.Contains(out, "NOT VERIFIED") {
		t.Fatalf("other key: %d %q", code, out)
	}
	os.WriteFile(p, bytes.Replace(b, []byte(`"verdict": "fail"`), []byte(`"verdict": "pass"`), 1), 0o600)
	if code, out, _ = runValor("verify", p, "--pubkey", k.Public()); code != 1 || !strings.Contains(out, "NOT VERIFIED") {
		t.Fatalf("changed list: %d %q", code, out)
	}
	for _, args := range [][]string{{"verify"}, {"verify", "a", "b"}, {"key", "x"}} {
		if code, _, _ := runValor(args...); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if code, _, _ := runValor("verify", filepath.Join(t.TempDir(), "missing.json")); code != 1 {
		t.Errorf("missing file: exit %d", code)
	}
}
