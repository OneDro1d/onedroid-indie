// SPDX-License-Identifier: Apache-2.0

package egress

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// egress.jsonl as a link: the line is not appended through it, and the failure is returned.
func TestAppendNeverFollowsALink(t *testing.T) {
	home := t.TempDir()
	out := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(out, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, Path(home)); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := Append(home, Conn{TS: time.Now(), Cmd: "sync", Via: "https", Dest: "example.org", Method: "POST"}); err == nil {
		t.Error("a line that could not be written must say so")
	}
	if b, _ := os.ReadFile(out); string(b) != "untouched\n" {
		t.Fatalf("the file behind the planted link was written: %q", b)
	}
}
