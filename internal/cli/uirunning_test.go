// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// `onedroid ui` prints the running dashboard's link instead of starting a second one, and the Stop audit links a
// session's page only while a dashboard runs (ui.json names it, its process is alive and it holds ui.lock).
func TestRunningUI(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	s := recorder.Store{Dir: home}
	if u := runningUI(s); u != "" {
		t.Fatalf("no ui.json: %q", u)
	}
	os.MkdirAll(home, 0o700)
	write := func(st uiState) { b, _ := json.Marshal(st); os.WriteFile(uiStatePath(s), b, 0o600) }
	write(uiState{URL: "http://127.0.0.1:4747/", PID: os.Getpid()})
	if u := runningUI(s); u != "" {
		t.Fatalf("a live process that holds no ui.lock is not a dashboard: %q", u)
	}
	lock, err := tryLock(uiLockPath(s)) // as the serving dashboard does
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if u := runningUI(s); u != "http://127.0.0.1:4747/" {
		t.Fatalf("a live process holding ui.lock: %q", u)
	}
	if l := sessionLink(s, "abc"); l != "http://127.0.0.1:4747/session?id=abc" {
		t.Errorf("session link: %q", l)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"ui"}, nil, &out, &errb); code != 0 || !strings.Contains(out.String(), "http://127.0.0.1:4747/") ||
		!strings.Contains(out.String(), "Already running") {
		t.Errorf("ui with one running: %d %q %q", code, out.String(), errb.String())
	}
	write(uiState{URL: "http://127.0.0.1:4747/", PID: 1 << 30}) // no such process
	if u := runningUI(s); u != "" {
		t.Errorf("a dead process: %q", u)
	}
	out.Reset()
	os.Remove(uiStatePath(s))
	lock.Close() // no dashboard holds ui.lock any more
	if code := run([]string{"ui", "stop"}, nil, &out, &errb); code != 0 || !strings.Contains(out.String(), "No dashboard is running") {
		t.Errorf("ui stop with none: %d %q", code, out.String())
	}
}
