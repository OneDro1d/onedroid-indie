// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/plugins"
)

// `onedroid audit <url|file>`: python3 and claude are shell scripts in a folder that is all of PATH, so nothing real runs
// and nothing leaves the machine.

type acEnv struct {
	bin     string // the PATH folder
	project string // the current folder
	args    string // where the fake claude writes its arguments
	store   recorder.Store
}

func fakeScript(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// acStart makes the PATH folder with the fake tools named in want (python3 prints its version, claude records its
// arguments, writes the run's audit-report.md as a finished run does unless FAKE_CLAUDE_NO_REPORT is set, and exits with
// claudeExit), and a project folder to run in.
func acStart(t *testing.T, python, claude string, claudeExit int) *acEnv {
	t.Helper()
	t.Setenv("ONEDROID_WITNESS_KEY", "odk_stand-in") // an audit starts only with a key and onedroid on the PATH (auditready_test.go)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VALOR_HOME", filepath.Join(home, "valor"))
	e := &acEnv{bin: t.TempDir(), project: t.TempDir(), args: filepath.Join(t.TempDir(), "claude-args"), store: recorder.Store{Dir: filepath.Join(home, "valor")}}
	fakeScript(t, e.bin, "onedroid", "exit 9")
	if python != "" {
		fakeScript(t, e.bin, "python3", `echo "`+python+`"`)
	}
	if claude != "" {
		fakeScript(t, e.bin, "claude", `for a in "$@"; do printf '%s\n' "$a"; done > "`+e.args+`"
pwd > "`+e.args+`.pwd"
printf '%s\n' "ARGUS_CLAIMS_RUNS_ROOT=$ARGUS_CLAIMS_RUNS_ROOT" "ARGUS_CLAIMS_SOURCES=$ARGUS_CLAIMS_SOURCES" "CLAUDE_CODE_EFFORT_LEVEL=$CLAUDE_CODE_EFFORT_LEVEL" > "`+e.args+`.env"
if [ -z "$FAKE_CLAUDE_NO_REPORT" ]; then
  eval "last=\${$#}"
  set -- $last
  /bin/mkdir -p "$ARGUS_CLAIMS_RUNS_ROOT/$3"
  printf 'report\n' > "$ARGUS_CLAIMS_RUNS_ROOT/$3/audit-report.md"
fi
exit `+string(rune('0'+claudeExit)))
	}
	t.Setenv("PATH", e.bin)
	t.Chdir(e.project)
	// the price list as the witness serves it: a judged claim 12 (the least: 10 + run fee 2), a page observation 5; never the real witness
	old := auditReadPrices
	auditReadPrices = func(recorder.Store, recorder.Config) (claimcheck.Prices, bool) {
		return claimcheck.Prices{Judge: 12, JudgeKnown: true, Observation: 5, ObservationKnown: true}, true
	}
	t.Cleanup(func() { auditReadPrices = old })
	return e
}

func (e *acEnv) consent(t *testing.T) {
	t.Helper()
	cfg := recorder.LoadConfig(e.store)
	cfg.AuditConsent = "2026-11-29T10:00:00Z"
	if err := recorder.SaveConfig(e.store, cfg); err != nil {
		t.Fatal(err)
	}
}

func (e *acEnv) claudeArgs(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(e.args)
	if err != nil {
		t.Fatalf("claude did not run: %v", err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// claudeEnv is the environment the fake claude was started with, as a map.
func (e *acEnv) claudeEnv(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile(e.args + ".env")
	if err != nil {
		t.Fatalf("claude did not record its environment: %v", err)
	}
	m := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			m[k] = v
		}
	}
	return m
}

// wantContainment checks the two variables that tie the toolkit to this run's folder and sources file.
func (e *acEnv) wantContainment(t *testing.T, runs, id string) {
	t.Helper()
	env := e.claudeEnv(t)
	if env["ARGUS_CLAIMS_RUNS_ROOT"] != runs {
		t.Errorf("ARGUS_CLAIMS_RUNS_ROOT = %q, want %q", env["ARGUS_CLAIMS_RUNS_ROOT"], runs)
	}
	if want := filepath.Join(runs, id+".sources.json"); env["ARGUS_CLAIMS_SOURCES"] != want {
		t.Errorf("ARGUS_CLAIMS_SOURCES = %q, want %q", env["ARGUS_CLAIMS_SOURCES"], want)
	}
}

func (e *acEnv) claudeRan() bool {
	_, err := os.Stat(e.args)
	return err == nil
}

func audit(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var o, er strings.Builder
	code := run(append([]string{"audit"}, args...), strings.NewReader(stdin), &o, &er)
	return code, o.String(), er.String()
}

func withTTY(t *testing.T) {
	t.Helper()
	old := auditTTY
	auditTTY = func(io.Reader) bool { return true }
	t.Cleanup(func() { auditTTY = old })
}

func TestAuditUsageAndHelpListAudit(t *testing.T) {
	var o, er strings.Builder
	if code := run([]string{"help"}, strings.NewReader(""), &o, &er); code != 0 {
		t.Fatal(code)
	}
	for _, want := range []string{"onedroid audit <url|file> [--publisher P] [--run ID] [--max N] [--importance high|medium|low] [--public] [--share-days N] [--max-credits N] [--print [--max-usd X]]",
		"onedroid audit witness RUN | report RUN"} {
		if !strings.Contains(o.String(), want) {
			t.Errorf("help lacks %q", want)
		}
	}
	e := acStart(t, "3 12", "claude", 0)
	_ = e
	code, _, errs := audit(t, "")
	if code != 2 || !strings.Contains(errs, "usage: onedroid audit <url|file>") {
		t.Fatalf("no argument: %d %q", code, errs)
	}
	for _, args := range [][]string{{"https://example.com/", "--share-days", "0"}, {"https://example.com/", "--share-days", "366"}, {"https://example.com/", "--max-credits", "0"}, {"a", "b"}} {
		if code, _, _ := audit(t, "", args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

func TestAuditNeedsPythonAndClaudeAndSaysWhichIsMissing(t *testing.T) {
	for _, tc := range []struct {
		name, python, claude, want string
	}{
		{"no python", "", "claude", "python3 (3.12 or newer) is needed and is not on PATH"},
		{"old python", "3 11", "claude", "python3 3.12 or newer is needed; python3 here is 3.11"},
		{"python 2", "2 7", "claude", "python3 3.12 or newer is needed; python3 here is 2.7"},
		{"unreadable version", "banana", "claude", "its version could not be read"},
		{"no claude", "3 12", "", "claude (Claude Code) is needed and is not on PATH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := acStart(t, tc.python, tc.claude, 0)
			e.consent(t)
			code, out, errs := audit(t, "", "https://example.com/")
			if code != 2 || strings.Count(strings.TrimSpace(errs), "\n") != 0 || !strings.Contains(errs, tc.want) {
				t.Fatalf("exit %d, stderr %q (want one line with %q)", code, errs, tc.want)
			}
			if out != "" {
				t.Fatalf("stdout %q", out)
			}
			if _, err := os.Stat(filepath.Join(e.project, auditRunsFolder)); err == nil {
				t.Fatal("something was written")
			}
		})
	}
	acStart(t, "3 13", "claude", 0).consent(t) // newer is fine
	if code, _, errs := audit(t, "", "https://example.com/"); code != 0 {
		t.Fatalf("3.13: %d %s", code, errs)
	}
}

func TestAuditAUrlRunWritesSourcesAndSettingsAndStartsClaude(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	code, out, errs := audit(t, "", "https://Example.com/docs", "--run", "r1")
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	runs := filepath.Join(e.project, "argus-claims-runs")
	var sources []map[string]string
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(runs, "r1.sources.json"))), &sources); err != nil || len(sources) != 1 || sources[0]["url"] != "https://Example.com/docs" {
		t.Fatalf("sources %v %v", sources, err)
	}
	var set map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(runs, "r1.onedroid.json"))), &set); err != nil {
		t.Fatal(err)
	}
	if set["public"] != false || set["share_days"] != float64(30) || set["max_credits"] != float64(330) || set["kind"] != "url" || set["public_consent"] != nil {
		t.Fatalf("settings %v", set)
	}
	pluginDir := filepath.Join(e.store.Dir, "plugins", "argus-claims-"+kitVersion()+"-effort-low")
	if _, err := os.Stat(filepath.Join(pluginDir, plugins.StampName)); err != nil {
		t.Fatalf("the plugin was not written to %s: %v", pluginDir, err)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, ".claude-plugin", "plugin.json")); err != nil {
		t.Fatal(err)
	}
	a := e.claudeArgs(t)
	want := []string{"--plugin-dir", pluginDir, "--setting-sources", "", "--permission-mode", "dontAsk", "--effort", "low", "--allowedTools",
		"Agent",
		"mcp__plugin_argus-claims_tools__*",
		"Bash(python3 -I " + filepath.Join(pluginDir, "toolkit", "plugin_launch.py") + " *)",
		"Bash(onedroid audit witness *)",
		"Bash(onedroid audit report *)",
		"Edit(/" + runs + "/r1/**)",
		"--",
		"/argus-claims:run new r1 example.com example.com " + filepath.Join(runs, "r1.sources.json") + " none none none"}
	if strings.Join(a, "\n") != strings.Join(want, "\n") {
		t.Fatalf("claude was started with\n%s\nwant\n%s", strings.Join(a, "\n"), strings.Join(want, "\n"))
	}
	e.wantContainment(t, runs, "r1")
	if pwd := strings.TrimSpace(readFile(t, e.args+".pwd")); pwd != e.project {
		// the shell may report the folder through a symbolic link
		if real, _ := filepath.EvalSymlinks(e.project); pwd != real {
			t.Fatalf("claude ran in %s, want %s", pwd, e.project)
		}
	}
}

