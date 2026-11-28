// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `onedroid test` writes the list to --out and keeps a copy in the record home, so `onedroid ui`
// can list it whatever --out was. It says so.
func TestTestCommandKeepsACopyInTheRecordHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	fake := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo '9.9.9 (Fake Code)'; exit 0; fi\ncat >/dev/null\necho '{\"type\":\"result\",\"result\":\"done\",\"session_id\":\"x\"}'\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "elsewhere.json")
	_, stdout, stderr := runValor("test", "--only", "B4", "--runs", "1", "--claude", fake, "--out", out)
	kept, _ := filepath.Glob(filepath.Join(home, "passlists", "*.json"))
	if len(kept) != 1 {
		t.Fatalf("copies in the home: %v\n%s\n%s", kept, stdout, stderr)
	}
	a, _ := os.ReadFile(out)
	b, _ := os.ReadFile(kept[0])
	if len(a) == 0 || string(a) != string(b) {
		t.Error("the kept copy is the list written to --out")
	}
	if !strings.Contains(stdout, "Kept a copy for `onedroid ui`: "+kept[0]) {
		t.Errorf("the command says where the copy is:\n%s", stdout)
	}
}
