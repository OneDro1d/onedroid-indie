package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// line builds one transcript line; nothing in it is real.
type ln struct {
	typ, sid, id, model, branch, cwd, at string
	in, out, cr, cw, cw1h                int64
	fast, side                           bool
	tools                                []string // tool_use inputs (raw JSON)
	usage                                string   // raw usage, overrides the counts
}

func (l ln) String() string {
	typ := l.typ
	if typ == "" {
		typ = "assistant"
	}
	at := l.at
	if at == "" {
		at = "2026-10-20T10:00:00.000Z"
	}
	model := l.model
	if model == "" {
		model = "claude-opus-5-5"
	}
	usage := l.usage
	if usage == "" {
		u := map[string]any{"input_tokens": l.in, "output_tokens": l.out, "cache_read_input_tokens": l.cr, "cache_creation_input_tokens": l.cw}
		if l.cw1h > 0 {
			u["cache_creation"] = map[string]any{"ephemeral_1h_input_tokens": l.cw1h, "ephemeral_5m_input_tokens": l.cw - l.cw1h}
		}
		if l.fast {
			u["speed"] = "fast"
		}
		b, _ := json.Marshal(u)
		usage = string(b)
	}
	content := `[{"type":"text","text":"placeholder answer"}]`
	if len(l.tools) > 0 {
		var parts []string
		for _, in := range l.tools {
			parts = append(parts, `{"type":"tool_use","name":"Bash","input":`+in+`}`)
		}
		content = "[" + strings.Join(parts, ",") + "]"
	}
	m := map[string]any{"type": typ, "timestamp": at, "isSidechain": l.side, "gitBranch": l.branch, "cwd": l.cwd}
	if l.sid != "" {
		m["sessionId"] = l.sid
	}
	if typ == "assistant" {
		m["message"] = map[string]any{"id": l.id, "model": model, "usage": json.RawMessage(usage), "content": json.RawMessage(content)}
	} else {
		m["message"] = map[string]any{"role": "user", "content": "placeholder prompt"}
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func write(t *testing.T, path string, lines ...ln) {
	t.Helper()
	var sb strings.Builder
	for _, l := range lines {
		sb.WriteString(l.String())
		sb.WriteByte('\n')
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readAll(t *testing.T, path string, sub bool, session string) Result {
	t.Helper()
	st := &FileState{}
	r, err := ReadFile(File{Path: path, Session: session, Sub: sub}, st, Options{Final: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestReadFileTable(t *testing.T) {
	const S = "sess-a"
	cases := []struct {
		name  string
		lines []ln
		want  map[string]Tokens // message id -> tokens
		fast  map[string]bool
		skips Skips
	}{
		{
			name:  "one message over two lines counted once (original m1)",
			lines: []ln{{sid: S, id: "m1", in: 100, out: 50, cr: 1000, cw: 10}, {sid: S, id: "m1", in: 100, out: 50, cr: 1000, cw: 10}},
			want:  map[string]Tokens{"m1": {Input: 100, Output: 50, CacheRead: 1000, CacheWrite5m: 10}},
		},
		{
			name:  "max output per id, consecutive",
			lines: []ln{{sid: S, id: "m1", in: 5, out: 1}, {sid: S, id: "m1", in: 5, out: 40}, {sid: S, id: "m1", in: 5, out: 12}},
			want:  map[string]Tokens{"m1": {Input: 5, Output: 40}},
		},
		{
			name: "max output per id, non-consecutive (the earlier implementation would count m1 twice)",
			lines: []ln{
				{sid: S, id: "m1", in: 5, out: 3}, {typ: "user", sid: S},
				{sid: S, id: "m2", in: 7, out: 2}, {sid: S, id: "m1", in: 5, out: 30},
			},
			want: map[string]Tokens{"m1": {Input: 5, Output: 30}, "m2": {Input: 7, Output: 2}},
		},
		{
			name:  "top level of zeros: the iterations (original m2)",
			lines: []ln{{sid: S, id: "m2", usage: `{"input_tokens":0,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"iterations":[{"input_tokens":7,"output_tokens":3,"cache_read_input_tokens":0,"cache_creation_input_tokens":0},{"input_tokens":1,"output_tokens":1,"cache_read_input_tokens":2,"cache_creation_input_tokens":4,"cache_creation":{"ephemeral_1h_input_tokens":3}}]}`}},
			want:  map[string]Tokens{"m2": {Input: 8, Output: 4, CacheRead: 2, CacheWrite5m: 1, CacheWrite1h: 3}},
		},
		{
			name:  "1-hour cache write split from 5-minute",
			lines: []ln{{sid: S, id: "m3", in: 1, out: 1, cw: 1000, cw1h: 630}},
			want:  map[string]Tokens{"m3": {Input: 1, Output: 1, CacheWrite5m: 370, CacheWrite1h: 630}},
		},
		{
			name:  "1-hour part larger than the write is capped",
			lines: []ln{{sid: S, id: "m3", usage: `{"input_tokens":1,"cache_creation_input_tokens":10,"cache_creation":{"ephemeral_1h_input_tokens":50}}`}},
			want:  map[string]Tokens{"m3": {Input: 1, CacheWrite1h: 10}},
		},
		{
			name:  "fast mode kept",
			lines: []ln{{sid: S, id: "m4", in: 9, out: 9, fast: true}},
			want:  map[string]Tokens{"m4": {Input: 9, Output: 9}},
			fast:  map[string]bool{"m4": true},
		},
		{
			name:  "a resumed session's carried-over line is skipped",
			lines: []ln{{sid: "older-session", id: "m0", in: 100}, {sid: S, id: "m1", in: 1}},
			want:  map[string]Tokens{"m1": {Input: 1}},
			skips: Skips{Resumed: 1},
		},
		{
			name:  "<synthetic> skipped",
			lines: []ln{{sid: S, id: "s1", model: "<synthetic>", in: 0}, {sid: S, id: "s2", model: "<synthetic>", in: 50}},
			want:  map[string]Tokens{},
			skips: Skips{Synthetic: 2},
		},
		{
			name:  "zero usage not handed over",
			lines: []ln{{sid: S, id: "z", in: 0}},
			want:  map[string]Tokens{},
		},
		{
			name:  "garbage numbers are zero",
			lines: []ln{{sid: S, id: "g", usage: `{"input_tokens":"12","output_tokens":-5,"cache_read_input_tokens":3.9,"cache_creation_input_tokens":null}`}},
			want:  map[string]Tokens{"g": {CacheRead: 3}},
		},
		{
			name:  "no sessionId on the line: the file's session",
			lines: []ln{{id: "n", in: 2}},
			want:  map[string]Tokens{"n": {Input: 2}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), S+".jsonl")
			write(t, p, c.lines...)
			r := readAll(t, p, false, S)
			got := map[string]Tokens{}
			for _, m := range r.Messages {
				if _, dup := got[m.ID]; dup {
					t.Fatalf("message %s handed over twice", m.ID)
				}
				got[m.ID] = m.Tokens
				if m.Session != S {
					t.Errorf("session = %q", m.Session)
				}
				if m.Fast != c.fast[m.ID] {
					t.Errorf("%s fast = %v", m.ID, m.Fast)
				}
			}
			if len(got) != len(c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
			for id, w := range c.want {
				if got[id] != w {
					t.Errorf("%s: got %+v, want %+v", id, got[id], w)
				}
			}
			if r.Skips != c.skips {
				t.Errorf("skips = %+v, want %+v", r.Skips, c.skips)
			}
		})
	}
}

func TestModelNormalisedAndFieldsKept(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	write(t, p,
		ln{sid: "s", id: "a", model: "claude-haiku-4-5-20251001", in: 1, branch: "feat/CAT-1-x", cwd: "/w/repo", at: "2026-10-20T10:00:00.5Z", tools: []string{`{"command":"git -C /w/other status"}`}},
		ln{sid: "s", id: "b", model: "claude-opus-5-5", in: 1, branch: "HEAD", side: true},
	)
	r := readAll(t, p, false, "s")
	if len(r.Messages) != 2 {
		t.Fatalf("got %d", len(r.Messages))
	}
	a, b := r.Messages[0], r.Messages[1]
	if a.Model != "claude-haiku-4-5" || a.Branch != "feat/CAT-1-x" || a.CWD != "/w/repo" || !a.At.Equal(time.Date(2026, 10, 20, 10, 0, 0, 5e8, time.UTC)) {
		t.Errorf("a = %+v", a)
	}
	if len(a.Tools) != 1 || !strings.Contains(string(a.Tools[0].Input), "/w/other") {
		t.Errorf("tool inputs = %s", a.Tools)
	}
	if b.Branch != "" || !b.Sidechain {
		t.Errorf("b = %+v", b)
	}
	// The state never keeps a tool input.
	st := &FileState{}
	if _, err := ReadFile(File{Path: p, Session: "s"}, st, Options{}); err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(st)
	if strings.Contains(string(js), "/w/other") || strings.Contains(string(js), "placeholder") {
		t.Errorf("state keeps content: %s", js)
	}
}

func TestIncremental(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	f := File{Path: p, Session: "s"}
	write(t, p, ln{sid: "s", id: "m1", in: 1, out: 1}, ln{sid: "s", id: "m2", in: 2, out: 1})
	st := &FileState{}
	r1, _ := ReadFile(f, st, Options{})
	if len(r1.Messages) != 1 || r1.Messages[0].ID != "m1" {
		t.Fatalf("first read: %+v (m2 stays open: it may go on)", r1.Messages)
	}
	if len(st.Open) != 1 || st.Open[0].ID != "m2" {
		t.Fatalf("open = %+v", st.Open)
	}
	// m2 goes on with more output, m1 gets a late non-consecutive line, m3 starts, and a
	// half line (no line break) is not read.
	fh, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	fh.WriteString(ln{sid: "s", id: "m2", in: 2, out: 9}.String() + "\n")
	fh.WriteString(ln{sid: "s", id: "m1", in: 1, out: 4}.String() + "\n")
	fh.WriteString(ln{sid: "s", id: "m3", in: 3, out: 1}.String() + "\n")
	half := ln{sid: "s", id: "m4", in: 4}.String()
	fh.WriteString(half[:40])
	fh.Close()
	before := st.Offset
	r2, _ := ReadFile(f, st, Options{})
	got := map[string]Message{}
	for _, m := range r2.Messages {
		got[m.ID] = m
	}
	if got["m2"].Tokens.Output != 9 || got["m2"].Adjust {
		t.Errorf("m2 = %+v", got["m2"])
	}
	if !got["m1"].Adjust || got["m1"].Tokens != (Tokens{Output: 3}) {
		t.Errorf("m1 adjustment = %+v", got["m1"])
	}
	if _, ok := got["m3"]; ok {
		t.Error("m3 must stay open")
	}
	info, _ := os.Stat(p)
	if st.Offset != info.Size()-40 || st.Offset <= before {
		t.Errorf("offset %d, size %d: the half line is not consumed", st.Offset, info.Size())
	}
	// Final hands m3 over; totals over both reads equal a single final read.
	r3, _ := ReadFile(f, st, Options{Final: true})
	all := append(append(r1.Messages, r2.Messages...), r3.Messages...)
	one := readAll(t, p, false, "s")
	if a, b := Totals(all), Totals(one.Messages); !equalTotals(a, b) {
		t.Errorf("incremental %+v != whole %+v", a, b)
	}
}

func TestShrunkFileReadAgain(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	write(t, p, ln{sid: "s", id: "m1", in: 1}, ln{sid: "s", id: "m2", in: 1}, ln{sid: "s", id: "m3", in: 1})
	st := &FileState{}
	ReadFile(File{Path: p, Session: "s"}, st, Options{Final: true})
	write(t, p, ln{sid: "s", id: "x1", in: 5})
	r, _ := ReadFile(File{Path: p, Session: "s"}, st, Options{Final: true})
	if len(r.Messages) != 1 || r.Messages[0].ID != "x1" {
		t.Errorf("got %+v", r.Messages)
	}
}

func TestDeadlineResumes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	var lines []ln
	for i := 0; i < 300; i++ {
		lines = append(lines, ln{sid: "s", id: "m" + string(rune('a'+i%26)) + string(rune('a'+i/26)), in: 1, out: 1})
	}
	write(t, p, lines...)
	st := &FileState{}
	r, _ := ReadFile(File{Path: p, Session: "s"}, st, Options{Deadline: time.Now().Add(-time.Second)})
	if !r.Partial || len(r.Messages) != 0 || st.Offset != 0 {
		t.Fatalf("a passed deadline reads nothing: partial=%v n=%d off=%d", r.Partial, len(r.Messages), st.Offset)
	}
	r, _ = ReadFile(File{Path: p, Session: "s"}, st, Options{Final: true})
	if r.Partial || len(r.Messages) != 300 {
		t.Errorf("resumed: partial=%v n=%d", r.Partial, len(r.Messages))
	}
}

func TestMalformedAndHugeLines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	big := ln{sid: "s", id: "big", in: 1, tools: []string{`{"command":"` + strings.Repeat("x", 3<<20) + `"}`}}.String()
	body := `{"type":"assistant", broken` + "\n" + big + "\n" + ln{sid: "s", id: "ok", in: 2}.String() + "\r\n"
	os.WriteFile(p, []byte(body), 0o644)
	r := readAll(t, p, false, "s")
	if r.Skips.Malformed != 1 || len(r.Messages) != 2 {
		t.Errorf("skips %+v, messages %d", r.Skips, len(r.Messages))
	}
}

func TestListAndRoots(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "C--work")
	for _, f := range []string{
		"sess-a.jsonl", "sess-b.jsonl",
		"sess-a/subagents/agent-r1.jsonl",
		"sess-a/subagents/workflows/wf_1/agent-w1.jsonl",
		"sess-a/subagents/agent-r1.meta.json",
		"notes.txt",
	} {
		p := filepath.Join(proj, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("\n"), 0o644)
	}
	deep := filepath.Join(proj, "a", "b", "c", "d", "e", "f", "g")
	os.MkdirAll(deep, 0o755)
	os.WriteFile(filepath.Join(deep, "too-deep.jsonl"), []byte("\n"), 0o644)
	got := List(root)
	var desc []string
	for _, f := range got {
		rel, _ := filepath.Rel(root, f.Path)
		desc = append(desc, filepath.ToSlash(rel)+"|"+f.Session+"|"+map[bool]string{true: "sub", false: "main"}[f.Sub])
	}
	sort.Strings(desc)
	want := []string{
		"C--work/sess-a.jsonl|sess-a|main",
		"C--work/sess-a/subagents/agent-r1.jsonl|sess-a|sub",
		"C--work/sess-a/subagents/workflows/wf_1/agent-w1.jsonl|sess-a|sub",
		"C--work/sess-b.jsonl|sess-b|main",
	}
	if strings.Join(desc, "\n") != strings.Join(want, "\n") {
		t.Errorf("List:\n%s\nwant:\n%s", strings.Join(desc, "\n"), strings.Join(want, "\n"))
	}

	// Roots: CLAUDE_CONFIG_DIR/projects and ~/.claude/projects, each once, only when there.
	home := t.TempDir()
	cfg := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".claude", "projects"), 0o755)
	os.MkdirAll(filepath.Join(cfg, "projects"), 0o755)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	rs := Roots()
	if len(rs) != 2 || !strings.HasPrefix(rs[0], cfg) || !strings.HasPrefix(rs[1], home) {
		t.Errorf("Roots = %v", rs)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	if rs := Roots(); len(rs) != 1 {
		t.Errorf("the same folder twice: %v", rs)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "missing"))
	if rs := Roots(); len(rs) != 1 {
		t.Errorf("a missing folder: %v", rs)
	}
}

func TestSubagentSession(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "proj", "sess-a", "subagents", "agent-r1.jsonl")
	write(t, p, ln{sid: "sess-a", id: "s1", in: 1, side: true}, ln{id: "s2", in: 1, side: true}, ln{sid: "other", id: "s3", in: 1})
	files := List(root)
	if len(files) != 1 || !files[0].Sub {
		t.Fatalf("files = %+v", files)
	}
	r := readAll(t, p, true, files[0].Session)
	got := map[string]string{}
	for _, m := range r.Messages {
		got[m.ID] = m.Session
	}
	// A line that names another session is a copy from that one's folder, where it counts. On real transcripts of Claude Code
	// 2.1.335 to 2.1.358 the other session's own folder held each of the 627 such messages.
	if got["s1"] != "sess-a" || got["s2"] != "sess-a" || len(got) != 2 {
		t.Errorf("sessions = %v", got)
	}
}

