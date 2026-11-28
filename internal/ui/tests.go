// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/report"
)

type resultRow struct {
	Scenario, Version, Verdict, KOfN, Tokens, Cost, Label string
}

type listRow struct {
	File, Source, Created, Pack, Kit, Agent, Machine, Request string
	OK                                                        bool
	OwnKey                                                    bool
	Problems                                                  []string
	Results                                                   []resultRow
}

type runRow struct {
	Dir, Scenario, Repo, Commit, Started, Finished, Verdict, Signer string
	Checks                                                          []checkRow
	Problem                                                         string
}

type checkRow struct {
	Name, Verdict string
	Broken        bool
}

type testsView struct {
	Lists []listRow
	Runs  []runRow
}

// maxRunFile bounds a run record's file read for display.
const maxRunFile = 1 << 20

// tests fills the Tests page: the signed pass lists the home holds (the copies `onedroid test`
// keeps, and the runner's) each verified offline on every request, and the runner's run records.
// It reads only; it never makes a signing key.
func (sv *Server) tests(p *page, hide func(string) string) {
	home := sv.store.Dir
	for _, s := range passlist.Saved(home, passlist.PublicOf(home)) {
		l := s.Report.List
		row := listRow{File: s.Path, Source: s.Source, OK: s.Report.OK, OwnKey: s.OwnKey, Agent: hide(l.AgentVersion), Kit: hide(l.KitVersion),
			Machine: hide(l.MachineID), Request: hide(l.RequestID), Pack: hide(l.Pack.ID)}
		if l.Pack.Version != "" {
			row.Pack += " v" + hide(l.Pack.Version)
		}
		row.Created = local(s.Created)
		for _, pr := range s.Report.Problems {
			row.Problems = append(row.Problems, hide(pr))
		}
		for _, r := range l.Results {
			row.Results = append(row.Results, resultRow{Scenario: hide(r.Scenario), Version: hide(r.Version), Verdict: hide(r.Verdict), KOfN: hide(r.KOfN),
				Tokens: report.Tokens(r.Tokens), Cost: "$" + hide(r.CostUSD), Label: hide(r.Label)})
		}
		p.Tests.Lists = append(p.Tests.Lists, row)
	}
	p.Tests.Runs = runRecords(home, hide)
}

// runRecords reads the run records the runner keeps under plane/runs/<request>.records/<scenario>/.
// (`onedroid record run` writes only to its --out folder, so those are not listed.)
func runRecords(home string, hide func(string) string) []runRow {
	dirs, _ := filepath.Glob(filepath.Join(home, "plane", "runs", "*.records", "*"))
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	var out []runRow
	for _, d := range dirs {
		fi, err := os.Lstat(filepath.Join(d, "run.json"))
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		row := runRow{Dir: d}
		raw, err := readSmall(filepath.Join(d, "run.json"))
		var m claimrecord.RunMeta
		if err == nil {
			err = json.Unmarshal(raw, &m)
		}
		if err != nil {
			row.Problem = "run.json could not be read: " + hide(err.Error())
			out = append(out, row)
			continue
		}
		row.Scenario = hide(m.Subject.Scenario.ID)
		row.Repo = hide(m.Subject.SystemUnderTest.Repository)
		row.Commit = hide(short12(m.Subject.SystemUnderTest.Commit))
		row.Started, row.Finished = hide(m.Subject.StartedAt), hide(m.Subject.FinishedAt)
		row.Signer = "unsigned"
		if m.Auditor != nil {
			row.Signer = "signed as " + hide(m.Auditor.Name) + " (" + hide(m.Auditor.KeyID) + ")"
		}
		if rb, err := readSmall(filepath.Join(d, "artefacts", "result.json")); err != nil {
			row.Problem = "the result artefact is not on this machine"
		} else if res, err := claimrecord.ParseResult(rb); err != nil {
			row.Problem = "the result artefact: " + hide(err.Error())
		} else {
			row.Verdict = hide(res.Verdict)
			for _, c := range res.Checks {
				row.Checks = append(row.Checks, checkRow{Name: hide(c.Name), Verdict: hide(c.Verdict), Broken: c.Verdict != "held"})
			}
		}
		out = append(out, row)
	}
	return out
}

func short12(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func readSmall(p string) ([]byte, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxRunFile {
		return nil, os.ErrInvalid
	}
	return os.ReadFile(p)
}
