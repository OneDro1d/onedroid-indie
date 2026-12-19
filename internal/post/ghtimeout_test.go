// SPDX-License-Identifier: Apache-2.0

package post

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// trilix (D73 c2): a `gh api` that hangs must never hold the turn end. GH.Do has a deadline per call and kills gh past
// it; a zero Timeout means the default, never no deadline.
func fakeSleepingGH(t *testing.T, secs string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell-script gh stands in for the real one")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nsleep " + secs + "\necho '{}'\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestGHCallPastItsDeadlineIsKilled(t *testing.T) {
	fakeSleepingGH(t, "20")
	start := time.Now()
	_, err := GH{Timeout: 300 * time.Millisecond}.Do("GET", "repos/o/r/git/ref/heads/main", nil)
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the call took %s: the deadline did not stop gh", took)
	}
	if err == nil || !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("want an error naming the deadline, got %v", err)
	}
}

func TestGHCallWithinItsDeadlineAnswers(t *testing.T) {
	fakeSleepingGH(t, "0")
	b, err := GH{Timeout: 5 * time.Second}.Do("GET", "user", nil)
	if err != nil || strings.TrimSpace(string(b)) != "{}" {
		t.Fatalf("want {} and no error, got %q, %v", b, err)
	}
}

func TestGHZeroTimeoutStillHasADeadline(t *testing.T) {
	if GHDefaultTimeout <= 0 || GHDefaultTimeout > time.Minute {
		t.Fatalf("GHDefaultTimeout = %s: a zero Timeout must still mean a bounded call", GHDefaultTimeout)
	}
}
