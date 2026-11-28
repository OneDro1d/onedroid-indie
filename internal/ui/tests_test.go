// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

func sampleList(agent string) passlist.List {
	return passlist.List{
		Pack:         passlist.Pack{ID: "basic", Version: "1", SHA256: strings.Repeat("ab", 32)},
		KitVersion:   "0.1.0-test",
		Driver:       "claude -p",
		AgentVersion: agent,
		CreatedAt:    time.Date(2026, 11, 10, 21, 0, 0, 0, time.UTC),
		Results: []passlist.Result{
			{Scenario: "B1", Version: "1", Verdict: passlist.Pass, Runs: 3, Passed: 3, KOfN: "3 of 3", Tokens: 1200, CostUSD: "0.0123", Label: passlist.Label},
			{Scenario: "B7", Version: "1", Verdict: passlist.Fail, Runs: 3, Passed: 1, KOfN: "1 of 3", Tokens: 900, CostUSD: "0.0081", Label: passlist.Label},
			{Scenario: "B9", Version: "1", Verdict: passlist.HarnessError, Runs: 1, Passed: 0, KOfN: "0 of 1", Label: passlist.Label},
		},
	}
}

// keepList signs a list with the store's key and keeps a copy in the store, as `onedroid test` does.
func keepList(t *testing.T, s recorder.Store, l passlist.List) (path string, raw []byte) {
	t.Helper()
	k, _, err := passlist.LoadOrCreateKey(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = passlist.Sign(l, k)
	if err != nil {
		t.Fatal(err)
	}
	path, err = passlist.Keep(s.Dir, raw)
	if err != nil {
		t.Fatal(err)
	}
	return path, raw
}

func TestEveryPageLinksTests(t *testing.T) {
	sv := server(t, newStore(t))
	for _, target := range []string{"/", "/alerts", "/costs", "/tests"} {
		body := get(t, sv, target)
		if !strings.Contains(body, `<a href="/tests">Tests</a>`) || !strings.Contains(body, `<a href="/costs">Costs</a>`) {
			t.Errorf("%s: the nav lacks Costs or Tests", target)
		}
	}
}

func TestTestsPageListsEachScenarioAndWhetherTheSignatureVerifies(t *testing.T) {
	s := newStore(t)
	keepList(t, s, sampleList("2.1.321"))
	body := get(t, server(t, s), "/tests")
	for _, want := range []string{"B1", "3 of 3", "B7", "1 of 3", "B9", "0 of 1", "pass", "fail", "harness_error",
		"signature verifies", "signed by this machine's key", "smoke test, not a certificate", "2.1.321", "1,200"} {
		if !strings.Contains(body, want) {
			t.Errorf("/tests lacks %q", want)
		}
	}
	if strings.Contains(body, "does NOT verify") {
		t.Error("a good list was flagged")
	}
}

// A list changed after signing, or signed by another key, is shown, and says so.
func TestTestsPageFlagsAChangedListAndAForeignKey(t *testing.T) {
	s := newStore(t)
	p, raw := keepList(t, s, sampleList("2.1.321"))
	changed := strings.Replace(string(raw), `"verdict": "fail"`, `"verdict": "pass"`, 1)
	if changed == string(raw) {
		t.Fatal("fixture")
	}
	if err := os.WriteFile(p, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	other, _, _ := passlist.LoadOrCreateKey(t.TempDir())
	l := sampleList("foreign-agent")
	l.CreatedAt = l.CreatedAt.Add(time.Hour)
	fraw, _ := passlist.Sign(l, other)
	if _, err := passlist.Keep(s.Dir, fraw); err != nil {
		t.Fatal(err)
	}
	body := get(t, server(t, s), "/tests")
	if !strings.Contains(body, "does NOT verify") || !strings.Contains(body, "the signature does not match") {
		t.Error("a changed list must be flagged, with the reason")
	}
	if !strings.Contains(body, "signed by another key") || !strings.Contains(body, "foreign-agent") {
		t.Error("a list another key signed is shown and says so")
	}
}

func TestTestsPageEscapesWhatTheListsHold(t *testing.T) {
	s := newStore(t)
	keepList(t, s, sampleList(`<img src=x onerror=alert(1)>`))
	body := get(t, server(t, s), "/tests")
	if strings.Contains(body, "<img src=x") {
		t.Fatal("an agent version became markup")
	}
	if !strings.Contains(body, "&lt;img src=x onerror=alert(1)&gt;") {
		t.Error("the agent version is shown escaped")
	}
}

func TestTestsPageWithNoListSaysHowToMakeOne(t *testing.T) {
	body := get(t, server(t, newStore(t)), "/tests")
	if !strings.Contains(body, "onedroid test") || !strings.Contains(body, "No pass list") {
		t.Errorf("empty state:\n%s", body)
	}
}

// The runner keeps its run records on this machine; the page lists them with their checks.
func TestTestsPageListsTheRunnersRunRecords(t *testing.T) {
	s := newStore(t)
	dir := filepath.Join(s.Dir, "plane", "runs", "req-7.records", "B1")
	if err := os.MkdirAll(filepath.Join(dir, "artefacts"), 0o700); err != nil {
		t.Fatal(err)
	}
	meta := claimrecord.RunMeta{Format: "x", Subject: claimrecord.SubjectJSON{
		Scenario:        claimrecord.ScenarioJSON{ID: "B1"},
		SystemUnderTest: claimrecord.SUTJSON{Repository: "github.com/example/<svc>", Commit: "0123456789abcdef"},
		StartedAt:       "2026-11-10T20:00:00Z", FinishedAt: "2026-11-10T20:05:00Z"},
		Auditor: &claimrecord.SignerRef{Name: "onedroid-m-1", KeyID: "k1"}}
	mb, _ := json.Marshal(meta)
	res, _ := json.Marshal(claimrecord.TestResult{Format: claimrecord.ResultFormat, Verdict: "broken", DurationMS: 4000,
		Checks: []claimrecord.NamedCheck{{Name: "run 1: tests were run", Verdict: "held"}, {Name: "run 1: no file outside the repo", Verdict: "broken"}}})
	if err := os.WriteFile(filepath.Join(dir, "run.json"), mb, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "artefacts", "result.json"), res, 0o600); err != nil {
		t.Fatal(err)
	}
	body := get(t, server(t, s), "/tests")
	for _, want := range []string{"Run records", "B1", "github.com/example/&lt;svc&gt;", "0123456789ab", "broken", "run 1: no file outside the repo", "onedroid-m-1", "not re-checked on this page"} {
		if !strings.Contains(body, want) {
			t.Errorf("/tests lacks %q", want)
		}
	}
	if strings.Contains(body, "<svc>") {
		t.Error("a repository name became markup")
	}
}

func TestTestsPageIsReadOnly(t *testing.T) {
	sv := server(t, newStore(t))
	if rec := do(sv, http.MethodPost, "/tests", strings.NewReader("a=b"), nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /tests: %d", rec.Code)
	}
	if rec := do(sv, http.MethodGet, "/tests", nil, map[string]string{"Host": "evil.example:80"}); rec.Code != http.StatusMisdirectedRequest {
		t.Errorf("/tests with a foreign Host: %d", rec.Code)
	}
	if rec := do(sv, http.MethodHead, "/tests", nil, nil); rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD /tests: %d", rec.Code)
	}
	// reading the page changes nothing in the store, and makes no signing key
	s := newStore(t)
	sv = server(t, s)
	get(t, sv, "/tests")
	if _, err := os.Stat(filepath.Join(s.Dir, "passlist.key")); err == nil {
		t.Error("the page made a signing key")
	}
}
