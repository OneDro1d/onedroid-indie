// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// wantEffort checks that claude was started with --effort effort (before the tool list, which takes every argument after
// it), and that every agent in the plugin folder it was given runs at that effort.
func (e *acEnv) wantEffort(t *testing.T, effort string) {
	t.Helper()
	a := e.claudeArgs(t)
	i := slices.Index(a, "--effort")
	if i < 0 || i+1 >= len(a) || a[i+1] != effort || i > slices.Index(a, "--allowedTools") {
		t.Fatalf("claude was not started with --effort %s before --allowedTools: %v", effort, a)
	}
	dir := a[slices.Index(a, "--plugin-dir")+1]
	if filepath.Base(dir) != "argus-claims-"+kitVersion()+"-effort-"+effort {
		t.Errorf("plugin folder %s, want one for effort %s", dir, effort)
	}
	agents, err := filepath.Glob(filepath.Join(dir, "agents", "*.md"))
	if err != nil || len(agents) == 0 {
		t.Fatalf("no agents in %s: %v", dir, err)
	}
	for _, p := range agents {
		b := readFile(t, p)
		if strings.Count(b, "\neffort: "+effort+"\n") != 1 || strings.Count(b, "\neffort: ") != 1 {
			t.Errorf("%s does not run at effort %s:\n%s", filepath.Base(p), effort, b[:min(len(b), 300)])
		}
	}
	if got := e.claudeEnv(t)["CLAUDE_CODE_EFFORT_LEVEL"]; got != effort {
		t.Errorf("claude's CLAUDE_CODE_EFFORT_LEVEL = %q, want %q", got, effort)
	}
}

// Claude Code ranks CLAUDE_CODE_EFFORT_LEVEL above --effort and above an agent's effort line, so a value the machine
// exported must not reach claude: the run's effort replaces it, on a start and on a resume.
func TestAuditEffortOutranksTheMachinesEffortVariable(t *testing.T) {
	t.Setenv("CLAUDE_CODE_EFFORT_LEVEL", "high")
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, out, errs := audit(t, "", "https://example.com/", "--run", "r1"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	e.wantEffort(t, "low")
	runs := filepath.Join(e.project, "argus-claims-runs")
	if err := os.WriteFile(filepath.Join(runs, "r1", "run.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := audit(t, "", "resume", "r1"); code != 0 {
		t.Fatalf("resume: %d\n%s\n%s", code, out, errs)
	}
	e.wantEffort(t, "low")
	if code, out, errs := audit(t, "", "resume", "r1", "--effort", "medium"); code != 0 {
		t.Fatalf("resume --effort medium: %d\n%s\n%s", code, out, errs)
	}
	e.wantEffort(t, "medium")
}

// The environment holds the variable exactly once, so which copy claude reads never depends on its lookup.
func TestAuditEnvHoldsTheRunsEffortExactlyOnce(t *testing.T) {
	t.Setenv("CLAUDE_CODE_EFFORT_LEVEL", "high")
	var got []string
	for _, kv := range auditEnv(t.TempDir(), "r1", "low") {
		if strings.HasPrefix(kv, "CLAUDE_CODE_EFFORT_LEVEL=") {
			got = append(got, kv)
		}
	}
	if !slices.Equal(got, []string{"CLAUDE_CODE_EFFORT_LEVEL=low"}) {
		t.Fatalf("CLAUDE_CODE_EFFORT_LEVEL entries: %q", got)
	}
}

// Grading and audits run at low effort unless told otherwise (Michal, 10 Dec 2026): the session claude gets --effort low,
// and every agent it launches gets it from its own file in the run's copy of the plugin, since an agent's own effort
// line wins over the session's. The run records its effort.
func TestAuditEffortIsLowByDefaultForTheSessionAndEveryAgent(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, out, errs := audit(t, "", "https://example.com/", "--run", "r1"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	e.wantEffort(t, "low")
	set, err := loadAuditSettings(filepath.Join(e.project, "argus-claims-runs", "r1"))
	if err != nil || set.Effort != "low" {
		t.Fatalf("the run's settings: %+v %v", set, err)
	}
}

func TestAuditEffortFlagSetsTheSessionAndTheAgents(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, out, errs := audit(t, "", "https://example.com/", "--run", "r1", "--effort", "high"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	e.wantEffort(t, "high")
}

func TestAuditEffortThatClaudeDoesNotTakeIsRefused(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	code, _, errs := audit(t, "", "https://example.com/", "--run", "r1", "--effort", "extreme")
	if code != 2 || !strings.Contains(errs, `--effort is one of low, medium, high, xhigh, max, not "extreme"`) {
		t.Fatalf("exit %d %q", code, errs)
	}
	if _, err := os.Stat(e.args); err == nil {
		t.Fatal("claude was started")
	}
}

// A resume runs at the effort the run was started with, so one run is not graded at two efforts; --effort overrides it.
func TestAuditResumeKeepsTheRunsEffort(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, out, errs := audit(t, "", "https://example.com/", "--run", "r1", "--effort", "medium"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	runs := filepath.Join(e.project, "argus-claims-runs")
	if err := os.WriteFile(filepath.Join(runs, "r1", "run.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := audit(t, "", "resume", "r1"); code != 0 {
		t.Fatalf("resume: %d\n%s\n%s", code, out, errs)
	}
	e.wantEffort(t, "medium")
	if code, out, errs := audit(t, "", "resume", "r1", "--effort", "max"); code != 0 {
		t.Fatalf("resume --effort max: %d\n%s\n%s", code, out, errs)
	}
	e.wantEffort(t, "max")
	if code, _, errs := audit(t, "", "resume", "r1", "--effort", "none"); code != 2 || !strings.Contains(errs, "--effort is one of") {
		t.Fatalf("resume --effort none: %d %q", code, errs)
	}
}

// A run started before the flag existed has no effort in its settings: its resume runs at the default.
func TestAuditResumeOfARunWithNoEffortRunsLow(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	runs := filepath.Join(e.project, "argus-claims-runs")
	if err := os.MkdirAll(filepath.Join(runs, "r2"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(runs, "r2", "run.json"), filepath.Join(runs, "r2.onedroid.json")} {
		if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if code, out, errs := audit(t, "", "resume", "r2"); code != 0 {
		t.Fatalf("resume: %d\n%s\n%s", code, out, errs)
	}
	e.wantEffort(t, "low")
}
