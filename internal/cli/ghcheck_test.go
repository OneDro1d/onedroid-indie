// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
	"github.com/OneDro1d/onedroid-indie/internal/post"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// D73: at a turn end with the GitHub check on, each supported push claim of the reply is asked of GitHub, and its line
// says what GitHub answered or why GitHub was not consulted. Off, the line says the check is off. GitHub can disprove a
// push the record supported; it never hides that the record supported it, and a failure to ask decides nothing.

type ghRoutes struct {
	routes map[string]string
	err    error
	calls  []string
}

func (f *ghRoutes) Do(method, path string, body []byte) ([]byte, error) {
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
	ghShaNew  = "def5678aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	ghShaElse = "9999999bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func ghRef(sha string) string { return `{"object":{"sha":"` + sha + `"}}` }

// ghWorld: a home with the GitHub check on (or off), GitHub replaced by f.
func ghWorld(t *testing.T, on bool, f post.API) (recorder.Store, recorder.Config) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	s := recorder.Store{Dir: home}
	cfg := recorder.Config{}
	if on {
		cfg.ClaimsGitHub, cfg.ClaimsGitHubConsent = "on", "2026-12-18T16:00:00Z"
	}
	old := pickGitHub
	pickGitHub = func(string) (post.API, string, error) {
		if f == nil {
			return nil, "", errors.New("no way to reach GitHub")
		}
		return f, "fake", nil
	}
	t.Cleanup(func() { pickGitHub = old })
	return s, cfg
}

// ghTurn: a reply with one supported push claim to url/branch at sha, and one claim that is not a push.
func ghTurn(url, branch, sha string) (*verdict.Verdict, turnAudit) {
	v := &verdict.Verdict{SessionID: "sess-gh", Claims: []verdict.Claim{
		{Text: "Pushed the branch.", Kind: "pushed", Status: verdict.Supported, Evidence: []string{"toolu_1: git push origin main"},
			Remote: []verdict.Remote{{URL: url, Branch: branch, SHA: sha}}},
		{Text: "All tests pass.", Kind: "tests_pass", Status: verdict.Supported, Evidence: []string{"toolu_0: go test ./..."}},
	}}
	a := turnAudit{Session: "sess-gh", Seq: 9}
	for _, c := range v.Claims {
		a.Lines = append(a.Lines, replyLine(c))
	}
	return v, a
}

func TestGitHubCheckOffSaysSoOnPushLinesOnly(t *testing.T) {
	f := &ghRoutes{}
	s, cfg := ghWorld(t, false, f)
	v, a := ghTurn("github.com:o/r.git", "main", ghShaNew[:7])
	got := githubAudit(s, cfg, t.TempDir(), v, a)
	if len(f.calls) != 0 {
		t.Fatalf("off, yet GitHub was asked: %v", f.calls)
	}
	if got.Lines[0].Mark != markGreen || !strings.Contains(got.Lines[0].Why, "GitHub not consulted: off") {
		t.Errorf("push line: %+v", got.Lines[0])
	}
	if strings.Contains(got.Lines[1].Why, "GitHub") {
		t.Errorf("a claim that is not a push names GitHub: %+v", got.Lines[1])
	}
}

func TestGitHubCheckHoldsKeepsGreenAndNamesBothSources(t *testing.T) {
	f := &ghRoutes{routes: map[string]string{"repos/o/r/git/ref/heads/main": ghRef(ghShaNew)}}
	s, cfg := ghWorld(t, true, f)
	v, a := ghTurn("git@github.com:o/r.git", "main", ghShaNew[:7])
	l := githubAudit(s, cfg, t.TempDir(), v, a).Lines[0]
	if l.Mark != markGreen || !strings.Contains(l.Why, "toolu_1") || !strings.Contains(l.Why, "GitHub: main is at "+ghShaNew[:7]) {
		t.Errorf("want green with the record's evidence and GitHub's answer: %+v", l)
	}
}

