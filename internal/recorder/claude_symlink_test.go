// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const bigSettings = `{
  "model": "opus",
  "bigint": 12345678901234567890,
  "ratio": 0.1000000000000000055511151231257827,
  "exp": 1.5e300
}
`

// A settings.json that is a symlink (dotfile managers do this) stays a symlink through install and
// uninstall: the target is rewritten in place, in its own directory, and the link is not replaced
// by a regular file.
func TestSymlinkedSettingsSurviveInstallAndUninstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	s := store(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles", "claude-settings.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(userSettings), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallClaude(s, link, "/opt/kit/valor", time.Now()); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("install replaced the symlink with a regular file (%v, %v)", fi, err)
	}
	if b, _ := os.ReadFile(target); !strings.Contains(string(b), "hook claude PreToolUse") {
		t.Fatalf("the target was not updated:\n%s", b)
	}
	if _, err := UninstallClaude(s, link); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("uninstall replaced the symlink with a regular file (%v, %v)", fi, err)
	}
	if b, _ := os.ReadFile(target); string(b) != userSettings {
		t.Fatalf("target not restored:\n%s", b)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(left) != 0 {
		t.Errorf("temp files beside the link: %v", left)
	}
}

// Numbers in the user's settings keep their exact text: a 20-digit integer is not squeezed through
// float64 (12345678901234567890 would become 12345678901234567000).
func TestSettingsNumbersRoundTripExactly(t *testing.T) {
	s := store(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(settings, []byte(bigSettings), 0o600)
	if _, err := InstallClaude(s, settings, "/opt/kit/valor", time.Now()); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(settings)
	wants := []string{"12345678901234567890", "0.1000000000000000055511151231257827", "1.5e300"}
	for _, want := range wants {
		if !strings.Contains(string(b), want) {
			t.Errorf("after install %q is gone:\n%s", want, b)
		}
	}
	// Uninstall rewrites the file only when it cannot restore the backup: make it take that path.
	b2 := strings.Replace(string(b), `"model": "opus"`, `"model": "sonnet"`, 1)
	os.WriteFile(settings, []byte(b2), 0o600)
	if _, err := UninstallClaude(s, settings); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(settings)
	for _, want := range wants {
		if !strings.Contains(string(b), want) {
			t.Errorf("after uninstall %q is gone:\n%s", want, b)
		}
	}
}
