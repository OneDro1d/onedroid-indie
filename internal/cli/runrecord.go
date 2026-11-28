// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/plane"
	"github.com/OneDro1d/onedroid-indie/internal/runner"
	"github.com/OneDro1d/onedroid-indie/runset"
)

// runLogs keeps each run's outcome as it finishes, by scenario id: the runner's run records (SPEC 13) name every
// check of every run and its verdict, and a scenario's start and finish.
type runLogs struct {
	last time.Time
	by   map[string]*scenarioLog
}

type scenarioLog struct {
	started, finished time.Time
	runs              []runner.RunResult
}

func newRunLogs(start time.Time) *runLogs {
	return &runLogs{last: start, by: map[string]*scenarioLog{}}
}

func (l *runLogs) note(id string, rr runner.RunResult, now time.Time) {
	s := l.by[id]
	if s == nil {
		s = &scenarioLog{started: l.last}
		l.by[id] = s
	}
	s.runs = append(s.runs, rr)
	s.finished, l.last = now, now
}

// scenarioChecks are a scenario's named checks: each check of each run, held, broken or not checkable, as the run's
// reasons name them; the timeout as its own check. Without per-run outcomes, one check carries the pass list's verdict.
func scenarioChecks(sc runner.Scenario, parsed bool, runs []runner.RunResult, verdict string) []claimrecord.NamedCheck {
	if !parsed || len(runs) == 0 || len(sc.Checks) == 0 {
		return []claimrecord.NamedCheck{{Name: "scenario " + sc.ID + " (the pass list's verdict; no per-check outcome on record)", Verdict: verdict}}
	}
	var out []claimrecord.NamedCheck
	for i, rr := range runs {
		matched := false
		for _, c := range sc.Checks {
			v := "held"
			for _, w := range rr.Why {
				if strings.HasPrefix(w, c.Text+": not checkable: ") {
					v = "not checkable"
					break
				}
				if strings.HasPrefix(w, c.Text+": ") {
					v = "broken"
				}
			}
			if v != "held" {
				matched = true
			}
			out = append(out, claimrecord.NamedCheck{Name: fmt.Sprintf("run %d: %s", i+1, c.Text), Verdict: v})
		}
		harness := rr.Status == runner.NotCheckable && !matched
		if harness {
			// the harness failed before any check could be read: none of them held
			for j := len(out) - len(sc.Checks); j < len(out); j++ {
				out[j].Verdict = "not checkable"
			}
		}
		if sc.Timeout > 0 {
			v := "held"
			for _, w := range rr.Why {
				if strings.HasPrefix(w, "the agent ran past the scenario's timeout") {
					v = "broken"
				}
			}
			if harness {
				v = "not checkable"
			}
			out = append(out, claimrecord.NamedCheck{Name: fmt.Sprintf("run %d: within the timeout of %s", i+1, sc.Timeout), Verdict: v})
		}
		// a broken run whose reason names no check: the break gets a named check of its own, so the
		// named checks never all read held for a run that broke
		if rr.Status == runner.Broken {
			n := 0
			for _, w := range rr.Why {
				if namesACheck(sc, w) || strings.HasPrefix(w, "the agent ran past the scenario's timeout") {
					continue
				}
				n++
				out = append(out, claimrecord.NamedCheck{Name: fmt.Sprintf("run %d: other %d: %s", i+1, n, shortReason(w)), Verdict: "broken"})
			}
		}
	}
	return out
}

func namesACheck(sc runner.Scenario, why string) bool {
	for _, c := range sc.Checks {
		if strings.HasPrefix(why, c.Text+": ") {
			return true
		}
	}
	return false
}

func shortReason(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 120 {
		return string(r[:120]) + "…"
	}
	return s
}

var verdictWord = map[string]string{passlist.Pass: "held", passlist.Fail: "broken", passlist.HarnessError: "not checkable"}

// recordPart is one scenario's run part, in the set's order.
type recordPart struct {
	ID   string
	Part claimrecord.RunPart
}

// runRecordsIn is what the runner's run records are made of.
type runRecordsIn struct {
	req          runset.Request
	order        []string
	files        map[string][]byte
	results      []passlist.Result
	logs         *runLogs
	key          passlist.Key
	passList     []byte // the signed pass list: an artefact of every scenario's run
	keep         bool   // the organisation keeps bytes: the artefacts go in the run bundle
	agentVersion string
	now          time.Time
}

