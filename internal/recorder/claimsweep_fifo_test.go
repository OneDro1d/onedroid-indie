// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// The second check of #28, F1: a FIFO in claims/ whose key has no record made the sweep open it (ReadDir) and block, so
// every later session start hung until Claude Code killed the hook, and the FIFO was never removed. The sweep opens
// nothing but folders now.
func TestSweepNeverOpensAFIFO(t *testing.T) {
	now := time.Now()
	for _, ext := range []string{".pending", ".submitted", ".written"} {
		t.Run(ext, func(t *testing.T) {
			s := Store{Dir: t.TempDir()}
			os.MkdirAll(filepath.Join(s.Dir, "claims"), 0o700)
			p := filepath.Join(s.Dir, "claims", "f1"+ext)
			if err := syscall.Mkfifo(p, 0o600); err != nil {
				t.Skipf("mkfifo: %v", err)
			}
			old := now.Add(-30 * time.Hour)
			os.Chtimes(p, old, old)
			done := make(chan struct{})
			go func() { sweepClaimsCalls(s, now, "bbbbbbbb-1111-2222-3333-444444444444"); close(done) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				f, _ := os.OpenFile(p, os.O_WRONLY, 0) // a writer, so the blocked open returns and the test can end
				if f != nil {
					f.Close()
				}
				t.Fatalf("the sweep blocked on a FIFO for 5 s")
			}
			if _, err := os.Lstat(p); err == nil {
				t.Errorf("a stale FIFO was not removed")
			}
		})
	}
}
