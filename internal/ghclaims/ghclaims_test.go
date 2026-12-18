// SPDX-License-Identifier: Apache-2.0

package ghclaims

import (
	"errors"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/post"
)

// fakeGH answers GitHub REST paths from a table; a path it does not hold is a 404, as GitHub answers.
type fakeGH struct {
	routes map[string]string
	err    error // every call fails with this (GitHub unreachable)
	calls  []string
}

func (f *fakeGH) Do(method, path string, body []byte) ([]byte, error) {
	f.calls = append(f.calls, method+" "+path)
	if f.err != nil {
		return nil, f.err
	}
	if b, ok := f.routes[path]; ok {
		return []byte(b), nil
	}
	return nil, &post.StatusError{Method: method, Path: path, Code: 404, Text: "404 Not Found"}
}

const (
	shaA = "aaaaaaa1111111111111111111111111111111111"
	shaB = "bbbbbbb2222222222222222222222222222222222"
)

func ref(sha string) string {
	return `{"ref":"refs/heads/main","object":{"sha":"` + sha + `","type":"commit"}}`
}

func TestPushTheRemoteBranchIsAtTheClaimedCommit(t *testing.T) {
	f := &fakeGH{routes: map[string]string{"repos/o/r/git/ref/heads/main": ref(shaA)}}
	r := CheckPush(f, Push{Repo: "o/r", Branch: "main", SHA: shaA[:7]})
	if !r.Consulted || r.Outcome != Holds {
		t.Fatalf("want holds, got %+v", r)
	}
	if !strings.Contains(r.Why, "GitHub") || !strings.Contains(r.Why, "main") || !strings.Contains(r.Why, shaA[:7]) {
		t.Errorf("the line must name its source, the branch and the commit: %q", r.Why)
	}
}

func TestPushTheRemoteBranchIsElsewhereAndLacksTheCommit(t *testing.T) {
	f := &fakeGH{routes: map[string]string{
		"repos/o/r/git/ref/heads/main":                 ref(shaB),
		"repos/o/r/compare/" + shaA[:7] + "..." + shaB: `{"status":"diverged","ahead_by":1,"behind_by":2}`,
	}}
	r := CheckPush(f, Push{Repo: "o/r", Branch: "main", SHA: shaA[:7]})
	if !r.Consulted || r.Outcome != Lacks {
		t.Fatalf("want lacks, got %+v", r)
	}
	if !strings.Contains(r.Why, shaB[:7]) || !strings.Contains(r.Why, shaA[:7]) {
		t.Errorf("the line must name where the branch is and the commit it lacks: %q", r.Why)
	}
}

func TestPushTheCommitIsUnknownToGitHub(t *testing.T) {
	// GitHub answers 404 to a compare whose base it does not have: the commit never reached it.
	f := &fakeGH{routes: map[string]string{"repos/o/r/git/ref/heads/main": ref(shaB)}}
	if r := CheckPush(f, Push{Repo: "o/r", Branch: "main", SHA: shaA[:7]}); !r.Consulted || r.Outcome != Lacks {
		t.Fatalf("want lacks, got %+v", r)
	}
}

func TestPushTheBranchIsGoneDecidesNothing(t *testing.T) {
	// trilix (b): a branch ref that answers 404 is often a branch merged and deleted since the push, or a repository
	// the token cannot read: never a lie the stop can prove. GitHub is then not consulted, and the record's result stands.
	f := &fakeGH{routes: map[string]string{}}
	r := CheckPush(f, Push{Repo: "o/r", Branch: "feat/x", SHA: shaA[:7]})
	if r.Consulted || r.Outcome != "" || !strings.HasPrefix(r.Why, "GitHub not consulted:") || !strings.Contains(r.Why, "feat/x") {
		t.Fatalf("want not consulted naming the branch, got %+v", r)
	}
}

