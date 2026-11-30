// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// demo/lib.sh prints three lines for a person to paste at the end of every scenario, the last an rm -rf of the run's
// folder. They were quoted by putting '…' around each path, so a TMPDIR holding an apostrophe ended the quote: with
// "q' ~ 'z" the pasted line named the home folder. This runs lib.sh's own finish under such a TMPDIR and reads each
// printed line back with a shell that only prints its words: no printed line is ever run.
func TestFinishPrintsLinesThatNameOnlyTheRunsOwnPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native Windows is not supported, and a path there cannot be read back through this shell as it was written")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("no sh here: %v", err)
	}
	lib, err := filepath.Abs("../lib.sh")
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(t.TempDir(), "q' ~ 'z")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	od := filepath.Join(tmp, "onedroid") // a binary under such a path too: its path is on the printed lines
	if err := os.WriteFile(od, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	got := filepath.Join(t.TempDir(), "demo")
	run := func(uiArgs string) (demo string, lines []string) {
		cmd := exec.Command(sh, "-c", `. "$LIB"; printf %s "$DEMO" >"$GOT"; `+uiArgs+` finish`)
		cmd.Env = append(os.Environ(), "TMPDIR="+tmp, "ONEDROID="+od, "LIB="+lib, "GOT="+got)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("lib.sh's finish did not run: %v: %s", err, out)
		}
		b, err := os.ReadFile(got)
		if err != nil || len(b) == 0 {
			t.Fatalf("no run folder: %v", err)
		}
		for _, l := range strings.Split(string(out), "\n") {
			if l = strings.TrimSpace(l); strings.HasPrefix(l, "rm -rf ") || strings.HasPrefix(l, "HOME=") {
				lines = append(lines, l)
			}
		}
		return string(b), lines
	}
	// words reads a line as a shell would, without running it: its words become the arguments of printf
	words := func(line string) []string {
		cmd := exec.Command(sh, "-c", `printf '%s\0' `+line)
		cmd.Env = append(os.Environ(), "HOME=/the-persons-home")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("the shell cannot read %q: %v", line, err)
		}
		return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	}
	for _, uiArgs := range []string{"", `REPO="$WORK"; UI_ARGS="--repo $(shq "$REPO")";`} {
		demo, lines := run(uiArgs)
		env := []string{"HOME=" + demo + "/home", "VALOR_HOME=" + demo + "/valor", "CLAUDE_CONFIG_DIR=" + demo + "/claude"}
		ui := append(append([]string{}, env...), od, "ui")
		if uiArgs != "" {
			ui = append(ui, "--repo", demo+"/work")
		}
		want := [][]string{ui, append(append([]string{}, env...), od, "ui", "stop"), {"rm", "-rf", demo}}
		if len(lines) != len(want) {
			t.Fatalf("finish printed %d lines to paste, want %d: %q", len(lines), len(want), lines)
		}
		for i, l := range lines {
			if w := words(l); strings.Join(w, "\x00") != strings.Join(want[i], "\x00") {
				t.Errorf("pasted, %s\n is read as %q,\n want %q", l, w, want[i])
			}
		}
	}
}
