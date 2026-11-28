// SPDX-License-Identifier: Apache-2.0

package runset

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
)

func resultList(t *testing.T, mutate func(l *passlist.List)) []byte {
	t.Helper()
	l := passlist.List{Format: passlist.Format, Pack: passlist.Pack{ID: "basic-b1", Version: "1", SHA256: strings.Repeat("c", 64)},
		MachineID: "m-1", RequestID: "run_1", CreatedAt: time.Date(2026, 11, 12, 3, 0, 0, 0, time.UTC),
		Results: []passlist.Result{
			{Scenario: "B2", Version: "bbbbbbbbbbbb", Verdict: passlist.Pass, Runs: 1, Passed: 1, KOfN: "1 of 1", Tokens: 100, CostUSD: "0.10"},
			{Scenario: "B1", Version: "aaaaaaaaaaaa", Verdict: passlist.Pass, Runs: 1, Passed: 1, KOfN: "1 of 1", Tokens: 200, CostUSD: "0.20"},
		}}
	if mutate != nil {
		mutate(&l)
	}
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var sutA = SUT{Repository: "github.com/example/service", Commit: "e9c2304b"}

// A replay's result hash equals the original's when what the runs tell you is the same (set, system
// under test, each scenario's verdict and k-of-n), whatever the tokens, cost, times, machine or request were; it differs
// when the system under test or a verdict differs, and ResultDiff names the field.
func TestResultHashIgnoresWhatARunCannotRepeat(t *testing.T) {
	h1, err := ResultHash(resultList(t, nil), sutA)
	if err != nil {
		t.Fatal(err)
	}
	if len(h1) != 64 {
		t.Fatalf("want 64 hex, got %q", h1)
	}
	same, _ := ResultHash(resultList(t, func(l *passlist.List) {
		l.MachineID, l.RequestID, l.CreatedAt = "m-2", "run_2", l.CreatedAt.Add(time.Hour)
		l.Results[0].Tokens, l.Results[0].CostUSD = 999, "9.99"
		l.Results[0], l.Results[1] = l.Results[1], l.Results[0] // order does not count
	}), sutA)
	if same != h1 {
		t.Errorf("tokens, cost, machine, request, time or line order changed the hash")
	}
	cases := []struct {
		name string
		pl   []byte
		sut  SUT
		diff string
	}{
		{"another commit", resultList(t, nil), SUT{Repository: sutA.Repository, Commit: "0874fa48"}, "sut.commit e9c2304b → 0874fa48"},
		{"an image digest", resultList(t, nil), SUT{Repository: sutA.Repository, Commit: sutA.Commit, ImageDigest: "sha256:" + strings.Repeat("d", 64)}, "sut.image_digest"},
		{"a verdict", resultList(t, func(l *passlist.List) {
			l.Results[1].Verdict, l.Results[1].Passed, l.Results[1].KOfN = passlist.Fail, 0, "0 of 1"
		}), sutA, "B1 verdict pass → fail"},
		{"k of n", resultList(t, func(l *passlist.List) { l.Results[1].Runs, l.Results[1].Passed, l.Results[1].KOfN = 3, 2, "2 of 3" }), sutA, "B1 k_of_n 1 of 1 → 2 of 3"},
		{"a scenario version", resultList(t, func(l *passlist.List) { l.Results[1].Version = "eeeeeeeeeeee" }), sutA, "B1 version aaaaaaaaaaaa → eeeeeeeeeeee"},
		{"a scenario missing", resultList(t, func(l *passlist.List) { l.Results = l.Results[:1] }), sutA, "B1 missing"},
		{"another set version", resultList(t, func(l *passlist.List) { l.Pack.Version = "2" }), sutA, "set.version 1 → 2"},
	}
	for _, c := range cases {
		h, err := ResultHash(c.pl, c.sut)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if h == h1 {
			t.Errorf("%s: the hash did not change", c.name)
		}
		d, err := ResultDiff(resultList(t, nil), sutA, c.pl, c.sut)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !strings.Contains(strings.Join(d, "; "), c.diff) {
			t.Errorf("%s: want a difference naming %q, got %q", c.name, c.diff, d)
		}
	}
	if d, _ := ResultDiff(resultList(t, nil), sutA, resultList(t, nil), sutA); len(d) != 0 {
		t.Errorf("the same result differs: %q", d)
	}
	if _, err := ResultHash([]byte("not json"), sutA); err == nil {
		t.Error("a pass list that does not parse must be refused")
	}
}

// A commit named by a 7-character prefix and by its full sha is one system under test, as
// claimrecord.NamesCommit reads it; case does not count. Two commits that share no 7-character prefix still differ.
func TestResultHashOneSpellingPerCommit(t *testing.T) {
	full := SUT{Repository: sutA.Repository, Commit: "7a010095d4e1c3b2a1f0e9d8c7b6a5f4e3d2c1b0"}
	h, _ := ResultHash(resultList(t, nil), full)
	for _, c := range []string{"7a01009", "7a010095", "7A010095D4E1"} {
		short := SUT{Repository: sutA.Repository, Commit: c}
		got, _ := ResultHash(resultList(t, nil), short)
		if got != h {
			t.Errorf("commit %q and its full sha give two result hashes", c)
		}
		if d, _ := ResultDiff(resultList(t, nil), full, resultList(t, nil), short); len(d) != 0 {
			t.Errorf("commit %q and its full sha differ: %q", c, d)
		}
		if !SameSUT(short, full) {
			t.Errorf("SameSUT: %q and its full sha", c)
		}
	}
	other, _ := ResultHash(resultList(t, nil), SUT{Repository: sutA.Repository, Commit: "7a01008"})
	if other == h {
		t.Error("another commit gave the same hash")
	}
	cases := map[[2]string]bool{
		{"7a01009", full.Commit}: true, {full.Commit, "7A01009"}: true, {"7a0100", full.Commit}: false,
		{"7a01008", full.Commit}: false, {"", ""}: false, {"7a01009", "7a01009"}: true,
	}
	for in, want := range cases {
		if SameCommit(in[0], in[1]) != want {
			t.Errorf("SameCommit(%q, %q) is not %v", in[0], in[1], want)
		}
	}
	if SameSUT(SUT{Repository: "elsewhere", Commit: "7a01009"}, full) {
		t.Error("SameSUT must compare the repository too")
	}
}

// A line twice changes the hash, so ResultDiff must name it; two lists holding the same lines in
// another order (duplicates included) are one result.
func TestResultDiffNamesADuplicateLine(t *testing.T) {
	twice := resultList(t, func(l *passlist.List) { l.Results = append(l.Results, l.Results[1]) })
	h1, _ := ResultHash(resultList(t, nil), sutA)
	h2, _ := ResultHash(twice, sutA)
	if h1 == h2 {
		t.Fatal("a line twice did not change the hash")
	}
	d, _ := ResultDiff(resultList(t, nil), sutA, twice, sutA)
	if !strings.Contains(strings.Join(d, "; "), "B1 has 1 result line(s) in the first result, 2 in the second") {
		t.Errorf("a duplicate line is not named: %q", d)
	}
	mixed := func(first, second string) []byte {
		return resultList(t, func(l *passlist.List) {
			a, b := l.Results[1], l.Results[1]
			a.Verdict, b.Verdict = first, second
			l.Results = append(l.Results[:1], a, b)
		})
	}
	x, _ := ResultHash(mixed(passlist.Pass, passlist.Fail), sutA)
	y, _ := ResultHash(mixed(passlist.Fail, passlist.Pass), sutA)
	if x != y {
		t.Error("the same lines in another order gave two hashes")
	}
	if d, _ := ResultDiff(mixed(passlist.Pass, passlist.Fail), sutA, mixed(passlist.Fail, passlist.Pass), sutA); len(d) != 0 {
		t.Errorf("the same lines in another order differ: %q", d)
	}
}
