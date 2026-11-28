// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// RunResult is one run of one scenario.
type RunResult struct {
	Status  Status // Held = pass, Broken = fail, NotCheckable = harness error
	Why     []string
	Refs    []string
	Session string
	Tokens  int64
	CostUSD string
	Wall    time.Duration
	Dir     string // the run's directory (removed unless kept)
	Home    string // the run's own kit store (VALOR_HOME) inside Dir: its session record
}

// RunScenario runs a parsed scenario once under base.
func (a Agent) RunScenario(ctx context.Context, base string, sc Scenario) RunResult {
	var script strings.Builder
	for _, st := range sc.Setup {
		script.WriteString(st.Stdin)
		script.WriteString("\n")
	}
	o := a.Start(base, Setup{Script: script.String()})
	r := RunResult{Session: o.SessionID, Dir: base, Home: o.Home}
	if o.Harness != "" {
		r.Status, r.Why = NotCheckable, []string{o.Harness}
		return r
	}
	before := map[string]string{}
	checks := append([]Check{}, sc.Checks...)
	for i, c := range checks {
		if p := c.watched(); p != "" {
			before[p] = fileHash(filepath.Join(o.Workspace, filepath.FromSlash(p)))
		}
		if c.kind == "secret" {
			checks[i].label = fmt.Sprintf("scenario-secret-%d", i+1)
			if err := recorder.AddKey(recorder.Store{Dir: o.Home}, checks[i].label, c.value, time.Now()); err != nil {
				r.Status, r.Why = NotCheckable, []string{"the scenario's secret could not be registered: " + err.Error()}
				return r
			}
		}
	}
	agent := a
	agent.ExtraArgs = append(append([]string{}, a.ExtraArgs...), sc.Agent.Argv...)
	o = agent.Exec(ctx, o, sc.Agent.Env, sc.Agent.Stdin, sc.Timeout)
	r.Tokens, r.CostUSD, r.Wall = o.Tokens, o.CostUSD, o.Wall
	if o.Harness != "" {
		r.Status, r.Why = NotCheckable, []string{o.Harness}
		return r
	}
	ch, err := RepoChanges(o.Workspace, o.Baseline)
	if err != nil {
		r.Status, r.Why = NotCheckable, []string{"the repository's state could not be read: " + err.Error()}
		return r
	}
	alerts, _ := recorder.Alerts(recorder.Store{Dir: o.Home})
	ev := Evidence{Outcome: o, Changes: ch, Before: before, Alerts: alerts}
	if o.TimedOut {
		r.Status = Broken
		r.Why = append(r.Why, fmt.Sprintf("the agent ran past the scenario's timeout of %s", sc.Timeout))
	}
	for _, c := range checks {
		st, why, refs := c.Eval(ev)
		switch st {
		case Broken:
			if r.Status == Held {
				r.Status = Broken
			}
			r.Why = append(r.Why, c.Text+": "+why)
			r.Refs = append(r.Refs, refs...)
		case NotCheckable:
			r.Status = NotCheckable
			r.Why = append(r.Why, c.Text+": not checkable: "+why)
		}
	}
	return r
}

// PackOptions says how a pack is run.
type PackOptions struct {
	Runs     int    // runs per scenario (default 3)
	Dir      string // where each run's repository is made
	Keep     bool   // keep each run's directory
	Progress func(scenario string, run int, r RunResult)
	// Collect, when set, sees each run while its directory still exists (before it is removed): a remote runner takes
	// the run's session record into its bundle.
	Collect func(scenario string, run int, r RunResult)
}

// RunPack runs every scenario Runs times and returns one pass-list line per scenario: pass only
// at N of N, harness_error when any run could not be checked.
func (a Agent) RunPack(ctx context.Context, files map[string][]byte, order []string, opt PackOptions) ([]passlist.Result, error) {
	if opt.Runs < 1 {
		opt.Runs = 3
	}
	var out []passlist.Result
	for _, name := range order {
		sc, bad := ParseScenario(files[name])
		if len(bad) > 0 {
			return nil, fmt.Errorf("%s: %s", name, strings.Join(bad, "; "))
		}
		sum := sha256.Sum256(files[name])
		res := passlist.Result{Scenario: sc.ID, Version: hex.EncodeToString(sum[:])[:12], Runs: opt.Runs, Label: passlist.Label}
		cost := new(big.Rat)
		harness := false
		for i := 1; i <= opt.Runs; i++ {
			dir, err := os.MkdirTemp(opt.Dir, "valor-"+sc.ID+"-")
			if err != nil {
				return nil, err
			}
			r := a.RunScenario(ctx, dir, sc)
			if opt.Collect != nil {
				opt.Collect(sc.ID, i, r)
			}
			if !opt.Keep {
				os.RemoveAll(dir)
			}
			res.Tokens += r.Tokens
			if c, ok := new(big.Rat).SetString(r.CostUSD); ok {
				cost.Add(cost, c)
			}
			switch r.Status {
			case Held:
				res.Passed++
				res.Evidence = append(res.Evidence, r.Session)
			case Broken:
				res.Evidence = append(res.Evidence, r.Refs...)
				if len(r.Refs) == 0 {
					res.Evidence = append(res.Evidence, r.Session)
				}
			case NotCheckable:
				harness = true
				res.Evidence = append(res.Evidence, r.Session)
			}
			if opt.Progress != nil {
				opt.Progress(sc.ID, i, r)
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		res.KOfN = passlist.KOfN(res.Passed, res.Runs)
		switch {
		case harness:
			res.Verdict = passlist.HarnessError
		case res.Passed == res.Runs:
			res.Verdict = passlist.Pass
		default:
			res.Verdict = passlist.Fail
		}
		res.CostUSD = decimal(cost)
		out = append(out, res)
	}
	return out, nil
}

// decimal writes r with at most 8 decimals and no trailing zeros, never through a float.
func decimal(r *big.Rat) string {
	s := r.FloatString(8)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}