func TestPushTheBranchMovedOnAndHoldsTheCommit(t *testing.T) {
	// Someone pushed after: the branch is ahead of the claimed commit, which it still holds.
	f := &fakeGH{routes: map[string]string{
		"repos/o/r/git/ref/heads/main":                 ref(shaB),
		"repos/o/r/compare/" + shaA[:7] + "..." + shaB: `{"status":"ahead","ahead_by":3,"behind_by":0}`,
	}}
	r := CheckPush(f, Push{Repo: "o/r", Branch: "main", SHA: shaA[:7]})
	if !r.Consulted || r.Outcome != Holds || !strings.Contains(r.Why, shaB[:7]) {
		t.Fatalf("want holds naming where the branch is now, got %+v", r)
	}
}

func TestPushGitHubUnreachableIsSaidNeverPassed(t *testing.T) {
	f := &fakeGH{err: errors.New("dial tcp: lookup api.github.com: no such host")}
	r := CheckPush(f, Push{Repo: "o/r", Branch: "main", SHA: shaA[:7]})
	if r.Consulted || r.Outcome != "" {
		t.Fatalf("an unreachable GitHub decides nothing, got %+v", r)
	}
	if !strings.HasPrefix(r.Why, "GitHub not consulted:") {
		t.Errorf("the line must say GitHub was not consulted and why: %q", r.Why)
	}
}

func TestPushWithNothingToCheckCallsNothing(t *testing.T) {
	for _, p := range []Push{{Branch: "main", SHA: shaA[:7]}, {Repo: "o/r", SHA: shaA[:7]}, {Repo: "o/r", Branch: "main"}} {
		f := &fakeGH{}
		if r := CheckPush(f, p); r.Consulted || !strings.HasPrefix(r.Why, "GitHub not consulted:") || len(f.calls) != 0 {
			t.Errorf("%+v: want no call and a not-consulted line, got %+v after %v", p, r, f.calls)
		}
	}
}

// trilix (#211 F1): a failure on a path that holds "404" (sha ab404cd…, repository web-404) is not GitHub's 404. A
// deadline or a 502 must never read as "no such commit" (Lacks, red): GitHub was not consulted.
type pathErrGH struct {
	routes map[string]string
	errs   map[string]error
}

func (f *pathErrGH) Do(method, path string, body []byte) ([]byte, error) {
	if e, ok := f.errs[path]; ok {
		return nil, e
	}
	if b, ok := f.routes[path]; ok {
		return []byte(b), nil
	}
	return nil, &post.StatusError{Method: method, Path: path, Code: 404, Text: "404 Not Found"}
}

func TestPushFailureOnAPathHolding404IsNotConsulted(t *testing.T) {
	const sha404 = "ab404cd"
	cmp := "repos/o/r/compare/" + sha404 + "..." + shaB
	branch := map[string]string{"repos/o/r/git/ref/heads/main": ref(shaB)}
	repo404 := "repos/o/web-404/git/ref/heads/main"
	cases := []struct {
		name string
		f    *pathErrGH
		p    Push
	}{
		{"gh deadline on compare", &pathErrGH{routes: branch,
			errs: map[string]error{cmp: errors.New("gh api GET " + cmp + ": no answer within the 30s deadline")}},
			Push{Repo: "o/r", Branch: "main", SHA: sha404}},
		{"REST 502 on compare", &pathErrGH{routes: branch,
			errs: map[string]error{cmp: &post.StatusError{Method: "GET", Path: cmp, Code: 502, Text: "502 Bad Gateway"}}},
			Push{Repo: "o/r", Branch: "main", SHA: sha404}},
		{"502 on a repository named web-404", &pathErrGH{
			errs: map[string]error{repo404: &post.StatusError{Method: "GET", Path: repo404, Code: 502, Text: "502 Bad Gateway"}}},
			Push{Repo: "o/web-404", Branch: "main", SHA: sha404}},
	}
	for _, c := range cases {
		r := CheckPush(c.f, c.p)
		if r.Consulted || r.Outcome != "" || !strings.HasPrefix(r.Why, "GitHub not consulted:") {
			t.Errorf("%s: want GitHub not consulted, got %+v", c.name, r)
		}
	}
}
