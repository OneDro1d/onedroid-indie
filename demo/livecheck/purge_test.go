// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// livePurge is live.sh's purge() function, the lines from "purge() {" to its closing "}".
func livePurge(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../live.sh")
	if err != nil {
		t.Fatal(err)
	}
	var fn []string
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "purge() {") {
			in = true
		}
		if in {
			fn = append(fn, line)
			if line == "}" {
				return strings.Join(fn, "\n")
			}
		}
	}
	t.Fatal("live.sh has no purge() { ... } function")
	return ""
}

// A Claude Code that runs `<args>` as given: fakeClaude writes a script that records its arguments in calls.txt and
// answers like a Claude Code of that age. old: `claude purge` does not exist (2.1.197 says "error: unknown option
// '--yes'" and exits 1), `claude project purge --yes DIR` removes it. new: `claude purge --yes DIR` removes it.
func fakeClaude(t *testing.T, dir string, old bool) string {
	t.Helper()
	p := filepath.Join(dir, "claude")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >>\"" + filepath.Join(dir, "calls.txt") + "\"\n"
	if old {
		script += "if [ \"$1 $2 $3\" = \"project purge --yes\" ]; then touch \"$4.purged\"; echo 'Purged 1 item'; exit 0; fi\n" +
			"echo \"error: unknown option '--yes'\" >&2\nexit 1\n"
	} else {
		script += "if [ \"$1 $2\" = \"purge --yes\" ]; then touch \"$3.purged\"; echo 'Purged 1 item'; exit 0; fi\n" +
			"echo \"error: unknown command\" >&2\nexit 1\n"
	}
	if err := os.WriteFile(p, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// The live run of 25 Nov on main 926824f: with an older Claude Code first on PATH (/usr/bin/claude 2.1.197), every
// check passed but "the run's transcript was removed from your Claude folder" failed: that version has no
// `claude purge`, only `claude project purge`, and the transcript stayed in the person's Claude folder. purge() now
// tries `claude purge --yes` and then `claude project purge --yes`, and succeeds with either Claude Code.
func TestPurgeWorksWithOlderAndNewerClaudeCode(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("no sh here: %v", err)
	}
	fn := livePurge(t)
	for _, old := range []bool{false, true} {
		dir := t.TempDir()
		cl := fakeClaude(t, dir, old)
		work := filepath.Join(dir, "work")
		if err := os.Mkdir(work, 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(sh, "-c", fn+"\npurge \"$WORK\"\n")
		cmd.Env = append(os.Environ(), "CL="+cl, "WORK="+work)
		out, err := cmd.CombinedOutput()
		if err != nil {
			calls, _ := os.ReadFile(filepath.Join(dir, "calls.txt"))
			t.Errorf("old=%v: purge failed: %v %s; calls:\n%s", old, err, out, calls)
			continue
		}
		if _, err := os.Stat(work + ".purged"); err != nil {
			t.Errorf("old=%v: purge succeeded but removed nothing", old)
		}
	}
}