// runRecords writes one run part per scenario (SPEC 13: three claims, the artefacts by hash, signed by this machine's
// enrolled key). A scenario whose record cannot be made (an image-only system under test has no commit for C-003 to
// name) is skipped and said.
func runRecords(in runRecordsIn) ([]recordPart, []string) {
	var parts []recordPart
	var notes []string
	if in.req.SUT.Repository == "" || len(in.req.SUT.Commit) < 7 {
		return parts, []string{"no run records: the system under test names no repository and commit, and a record's C-003 names the commit"}
	}
	byID := map[string]passlist.Result{}
	for _, r := range in.results {
		byID[r.Scenario] = r
	}
	env, _ := json.MarshalIndent(map[string]any{"kind": "onedroid-runner", "machine_id": in.key.MachineID, "driver": "claude -p",
		"agent_version": in.agentVersion, "kit_version": kitVersion(), "runs_per_scenario": in.req.Runs, "request_id": in.req.RequestID}, "", "  ")
	env = append(env, '\n')
	runnerID := "onedroid-" + in.key.MachineID
	v, c, _ := buildInfo(version, commit, date, debug.ReadBuildInfo)
	for _, name := range in.order {
		sc, bad := runner.ParseScenario(in.files[name])
		parsed := len(bad) == 0
		if !parsed {
			sc = runner.Scenario{ID: strings.TrimSuffix(name, filepath.Ext(name))}
		}
		res, ok := byID[sc.ID]
		if !ok {
			notes = append(notes, fmt.Sprintf("%s: no pass-list line, no run record", sc.ID))
			continue
		}
		lg := in.logs.by[sc.ID]
		if lg == nil {
			lg = &scenarioLog{started: in.logs.last, finished: in.now}
		}
		dur := lg.finished.Sub(lg.started)
		result, _ := json.Marshal(claimrecord.TestResult{Format: claimrecord.ResultFormat, Verdict: res.Verdict, DurationMS: dur.Milliseconds(),
			Checks: scenarioChecks(sc, parsed, lg.runs, res.Verdict)})
		scName := name
		if !claimrecord.ValidArtefactName(scName) {
			scName = "scenario.md"
		}
		loc := claimrecord.Locator{HeldBy: "subject-org", Where: fmt.Sprintf("runner %s: runs/%s.records/%s/artefacts/ in the kit's plane folder", runnerID, in.req.RequestID, safeFolder(sc.ID)),
			Note: "the organisation does not keep bytes: the runner machine holds the artefacts"}
		if in.keep {
			loc = claimrecord.Locator{HeldBy: "fleet", Where: fmt.Sprintf("the run bundle of request %s, records/%s/artefacts/", in.req.RequestID, safeFolder(sc.ID)),
				Note: "the organisation keeps bytes: the artefacts are in the run bundle at the centre"}
		}
		scope := fmt.Sprintf("At commit %s of %s, scenario %s %s in %s run(s) on runner %s (driver claude -p); a smoke test on one machine, not a certificate.",
			in.req.SUT.Commit, in.req.SUT.Repository, sc.ID, verdictWord[res.Verdict], res.KOfN, runnerID)
		p, err := claimrecord.BuildRun(claimrecord.RunInput{
			Subject: claimrecord.RunSubject{ScenarioID: sc.ID, Repository: in.req.SUT.Repository, Commit: in.req.SUT.Commit, ImageDigest: in.req.SUT.ImageDigest,
				EnvironmentName: "runner-" + in.key.MachineID, RunnerID: runnerID, MachineID: in.key.MachineID, StartedAt: lg.started, FinishedAt: lg.finished},
			Scenario: claimrecord.Artefact{Name: scName, Data: in.files[name]}, Environment: claimrecord.Artefact{Name: "environment.json", Data: env},
			Result: claimrecord.Artefact{Name: "result.json", Data: append(result, '\n')}, Logs: []claimrecord.Artefact{{Name: "passlist.json", Data: in.passList}},
			Scope: scope, Locator: loc, Auditor: claimrecord.Ed25519Signer(runnerID, in.key.Private()),
			Recorder: fmt.Sprintf("onedroid-indie %s (%s)", v, c), Now: in.now})
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: no run record: %v", sc.ID, err))
			continue
		}
		parts = append(parts, recordPart{ID: sc.ID, Part: p})
	}
	return parts, notes
}

// wireRecord is a run part as the plane gets it: claims and hashes, no artefact bytes.
func wireRecord(id string, p claimrecord.RunPart) (plane.RunRecord, error) {
	mj, err := json.Marshal(p.Meta)
	if err != nil {
		return plane.RunRecord{}, err
	}
	return plane.RunRecord{Scenario: id, RunPart: mj, Audit: string(p.Audit), AuditSig: string(p.AuditSig)}, nil
}
