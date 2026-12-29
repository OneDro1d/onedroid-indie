// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// Two `onedroid ui` at once: the second waits for the first one's start (ui.start.lock), then finds its dashboard
// and says "Already running" instead of failing on ui.lock.
func TestUIStartWaitsForTheOtherStart(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	s := recorder.Store{Dir: home}
	os.MkdirAll(home, 0o700)
	start, err := tryLock(uiStartLockPath(s)) // the first `onedroid ui`, still starting
	if err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- uiBackground(s, "127.0.0.1", 0, nil, &out, &errb) }()
	select {
	case code := <-done:
		t.Fatalf("the second start did not wait for the first: %d %q %q", code, out.String(), errb.String())
	case <-time.After(400 * time.Millisecond):
	}
	// the first one's dashboard now serves: it holds ui.lock and ui.json names it
	lock, err := tryLock(uiLockPath(s))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	b, _ := json.Marshal(uiState{URL: "http://127.0.0.1:4747/", PID: os.Getpid(), Key: "abc123"})
	os.WriteFile(uiStatePath(s), b, 0o600)
	start.Close()
	select {
	case code := <-done:
		if code != 0 || !strings.Contains(out.String(), "Already running") {
			t.Errorf("second start: %d %q %q", code, out.String(), errb.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the second start never finished")
	}
}
