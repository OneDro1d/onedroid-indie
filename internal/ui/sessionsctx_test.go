// SPDX-License-Identifier: Apache-2.0

package ui

// Product decision, 22 Nov 2026: "I'd like to see sessions info with more context: sort by started or last
// event, the folder it's running in, the beginning of my last prompt and of the last response",
// and "how can I see what exactly happened and when": an alert links to its timeline entry.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

const (
	sidA = "aaaaaaaa-0000-4000-8000-00000000000a"
	sidB = "bbbbbbbb-0000-4000-8000-00000000000b"
)

// rowOrder is the order the sessions table lists the ids in (doctor's findings above it link
// sessions too).
func rowOrder(body string, ids ...string) []string {
	if i := strings.Index(body, "<h2>Sessions</h2>"); i >= 0 {
		body = body[i:]
	}
	type at struct {
		id string
		i  int
	}
	var got []at
	for _, id := range ids {
		if i := strings.Index(body, `<a href="/session?id=`+id+`">`); i >= 0 {
			got = append(got, at{id, i})
		}
	}
	for i := range got {
		for j := i + 1; j < len(got); j++ {
			if got[j].i < got[i].i {
				got[i], got[j] = got[j], got[i]
			}
		}
	}
	out := make([]string, 0, len(got))
	for _, g := range got {
		out = append(out, g.id)
	}
	return out
}

// A started first but was used last; B started later and went quiet. Each column sorts both ways,
// and the column title shows the order and links to the other one.
func TestSessionsTableSortsByStartedAndLastEvent(t *testing.T) {
	s := newStore(t)
	t0 := time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)
	fireAt(t, s, t0, "SessionStart", map[string]any{"session_id": sidA, "source": "startup"})
	fireAt(t, s, t0.Add(time.Hour), "SessionStart", map[string]any{"session_id": sidB, "source": "startup"})
	fireAt(t, s, t0.Add(2*time.Hour), "UserPromptSubmit", map[string]any{"session_id": sidB, "prompt": "b's last"})
	fireAt(t, s, t0.Add(5*time.Hour), "UserPromptSubmit", map[string]any{"session_id": sidA, "prompt": "a's last"})
	sv := server(t, s)
	sv.roots = func() []string { return nil }

	for _, c := range []struct {
		q     string
		want  []string
		arrow string
	}{
		{"/", []string{sidB, sidA}, `>Started</a> ▼`},
		{"/?sort=started&order=desc", []string{sidB, sidA}, `>Started</a> ▼`},
		{"/?sort=started&order=asc", []string{sidA, sidB}, `>Started</a> ▲`},
		{"/?sort=last&order=desc", []string{sidA, sidB}, `>Last event</a> ▼`},
		{"/?sort=last&order=asc", []string{sidB, sidA}, `>Last event</a> ▲`},
		{"/?sort=nonsense&order=sideways", []string{sidB, sidA}, `>Started</a> ▼`},
	} {
		body := get(t, sv, c.q)
		if got := rowOrder(body, sidA, sidB); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: order %v, want %v", c.q, got, c.want)
		}
		if !strings.Contains(body, c.arrow) {
			t.Errorf("%s: no %q in the column titles", c.q, c.arrow)
		}
	}
	// the sorted column's title reverses it; the other column's starts newest first
	body := get(t, sv, "/?sort=last&order=desc")
	if !strings.Contains(body, `<a href="/?sort=last&amp;order=asc">Last event</a>`) ||
		!strings.Contains(body, `<a href="/?sort=started&amp;order=desc">Started</a>`) {
		t.Errorf("column title links wrong:\n%s", body)
	}
}

// projectsWith writes a transcript for id under a projects folder, naming cwd on its lines.
func projectsWith(t *testing.T, id, cwd string) (root, path string) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "projects")
	path = filepath.Join(root, "-work-repo", id+".jsonl")
	line := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) }
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := line(map[string]any{"type": "user", "cwd": cwd, "message": map[string]any{"role": "user", "content": "go"}}) + "\n" +
		line(map[string]any{"type": "assistant", "cwd": cwd, "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": "done"}}}}) + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, path
}

