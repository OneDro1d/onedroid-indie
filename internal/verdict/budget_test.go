// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildWithin(t *testing.T, d time.Duration, path string) error {
	t.Helper()
	res := make(chan error, 1)
	go func() {
		_, err := Build("s1", path, 0)
		res <- err
	}()
	select {
	case err := <-res:
		return err
	case <-time.After(d):
		t.Fatalf("Build(%s) did not return within %v", path, d)
		return nil
	}
}

// Build refuses what is not a regular file: /dev/zero never ends, and a transcript_path pointed at
// it kept the Stop hook running for over 30 seconds.
func TestBuildRefusesADevice(t *testing.T) {
	if _, err := os.Stat("/dev/zero"); err != nil {
		t.Skip("no /dev/zero")
	}
	err := buildWithin(t, 500*time.Millisecond, "/dev/zero")
	if err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("want a refusal naming regular files, got %v", err)
	}
}

// A transcript over the cap is not read at all, and the error says so (the Stop hook shows it as
// "verdict: not built (...)").
func TestBuildRefusesATranscriptOverTheCap(t *testing.T) {
	old := MaxTranscriptBytes
	MaxTranscriptBytes = 1024
	defer func() { MaxTranscriptBytes = old }()
	p := filepath.Join(t.TempDir(), "big.jsonl")
	if err := os.WriteFile(p, []byte(strings.Repeat(`{"type":"summary"}`+"\n", 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	err := buildWithin(t, 2*time.Second, p)
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("want a refusal naming the cap, got %v", err)
	}
}