func TestAuditPrintRunsHeadlessAndTheExitCodeIsClaudes(t *testing.T) {
	e := acStart(t, "3 12", "claude", 3)
	e.consent(t)
	code, _, _ := audit(t, "", "https://example.com/", "--print", "--run", "r2")
	if code != 3 {
		t.Fatalf("exit %d, want claude's 3", code)
	}
	a := e.claudeArgs(t)
	if !containsStr(a, "-p") || a[len(a)-2] != "--" || !strings.HasPrefix(a[len(a)-1], "/argus-claims:run new r2 ") {
		t.Fatalf("args %v", a)
	}
	if i := indexOf(a, "-p"); i < indexOf(a, "--allowedTools") {
		t.Fatalf("-p is among the tools: %v", a)
	}
}

// #39: Claude Code ends with 0 when its session ends normally, whatever state the run is in. A run that stopped before its
// report (a grading unit ended PASS_INCOMPLETE, say) must not exit 0: --print is what a script or an agent reads.
func TestAuditARunThatStopsBeforeItsReportDoesNotExitZero(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	t.Setenv("FAKE_CLAUDE_NO_REPORT", "1")
	code, _, errs := audit(t, "", "https://example.com/", "--print", "--run", "r9")
	if code != auditExitIncomplete {
		t.Fatalf("exit %d, want %d\n%s", code, auditExitIncomplete, errs)
	}
	for _, want := range []string{"run r9 stopped before its report", "onedroid audit resume r9",
		"is not graded again by a resume", "onedroid audit resume r9 --regrade-ended"} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errs)
		}
	}
}

