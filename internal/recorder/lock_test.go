// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// On Windows a lock file that is just being deleted answers "access denied", not "exists": the lock is waited for. It is an
// error on every other system at once, and on Windows when it does not end.
func TestLockWaitsForAFileThatIsBeingDeletedOnWindows(t *testing.T) {
	create, goos := createLock, lockOS
	t.Cleanup(func() { createLock, lockOS = create, goos })
	denied := &fs.PathError{Op: "open", Path: "x.lock", Err: os.ErrPermission}
	for _, tc := range []struct {
		name  string
		goos  string
		times int // how often the create is denied, -1 for always
		other error
		wait  time.Duration
		calls int // the creates made, -1 for more than one
		want  error
	}{
		{"denied three times", "windows", 3, nil, 10 * time.Second, 4, nil},
		{"always denied", "windows", -1, nil, 20 * time.Millisecond, -1, os.ErrPermission},
		{"denied on Linux", "linux", 3, nil, 10 * time.Second, 1, os.ErrPermission},
		{"denied on macOS", "darwin", 3, nil, 10 * time.Second, 1, os.ErrPermission},
		{"another error on Windows", "windows", 1, os.ErrNotExist, 10 * time.Second, 1, os.ErrNotExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "x.lock")
			n := 0
			lockOS = tc.goos
			createLock = func(path string) (*os.File, error) {
				n++
				if tc.times >= 0 && n > tc.times {
					return create(path)
				}
				if tc.other != nil {
					return nil, &fs.PathError{Op: "open", Path: path, Err: tc.other}
				}
				return nil, denied
			}
			start := time.Now()
			unlock, err := lock(p, tc.wait, time.Minute)
			if !errors.Is(err, tc.want) || (err == nil) != (unlock != nil) {
				t.Fatalf("error %v", err)
			}
			if tc.calls >= 0 && n != tc.calls || tc.calls < 0 && n < 2 {
				t.Fatalf("%d creates", n)
			}
			if tc.calls < 0 && time.Since(start) < tc.wait {
				t.Fatalf("gave up after %v", time.Since(start))
			}
			if err == nil {
				unlock()
				if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("the lock is still there: %v", err)
				}
			}
		})
	}
}

// A held lock is waited for, then said to be busy, and a crashed writer's is taken over.
func TestLockHeldAndStale(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := lock(p, time.Second, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lock(p, 20*time.Millisecond, time.Minute); err == nil || err.Error() != "session lock busy" {
		t.Fatalf("a held lock: %v", err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	unlock2, err := lock(p, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("a crashed writer's lock: %v", err)
	}
	unlock2()
	unlock()
}
