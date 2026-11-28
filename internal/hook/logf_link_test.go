// SPDX-License-Identifier: Apache-2.0

package hook

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// hook.log as a link: the line is not appended through it.
func TestLogfNeverFollowsALink(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(out, []byte("untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(dir, "hook.log")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	c := &ctx{dir: dir, env: Env{Now: time.Now, Log: io.Discard}}
	c.logf("hello %s", "world")
	if b, _ := os.ReadFile(out); string(b) != "untouched\n" {
		t.Fatalf("the file behind the planted link was written: %q", b)
	}
}