// Every cause a grading unit can end with (ledgerWhy, which is grade_run.py's _ending) is named where the person is told
// a resume does not grade an ended unit again: the exit-4 message and the --regrade-ended flag's help. Each ledger below
// ends one way; the cause ledgerWhy gives it must be in both texts.
func TestAuditEndedCausesNameEveryWayAUnitEnds(t *testing.T) {
	inc := func(code string) ledgerAttempt { return ledgerAttempt{Outcome: "incomplete", Code: code} }
	ledgers := []gradeLedger{
		{IDs: []string{"c1", "c2"}, Attempts: []ledgerAttempt{inc("PASS_INCOMPLETE")}},
		{IDs: []string{"c1", "c2"}, Attempts: []ledgerAttempt{inc("TURN_LIMIT")}},
		{IDs: []string{"c1", "c2"}, Attempts: []ledgerAttempt{{Outcome: "refused"}, {Outcome: "refused"}}},
		{IDs: []string{"c1", "c2"}, Attempts: []ledgerAttempt{{Outcome: "error", Code: "STOP_REASON"}, {Outcome: "error", Code: "EMPTY_ANSWER"}}},
		{IDs: []string{"c1"}, Attempts: []ledgerAttempt{{Outcome: "split"}}},
	}
	for _, code := range toolkitIncompleteCodes(t) {
		ledgers = append(ledgers, gradeLedger{IDs: []string{"c1", "c2"}, Attempts: []ledgerAttempt{inc(code)}})
	}
	var errs strings.Builder
	auditFinished(t.TempDir(), "r1", reportStamp{}, &errs)
	for _, l := range ledgers {
		if len(l.Attempts) == 1 && l.Attempts[0].Outcome == "incomplete" && ledgerWhy(l) == l.Attempts[0].Code {
			t.Errorf("ledgerWhy has no words for the toolkit's incomplete code %s: it would show the raw code", l.Attempts[0].Code)
		}
		why := ledgerWhy(l)
		if why == "" {
			t.Fatalf("ledger %+v does not end", l)
		}
		for name, text := range map[string]string{"exit-4 message": errs.String(), "flag help": auditRegradeFlagHelp} {
			if !strings.Contains(text, why) {
				t.Errorf("the %s does not name %q:\n%s", name, why, text)
			}
		}
	}
}

// toolkitIncompleteCodes is every code the toolkit writes with an "incomplete" outcome, read from its own source, so a code
// added there later cannot end a unit without ledgerWhy naming it (trilix's holdout on #125: CLAUDE_CODE_TOO_OLD,
// session.py decide). It fails when the scan misses a code known today, so a changed source shape cannot empty it.
func toolkitIncompleteCodes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "plugins", "argus-claims", "toolkit", "*.py"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no toolkit sources: %v", err)
	}
	re := regexp.MustCompile(`"incomplete",\s*(?:"code":\s*)?"([A-Z][A-Z0-9_]*)"`)
	seen := map[string]bool{}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			seen[m[1]] = true
		}
	}
	for _, known := range []string{"PASS_INCOMPLETE", "TURN_LIMIT", "CLAUDE_CODE_TOO_OLD"} {
		if !seen[known] {
			t.Fatalf("the scan of the toolkit's sources missed %s; found %v", known, seen)
		}
	}
	codes := make([]string, 0, len(seen))
	for c := range seen {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	return codes
}