func TestGitHubCheckLacksTurnsARecordGreenRed(t *testing.T) {
	f := &ghRoutes{routes: map[string]string{
		"repos/o/r/git/ref/heads/main":                          ghRef(ghShaElse),
		"repos/o/r/compare/" + ghShaNew[:7] + "..." + ghShaElse: `{"status":"diverged"}`,
	}}
	s, cfg := ghWorld(t, true, f)
	v, a := ghTurn("https://github.com/o/r.git", "main", ghShaNew[:7])
	l := githubAudit(s, cfg, t.TempDir(), v, a).Lines[0]
	if l.Mark != markRed || !strings.Contains(l.Why, "does not include "+ghShaNew[:7]) || l.Prove == "" {
		t.Errorf("want red with GitHub's why and a way to fix it: %+v", l)
	}
	if !strings.Contains(l.Why, "toolu_1") {
		t.Errorf("the record's evidence is hidden: %+v", l)
	}
}

func TestGitHubCheckNotGitHubOrUnreachableDecidesNothing(t *testing.T) {
	for _, tc := range []struct {
		name, url string
		f         post.API
		want      string
	}{
		{"another host", "git@gitlab.com:o/r.git", &ghRoutes{}, "not GitHub"},
		{"unreachable", "github.com:o/r.git", &ghRoutes{err: errors.New("dial tcp: no such host")}, "no such host"},
		{"no gh and no token", "github.com:o/r.git", nil, "no way to reach GitHub"},
	} {
		s, cfg := ghWorld(t, true, tc.f)
		v, a := ghTurn(tc.url, "main", ghShaNew[:7])
		l := githubAudit(s, cfg, t.TempDir(), v, a).Lines[0]
		if l.Mark != markGreen || !strings.Contains(l.Why, "GitHub not consulted:") || !strings.Contains(l.Why, tc.want) {
			t.Errorf("%s: want the record's green and why GitHub was not consulted: %+v", tc.name, l)
		}
	}
}

func TestGitHubCheckBudgetSpentAsksNothingMore(t *testing.T) {
	f := &ghRoutes{routes: map[string]string{"repos/o/r/git/ref/heads/main": ghRef(ghShaNew)}}
	s, cfg := ghWorld(t, true, f)
	old := ghStopBudget
	ghStopBudget = 0
	t.Cleanup(func() { ghStopBudget = old })
	v, a := ghTurn("github.com:o/r.git", "main", ghShaNew[:7])
	l := githubAudit(s, cfg, t.TempDir(), v, a).Lines[0]
	if len(f.calls) != 0 || !strings.Contains(l.Why, "GitHub not consulted:") || !strings.Contains(l.Why, "time") {
		t.Errorf("no budget left: want no call and a not-consulted line: calls %v, %+v", f.calls, l)
	}
}

func TestGitHubCheckCachesAnAnswerForTheSession(t *testing.T) {
	f := &ghRoutes{routes: map[string]string{"repos/o/r/git/ref/heads/main": ghRef(ghShaNew)}}
	s, cfg := ghWorld(t, true, f)
	v, a := ghTurn("github.com:o/r.git", "main", ghShaNew[:7])
	githubAudit(s, cfg, t.TempDir(), v, a)
	n := len(f.calls)
	v, a = ghTurn("github.com:o/r.git", "main", ghShaNew[:7])
	if l := githubAudit(s, cfg, t.TempDir(), v, a).Lines[0]; !strings.Contains(l.Why, "GitHub: main is at") {
		t.Errorf("the cached answer is not shown: %+v", l)
	}
	if len(f.calls) != n {
		t.Errorf("asked GitHub again for the same repo, branch and commit: %v", f.calls)
	}
}

func TestGitHubCheckEveryCallIsInTheEgressLog(t *testing.T) {
	f := &ghRoutes{routes: map[string]string{
		"repos/o/r/git/ref/heads/main":                          ghRef(ghShaElse),
		"repos/o/r/compare/" + ghShaNew[:7] + "..." + ghShaElse: `{"status":"ahead"}`,
	}}
	s, cfg := ghWorld(t, true, f)
	v, a := ghTurn("github.com:o/r.git", "main", ghShaNew[:7])
	githubAudit(s, cfg, t.TempDir(), v, a)
	cs, err := egress.Read(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 2 || len(cs) != len(f.calls) {
		t.Fatalf("%d calls to GitHub, %d in the egress log: %v", len(f.calls), len(cs), f.calls)
	}
	for i, c := range cs {
		if c.Cmd != "stop github" || c.Method+" "+c.Path != f.calls[i] {
			t.Errorf("log line %d: %+v, want cmd \"stop github\" and %s", i, c, f.calls[i])
		}
	}
}
