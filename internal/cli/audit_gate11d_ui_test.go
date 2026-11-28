// SPDX-License-Identifier: Apache-2.0

// Adversarial cases from the third independent check of PR #11 (gate11d, 20 Nov), each red before its fix.

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// Claim 6: while a dashboard holds ui.lock but ui.json is gone, `ui stop` must not claim none is running.
func TestGate11dUIStopWhileLockHeldWithoutJSON(t *testing.T) {
	s := recorder.Store{Dir: filepath.Join(t.TempDir(), "valor")}
	os.MkdirAll(s.Dir, 0o700)
	f, err := tryLock(uiLockPath(s))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out, errb bytes.Buffer
	code := uiStop(s, &out, &errb)
	t.Logf("exit %d out=%q err=%q serving=%v", code, out.String(), errb.String(), uiServing(s))
	if strings.Contains(out.String(), "No dashboard is running") && uiServing(s) {
		t.Errorf("ui stop says no dashboard is running while one holds ui.lock")
	}
}

// Claim 6: a second holder of the start lock must be refused (one start at a time).
func TestGate11dStartLockIsExclusive(t *testing.T) {
	s := recorder.Store{Dir: t.TempDir()}
	a, err := tryLock(uiStartLockPath(s))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if b, err := tryLock(uiStartLockPath(s)); err == nil {
		b.Close()
		t.Errorf("two holders of ui.start.lock")
	}
}
