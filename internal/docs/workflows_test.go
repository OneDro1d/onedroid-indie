// SPDX-License-Identifier: Apache-2.0

package docs

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func workflows(t *testing.T) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "..", ".github", "workflows", "*.yml"))
	if err != nil || len(paths) < 3 {
		t.Fatalf("workflows: %v %v", paths, err)
	}
	out := map[string]string{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(p)] = strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	return out
}

var (
	reStep   = regexp.MustCompile(`(?m)^      - `)
	reUses   = regexp.MustCompile(`(?m)^\s*(?:- )?uses: (\S+)`)
	reCommit = regexp.MustCompile(`^[\w./-]+@[0-9a-f]{40}$`)
)

// Every action is one commit, and no checkout leaves the job's token in the checkout, but the tap's, which is pushed from.
func TestWorkflowsPinActionsAndKeepNoToken(t *testing.T) {
	tap := 0
	for name, s := range workflows(t) {
		for _, m := range reUses.FindAllStringSubmatch(s, -1) {
			if !reCommit.MatchString(m[1]) {
				t.Errorf("%s: %s is not pinned to a commit", name, m[1])
			}
		}
		for _, step := range reStep.Split(s, -1) {
			if !strings.Contains(step, "actions/checkout@") {
				continue
			}
			if strings.Contains(step, "secrets.TAP_DEPLOY_KEY") {
				tap++
				continue
			}
			if !strings.Contains(step, "\n          persist-credentials: false\n") {
				t.Errorf("%s: a checkout keeps its token:\n%s", name, step)
			}
		}
	}
	if tap != 1 {
		t.Errorf("%d checkouts use the tap's key, want 1", tap)
	}
}

// The release is built with one version of each tool and with nothing out of a cache.
func TestReleaseToolsAreFixed(t *testing.T) {
	s := workflows(t)["release.yml"]
	exact := regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)
	n := 0
	for _, m := range regexp.MustCompile(`(?m)^\s+(go-version|syft-version|version): '?([^'\n]+?)'?$`).FindAllStringSubmatch(s, -1) {
		n++
		if !exact.MatchString(m[2]) {
			t.Errorf("%s: %q is not one version", m[1], m[2])
		}
	}
	if n != 4 {
		t.Errorf("%d tool versions, want 4 (Go twice, syft, GoReleaser)", n)
	}
	goes := regexp.MustCompile(`go-version: '([\d.]+)'`).FindAllStringSubmatch(s, -1)
	if len(goes) != 2 || goes[0][1] != goes[1][1] {
		t.Errorf("the check and the build use different Go versions: %v", goes)
	}
	if strings.Count(s, "cache: false") != 2 || strings.Contains(s, "check-latest") {
		t.Error("a release job may take something out of a cache, or a newer Go")
	}
	for name, s := range workflows(t) {
		if strings.Contains(s, "@latest") {
			t.Errorf("%s runs a tool @latest", name)
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "..", ".goreleaser.yaml"))
	if err != nil || regexp.MustCompile(`go mod tidy(\s*$| [^-])`).Match(b) || !strings.Contains(string(b), "go mod tidy -diff") {
		t.Errorf("the release build may change go.mod (%v)", err)
	}
}

