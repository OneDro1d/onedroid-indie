// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/checkpoint"
)

func TestCheckpointsPrune(t *testing.T) {
	home, d := t.TempDir(), t.TempDir()
	t.Setenv("VALOR_HOME", home)
	if out, err := exec.Command("git", "init", "-q", d).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(d, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for session, days := range map[string]int{"older": 31, "newer": 29} {
		cp, err := checkpoint.Take(home, d, session, time.Now().AddDate(0, 0, -days), checkpoint.Default)
		if err == nil {
			err = checkpoint.Append(home, cp)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{}, {"--older", "30"}, {"--older", "0d"}, {"--older", "-3d"}, {"--older", "d"}, {"--older", "30d", "all"}, {"--older", "99999999d"}} {
		if code, _, errs := cliRun(t, append([]string{"checkpoints", "prune"}, args...)...); code != 2 || !strings.Contains(errs, "--older DAYSd") {
			t.Errorf("%v: %d %s", args, code, errs)
		}
	}
	listed := func() string {
		_, out, _ := cliRun(t, "checkpoints")
		return out
	}
	if code, out, errs := cliRun(t, "checkpoints", "prune", "--older", "30d", "--dry-run"); code != 0 || !strings.Contains(out, "Would delete 1 checkpoint(s) of 1 session(s)") || strings.Contains(out, "git gc") {
		t.Errorf("dry: %d %s%s", code, out, errs)
	}
	if out := listed(); !strings.Contains(out, "older") || !strings.Contains(out, "newer") {
		t.Errorf("after the dry run: %s", out)
	}
	code, out, errs := cliRun(t, "checkpoints", "prune", "--older", "30d")
	if code != 0 || !strings.Contains(out, "Deleted 1 checkpoint(s) of 1 session(s)") || !strings.Contains(out, "git gc --prune=now") || !strings.Contains(out, ".git\n") {
		t.Errorf("%d %s%s", code, out, errs)
	}
	if out := listed(); strings.Contains(out, "older") || !strings.Contains(out, "newer") {
		t.Errorf("after it: %s", out)
	}

	cp, err := checkpoint.Find(home, "newer", -1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cp.GitDir, filepath.FromSlash(cp.Ref))+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := cliRun(t, "checkpoints", "prune", "--older", "1d"); code != 1 || !strings.Contains(errs, "not deleted: checkpoint 0 of session newer") {
		t.Errorf("one that cannot be deleted: %d %s", code, errs)
	}
}
