// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `onedroid audit resume RUN --regrade-ended`, the Go half (the toolkit's half is plugins/argus-claims/toolkit/tests/
// test_regrade.py). The run folder here is invented: one prove unit with six rows, one disprove unit that ended
// PASS_INCOMPLETE, the shape of the case the flag was made for. Test names carry the gate they hold.

var regradeIDs = []string{"C-001", "C-002", "C-003", "C-004.1", "C-004.2", "C-004.3"}

// regradeRun makes RUN r1: run.json, settings and the two ledgers. A second ended unit is added when more is true.
func regradeRun(t *testing.T, e *acEnv, more bool) (runs, settings string) {
	t.Helper()
	runs = filepath.Join(e.project, auditRunsFolder)
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ledger := func(attempts string, rows bool) string {
		ids, _ := json.Marshal(regradeIDs)
		b := `{"unit":"b001","ids":` + string(ids) + `,"attempts":` + attempts
		if rows {
			var rs []string
			for _, id := range regradeIDs {
				rs = append(rs, `{"id":"`+id+`","evidence":"none","uncovered":[],"refs":[],"note":"Nothing found."}`)
			}
			b += `,"rows":[` + strings.Join(rs, ",") + `]`
		}
		return b + "}\n"
	}
	write(filepath.Join(runs, "r1", "run.json"), "{}\n")
	settings = filepath.Join(runs, "r1.onedroid.json")
	write(settings, "{\n  \"public\": false,\n  \"max\": 25,\n  \"importance\": \"low\",\n  \"kind\": \"url\"\n}\n")
	write(filepath.Join(runs, "r1", "grade", "prove", "b001.json"), ledger(`[{"attempt":1,"outcome":"ok"}]`, true))
	write(filepath.Join(runs, "r1", "grade", "disprove", "b001.json"),
		ledger(`[{"attempt":1,"outcome":"incomplete","code":"PASS_INCOMPLETE"}]`, false))
	if more {
		write(filepath.Join(runs, "r1", "grade", "prove", "b002.json"),
			`{"unit":"b002","ids":["C-010","C-011"],"attempts":[{"attempt":1,"outcome":"refused"},{"attempt":2,"outcome":"refused"}]}`+"\n")
		write(filepath.Join(runs, "r1", "grade", "prove", "b003.json"),
			`{"unit":"b003","ids":["C-020"],"attempts":[{"attempt":1,"outcome":"refused"}]}`+"\n")
	}
	return runs, settings
}

// regradeClaude replaces the fake claude with one that also copies the settings file as it is when claude starts.
func regradeClaude(t *testing.T, e *acEnv) {
	t.Helper()
	fakeScript(t, e.bin, "claude", `for a in "$@"; do printf '%s\n' "$a"; done > "`+e.args+`"
/bin/cp "$ARGUS_CLAIMS_RUNS_ROOT/r1.onedroid.json" "`+e.args+`.settings"
printf 'report\n' > "$ARGUS_CLAIMS_RUNS_ROOT/r1/audit-report.md"
exit 0`)
}

func snapshot(t *testing.T, paths ...string) string {
	t.Helper()
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(p + "\x00" + readFile(t, p) + "\x00")
	}
	return b.String()
}

const wantResumePrompt = "/argus-claims:run resume r1 none"

func TestRegradeGate1ResumeWithoutTheFlagIsAsBefore(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	runs, settings := regradeRun(t, e, false)
	files := []string{settings, filepath.Join(runs, "r1", "grade", "prove", "b001.json"), filepath.Join(runs, "r1", "grade", "disprove", "b001.json")}
	before := snapshot(t, files...)
	withTTY(t)
	code, out, errs := audit(t, "y\n", "resume", "r1", "--print")
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	a := e.claudeArgs(t)
	if a[len(a)-1] != wantResumePrompt || a[len(a)-2] != "--" {
		t.Fatalf("the prompt changed: %v", a)
	}
	if strings.Contains(out, "again") || strings.Contains(out, "[y/N]") {
		t.Fatalf("a resume without the flag asked something new:\n%s", out)
	}
	if after := snapshot(t, files...); after != before {
		t.Fatal("a resume without the flag changed the settings or a ledger")
	}
	// and the exit 4 when it stops again is the same exit 4
	t.Setenv("FAKE_CLAUDE_NO_REPORT", "1")
	os.Remove(filepath.Join(runs, "r1", "audit-report.md"))
	if code, _, errs := audit(t, "", "resume", "r1", "--print"); code != auditExitIncomplete || !strings.Contains(errs, "is not graded again by a resume") {
		t.Fatalf("exit %d\n%s", code, errs)
	}
}

