// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"

	"github.com/OneDro1d/onedroid-indie/internal/prices"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/report"
)

// costRow is one group of a cost table, ready to draw.
type costRow struct {
	Name, Label                    string
	In, Out, CacheRead, CacheWrite string
	USD                            string
	Lines                          int
	Unpriced                       bool
}

type costTable struct {
	Rows  []costRow
	Total string
}

// costView is the Costs page: per day and per session from the recorded sessions' transcripts
// (estimates), per repo and per commit from the commits' 'Valor:' lines.
type costView struct {
	Day, Session, Repo, Commit costTable
	Notes                      []string
	Repos                      []string
	PricesOf                   string
	Basis, ValorBasis          string
	NoRepos                    bool
}

func costRows(gs []report.Group) []costRow {
	out := make([]costRow, 0, len(gs))
	for _, g := range gs {
		k := g.Tokens
		out = append(out, costRow{Name: g.Name, Label: g.Label, In: report.Tokens(k.Input), Out: report.Tokens(k.Output),
			CacheRead: report.Tokens(k.CacheRead), CacheWrite: report.Tokens(k.CacheWrite()), USD: report.USD(g), Lines: g.Lines, Unpriced: g.Unpriced})
	}
	return out
}

// costs fills the Costs page. It reads the transcripts of the recorded sessions and the commits of
// the named repositories afresh on every request, and writes nothing.
func (sv *Server) costs(p *page, list []recorder.Session) {
	pl := prices.Default()
	cv := &p.Cost
	ids := make([]string, 0, len(list))
	for _, s := range list {
		ids = append(ids, s.ID)
	}
	var roots []string
	if sv.roots != nil {
		roots = sv.roots()
	}
	u := report.ReadUsage(ids, roots, pl)
	day, _ := u.Breakdown("day")
	cv.Day = costTable{Rows: costRows(day.Groups), Total: report.USD(u.Total)}
	cv.Session = costTable{Rows: costRows(u.BySession()), Total: report.USD(u.Total)}
	cv.Notes = append(cv.Notes, day.Notes...)
	cv.PricesOf, cv.Basis = pl.Latest(), day.Basis

	cv.Repos = sv.repos
	if len(sv.repos) == 0 {
		cv.NoRepos = true
		return
	}
	var commits []report.Commit
	for _, r := range sv.repos {
		cs, err := report.FromGit(r, "HEAD")
		if err != nil {
			p.Warnings = append(p.Warnings, fmt.Sprintf("The commits of %s could not be read: %v", r, err))
			continue
		}
		for i := range cs {
			cs[i].Repo = r
		}
		commits = append(commits, cs...)
	}
	rep := report.Build(commits, pl, "")
	rb, _ := rep.Breakdown("repo")
	cb, _ := rep.Breakdown("commit")
	cv.Repo = costTable{Rows: costRows(rb.Groups), Total: report.USD(rep.Total)}
	cv.Commit = costTable{Rows: costRows(cb.Groups), Total: report.USD(rep.Total)}
	cv.ValorBasis = cb.Basis
	cv.Notes = append(cv.Notes, cb.Notes...)
}
