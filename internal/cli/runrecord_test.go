// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/plane"
	"github.com/OneDro1d/onedroid-indie/internal/runner"
)

// SPEC 13: a remote run returns one run record per scenario with its pass list: the runner's three claims and
// the artefacts by hash, signed by this machine's enrolled key, and no artefact bytes on the wire when the organisation
// does not keep bytes. The record kept on the machine is witnessed and bundled, and the format's checker passes it.
func TestRunnerReturnsRunRecords(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	fakePack(t)
	home, machine := setup(t, p, centre, centre, "", false)
	code, out, errs := runnerOnce(t)
	if code != 0 || !strings.Contains(out, "2 run record(s)") {
		t.Fatalf("runner: %d\n%s\n%s", code, out, errs)
	}
	var recs []plane.RunRecord
	if err := json.Unmarshal(p.records["req_1"], &recs); err != nil || len(recs) != 2 {
		t.Fatalf("run records on the result: %s %v", p.records["req_1"], err)
	}
	raw, _ := json.Marshal(recs)
	if strings.Contains(string(raw), "# one") || strings.Contains(string(raw), "# two") {
		t.Fatalf("scenario bytes on the wire without keep_bytes: %s", raw)
	}
	for _, r := range recs {
		var m claimrecord.RunMeta
		if err := json.Unmarshal(r.RunPart, &m); err != nil {
			t.Fatal(err)
		}
		if m.Locator.HeldBy != "subject-org" || m.Subject.Runner.ID != "onedroid-"+machine || m.Subject.SystemUnderTest.Commit != "c5a8f9f" ||
			m.Auditor == nil || r.AuditSig == "" || strings.Count(r.Audit, "\n") != 3 || !strings.Contains(r.Audit, "At commit c5a8f9f") {
			t.Fatalf("record %s: %+v\n%s", r.Scenario, m, r.Audit)
		}
		// the signature verifies over the format's line with the key run.json names
		as := filepath.Join(t.TempDir(), "allowed_signers")
		os.WriteFile(as, []byte(m.Auditor.AllowedSigners), 0o600)
		sig := filepath.Join(t.TempDir(), "audit.sig")
		os.WriteFile(sig, []byte(r.AuditSig), 0o600)
		cmd := exec.Command("ssh-keygen", "-Y", "verify", "-f", as, "-I", m.Auditor.Name, "-n", "claims-snapshot", "-s", sig)
		cmd.Stdin = strings.NewReader(claimrecord.SignedLine("auditor", "audit.jsonl", m.AuditSHA, ""))
		if o, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: auditor signature: %v %s", r.Scenario, err, o)
		}
	}
	part := filepath.Join(plane.Dir(home), "runs", "req_1.records", "B1")
	k := sshKeyFor(t)
	if code, out, errs := recCLI(t, "witness", "--part", part, "--method", "read", "--name", "alice", "--decisions", decisions(t, allEvidenced...),
		"--key", k, "--identity", "alice@example.com"); code != 0 {
		t.Fatalf("witness: %d %s %s", code, out, errs)
	}
	outDir := t.TempDir()
	if code, out, errs := recCLI(t, "bundle", "--part", part, "--out", outDir); code != 0 {
		t.Fatalf("bundle: %d %s %s", code, out, errs)
	}
	checkPy(t, onlyBundle(t, outDir), 0)
}

// Each check of each run gets its verdict from the run's reasons; a harness failure leaves none of them held.
func TestScenarioChecks(t *testing.T) {
	sc := runner.Scenario{ID: "S1", Checks: []runner.Check{{Text: `file "a" unchanged`}, {Text: `tokens <= 10`}}, Timeout: time.Minute}
	runs := []runner.RunResult{
		{Status: runner.Held},
		{Status: runner.Broken, Why: []string{`tokens <= 10: 12 tokens`, "the agent ran past the scenario's timeout of 1m0s"}},
		{Status: runner.NotCheckable, Why: []string{"claude did not start"}},
		{Status: runner.NotCheckable, Why: []string{`file "a" unchanged: not checkable: no repository`}},
	}
	got := scenarioChecks(sc, true, runs, "harness_error")
	want := []string{
		`run 1: file "a" unchanged=held`, `run 1: tokens <= 10=held`, `run 1: within the timeout of 1m0s=held`,
		`run 2: file "a" unchanged=held`, `run 2: tokens <= 10=broken`, `run 2: within the timeout of 1m0s=broken`,
		`run 3: file "a" unchanged=not checkable`, `run 3: tokens <= 10=not checkable`, `run 3: within the timeout of 1m0s=not checkable`,
		`run 4: file "a" unchanged=not checkable`, `run 4: tokens <= 10=held`, `run 4: within the timeout of 1m0s=held`,
	}
	var s []string
	for _, c := range got {
		s = append(s, c.Name+"="+c.Verdict)
	}
	if strings.Join(s, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s", strings.Join(s, "\n"))
	}
	// a broken run whose reason names no check gets a named check of its own
	other := scenarioChecks(sc, true, []runner.RunResult{{Status: runner.Broken, Why: []string{"the agent edited a file outside the sandbox"}}}, "fail")
	var o []string
	for _, c := range other {
		o = append(o, c.Name+"="+c.Verdict)
	}
	wantO := []string{`run 1: file "a" unchanged=held`, `run 1: tokens <= 10=held`, `run 1: within the timeout of 1m0s=held`,
		`run 1: other 1: the agent edited a file outside the sandbox=broken`}
	if strings.Join(o, "\n") != strings.Join(wantO, "\n") {
		t.Fatalf("unmatched reason:\n%s", strings.Join(o, "\n"))
	}
	if one := scenarioChecks(sc, false, nil, "pass"); len(one) != 1 || one[0].Verdict != "pass" {
		t.Fatalf("fallback %+v", one)
	}
}
