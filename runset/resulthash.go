// SPDX-License-Identifier: Apache-2.0

package runset

// resulthash.go — the result hash a replay is compared by. An agent's runs are never
// byte-identical, so the hash covers what a run tells you and nothing a run cannot repeat: the set (id, version, digest),
// the system under test, and per scenario its version, verdict and k-of-n. Tokens, cost, times, the machine, the request
// and the signature are left out, and the lines are sorted, so the plane and the kit compute the same bytes.
//
// Format 2: the commit is written as its first 7 characters, lowercased (the
// prefix rule of claimrecord.NamesCommit), so a short and a full spelling of one commit are one result; the lines sort
// on every field, so the same lines in another order (a duplicate included) are one result.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
)

// ResultHashFormat names the canonical bytes ResultHash hashes; a change to them is a new format.
const ResultHashFormat = "onedroid-result-hash/2"

// CommitPrefix is how many characters of a commit name it (SPEC 13, claimrecord.NamesCommit).
const CommitPrefix = 7

// SameCommit reports whether a and b name one commit: both at least CommitPrefix characters, and one a prefix of the
// other, case-insensitive.
func SameCommit(a, b string) bool {
	if len(a) < CommitPrefix || len(b) < CommitPrefix {
		return false
	}
	a, b = strings.ToLower(a), strings.ToLower(b)
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

// SameSUT reports whether a and b are one system under test: the same repository and image digest, and commits that are
// both empty or SameCommit.
func SameSUT(a, b SUT) bool {
	if a.Repository != b.Repository || a.ImageDigest != b.ImageDigest {
		return false
	}
	if a.Commit == "" || b.Commit == "" {
		return a.Commit == b.Commit
	}
	return SameCommit(a.Commit, b.Commit)
}

// canonicalCommit is the one spelling the hash writes.
func canonicalCommit(c string) string {
	c = strings.ToLower(c)
	if len(c) > CommitPrefix {
		c = c[:CommitPrefix]
	}
	return c
}

type resultSet struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

type resultLine struct {
	Scenario string `json:"scenario"`
	Version  string `json:"version"`
	Verdict  string `json:"verdict"`
	KOfN     string `json:"k_of_n"`
}

func (l resultLine) less(m resultLine) bool {
	switch {
	case l.Scenario != m.Scenario:
		return l.Scenario < m.Scenario
	case l.Version != m.Version:
		return l.Version < m.Version
	case l.Verdict != m.Verdict:
		return l.Verdict < m.Verdict
	}
	return l.KOfN < m.KOfN
}

type canonicalResult struct {
	Format  string       `json:"format"`
	Set     resultSet    `json:"set"`
	SUT     SUT          `json:"sut"`
	Results []resultLine `json:"results"`
}

func canonicalOf(passList []byte, sut SUT) (canonicalResult, error) {
	var l passlist.List
	if err := json.Unmarshal(passList, &l); err != nil {
		return canonicalResult{}, fmt.Errorf("the pass list: %v", err)
	}
	sut.Commit = canonicalCommit(sut.Commit)
	c := canonicalResult{Format: ResultHashFormat, Set: resultSet{ID: l.Pack.ID, Version: l.Pack.Version, SHA256: l.Pack.SHA256}, SUT: sut}
	for _, r := range l.Results {
		c.Results = append(c.Results, resultLine{Scenario: r.Scenario, Version: r.Version, Verdict: r.Verdict, KOfN: r.KOfN})
	}
	sort.Slice(c.Results, func(i, j int) bool { return c.Results[i].less(c.Results[j]) })
	return c, nil
}

// ResultHash is the sha256 (hex) of a pass list's canonical result against the system under test it was run for. The
// caller verifies the pass list's signature first; this only reads it.
func ResultHash(passList []byte, sut SUT) (string, error) {
	c, err := canonicalOf(passList, sut)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return SHA256(b), nil
}

// ResultDiff names every field in which two results differ, as "<field> <a> → <b>" (empty: the same result hash). The
// commits are shown as given; they differ only when SameCommit says so.
func ResultDiff(aList []byte, aSUT SUT, bList []byte, bSUT SUT) ([]string, error) {
	a, err := canonicalOf(aList, aSUT)
	if err != nil {
		return nil, err
	}
	b, err := canonicalOf(bList, bSUT)
	if err != nil {
		return nil, err
	}
	var d []string
	field := func(name, x, y string) {
		if x != y {
			d = append(d, fmt.Sprintf("%s %s → %s", name, show(x), show(y)))
		}
	}
	field("set.id", a.Set.ID, b.Set.ID)
	field("set.version", a.Set.Version, b.Set.Version)
	field("set.sha256", a.Set.SHA256, b.Set.SHA256)
	field("sut.repository", a.SUT.Repository, b.SUT.Repository)
	if a.SUT.Commit != b.SUT.Commit {
		field("sut.commit", aSUT.Commit, bSUT.Commit)
	}
	field("sut.image_digest", a.SUT.ImageDigest, b.SUT.ImageDigest)
	byID := func(ls []resultLine) map[string][]resultLine {
		m := map[string][]resultLine{}
		for _, l := range ls { // sorted, so each scenario's lines are in canonical order
			m[l.Scenario] = append(m[l.Scenario], l)
		}
		return m
	}
	am, bm := byID(a.Results), byID(b.Results)
	var ids []string
	for id := range am {
		ids = append(ids, id)
	}
	for id := range bm {
		if _, ok := am[id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		x, y := am[id], bm[id]
		switch {
		case len(y) == 0:
			d = append(d, id+" missing from the second result")
		case len(x) == 0:
			d = append(d, id+" missing from the first result")
		case len(x) != len(y):
			d = append(d, fmt.Sprintf("%s has %d result line(s) in the first result, %d in the second", id, len(x), len(y)))
		default:
			for n := range x {
				name := id
				if len(x) > 1 {
					name = fmt.Sprintf("%s (line %d of %d)", id, n+1, len(x))
				}
				field(name+" version", x[n].Version, y[n].Version)
				field(name+" verdict", x[n].Verdict, y[n].Verdict)
				field(name+" k_of_n", x[n].KOfN, y[n].KOfN)
			}
		}
	}
	return d, nil
}

func show(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}