// The versions install-check writes into its scripts are release versions. The lines of the workflow itself are run.
func TestInstallCheckTakesReleaseVersionsOnly(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil || os.PathSeparator == '\\' {
		t.Skip("needs bash")
	}
	s := workflows(t)["install-check.yml"]
	from := strings.Index(s, `          for t in "$tag"`)
	if from < 0 {
		t.Fatal("the check is gone")
	}
	to := strings.Index(s[from:], "\n          done\n")
	if to < 0 || strings.Index(s, `echo "version=${tag#v}"`) < from {
		t.Fatal("the check does not come before the version is given on")
	}
	script := s[from:from+to] + "\n          done\n"
	for _, c := range []struct {
		tag, previous string
		ok            bool
	}{
		{"v0.6.40", "v0.6.39", true},
		{"0.6.40", "", true},
		{"", "", false},
		{"v0.6", "", false},
		{"v0.6.40-rc1", "", false},
		{`v0.6.40"; id; "`, "", false},
		{"v0.6.40$(id)", "", false},
		{"v0.6.40\nid", "", false},
		{"id\nv0.6.40", "", false},
		{"v0.6.40", "v0.6.39 id", false},
		{"v0.6.40", "v0.6.39\nid", false},
	} {
		cmd := exec.Command(bash, "-e", "-c", script)
		cmd.Env = append(os.Environ(), "tag="+c.tag, "previous="+c.previous)
		if out, err := cmd.CombinedOutput(); (err == nil) != c.ok {
			t.Errorf("tag %q, previous %q: %v %s", c.tag, c.previous, err, out)
		}
	}
}

// A run that was not started for a named release may wait for its machine while the next release comes out. Then it
// takes the release it was planned with or the newest one, and nothing else. A run for a named release takes only that.
func TestInstallCheckTakesTheReleaseThatCameWhileItWaited(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil || os.PathSeparator == '\\' {
		t.Skip("needs bash")
	}
	script := filepath.Join("..", "..", ".github", "scripts", "expected-now.sh")
	for _, c := range []struct {
		name, attempts, gh, want string
	}{
		{"no new release", "1", "echo v0.6.46", `0\.6\.46`},
		{"a new release", "1", "echo v0.6.47", `0\.6\.46|0\.6\.47`},
		{"a named release", "15", "echo v0.6.47", `0\.6\.46`},
		{"attempts not known", "", "echo v0.6.47", `0\.6\.46`},
		{"the newest cannot be read", "1", "echo v0.6.47; exit 1", `0\.6\.46`},
		{"nothing is said", "1", "true", `0\.6\.46`},
		{"not a release version", "1", "echo 'v0.6.47|.*'", `0\.6\.46`},
		{"two numbers", "1", "echo v0.7", `0\.6\.46`},
		{"four numbers", "1", "echo v0.6.47.1", `0\.6\.46`},
		{"two lines", "1", "echo v0.6.47; echo v0.6.48", `0\.6\.46`},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\n"+c.gh+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bash, script, "0.6.46")
		cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
			"ATTEMPTS="+c.attempts, "GITHUB_REPOSITORY=OneDro1d/onedroid-indie")
		out, err := cmd.Output()
		if err != nil || string(out) != c.want+"\n" {
			t.Errorf("%s: %q %v, want %q", c.name, out, err, c.want)
		}
	}

	s := workflows(t)["install-check.yml"]
	asks := strings.Count(s, `sh .github/scripts/expected-now.sh "$EXPECTED"`)
	compares := strings.Count(s, `grep -Eq \"^onedroid (${WANT}) \"`)
	if asks != 4 || compares != 4 {
		t.Errorf("%d jobs ask for the newest release and %d compare with it, want 4 and 4", asks, compares)
	}
	if strings.Contains(s, `onedroid ${EXPECTED}`) {
		t.Error("a job still compares only with the release of the plan")
	}
	for _, step := range reStep.Split(s, -1) { // without it a job quietly takes the release of the plan only
		if strings.Contains(step, "expected-now.sh \"$EXPECTED\"") && !strings.Contains(step, "\n          ATTEMPTS: ${{ needs.expected.outputs.attempts }}\n") {
			t.Errorf("a step asks for the newest release and does not say how many tries the run has:\n%s", step)
		}
	}
	for _, script := range []string{"doc-blocks.sh", "expected-now.sh"} {
		if n := strings.Count(s, "\n      - .github/scripts/"+script+"\n"); n != 2 {
			t.Errorf("a change of %s starts the check in %d of 2 cases (a pull request, a push)", script, n)
		}
	}
}
