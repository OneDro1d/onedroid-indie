// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A FIFO with no writer blocks an open for ever: the hook must not open it.
func TestUsageRefusesAFifoAsTranscript(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.jsonl")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip("no mkfifo:", err)
	}
	s := store(t)
	var err error
	within(t, 2*time.Second, "spoolUsage on a FIFO", func() {
		_, err = spoolUsage(s, hbSession, p, false, time.Now())
	})
	if err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("want a refusal naming regular files, got %v", err)
	}
}
