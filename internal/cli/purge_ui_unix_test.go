// SPDX-License-Identifier: Apache-2.0

//go:build unix

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The independent checks of PR #13: a purge deleted ui.json while the record's dashboard ran, so the dashboard went
// on serving a deleted record and `ui stop` could no longer find it (29258fa); and a purge that stopped the dashboard
// itself signalled whatever process ui.json named, also one that was not the dashboard (6d46027). A purge signals no
// process: while a dashboard serves the record it changes nothing and asks for `onedroid ui stop`.

// TestHelperHoldsUILock is not a test: run as a separate process, it holds ui.lock as a serving dashboard does.
func TestHelperHoldsUILock(t *testing.T) {
	lock := os.Getenv("ONEDROID_TEST_HOLD_UI_LOCK")
	if lock == "" {
		t.Skip("helper process only")
	}
	f, err := tryLock(lock)
	if err != nil {
		os.Exit(3)
	}
	defer f.Close()
	os.WriteFile(os.Getenv("ONEDROID_TEST_READY"), nil, 0o600)
	time.Sleep(60 * time.Second)
}

// watch starts cmd and returns a channel closed when it exits. A child that was signalled stays a zombie until it is
// waited for, and kill(pid, 0) still succeeds on it: only Wait tells that it ended.
func watch(t *testing.T, cmd *exec.Cmd) <-chan struct{} {
	t.Helper()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	t.Cleanup(func() { cmd.Process.Kill(); <-done })
	return done
}

// ended says whether the watched process ended within d.
func ended(done <-chan struct{}, d time.Duration) bool {
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

// startDashboard starts a helper process that holds the record's ui.lock, and returns it once it holds it.
func startDashboard(t *testing.T, pkg string, s recorder.Store) (*exec.Cmd, <-chan struct{}) {
	t.Helper()
	ready := filepath.Join(t.TempDir(), "ready")
	helper := exec.Command(os.Args[0], "-test.run=^TestHelperHoldsUILock$")
	helper.Env = append(os.Environ(), "ONEDROID_TEST_HOLD_UI_LOCK="+uiLockPath(s), "ONEDROID_TEST_READY="+ready)
	helper.Dir = pkg // its TestMain builds the binary from a path relative to this package
	var out bytes.Buffer
	helper.Stdout, helper.Stderr = &out, &out
	done := watch(t, helper)
	// Up to 120 s: the helper's TestMain builds the binary first, which took over 30 s on a busy macOS CI runner
	// (PR #3, 29 Nov 2026). The wait ends as soon as the helper is ready.
	for i := 0; i < 2400; i++ {
		if _, err := os.Stat(ready); err == nil {
			return helper, done
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the helper did not take ui.lock: %s", out.String())
	return nil, nil
}

func writeUIState(s recorder.Store, pid int) {
	b, _ := json.Marshal(uiState{URL: "http://127.0.0.1:4747/", PID: pid})
	os.WriteFile(uiStatePath(s), b, 0o600)
}

func TestPurgeChangesNothingWhileTheDashboardRuns(t *testing.T) {
	pkg, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	vhome, cfg := uninstallEnv(t)
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	s := recorder.Store{Dir: vhome}
	helper, helperDone := startDashboard(t, pkg, s)
	writeUIState(s, helper.Process.Pid)
	settings, _ := os.ReadFile(filepath.Join(cfg, "settings.json"))

	code, out, errs := initRun(t, "uninstall", "--purge", "--yes")
	if code == 0 {
		t.Fatalf("uninstall --purge went on while a dashboard served the record:\n%s", out)
	}
	if !strings.Contains(errs, "onedroid ui stop") || !strings.Contains(errs, "Nothing was changed") {
		t.Errorf("the refusal does not say what to do: %q", errs)
	}
	if ended(helperDone, 500*time.Millisecond) {
		t.Errorf("the purge signalled the dashboard; it must signal no process")
	}
	if b, _ := os.ReadFile(filepath.Join(cfg, "settings.json")); !bytes.Equal(b, settings) {
		t.Errorf("the refused purge changed Claude Code's settings (the hooks):\n%s", b)
	}
	for _, f := range []string{"ui.json", "ui.lock", "sessions"} {
		if _, err := os.Stat(filepath.Join(vhome, f)); err != nil {
			t.Errorf("the refused purge removed %s: %v", f, err)
		}
	}

	// the way out it names: ui stop, then the purge
	if code, out, errs := initRun(t, "ui", "stop"); code != 0 || !strings.Contains(out, "Stopped the dashboard") {
		t.Fatalf("ui stop: %d %q %q", code, out, errs)
	}
	if code, out, errs := initRun(t, "uninstall", "--purge", "--yes"); code != 0 {
		t.Fatalf("uninstall --purge after ui stop: %d %s %s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(vhome, "sessions")); err == nil {
		t.Errorf("the record survived the purge after ui stop")
	}
}

// The 6d46027 check: ui.json naming another live process while a dashboard holds ui.lock. The purge signals neither.
func TestPurgeSignalsNoProcessUIJSONNames(t *testing.T) {
	pkg, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	vhome, _ := uninstallEnv(t)
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	s := recorder.Store{Dir: vhome}
	_, helperDone := startDashboard(t, pkg, s)
	other := exec.Command("sleep", "30")
	otherDone := watch(t, other)
	writeUIState(s, other.Process.Pid)

	code, out, _ := initRun(t, "uninstall", "--purge", "--yes")
	if ended(otherDone, 500*time.Millisecond) {
		t.Errorf("the purge signalled the process ui.json names, which is not the dashboard")
	}
	if ended(helperDone, 0) {
		t.Errorf("the purge signalled the dashboard")
	}
	if code == 0 {
		t.Errorf("uninstall --purge went on while a dashboard served the record:\n%s", out)
	}
}

// A dashboard that holds ui.lock but that ui.json does not name: the purge refuses and changes nothing.
func TestPurgeRefusesWhileAnUnknownDashboardServes(t *testing.T) {
	vhome, _ := uninstallEnv(t)
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	s := recorder.Store{Dir: vhome}
	f, err := tryLock(uiLockPath(s))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	code, out, errs := initRun(t, "uninstall", "--purge", "--yes")
	if code == 0 {
		t.Fatalf("uninstall --purge went on while a dashboard served the record:\n%s", out)
	}
	if !strings.Contains(errs, "dashboard") {
		t.Errorf("the refusal does not name the dashboard: %q", errs)
	}
	if _, err := os.Stat(filepath.Join(vhome, "sessions")); err != nil {
		t.Errorf("the record was purged although the purge was refused: %v", err)
	}
}
