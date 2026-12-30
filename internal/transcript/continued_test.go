package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Claude Code 2.1.335 and later: a session continued under a new id begins with a copy of the earlier one's lines. They
// carry the new sessionId, and forkedFrom names the session they are from. That one counted them.
func TestLinesOfAnEarlierSessionAreCountedOnce(t *testing.T) {
	fork := func(line, from string) string {
		return strings.TrimSuffix(line, "}") + `,"forkedFrom":` + from + `}`
	}
	const earlier = `{"sessionId":"earlier","messageUuid":"u"}`
	prompt := func(text string) string {
		return `{"type":"user","sessionId":"s","message":{"role":"user","content":"` + text + `"}}`
	}
	p := filepath.Join(t.TempDir(), "s.jsonl")
	lines := []string{
		fork(prompt("CAT-1 of the earlier session"), earlier),
		fork(ln{sid: "s", id: "copied", in: 100, out: 50, tools: []string{`{"command":"ls"}`}}.String(), earlier),
		prompt("its own"),
		ln{sid: "s", id: "own", in: 3, out: 2}.String(),
		// not a copy: these name no other session
		fork(ln{sid: "s", id: "itself", out: 1}.String(), `{"sessionId":"s"}`),
		fork(ln{sid: "s", id: "null", out: 1}.String(), `null`),
		fork(ln{sid: "s", id: "text", out: 1}.String(), `"earlier"`),
		fork(ln{sid: "s", id: "empty", out: 1}.String(), `{}`),
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := File{Path: p, Session: "s"}
	var ob seen
	r, err := ReadFile(f, &FileState{}, Options{Final: true, Observer: &ob})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range r.Messages {
		ids = append(ids, m.ID)
		if m.Turn != 1 {
			t.Errorf("%s is in turn %d, want 1", m.ID, m.Turn)
		}
	}
	if got := strings.Join(ids, " "); got != "own itself null text empty" || r.Skips != (Skips{Resumed: 1}) {
		t.Errorf("counted %q, skips %+v", got, r.Skips)
	}
	if len(ob.texts) != 1 || ob.texts[0] != "its own" || len(ob.tools) != 0 {
		t.Errorf("prompts %q, tools %v", ob.texts, ob.tools)
	}
	var first string
	if !FirstPrompt(f, 1<<20, func(s string) { first = s }) || first != "its own" {
		t.Errorf("FirstPrompt = %q", first)
	}
}

// Claude Code copies the sub-agents' files of the earlier session into the new session's folder too, byte for byte: their
// lines keep the earlier sessionId and have no forkedFrom. Both folders are read, and each message counts in its own.
func TestACopiedSubAgentFileIsCountedOnce(t *testing.T) {
	root := t.TempDir()
	prompt := `{"type":"user","sessionId":"old","isSidechain":true,"message":{"role":"user","content":"the earlier task"}}`
	copied := []string{prompt, ln{sid: "old", id: "sub-old", in: 7, out: 300, tools: []string{`{"command":"ls"}`}}.String()}
	writeLines(t, filepath.Join(root, "p", "old", "subagents", "agent-a.jsonl"), copied...)
	writeLines(t, filepath.Join(root, "p", "new", "subagents", "agent-a.jsonl"), copied...)
	// a sub-agent that goes on in the new session, and a workflow's one level deeper
	writeLines(t, filepath.Join(root, "p", "new", "subagents", "workflows", "wf", "agent-b.jsonl"), append(copied,
		`{"type":"user","sessionId":"new","isSidechain":true,"message":{"role":"user","content":"the new task"}}`,
		ln{sid: "new", id: "sub-new", in: 1, out: 5}.String(),
		ln{id: "no-session", out: 2}.String())...)

	got := map[string]string{}
	var ob seen
	skipped := 0
	for _, f := range List(root) {
		r, err := ReadFile(f, &FileState{}, Options{Final: true, Observer: &ob})
		if err != nil || !f.Sub {
			t.Fatalf("%+v: %v", f, err)
		}
		skipped += r.Skips.Resumed
		for _, m := range r.Messages {
			if was, ok := got[m.ID]; ok {
				t.Errorf("%s is counted in %s and in %s", m.ID, was, m.Session)
			}
			got[m.ID] = m.Session
		}
	}
	if len(got) != 3 || got["sub-old"] != "old" || got["sub-new"] != "new" || got["no-session"] != "new" || skipped != 2 {
		t.Errorf("counted %v, skipped %d", got, skipped)
	}
	if strings.Join(ob.texts, "|") != "the new task|the earlier task" || len(ob.tools[1]) != 1 {
		t.Errorf("prompts %q, tools %v", ob.texts, ob.tools)
	}
}