// Each row shows the folder the session runs in (from its transcript), and the start of the last
// prompt and of the last reply, redacted and cut to GlanceChars on one line.
func TestSessionsTableShowsFolderPromptAndReply(t *testing.T) {
	s := newStore(t)
	root, tp := projectsWith(t, sid, "/work/repo-a")
	first := "an earlier prompt that is not the last one"
	last := "Please refactor the billing module\nso that the invoice totals use the new rounding rule, and use " +
		awsKey + " for the bucket, then run every test."
	reply := "I refactored the billing module: totals now round half-even.\nAll 42 tests pass; the bucket step was skipped because it needs a key."
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": first})
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "first reply", "transcript_path": tp})
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": last})
	fire(t, s, "Stop", map[string]any{"last_assistant_message": reply, "transcript_path": tp})
	sv := server(t, s)
	sv.roots = func() []string { return []string{root} }

	body := get(t, sv, "/")
	for _, want := range []string{
		"<td class=\"mono sum\">/work/repo-a</td>",
		"Please refactor the billing module so that the invoice totals use the new roundi…",
		"I refactored the billing module: totals now round half-even. All 42 tests pass;…",
		"<th>Folder</th>", "<th>Last prompt</th>", "<th>Last reply</th>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sessions table lacks %q", want)
		}
	}
	for _, not := range []string{first, "first reply", awsKey, awsTail} {
		if strings.Contains(body, not) {
			t.Errorf("sessions table shows %q", not)
		}
	}
	if sp := get(t, sv, "/session?id="+sid); !strings.Contains(sp, `in <span class="mono">/work/repo-a</span>`) {
		t.Errorf("session page does not name the folder")
	}

	// The session moved: the folder follows the transcript's last lines.
	f, err := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(f, `{"type":"user","cwd":"/work/repo-b","message":{"role":"user","content":"cd"}}`)
	f.Close()
	if body := get(t, sv, "/"); !strings.Contains(body, ">/work/repo-b</td>") {
		t.Errorf("folder not read again after the transcript grew")
	}

	// No transcript: the cell is empty, and the page still draws.
	sv.roots = func() []string { return []string{t.TempDir()} }
	if body := get(t, sv, "/"); strings.Contains(body, "/work/repo-") {
		t.Errorf("a folder shown without a transcript")
	}
}

// An alert links to its entry in the session's timeline, and that entry is marked; in a long
// session the window moves to it.
func TestAlertLinksToItsTimelineEntry(t *testing.T) {
	s := newStore(t)
	session(t, s) // its prompt carries an AWS key: one alert
	as, err := recorder.Alerts(s)
	if err != nil || len(as) == 0 {
		t.Fatalf("alerts: %v %v", as, err)
	}
	a := as[0]
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	link := fmt.Sprintf(`href="/session?id=%s&amp;seq=%d#e%d"`, sid, a.Sequence, a.Sequence)
	for _, page := range []string{"/", "/alerts", "/session?id=" + sid} {
		if body := get(t, sv, page); !strings.Contains(body, link) {
			t.Errorf("%s: no link %s", page, link)
		}
	}
	body := get(t, sv, fmt.Sprintf("/session?id=%s&seq=%d", sid, a.Sequence))
	if !strings.Contains(body, fmt.Sprintf(`<tr id="e%d" class="hit">`, a.Sequence)) {
		t.Errorf("the alert's entry is not marked")
	}
	if n := strings.Count(body, `class="hit"`); n != 1 {
		t.Errorf("%d entries marked, want 1", n)
	}
}

func TestTimelineWindow(t *testing.T) {
	es := make([]record.Entry, 10)
	for i := range es {
		es[i].Sequence = int64(i + 1)
	}
	for _, c := range []struct {
		seq           int64
		max, from, to int
	}{
		{0, 4, 6, 10},  // the newest
		{99, 4, 6, 10}, // an entry not there: the newest
		{2, 4, 0, 4},   // near the start
		{6, 4, 3, 7},   // in the middle
		{10, 4, 6, 10}, // the last
		{3, 20, 0, 10}, // all fit
	} {
		if f, to := timelineWindow(es, c.seq, c.max); f != c.from || to != c.to {
			t.Errorf("seq %d max %d: [%d,%d), want [%d,%d)", c.seq, c.max, f, to, c.from, c.to)
		}
	}
}
