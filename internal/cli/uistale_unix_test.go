// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// A ui.json left behind names a process id the system may have given to another program: that is not a dashboard,
// and `ui stop` must not signal it.
func TestUIStaleStateNamesAnotherProcess(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Skip("no sleep:", err)
	}
	defer other.Process.Kill()
	b, _ := json.Marshal(uiState{URL: "http://127.0.0.1:1/", PID: other.Process.Pid})
	os.WriteFile(filepath.Join(home, "ui.json"), b, 0o600)

	if u := runningUI(recorder.Store{Dir: home}); u != "" {
		t.Fatalf("runningUI: an unrelated live process counted as the dashboard: %s", u)
	}
	var out, errb bytes.Buffer
	uiStop(recorder.Store{Dir: home}, &out, &errb)
	if !processAlive(other.Process.Pid) {
		t.Fatal("ui stop killed a process that is not the dashboard")
	}
	if !strings.Contains(out.String(), "No dashboard is running") {
		t.Fatalf("ui stop: want 'No dashboard is running', got %q", out.String())
	}
}