func TestRegradeGate2TheEstimateAndTheTokenCoverOnlyTheUnitsThatEnded(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	runs, settings := regradeRun(t, e, true)
	regradeClaude(t, e)
	withTTY(t)
	code, out, errs := audit(t, "y\n", "resume", "r1", "--regrade-ended", "--print")
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	for _, want := range []string{"disprove b001 (6 claims)", "prove b002 (2 claims)", "2 units, 8 claims"} {
		if !strings.Contains(out, want) {
			t.Errorf("the estimate lacks %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"prove b001", "b003", "C-020"} { // a unit with rows, and one refused once, are not graded again
		if strings.Contains(strings.ReplaceAll(out, "disprove b001", ""), not) {
			t.Errorf("the estimate names %q, which is not regraded:\n%s", not, out)
		}
	}
	var set map[string]any
	if err := json.Unmarshal([]byte(readFile(t, e.args+".settings")), &set); err != nil {
		t.Fatal(err)
	}
	tok, _ := set["regrade_token"].(string)
	if !strings.HasPrefix(tok, "rg-") || len(tok) < 20 || set["max"] != float64(25) || set["importance"] != "low" {
		t.Fatalf("what claude saw in the settings: %v", set)
	}
	_ = runs
	_ = settings
}

func TestRegradeGate3TheTokenIsSingleUseAndAStaleOneIsRemoved(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	_, settings := regradeRun(t, e, false)
	regradeClaude(t, e)
	withTTY(t)
	if code, out, errs := audit(t, "y\n", "resume", "r1", "--regrade-ended", "--print"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	if strings.Contains(readFile(t, settings), "regrade_token") {
		t.Fatalf("the token was left in the settings after the run:\n%s", readFile(t, settings))
	}
	if !strings.Contains(readFile(t, e.args+".settings"), "regrade_token") {
		t.Fatal("claude did not see the token")
	}
	for _, k := range []string{`"public": false`, `"max": 25`, `"importance": "low"`, `"kind": "url"`} {
		if !strings.Contains(readFile(t, settings), k) {
			t.Fatalf("the settings lost %s:\n%s", k, readFile(t, settings))
		}
	}
	// a token left behind (a crash) is removed by the next resume without the flag, before claude starts
	stale := strings.Replace(readFile(t, settings), "\"kind\"", "\"regrade_token\": \"rg-00000000000000000000000000000000\",\n  \"kind\"", 1)
	if err := os.WriteFile(settings, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := audit(t, "", "resume", "r1", "--print"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	if strings.Contains(readFile(t, e.args+".settings"), "regrade_token") || strings.Contains(readFile(t, settings), "regrade_token") {
		t.Fatal("a resume without the flag left a stale token for the toolkit to use")
	}
}

func TestRegradeGate4ConsentComesBeforeAnythingIsSentAndNothingEndedMeansNothingToDo(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	_, settings := regradeRun(t, e, false)
	before := readFile(t, settings)
	// not a terminal: refused, nothing started, nothing written
	code, out, errs := audit(t, "y\n", "resume", "r1", "--regrade-ended", "--print")
	if code != 2 || e.claudeRan() || readFile(t, settings) != before || !strings.Contains(out, "disprove b001 (6 claims)") {
		t.Fatalf("no terminal: exit %d ran=%v\n%s\n%s", code, e.claudeRan(), out, errs)
	}
	withTTY(t)
	for _, answer := range []string{"", "\n", "n\n", "maybe\n"} {
		code, out, errs := audit(t, answer, "resume", "r1", "--regrade-ended", "--print")
		if code != 2 || e.claudeRan() || readFile(t, settings) != before {
			t.Fatalf("answer %q: exit %d ran=%v\n%s", answer, code, e.claudeRan(), errs)
		}
		if !strings.Contains(out, "Grade these units again? [y/N] ") || !strings.Contains(out, "no OneDroid credits") {
			t.Fatalf("the question or the estimate is missing:\n%s", out)
		}
	}
	if code, _, errs := audit(t, "y\n", "resume", "r1", "--regrade-ended", "--print"); code != 0 || !e.claudeRan() {
		t.Fatalf("yes: exit %d\n%s", code, errs)
	}
	// no unit ended: nothing to do, nothing started
	e2 := acStart(t, "3 12", "claude", 0)
	e2.consent(t)
	runs := filepath.Join(e2.project, auditRunsFolder)
	for p, body := range map[string]string{filepath.Join(runs, "r1", "run.json"): "{}\n", filepath.Join(runs, "r1.onedroid.json"): "{}\n"} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	if code, _, errs := audit(t, "y\n", "resume", "r1", "--regrade-ended"); code != 2 || e2.claudeRan() || !strings.Contains(errs, "nothing to grade again") {
		t.Fatalf("nothing ended: exit %d ran=%v %q", code, e2.claudeRan(), errs)
	}
}

func TestRegradeGate4ATokenInTheSettingsDoesNotChangeHowTheWitnessStopsOn402(t *testing.T) {
	f := &awFake{refuse: func(n int, c awCall) (int, string) {
		if n == 4 {
			return 402, "payment-required"
		}
		return 0, ""
	}}
	e := awStart(t, f, true, true)
	p := filepath.Join(e.runs, "a-fixture.onedroid.json")
	var set map[string]any
	if err := json.Unmarshal([]byte(readFile(t, p)), &set); err != nil {
		t.Fatal(err)
	}
	set["regrade_token"] = "rg-0123456789abcdef0123456789abcdef"
	b, _ := json.Marshal(set)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if code := e.witness(t); code != 1 {
		t.Fatalf("exit %d, want 1\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if n := len(f.checksOf("")); n != 4 {
		t.Fatalf("%d checks were made; the 402 on the 4th should stop the rest", n)
	}
}

func TestRegradeGate5TheExit4MessageNamesTheFlag(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	t.Setenv("FAKE_CLAUDE_NO_REPORT", "1")
	code, _, errs := audit(t, "", "https://example.com/", "--print", "--run", "r9")
	if code != auditExitIncomplete {
		t.Fatalf("exit %d\n%s", code, errs)
	}
	if want := "onedroid audit resume r9 --regrade-ended"; !strings.Contains(errs, want) {
		t.Fatalf("stderr lacks %q:\n%s", want, errs)
	}
}