// The Claude Code floor the old-Claude-Code cause names is the toolkit's own (session.py CLAUDE_CODE_MIN), and a regrade
// of such a unit says to update Claude Code first: on the same Claude Code it ends the same way.
func TestAuditOldClaudeCodeCauseNamesTheToolkitsFloor(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "plugins", "argus-claims", "toolkit", "session.py"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^CLAUDE_CODE_MIN = \((\d+), (\d+), (\d+)\)`).FindStringSubmatch(string(src))
	if m == nil {
		t.Fatal("no CLAUDE_CODE_MIN in session.py")
	}
	floor := m[1] + "." + m[2] + "." + m[3]
	why := ledgerWhy(gradeLedger{IDs: []string{"c1", "c2"}, Attempts: []ledgerAttempt{{Outcome: "incomplete", Code: "CLAUDE_CODE_TOO_OLD"}}})
	if !strings.Contains(why, floor) {
		t.Errorf("ledgerWhy %q does not name the floor %s", why, floor)
	}
	var errs strings.Builder
	auditFinished(t.TempDir(), "r1", reportStamp{}, &errs)
	est := auditRegradeEstimate([]auditEndedUnit{{pass: "prove", unit: "b002", claims: 2, why: why}})
	for name, text := range map[string]string{"exit-4 message": errs.String(), "regrade estimate": est} {
		if !strings.Contains(text, auditUpdateClaudeCode) {
			t.Errorf("the %s does not say to update Claude Code first:\n%s", name, text)
		}
	}
	if other := auditRegradeEstimate([]auditEndedUnit{{pass: "prove", unit: "b002", claims: 2, why: "refused twice"}}); strings.Contains(other, auditUpdateClaudeCode) {
		t.Errorf("the estimate says to update Claude Code when no unit ended on an old one:\n%s", other)
	}
}

// A resume that stops again is incomplete too, even when an earlier session left a report: only a report this session
// wrote counts.
func TestAuditResumeThatStopsAgainDoesNotExitZero(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	runs := filepath.Join(e.project, auditRunsFolder)
	if err := os.MkdirAll(filepath.Join(runs, "r8"), 0o755); err != nil {
		t.Fatal(err)
	}
	for p, body := range map[string]string{filepath.Join(runs, "r8", "run.json"): "{}\n", filepath.Join(runs, "r8.onedroid.json"): "{}\n",
		filepath.Join(runs, "r8", "audit-report.md"): "an earlier report\n"} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FAKE_CLAUDE_NO_REPORT", "1")
	code, _, errs := audit(t, "", "resume", "r8", "--print")
	if code != auditExitIncomplete || !strings.Contains(errs, "run r8 stopped before its report") {
		t.Fatalf("exit %d, want %d\n%s", code, auditExitIncomplete, errs)
	}
	os.Unsetenv("FAKE_CLAUDE_NO_REPORT")
	if code, _, errs := audit(t, "", "resume", "r8", "--print"); code != 0 {
		t.Fatalf("a resume that writes the report: exit %d\n%s", code, errs)
	}
}

// An empty audit-report.md is not a report: the report step never writes one, so a session that leaves one stopped
// before its report (trilix's probe on #46).
func TestAuditAnEmptyReportIsNotAFinishedRun(t *testing.T) {
	dir := t.TempDir()
	before := auditReportNow(dir)
	if err := os.WriteFile(filepath.Join(dir, "audit-report.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var errs strings.Builder
	if code := auditFinished(dir, "r7", before, &errs); code != auditExitIncomplete {
		t.Fatalf("an empty report: exit %d, want %d", code, auditExitIncomplete)
	}
}

func indexOf(l []string, s string) int {
	for i, x := range l {
		if x == s {
			return i
		}
	}
	return -1
}

func TestAuditAFileRunHasDomainLocalAndPublisherFromTheFileName(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	file := filepath.Join(e.project, "draft notes.md")
	if err := os.WriteFile(file, []byte("We ship every Friday.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs := audit(t, "", "draft notes.md", "--run", "f1")
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	runs := filepath.Join(e.project, "argus-claims-runs")
	var sources []map[string]string
	json.Unmarshal([]byte(readFile(t, filepath.Join(runs, "f1.sources.json"))), &sources)
	real, _ := filepath.EvalSymlinks(file)
	if len(sources) != 1 || (sources[0]["file"] != file && sources[0]["file"] != real) || len(sources[0]) != 1 {
		t.Fatalf("sources %v", sources)
	}
	var set map[string]any
	json.Unmarshal([]byte(readFile(t, filepath.Join(runs, "f1.onedroid.json"))), &set)
	if set["kind"] != "file" || set["public"] != false {
		t.Fatalf("a file run with no flag: %v", set)
	}
	a := e.claudeArgs(t)
	if got := a[len(a)-1]; !strings.HasPrefix(got, `/argus-claims:run new f1 local.invalid "draft notes.md" `) {
		t.Fatalf("prompt %q: the domain is local.invalid and a publisher with a space is quoted", got)
	}
	// The toolkit's init refuses a domain that isn't a host name with a dot (grade_request.py HOST, the lookahead for
	// the 253-character limit left out: RE2 has none). "local" failed it, so `onedroid audit <file>` stopped at init in
	// every release up to v0.4.0 (found by the real run of 2 Dec 2026, a-20261202T141440).
	host := regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])$`)
	if !host.MatchString(fileDomain) {
		t.Fatalf("the file domain %q is not a host name the toolkit accepts", fileDomain)
	}
	if code, _, _ := audit(t, "", "no-such-file.md"); code != 2 {
		t.Fatalf("a file that is not there: %d", code)
	}
	if code, _, errs := audit(t, "", "http://example.com/"); code != 2 || !strings.Contains(errs, "only https pages") {
		t.Fatalf("http: %d %q", code, errs)
	}
}

