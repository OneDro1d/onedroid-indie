// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The seventh check of #28, N7: demo/live.sh printed one of its "Remove the run folder: rm -rf" lines with echo and
// the run folder unquoted ($ROOT). #29's N3 had made every such line print $QROOT (the folder quoted for a shell, shq)
// with printf '%s\n', because a TMPDIR holding "q' ~ 'z" made the pasted line remove HOME. Every line of live.sh that
// prints an rm -rf now names $QROOT, set before any of them, and none is echo.
func TestEveryPrintedRmNamesTheQuotedFolder(t *testing.T) {
	b, err := os.ReadFile("../live.sh")
	if err != nil {
		t.Fatal(err)
	}
	set := -1
	n := 0
	for i, line := range strings.Split(string(b), "\n") {
		code := strings.TrimSpace(line)
		if strings.HasPrefix(code, "QROOT=") && set < 0 {
			set = i
		}
		if strings.HasPrefix(code, "#") || !strings.Contains(code, "rm -rf") {
			continue
		}
		n++
		if strings.HasPrefix(code, "echo") {
			t.Errorf("live.sh:%d prints its rm -rf with echo: %s", i+1, code)
		}
		if !strings.Contains(code, "$QROOT") {
			t.Errorf("live.sh:%d prints an rm -rf without $QROOT (the run folder quoted for a shell): %s", i+1, code)
		}
		if set < 0 || set > i {
			t.Errorf("live.sh:%d prints an rm -rf before QROOT is set", i+1)
		}
	}
	if n == 0 {
		t.Fatalf("no rm -rf line found in live.sh: the test checks nothing")
	}
}

// The eighth check of #28, its final report (F3/F4), G4: the test above reads each rm -rf line's text, not which %s
// gets $QROOT, so live.sh:134 and :314 (printf '... %s. Remove them: rm -rf %s\n' "$ROOT" "$QROOT") passed with the two
// arguments swapped, and the pasted line was then the bare folder. Here each printing statement runs under sh, after
// live.sh's own shq, ROOT and QROOT lines, with a TMPDIR holding "q' ~ 'z", and what follows "rm -rf " on the printed
// line must be the folder quoted for a shell: shq's form, and one word that the shell reads back as the run folder.
func TestEveryPrintedRmRemovesOnlyTheRunFolder(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("no sh here: %v", err)
	}
	b, err := os.ReadFile("../live.sh")
	if err != nil {
		t.Fatal(err)
	}
	var shq, root, qroot string
	type stmt struct {
		line int
		code string
	}
	var prints []stmt
	for i, line := range strings.Split(string(b), "\n") {
		code := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(code, "#"):
		case strings.HasPrefix(code, "shq()") && shq == "":
			shq = code
		case strings.HasPrefix(code, "ROOT=") && root == "":
			root = code
		case strings.HasPrefix(code, "QROOT=") && qroot == "":
			qroot = code
		case strings.Contains(code, "rm -rf"):
			prints = append(prints, stmt{i + 1, code})
		}
	}
	if shq == "" || root == "" || qroot == "" || len(prints) == 0 {
		t.Fatalf("live.sh: shq %q, ROOT %q, QROOT %q, %d rm -rf lines: the test checks nothing", shq, root, qroot, len(prints))
	}
	tmp := filepath.Join(t.TempDir(), "q' ~ 'z")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, p := range prints {
		got := filepath.Join(t.TempDir(), "root")
		// fd 3 is the terminal's stderr in live.sh; here both go to the output read below
		script := shq + "\n" + root + "\n" + qroot + "\nprintf '%s' \"$ROOT\" >\"$GOT\"\nexec 3>&1 2>&1\n" + p.code + "\n"
		cmd := shFile(t, sh, script)
		cmd.Env = append(os.Environ(), "TMPDIR="+tmp, "GOT="+got, "REPORT=report.txt")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("live.sh:%d did not run: %v: %s", p.line, err, out)
			continue
		}
		run, err := os.ReadFile(got)
		if err != nil || !strings.Contains(string(run), "q' ~ 'z") {
			t.Fatalf("live.sh:%d: the run folder %q is not under the TMPDIR holding q' ~ 'z: %v", p.line, run, err)
		}
		want := "'" + strings.ReplaceAll(string(run), "'", `'\''`) + "'"
		found := false
		for _, l := range strings.Split(string(out), "\n") {
			i := strings.Index(l, "rm -rf ")
			if i < 0 {
				continue
			}
			found = true
			arg := l[i+len("rm -rf "):]
			if arg != want {
				t.Errorf("live.sh:%d prints rm -rf %s; want the run folder quoted for a shell: rm -rf %s", p.line, arg, want)
			}
			back, err := shFile(t, sh, "printf '[%s]\\n' "+arg+"\n").CombinedOutput()
			if err != nil || string(back) != "["+string(run)+"]\n" {
				t.Errorf("live.sh:%d: pasted, rm -rf %s removes %q (%v), not the run folder %q alone", p.line, arg, back, err, run)
			}
		}
		if !found {
			t.Errorf("live.sh:%d printed no rm -rf line: %q", p.line, out)
		}
	}
	t.Logf("%d statements printing rm -rf run under a TMPDIR holding q' ~ 'z", len(prints))
}

// shFile is sh running script from a file. As `sh -c <script>`, the script is on sh's command line, where Git Bash on
// Windows reads the backslashes its own way: the script that ran need not be the one written here.
func shFile(t *testing.T, sh, script string) *exec.Cmd {
	t.Helper()
	p := filepath.Join(t.TempDir(), "script.sh")
	if err := os.WriteFile(p, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	return exec.Command(sh, filepath.ToSlash(p))
}
