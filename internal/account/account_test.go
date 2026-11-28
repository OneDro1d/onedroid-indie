package account

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/attrib"
	"github.com/OneDro1d/onedroid-indie/internal/mark"
	"github.com/OneDro1d/onedroid-indie/internal/transcript"
)

func TestMainTranscriptAndPromptKey(t *testing.T) {
	root := t.TempDir()
	main := filepath.Join(root, "proj", "sess-1.jsonl")
	sub := filepath.Join(root, "proj", "sess-1", "subagents", "workflows", "wf", "agent-x.jsonl")
	if got := mainTranscript(transcript.Message{File: sub, Session: "sess-1", Sub: true}); got != main {
		t.Errorf("sub-agent: %q", got)
	}
	if got := mainTranscript(transcript.Message{File: main, Session: "sess-1"}); got != main {
		t.Errorf("main: %q", got)
	}
	os.MkdirAll(filepath.Dir(main), 0o755)
	os.WriteFile(main, []byte(`{"type":"user","sessionId":"sess-1","message":{"role":"user","content":"placeholder CAT-42 text"}}`+"\n"), 0o644)
	got := PromptKey(main, func(text string) string {
		if strings.Contains(text, "CAT-42") {
			return "CAT-42"
		}
		return ""
	})
	if got != "CAT-42" || PromptKey("", nil) != "" {
		t.Errorf("PromptKey = %q", got)
	}
}

// Run splits a two-repository turn between them: the shares add up to the turn.
func TestRunSplitsAcrossCheckouts(t *testing.T) {
	base := t.TempDir()
	a, b := filepath.Join(base, "a"), filepath.Join(base, "b")
	os.MkdirAll(filepath.Join(a, ".git"), 0o755)
	os.MkdirAll(filepath.Join(b, ".git"), 0o755)
	root := filepath.Join(base, "projects")
	p := filepath.Join(root, "proj", "s.jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	esc := func(s string) string { return strings.ReplaceAll(filepath.ToSlash(s), `"`, `\"`) }
	os.WriteFile(p, []byte(`{"type":"user","sessionId":"s","message":{"role":"user","content":"x"}}
{"type":"assistant","sessionId":"s","timestamp":"2026-10-22T10:00:00Z","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":101,"output_tokens":3},"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"`+esc(a)+`/x"}},{"type":"tool_use","name":"Write","input":{"file_path":"`+esc(b)+`/y"}}]}}
`), 0o644)
	var total transcript.Tokens
	for _, top := range []string{a, b} {
		self := Self{Top: top, Res: attrib.NewResolver(filepath.Join(base, "claude")), Roots: []string{root}}
		r := Run(self, transcript.NewStore(), mark.NewTally(), Window{})
		if r.Partial || r.Tally.Others.Total() == 0 {
			t.Errorf("%s: %+v", top, r.Tally)
		}
		for _, v := range r.Tally.ByModel {
			total.Add(v)
		}
	}
	if total.Input != 101 || total.Output != 3 {
		t.Errorf("together %+v", total)
	}
}