func TestAuditPublisherAndRunIDAreChecked(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, _, errs := audit(t, "", "https://example.com/", "--publisher", "Example Co", "--run", "p1"); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	if a := e.claudeArgs(t); !strings.Contains(a[len(a)-1], ` "Example Co" `) {
		t.Fatalf("prompt %q", a[len(a)-1])
	}
	for _, args := range [][]string{{"--publisher", `Ex"ample`}, {"--publisher", " lead"}, {"--run", "../x"}, {"--run", "-x"}, {"--run", "p1"}} {
		before := e.claudeRan()
		os.Remove(e.args)
		code, _, _ := audit(t, "", append([]string{"https://example.com/"}, args...)...)
		if code != 2 || e.claudeRan() {
			t.Errorf("%v: exit %d, claude ran %v (was %v)", args, code, e.claudeRan(), before)
		}
	}
}

func TestAuditAsksForConsentAndNeverAssumesYes(t *testing.T) {
	// not a terminal, no consent on record: refused, nothing written, nothing started
	e := acStart(t, "3 12", "claude", 0)
	code, out, errs := audit(t, "y\n", "https://example.com/", "--run", "c1")
	if code != 2 || !strings.Contains(errs, "not a terminal") || e.claudeRan() {
		t.Fatalf("no terminal: %d %q ran=%v", code, errs, e.claudeRan())
	}
	if !strings.Contains(out, "sends the text of the page or file you name, and the claims found in it, to the OneDroid claim") ||
		!strings.Contains(out, "go on through the witness to AI models") || !strings.Contains(out, "private unless you pass --public") {
		t.Fatalf("the consent text was not shown:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(e.project, auditRunsFolder)); err == nil {
		t.Fatal("something was written without consent")
	}
	if recorder.LoadConfig(e.store).AuditConsent != "" {
		t.Fatal("consent recorded without an answer")
	}

	withTTY(t)
	for _, answer := range []string{"\n", "n\n", "no\n", "", "maybe\n"} {
		code, _, errs := audit(t, answer, "https://example.com/", "--run", "c1")
		if code != 2 || e.claudeRan() || recorder.LoadConfig(e.store).AuditConsent != "" {
			t.Fatalf("answer %q: exit %d %q ran=%v", answer, code, errs, e.claudeRan())
		}
	}
	code, out, errs = audit(t, "y\n", "https://example.com/", "--run", "c1")
	if code != 0 || !e.claudeRan() {
		t.Fatalf("yes: exit %d %q", code, errs)
	}
	if !strings.Contains(out, "Go ahead? This check costs at least 325 credits. [y/N] ") || recorder.LoadConfig(e.store).AuditConsent == "" {
		t.Fatalf("the question was not asked or the consent not recorded:\n%s", out)
	}
	// recorded: the next run does not ask
	os.Remove(e.args)
	code, out, _ = audit(t, "", "https://example.com/", "--run", "c2")
	if code != 0 || strings.Contains(out, "Go ahead?") {
		t.Fatalf("asked again: %d\n%s", code, out)
	}
}

func TestAuditPublicAsksAgainWithTheWitnessSentenceAndRecordsTheConfirmation(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)

	// no terminal: refused
	code, _, errs := audit(t, "y\n", "https://example.com/", "--public", "--run", "u1")
	if code != 2 || e.claudeRan() || !strings.Contains(errs, "--public needs you to confirm in a terminal") {
		t.Fatalf("public with no terminal: %d %q", code, errs)
	}

	withTTY(t)
	for _, answer := range []string{"", "\n", "n\n", "yes please\n"} {
		code, out, _ := audit(t, answer, "https://example.com/", "--public", "--run", "u1")
		if code != 2 || e.claudeRan() {
			t.Fatalf("answer %q: exit %d ran=%v", answer, code, e.claudeRan())
		}
		if _, err := os.Stat(filepath.Join(e.project, "argus-claims-runs", "u1.onedroid.json")); err == nil {
			t.Fatalf("settings written for a refused run, after %q:\n%s", answer, out)
		}
	}
	code, out, errs := audit(t, "y\n", "https://example.com/", "--public", "--run", "u1")
	if code != 0 || !e.claudeRan() {
		t.Fatalf("exit %d %q", code, errs)
	}
	if !strings.Contains(out, "I confirm the claim and evidence use only public information, or information I am legally allowed to publish. [y/N] ") {
		t.Fatalf("the witness's sentence was not asked:\n%s", out)
	}
	var set map[string]any
	json.Unmarshal([]byte(readFile(t, filepath.Join(e.project, "argus-claims-runs", "u1.onedroid.json"))), &set)
	if set["public"] != true || set["public_consent"] == nil || set["public_consent"] == "" {
		t.Fatalf("settings %v", set)
	}

	// the first run's consent and the public confirmation are two answers
	e2 := acStart(t, "3 12", "claude", 0)
	if code, out, _ := audit(t, "y\ny\n", "https://example.com/", "--public", "--run", "u2"); code != 0 || strings.Count(out, "[y/N]") != 2 {
		t.Fatalf("two questions: exit %d\n%s", code, out)
	}
	_ = e2
	e3 := acStart(t, "3 12", "claude", 0)
	if code, _, _ := audit(t, "y\nn\n", "https://example.com/", "--public", "--run", "u3"); code != 2 || e3.claudeRan() {
		t.Fatalf("consent yes, public no: exit %d", code)
	}
	// a person's terminal answer is recorded as such
	json.Unmarshal([]byte(readFile(t, filepath.Join(e.project, "argus-claims-runs", "u1.onedroid.json"))), &set)
	if set["public_consent_by"] != "terminal" {
		t.Fatalf("public_consent_by %v, want terminal", set["public_consent_by"])
	}
}