func TestScanStoreSinceAndPersist(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "p", "old.jsonl")
	cur := filepath.Join(root, "p", "cur.jsonl")
	write(t, old, ln{sid: "old", id: "o1", in: 100, at: "2026-10-01T00:00:00Z"})
	write(t, cur, ln{sid: "cur", id: "c0", in: 7, at: "2026-10-19T23:00:00Z"}, ln{sid: "cur", id: "c1", in: 1, at: "2026-10-20T10:00:00Z"}, ln{sid: "cur", id: "c2", in: 2, at: "2026-10-20T11:00:00Z"})
	past := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	os.Chtimes(old, past, past)
	since := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)

	st := NewStore()
	r := Scan([]string{root}, st, Options{Since: since})
	if r.FilesSeen != 2 || r.FilesRead != 1 || len(r.Messages) != 1 || r.Messages[0].ID != "c1" || r.Skips.Early != 1 {
		t.Fatalf("scan 1: %+v", r)
	}
	path := filepath.Join(t.TempDir(), "valor", "store.json")
	if err := SaveStore(path, st); err != nil {
		t.Fatal(err)
	}
	st2 := LoadStore(path)
	r = Scan([]string{root}, st2, Options{Since: since})
	if r.FilesRead != 0 || len(r.Messages) != 0 {
		t.Errorf("nothing new: %+v", r)
	}
	r = Scan([]string{root}, st2, Options{Since: since, Final: true})
	if len(r.Messages) != 1 || r.Messages[0].ID != "c2" {
		t.Errorf("final hands c2 over: %+v", r.Messages)
	}
	if s := LoadStore(filepath.Join(t.TempDir(), "none.json")); s.Files == nil {
		t.Error("a missing store is empty, not nil")
	}
}

func TestTotals(t *testing.T) {
	ms := []Message{
		{Model: "b", Tokens: Tokens{Input: 1}},
		{Model: "a", Tokens: Tokens{Input: 2, CacheWrite1h: 5}},
		{Model: "a", Fast: true, Tokens: Tokens{Output: 3}},
		{Model: "a", Tokens: Tokens{Input: 1}},
		{Model: "a", Adjust: true, Tokens: Tokens{Output: 4}},
	}
	got := Totals(ms)
	want := []Total{
		{Key: Key{Model: "a"}, Tokens: Tokens{Input: 3, Output: 4, CacheWrite1h: 5}, Messages: 2},
		{Key: Key{Model: "a", Fast: true}, Tokens: Tokens{Output: 3}, Messages: 1},
		{Key: Key{Model: "b"}, Tokens: Tokens{Input: 1}, Messages: 1},
	}
	if !equalTotals(got, want) {
		t.Errorf("Totals = %+v", got)
	}
}

func equalTotals(a, b []Total) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
