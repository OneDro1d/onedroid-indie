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
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The ids look like Claude Code's: a word such as old also stands in a path (a Mac's temp folder is below /private/var/folders).
const (
	olderID = "0a1e0a1e-0000-4000-8000-0000000000a1"
	newerID = "0a1e0a1e-0000-4000-8000-0000000000a2"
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
	for session, days := range map[string]int{olderID: 31, newerID: 29} {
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
	if out := listed(); !strings.Contains(out, olderID) || !strings.Contains(out, newerID) {
		t.Errorf("after the dry run: %s", out)
	}
	if cs, err := recorder.Changes(store()); err != nil || len(cs) != 0 {
		t.Errorf("a dry run is in the log of changes: %+v %v", cs, err)
	}
	log := filepath.Join(home, "changes.lock") // a folder there: the log cannot be written to
	if err := os.Mkdir(log, 0o700); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := cliRun(t, "checkpoints", "prune", "--older", "30d"); code != 1 || !strings.Contains(errs, "nothing was changed") || !strings.Contains(listed(), olderID) {
		t.Errorf("without a line in the log: %d %s\n%s", code, errs, listed())
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	code, out, errs := cliRun(t, "checkpoints", "prune", "--older", "30d")
	if code != 0 || !strings.Contains(out, "Deleted 1 checkpoint(s) of 1 session(s)") || !strings.Contains(out, "git gc --prune=now") || !strings.Contains(out, ".git\n") {
		t.Errorf("%d %s%s", code, out, errs)
	}
	if out := listed(); strings.Contains(out, olderID) || !strings.Contains(out, newerID) {
		t.Errorf("after it: %s", out)
	}
	for range 2 { // the second one has nothing to delete, and no line
		if cs, err := recorder.Changes(store()); err != nil || len(cs) != 1 || !cs[0].Loosens || !strings.HasPrefix(cs[0].What, "1 checkpoint(s) deleted, of the 1 session(s) last started before ") {
			t.Errorf("the log of changes: %+v %v", cs, err)
		}
		if code, _, errs := cliRun(t, "checkpoints", "prune", "--older", "30d"); code != 0 {
			t.Errorf("nothing to delete: %d %s", code, errs)
		}
	}

	// a line that cannot be read: the refs go and the private files stay, and the log says what went
	list := filepath.Join(home, "checkpoints.jsonl")
	whole, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	gone := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", gone).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	cp, err := checkpoint.Take(home, gone, "0a1e0a1e-0000-4000-8000-0000000000a3", time.Now().AddDate(0, 0, -31), checkpoint.Default)
	if err == nil {
		err = checkpoint.Append(home, cp)
	}
	if err == nil {
		err = os.RemoveAll(filepath.Join(gone, ".git"))
	}
	if err != nil {
		t.Fatal(err)
	}
	with, err := os.ReadFile(list)
	if err == nil {
		err = os.WriteFile(list, append(with, "{\"session_id\":\n"...), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	if code, out, errs := cliRun(t, "checkpoints", "prune", "--older", "30d"); code != 1 || !strings.Contains(out, "Deleted 1 checkpoint(s)") || !strings.Contains(out, "are not there") || !strings.Contains(out, cp.GitDir) || !strings.Contains(errs, "cannot be read") {
		t.Errorf("a damaged list: %d %s%s", code, out, errs)
	}
	if cs, err := recorder.Changes(store()); err != nil || len(cs) != 2 {
		t.Errorf("a prune beside a damaged line is not in the log of changes: %+v %v", cs, err)
	}
	if err := os.WriteFile(list, whole, 0o600); err != nil {
		t.Fatal(err)
	}

	cp, err = checkpoint.Find(home, newerID, -1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cp.GitDir, filepath.FromSlash(cp.Ref))+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := cliRun(t, "checkpoints", "prune", "--older", "1d"); code != 1 || !strings.Contains(errs, "not deleted: checkpoint 0 of session "+newerID) {
		t.Errorf("one that cannot be deleted: %d %s", code, errs)
	}
}
