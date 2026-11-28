package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type seen struct {
	prompts []int
	texts   []string
	tools   map[int][]string
}

func (s *seen) Prompt(st *FileState, f File, text string) {
	s.prompts = append(s.prompts, st.Turn)
	s.texts = append(s.texts, text)
}

func (s *seen) Tools(st *FileState, f File, cwd, branch string, calls []ToolCall) {
	if s.tools == nil {
		s.tools = map[int][]string{}
	}
	for _, c := range calls {
		s.tools[st.Turn] = append(s.tools[st.Turn], c.Name)
	}
}

func TestTurnsAndPrompts(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	lines := []string{
		`{"type":"user","sessionId":"s","message":{"role":"user","content":"fix CAT-12 please"}}`,
		ln{sid: "s", id: "a", out: 5, tools: []string{`{"command":"ls"}`}}.String(),
		`{"type":"user","sessionId":"s","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":"out"}]}}`,
		ln{sid: "s", id: "b", out: 6}.String(),
		`{"type":"user","sessionId":"s","isMeta":true,"message":{"role":"user","content":"<local-command-caveat>"}}`,
		`{"type":"user","sessionId":"other","message":{"role":"user","content":"carried over by a resume"}}`,
		`{"type":"user","sessionId":"s","message":{"role":"user","content":[{"type":"text","text":"second"},{"type":"image"}]}}`,
		ln{sid: "s", id: "c", out: 7, tools: []string{`{"file_path":"/x"}`}}.String(),
		`{"type":"user","sessionId":"s","message":{"role":"user","content":"tru`, // still being written
	}
	os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644)
	var ob seen
	st := &FileState{}
	r, err := ReadFile(File{Path: p, Session: "s"}, st, Options{Final: true, Observer: &ob})
	if err != nil {
		t.Fatal(err)
	}
	if st.Turn != 2 || len(ob.prompts) != 2 || ob.prompts[0] != 1 || ob.prompts[1] != 2 || ob.texts[1] != "second" {
		t.Fatalf("turns: st.Turn=%d prompts=%v", st.Turn, ob.prompts)
	}
	turn := map[string]int{}
	for _, m := range r.Messages {
		turn[m.ID] = m.Turn
	}
	if turn["a"] != 1 || turn["b"] != 1 || turn["c"] != 2 {
		t.Errorf("message turns = %v", turn)
	}
	if strings.Join(ob.tools[1], ",") != "Bash" || strings.Join(ob.tools[2], ",") != "Bash" {
		t.Errorf("tools = %v", ob.tools)
	}
	// The partial last line is not read (no line break), so a later read sees it whole.
	var got string
	if !FirstPrompt(File{Path: p, Session: "s"}, 1<<20, func(s string) { got = s }) || got != "fix CAT-12 please" {
		t.Errorf("FirstPrompt = %q", got)
	}
	if FirstPrompt(File{Path: p, Session: "s"}, 10, func(string) {}) {
		t.Error("FirstPrompt within 10 bytes")
	}
}
