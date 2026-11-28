// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tx "github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/internal/valorline"
)

// costRoot writes the transcript of the recorded session sid under a fake Claude projects folder:
// one message just before UTC midnight, one just after, so two days.
func costRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "projects")
	msg := func(id, at string, in int64) string {
		b, _ := json.Marshal(map[string]any{"type": "assistant", "sessionId": sid, "timestamp": at,
			"message": map[string]any{"id": id, "model": "claude-opus-5-5", "usage": map[string]any{"input_tokens": in, "output_tokens": 0}}})
		return string(b)
	}
	if err := os.MkdirAll(filepath.Join(root, "-p"), 0o700); err != nil {
		t.Fatal(err)
	}
	body := msg("m1", "2026-11-01T23:30:00Z", 1e6) + "\n" + msg("m2", "2026-11-02T00:10:00Z", 2e6) + "\n"
	if err := os.WriteFile(filepath.Join(root, "-p", sid+".jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

// gitRepoWithLines makes a repository whose commits carry Valor lines; subjects[i] is commit i's
// subject, and each costs i+1 million input tokens of opus ($4 per million).
func gitRepoWithLines(t *testing.T, subjects ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	base := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(base, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := filepath.Join(base, "myrepo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Dev", "GIT_AUTHOR_EMAIL=d@example.com", "GIT_COMMITTER_NAME=Dev", "GIT_COMMITTER_EMAIL=d@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	for i, s := range subjects {
		if err := os.WriteFile(filepath.Join(dir, "f"+string(rune('a'+i))), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		l := valorline.Line{ID: "L" + string(rune('A'+i)), Ticket: "CAT-1", Model: "claude-opus-5-5", Tokens: tx.Tokens{Input: int64(i+1) * 1e6}}
		git("add", ".")
		git("commit", "-q", "-m", s+"\n\n"+l.String())
	}
	return dir
}

func costServer(t *testing.T, repos ...string) *Server {
	t.Helper()
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	root := costRoot(t)
	sv.roots = func() []string { return []string{root} }
	sv.repos = repos
	return sv
}

func TestEveryPageLinksCosts(t *testing.T) {
	sv := costServer(t)
	for _, target := range []string{"/", "/alerts", "/costs"} {
		if body := get(t, sv, target); !strings.Contains(body, `<a href="/costs">Costs</a>`) {
			t.Errorf("%s: the nav lacks Costs", target)
		}
	}
}

func TestCostsPageShowsDayAndSessionAsEstimates(t *testing.T) {
	sv := costServer(t)
	body := get(t, sv, "/costs")
	for _, want := range []string{"2026-11-01", "2026-11-02", "$4.00", "$8.00", "$12.00", "ESTIMATE", "UTC", "list price",
		`<a href="/session?id=` + sid + `">` + sid + `</a>`} {
		if !strings.Contains(body, want) {
			t.Errorf("/costs lacks %q", want)
		}
	}
	if !strings.Contains(body, "onedroid ui --repo") {
		t.Error("with no repository the page says how to give it one")
	}
}

func TestCostsPageShowsRepoAndCommitFromValorLines(t *testing.T) {
	dir := gitRepoWithLines(t, "first change", "second change")
	sv := costServer(t, dir)
	body := get(t, sv, "/costs")
	for _, want := range []string{"myrepo", "first change", "second change", "$4.00", "$8.00", "$12.00", "Valor:"} {
		if !strings.Contains(body, want) {
			t.Errorf("/costs lacks %q", want)
		}
	}
	if strings.Contains(body, "onedroid ui --repo") {
		t.Error("a repository was given: no hint needed")
	}
}

// What a commit's author typed is text, never markup.
func TestCostsPageEscapesCommitSubjectsAndSessionNames(t *testing.T) {
	dir := gitRepoWithLines(t, `<script>alert("x")</script> & more`)
	sv := costServer(t, dir)
	body := get(t, sv, "/costs")
	if strings.Contains(body, "<script>alert") {
		t.Fatal("a commit subject became markup")
	}
	if !strings.Contains(body, "&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt; &amp; more") {
		t.Errorf("the subject is shown escaped")
	}
}

func TestCostsPageIsReadOnlyAndLoopbackOnly(t *testing.T) {
	sv := costServer(t)
	if rec := do(sv, http.MethodPost, "/costs", strings.NewReader("a=b"), nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /costs: %d", rec.Code)
	}
	if rec := do(sv, http.MethodGet, "/costs", nil, map[string]string{"Host": "evil.example:80"}); rec.Code != http.StatusMisdirectedRequest {
		t.Errorf("/costs with a foreign Host: %d", rec.Code)
	}
	if rec := do(sv, http.MethodHead, "/costs", nil, nil); rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD /costs: %d", rec.Code)
	}
}

// A recorded session whose transcript is gone is named, not silently counted as free.
func TestCostsPageNamesSessionsWithoutATranscript(t *testing.T) {
	sv := costServer(t)
	empty := t.TempDir()
	sv.roots = func() []string { return []string{empty} }
	body := get(t, sv, "/costs")
	if !strings.Contains(body, "no transcript") || !strings.Contains(body, sid) {
		t.Errorf("the page must name the session with no transcript")
	}
}
