// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// An `onedroid` on the PATH can be a wrapper that sets VALOR_HOME or CLAUDE_CONFIG_DIR itself. The demo's made-up sessions then
// went into the person's real record. Each scenario now stops after `init`, before it replays anything.
func TestTheDemoStopsWhenTheProgramWritesSomewhereElse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native Windows is not supported")
	}
	for _, name := range []string{"sh", "git"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("no %s here: %v", name, err)
		}
	}
	od := filepath.Join(t.TempDir(), "onedroid")
	if out, err := exec.Command("go", "build", "-o", od, "../../cmd/onedroid").CombinedOutput(); err != nil {
		t.Fatalf("build onedroid: %v: %s", err, out)
	}
	for _, variable := range []string{"VALOR_HOME", "CLAUDE_CONFIG_DIR"} {
		for _, script := range []string{"1-caught-overclaim.sh", "2-leaked-key.sh", "3-cost-per-commit.sh"} {
			t.Run(variable+" "+script, func(t *testing.T) {
				t.Parallel()
				root := t.TempDir()
				real, tmp, wrapper := filepath.Join(root, "real"), filepath.Join(root, "tmp"), filepath.Join(root, "wrapper")
				for _, d := range []string{real, tmp} {
					if err := os.MkdirAll(d, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				text := fmt.Sprintf("#!/bin/sh\n%s='%s' exec '%s' \"$@\"\n", variable, real, od)
				if err := os.WriteFile(wrapper, []byte(text), 0o700); err != nil { //nolint:gosec // it has to run
					t.Fatal(err)
				}
				path, err := filepath.Abs("../" + script)
				if err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command("sh", path)
				cmd.Dir = root
				cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(root, "home"), "TMPDIR=" + tmp, "ONEDROID=" + wrapper}
				out, err := cmd.CombinedOutput()
				if err == nil || !strings.Contains(string(out), "sets "+variable+" itself") {
					t.Errorf("want it to stop and name %s, got %v\n%s", variable, err, out)
				}
				if _, err := os.Stat(filepath.Join(real, "sessions")); err == nil {
					t.Error("a made-up session went into the real record")
				}
			})
		}
	}
}
