// SPDX-License-Identifier: Apache-2.0

package gitx

import (
	"errors"
	"os"
	"testing"
)

// A git call that runs out of its time says so in a form its caller can test (errors.Is ErrTimeout), so a caller never
// mistakes a slow git for another failure (issue #110: a slow first call of a checkpoint was reported as "not inside a
// git worktree"). A time already spent makes the call time out on every platform, however fast git is.
func TestACallOutOfTimeIsATimeout(t *testing.T) {
	dir := t.TempDir()
	if _, err := RunTimeout(-1, dir, "version"); !errors.Is(err, ErrTimeout) {
		t.Errorf("RunTimeout out of time: err = %v, want ErrTimeout", err)
	}
	if _, err := raw(-1, dir, os.Environ(), nil, []string{"-c", "a.b=c", "version"}); !errors.Is(err, ErrTimeout) {
		t.Errorf("raw out of time: err = %v, want ErrTimeout", err)
	}
}

// A call that fails for another reason is not a timeout.
func TestAFailedCallIsNotATimeout(t *testing.T) {
	dir := t.TempDir()
	_, err := RunTimeout(Timeout, dir, "rev-parse", "--show-toplevel")
	if err == nil {
		t.Skip("the temp folder is inside a git worktree here")
	}
	if errors.Is(err, ErrTimeout) {
		t.Errorf("a call outside a worktree was taken for a timeout: %v", err)
	}
}
