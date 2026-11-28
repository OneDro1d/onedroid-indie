// SPDX-License-Identifier: Apache-2.0

package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The stdin buffer of a hook must never fall back to a predictable name under /tmp (a literal `$`
// is not the shell's process id, so "valor-hook-$" was the same path for everyone).
func TestStdinBufferHasNoPredictableFallback(t *testing.T) {
	for _, hook := range []string{"pre-push", "post-rewrite", "reference-transaction"} {
		for name, script := range map[string]string{
			"local":  localScript(hook, "/opt/kit/onedroid"),
			"global": globalScript(hook, "/opt/kit/onedroid", "", "/opt/kit/hooks"),
		} {
			if strings.Contains(script, "valor-hook-") || strings.Contains(script, "${TMPDIR:-/tmp}") {
				t.Errorf("%s %s script names a fixed temp path:\n%s", name, hook, script)
			}
			if !strings.Contains(script, "mktemp") {
				t.Errorf("%s %s script does not use mktemp:\n%s", name, hook, script)
			}
		}
	}
}

// pathWithout makes a PATH directory holding links to the named tools only, so a hook script runs
// as on a machine without mktemp.
func pathWithout(t *testing.T, tools ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, tool := range tools {
		p, err := exec.LookPath(tool)
		if err != nil {
			t.Skipf("no %s", tool)
		}
		if err := os.Symlink(p, filepath.Join(dir, tool)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A blocking hook of the user's own, chained by Valor's hook, must still run, read every byte of
// standard input and keep its exit status when there is no mktemp. A review found the
// earlier fail-closed buffer skipped it: a pre-push secret guard that refused the push let it go.
func TestChainedHookRunsWithoutMktemp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sh")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	input := "refs/heads/x abc refs/heads/x def\nrefs/heads/y 123 refs/heads/y 456\n"
	path := pathWithout(t, "dirname", "cat")
	if _, err := exec.LookPath(filepath.Join(path, "mktemp")); err == nil {
		t.Fatal("mktemp still on PATH")
	}

	cases := map[string]func(hooks, prev string) (string, string){
		// local: the user's hook was moved beside Valor's as <hook>.valor-chained
		"local": func(hooks, prev string) (string, string) {
			return localScript("pre-push", "/nonexistent/onedroid"), filepath.Join(hooks, "pre-push"+ChainedSuffix)
		},
		// global: the previous core.hooksPath's pre-push
		"global": func(hooks, prev string) (string, string) {
			return globalScript("pre-push", "/nonexistent/onedroid", prev, hooks), filepath.Join(prev, "pre-push")
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			hooks := filepath.Join(tmp, "hooks")
			prev := filepath.Join(tmp, "prev")
			for _, d := range []string{hooks, prev} {
				if err := os.Mkdir(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			script, guard := mk(hooks, prev)
			got := filepath.Join(tmp, "guard-read")
			// The guard uses shell built-ins only, then refuses the push.
			body := "#!" + sh + "\nwhile IFS= read -r l; do printf '%s\\n' \"$l\" >> '" + got + "'; done\necho 'secret scanner: push refused' >&2\nexit 1\n"
			if err := os.WriteFile(guard, []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
			self := filepath.Join(hooks, "pre-push")
			if err := os.WriteFile(self, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(self, "origin", "https://example.invalid/r.git")
			cmd.Dir = tmp
			cmd.Env = []string{"PATH=" + path, "TMPDIR=" + tmp, "HOME=" + tmp}
			cmd.Stdin = strings.NewReader(input)
			out, err := cmd.CombinedOutput()
			ee, ok := err.(*exec.ExitError)
			if !ok || ee.ExitCode() != 1 {
				t.Fatalf("want exit 1 from the user's guard, got %v\n%s", err, out)
			}
			if !strings.Contains(string(out), "push refused") {
				t.Errorf("the guard did not run:\n%s", out)
			}
			b, _ := os.ReadFile(got)
			if string(b) != input {
				t.Errorf("guard read %q, want %q", b, input)
			}
			left, _ := filepath.Glob(filepath.Join(tmp, "tmp.*"))
			if len(left) != 0 {
				t.Errorf("wrote %v", left)
			}
		})
	}
}

// With mktemp present, the buffer file is removed when the hook ends, and the chained hook and its
// status are unchanged.
func TestChainedHookWithMktempLeavesNoFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sh")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	path := pathWithout(t, "dirname", "cat", "mktemp", "rm")
	tmp := t.TempDir()
	bufdir := filepath.Join(tmp, "buf")
	if err := os.Mkdir(bufdir, 0o700); err != nil {
		t.Fatal(err)
	}
	got := filepath.Join(tmp, "guard-read")
	guard := filepath.Join(tmp, "pre-push"+ChainedSuffix)
	body := "#!" + sh + "\nwhile IFS= read -r l; do printf '%s\\n' \"$l\" >> '" + got + "'; done\nexit 3\n"
	if err := os.WriteFile(guard, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	self := filepath.Join(tmp, "pre-push")
	if err := os.WriteFile(self, []byte(localScript("pre-push", "/nonexistent/onedroid")), 0o755); err != nil {
		t.Fatal(err)
	}
	input := "refs/heads/x abc refs/heads/x def\n"
	cmd := exec.Command(self)
	cmd.Env = []string{"PATH=" + path, "TMPDIR=" + bufdir, "HOME=" + tmp}
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 3 {
		t.Fatalf("want exit 3, got %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(got); string(b) != input {
		t.Errorf("guard read %q, want %q", b, input)
	}
	if left, _ := filepath.Glob(filepath.Join(bufdir, "*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}