// --confirm-public is the per-run confirmation given on the command line, so a --public run can start with no terminal (an
// agent session, a script; Michal, Slack C0CDYK0D6KW 1796804453.592589). The witness's sentence is still printed, the
// settings say the flag confirmed it, and without the flag nothing changes: no terminal, no public run.
func TestAuditConfirmPublicConfirmsWithoutATerminalAndSaysSo(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)

	// no terminal, no flag: refused as before, nothing written, and the refusal names the flag
	code, _, errs := audit(t, "", "https://example.com/", "--public", "--run", "p0")
	if code != 2 || e.claudeRan() || !strings.Contains(errs, "--public needs you to confirm in a terminal") || !strings.Contains(errs, "--confirm-public") {
		t.Fatalf("public with no terminal and no flag: %d %q", code, errs)
	}
	if _, err := os.Stat(filepath.Join(e.project, "argus-claims-runs", "p0.onedroid.json")); err == nil {
		t.Fatal("settings written for a refused run")
	}

	// no terminal, the flag: the run starts public, the sentence is printed, nothing is read from stdin
	code, out, errs := audit(t, "", "https://example.com/", "--public", "--confirm-public", "--run", "p1")
	if code != 0 || !e.claudeRan() {
		t.Fatalf("public with the flag: exit %d %q", code, errs)
	}
	if !strings.Contains(out, auditPublicConfirm) || strings.Contains(out, "[y/N]") {
		t.Fatalf("the witness's sentence was not printed, or a question was asked:\n%s", out)
	}
	if !strings.Contains(out, "Confirmed by --confirm-public") || !strings.Contains(out, "records public") {
		t.Fatalf("the output does not say the flag confirmed it, or the run is not public:\n%s", out)
	}
	var set map[string]any
	json.Unmarshal([]byte(readFile(t, filepath.Join(e.project, "argus-claims-runs", "p1.onedroid.json"))), &set)
	if set["public"] != true || set["public_consent"] == nil || set["public_consent"] == "" || set["public_consent_by"] != "flag" {
		t.Fatalf("settings %v", set)
	}

	// on a terminal the flag still confirms, asks nothing, and is recorded as the flag
	os.Remove(e.args)
	withTTY(t)
	code, out, _ = audit(t, "", "https://example.com/", "--public", "--confirm-public", "--run", "p2")
	if code != 0 || !e.claudeRan() || strings.Contains(out, "[y/N]") {
		t.Fatalf("flag on a terminal: exit %d\n%s", code, out)
	}
	json.Unmarshal([]byte(readFile(t, filepath.Join(e.project, "argus-claims-runs", "p2.onedroid.json"))), &set)
	if set["public_consent_by"] != "flag" {
		t.Fatalf("public_consent_by %v, want flag", set["public_consent_by"])
	}

	// the flag without --public is a mistake: refused, nothing started
	os.Remove(e.args)
	code, _, errs = audit(t, "", "https://example.com/", "--confirm-public", "--run", "p3")
	if code != 2 || e.claudeRan() || !strings.Contains(errs, "--confirm-public goes with --public") {
		t.Fatalf("flag without --public: %d %q", code, errs)
	}

	// a private run records no public consent of either kind
	code, _, errs = audit(t, "", "https://example.com/", "--run", "p4")
	if code != 0 {
		t.Fatalf("private run: %d %q", code, errs)
	}
	set = nil
	json.Unmarshal([]byte(readFile(t, filepath.Join(e.project, "argus-claims-runs", "p4.onedroid.json"))), &set)
	if set["public_consent"] != nil || set["public_consent_by"] != nil {
		t.Fatalf("private run settings %v", set)
	}
}

