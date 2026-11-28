// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package egress

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// The log and its folder are the owner's only, whatever the umask (this sandbox's is 077, which
// would hide a 0644 file; a laptop's is usually 022).
func TestLogIsPrivate(t *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
	home := filepath.Join(t.TempDir(), "h")
	l := Logged{API: fakeAPI{resp: []byte("ok")}, Home: home, Cmd: "post", Via: "gh", Dest: "api.github.com", Now: clock()}
	l.Do("GET", "user", nil)
	st, err := os.Stat(Path(home))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v, %v", st, err)
	}
	if d, err := os.Stat(home); err != nil || d.Mode().Perm() != 0o700 {
		t.Fatalf("folder mode %v, %v", d, err)
	}
}