// The general consent is not changed by the flag: with none on record and no terminal, a --confirm-public run is refused.
func TestAuditConfirmPublicDoesNotGiveTheFirstConsent(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	code, _, errs := audit(t, "", "https://example.com/", "--public", "--confirm-public", "--run", "q1")
	if code != 2 || e.claudeRan() || !strings.Contains(errs, "no consent is on record") || recorder.LoadConfig(e.store).AuditConsent != "" {
		t.Fatalf("no consent on record: %d %q", code, errs)
	}
}

func TestAuditSettingsCarryTheFlags(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, _, errs := audit(t, "", "https://example.com/", "--run", "s1", "--share-days", "7", "--max-credits", "40"); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	var set map[string]any
	json.Unmarshal([]byte(readFile(t, filepath.Join(e.project, "argus-claims-runs", "s1.onedroid.json"))), &set)
	if set["share_days"] != float64(7) || set["max_credits"] != float64(40) {
		t.Fatalf("settings %v", set)
	}
}

func TestAuditDefaultRunIDIsAUTCTimestamp(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, _, errs := audit(t, "", "https://example.com/"); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	matches, _ := filepath.Glob(filepath.Join(e.project, "argus-claims-runs", "a-*.sources.json"))
	if len(matches) != 1 || !regexp.MustCompile(`/a-[0-9]{8}T[0-9]{6}\.sources\.json$`).MatchString(matches[0]) {
		t.Fatalf("run files %v", matches)
	}
}

func TestAuditResumeStartsClaudeOnTheRunWithTheSameTools(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, out, errs := audit(t, "", "https://example.com/", "--run", "r1"); code != 0 {
		t.Fatalf("start: %d\n%s\n%s", code, out, errs)
	}
	runs := filepath.Join(e.project, "argus-claims-runs")
	// the run skill makes the run folder; the fake claude does not, so make what resume looks for
	if err := os.MkdirAll(filepath.Join(runs, "r1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runs, "r1", "run.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs := audit(t, "", "resume", "r1", "--print")
	if code != 0 {
		t.Fatalf("resume: %d\n%s\n%s", code, out, errs)
	}
	pluginDir := filepath.Join(e.store.Dir, "plugins", "argus-claims-"+kitVersion()+"-effort-low")
	want := []string{"--plugin-dir", pluginDir, "--setting-sources", "", "--permission-mode", "dontAsk", "--effort", "low", "--allowedTools",
		"Agent",
		"mcp__plugin_argus-claims_tools__*",
		"Bash(python3 -I " + filepath.Join(pluginDir, "toolkit", "plugin_launch.py") + " *)",
		"Bash(onedroid audit witness *)",
		"Bash(onedroid audit report *)",
		"Edit(/" + runs + "/r1/**)",
		"-p",
		"--",
		"/argus-claims:run resume r1 none"}
	if a := e.claudeArgs(t); strings.Join(a, "\n") != strings.Join(want, "\n") {
		t.Fatalf("claude was started with\n%s\nwant\n%s", strings.Join(a, "\n"), strings.Join(want, "\n"))
	}
	e.wantContainment(t, runs, "r1")
}

// --max-usd caps what Claude Code may spend on the run's model calls (claude's --max-budget-usd, print mode only):
// --max-credits caps the witness credits and nothing else, so a headless run on someone else's key needs this one.
func TestAuditMaxUSDIsPassedToClaudeAsItsBudget(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, out, errs := audit(t, "", "https://example.com/", "--run", "b1", "--print", "--max-usd", "6.000000"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	a := e.claudeArgs(t)
	i := indexOf(a, "--max-budget-usd")
	if i < 0 || i+1 >= len(a) || a[i+1] != "6.000000" {
		t.Fatalf("no --max-budget-usd 6.000000 in %v", a)
	}
	if i < indexOf(a, "-p") || i > indexOf(a, "--") {
		t.Fatalf("--max-budget-usd must come after -p and before --: %v", a)
	}
	var set map[string]any
	json.Unmarshal([]byte(readFile(t, filepath.Join(e.project, "argus-claims-runs", "b1.onedroid.json"))), &set)
	if set["max_usd"] != "6.000000" {
		t.Fatalf("settings %v: max_usd not recorded", set)
	}

	// without the flag nothing changes: no budget is passed and none is recorded
	os.Remove(e.args)
	if code, _, errs := audit(t, "", "https://example.com/", "--run", "b2", "--print"); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	if containsStr(e.claudeArgs(t), "--max-budget-usd") {
		t.Fatal("a budget was passed that nobody asked for")
	}
	set = nil
	json.Unmarshal([]byte(readFile(t, filepath.Join(e.project, "argus-claims-runs", "b2.onedroid.json"))), &set)
	if _, ok := set["max_usd"]; ok {
		t.Fatalf("settings %v: max_usd written with no flag", set)
	}
}

func TestAuditMaxUSDIsCheckedAndNeedsPrint(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	for _, v := range []string{"0", "0.000000", "-1", "abc", "1e3", "1.1234567", ".5", "5.", " 5", "NaN"} {
		os.Remove(e.args)
		code, _, errs := audit(t, "", "https://example.com/", "--print", "--max-usd", v)
		if code != 2 || e.claudeRan() || !strings.Contains(errs, "--max-usd") {
			t.Errorf("--max-usd %q: exit %d, claude ran %v, stderr %q", v, code, e.claudeRan(), errs)
		}
	}
	// Claude Code honours the budget only with -p: without --print the flag would be a cap that is not there
	os.Remove(e.args)
	code, _, errs := audit(t, "", "https://example.com/", "--max-usd", "2")
	if code != 2 || e.claudeRan() || !strings.Contains(errs, "--max-usd needs --print") {
		t.Fatalf("--max-usd without --print: exit %d, ran %v, %q", code, e.claudeRan(), errs)
	}
	if _, err := os.Stat(filepath.Join(e.project, auditRunsFolder)); err == nil {
		t.Fatal("something was written for a refused run")
	}
}

func TestAuditResumeTakesMaxUSD(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	if code, out, errs := audit(t, "", "https://example.com/", "--run", "r1"); code != 0 {
		t.Fatalf("start: %d\n%s\n%s", code, out, errs)
	}
	runs := filepath.Join(e.project, "argus-claims-runs")
	if err := os.MkdirAll(filepath.Join(runs, "r1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runs, "r1", "run.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// what is left of the run's budget is the caller's to work out; resume passes the figure it is given
	if code, out, errs := audit(t, "", "resume", "r1", "--print", "--max-usd", "1.25"); code != 0 {
		t.Fatalf("resume: %d\n%s\n%s", code, out, errs)
	}
	a := e.claudeArgs(t)
	if i := indexOf(a, "--max-budget-usd"); i < 0 || a[i+1] != "1.25" || i > indexOf(a, "--") {
		t.Fatalf("resume args %v", a)
	}
	os.Remove(e.args)
	if code, _, errs := audit(t, "", "resume", "r1", "--max-usd", "1.25"); code != 2 || e.claudeRan() || !strings.Contains(errs, "--max-usd needs --print") {
		t.Fatalf("resume --max-usd without --print: %d %q", code, errs)
	}
	if code, _, errs := audit(t, "", "resume", "r1", "--print", "--max-usd", "0"); code != 2 || e.claudeRan() || !strings.Contains(errs, "--max-usd") {
		t.Fatalf("resume --max-usd 0: %d %q", code, errs)
	}
}

func TestAuditResumeRefusesAMissingRunOrConsent(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	if code, _, errs := audit(t, "", "resume", "nope"); code != 2 || !strings.Contains(errs, "is missing") {
		t.Fatalf("a missing run: %d %q", code, errs)
	}
	if code, _, errs := audit(t, "", "resume"); code != 2 || !strings.Contains(errs, "usage: onedroid audit resume") {
		t.Fatalf("no id: %d %q", code, errs)
	}
	runs := filepath.Join(e.project, "argus-claims-runs")
	if err := os.MkdirAll(filepath.Join(runs, "r2"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(runs, "r2", "run.json"), filepath.Join(runs, "r2.onedroid.json")} {
		if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// the run exists but no consent is on record: nothing is started
	if code, _, errs := audit(t, "", "resume", "r2"); code != 2 || !strings.Contains(errs, "no consent is on record") {
		t.Fatalf("no consent: %d %q", code, errs)
	}
	if _, err := os.Stat(e.args); err == nil {
		t.Fatal("claude was started without consent")
	}
}
