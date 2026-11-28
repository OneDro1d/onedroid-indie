package attrib

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/transcript"
)

// Every turn read since the mark keeps its own owner, however many turns followed it in the
// same read: the review of 26 Oct found turns older than the last four lost theirs
// and fell through to the cwd rule.
func TestOldTurnKeepsItsOwner(t *testing.T) {
	base, a, b, _ := tree(t)
	tr := &Tracker{Res: NewResolver(filepath.Join(base, "claude-home"))}
	A, B := RealKey(a), RealKey(b)
	st := &transcript.FileState{}
	f := transcript.File{Path: "x.jsonl", Session: "s"}
	notepad := filepath.Join(base, "else")
	prompt := func() { st.Turn++; tr.Prompt(st, f, "placeholder") }

	prompt()
	tr.Tools(st, f, notepad, "", []transcript.ToolCall{call("Edit", map[string]string{"file_path": filepath.Join(a, "x.go")})})
	for i := 0; i < 6; i++ {
		prompt()
		tr.Tools(st, f, notepad, "", []transcript.ToolCall{call("Edit", map[string]string{"file_path": filepath.Join(b, "y.go")})})
	}
	if o, r := tr.Owners(st, transcript.Message{Turn: 1, CWD: notepad}, nil); !reflect.DeepEqual(o, []string{A}) || r != RulePaths {
		t.Fatalf("turn 1 of 7: %v %s, want [%s] paths", o, r, A)
	}
	if o, _ := tr.Owners(st, transcript.Message{Turn: 7, CWD: notepad}, nil); !reflect.DeepEqual(o, []string{B}) {
		t.Fatalf("turn 7: %v", o)
	}
}

// Once a read's messages are attributed, the turns no message can still need are dropped: the
// file's current turn and the turns of messages still open stay.
func TestPruneTurns(t *testing.T) {
	st := &transcript.FileState{Turn: 9, Open: []*transcript.Message{{ID: "m", Turn: 7}}}
	for n := 1; n <= 9; n++ {
		st.Turns = append(st.Turns, transcript.TurnInfo{N: n, Ended: n < 9})
	}
	PruneTurns(st)
	var kept []int
	for _, ti := range st.Turns {
		kept = append(kept, ti.N)
	}
	if !reflect.DeepEqual(kept, []int{7, 8, 9}) {
		t.Fatalf("kept %v, want [7 8 9]", kept)
	}
	st.Open = nil
	PruneTurns(st)
	if len(st.Turns) != 1 || st.Turns[0].N != 9 {
		t.Fatalf("with nothing open: %+v", st.Turns)
	}
}

// An edit tool names its target in one field. The text it writes is not a path: a
// Write into repository A whose content mentions a file of B belongs to A alone.
func TestEditContentIsNotAPath(t *testing.T) {
	base, a, b, _ := tree(t)
	tr := &Tracker{Res: NewResolver(filepath.Join(base, "claude-home"))}
	A := RealKey(a)
	st := &transcript.FileState{}
	f := transcript.File{Path: "x.jsonl", Session: "s"}
	notepad := filepath.Join(base, "else")
	st.Turn++
	tr.Prompt(st, f, "placeholder")
	tr.Tools(st, f, notepad, "", []transcript.ToolCall{
		call("Write", map[string]string{"file_path": filepath.Join(a, "notes.md"), "content": "see " + filepath.ToSlash(filepath.Join(b, "README")) + " for details"}),
		call("Edit", map[string]string{"file_path": filepath.Join(a, "x.go"), "old_string": "// " + filepath.ToSlash(b), "new_string": "// moved"}),
		call("MultiEdit", map[string]any{"file_path": filepath.Join(a, "y.go"), "edits": []any{map[string]string{"old_string": filepath.ToSlash(b) + "/z", "new_string": "z"}}}),
	})
	if o, r := tr.Owners(st, transcript.Message{Turn: 1, CWD: notepad}, nil); !reflect.DeepEqual(o, []string{A}) || r != RulePaths {
		t.Fatalf("owners %v %s, want [%s] paths", o, r, A)
	}
}

// A path with a space in it is one path: as a tool's named path field, and quoted in a command.
func TestPathWithSpace(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "my repo")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	R := RealKey(repo)
	tr := &Tracker{Res: NewResolver(filepath.Join(base, "claude-home"))}
	f := transcript.File{Path: "x.jsonl", Session: "s"}
	notepad := filepath.Join(base, "else")
	for _, c := range []transcript.ToolCall{
		call("Read", map[string]string{"file_path": filepath.Join(repo, "a.go")}),
		call("Bash", map[string]string{"command": `cat "` + filepath.ToSlash(filepath.Join(repo, "a.go")) + `" | head`}),
		call("Bash", map[string]string{"command": `wc -l '` + filepath.ToSlash(filepath.Join(repo, "b.go")) + `'`}),
	} {
		st := &transcript.FileState{}
		st.Turn++
		tr.Prompt(st, f, "placeholder")
		tr.Tools(st, f, notepad, "", []transcript.ToolCall{c})
		if o, r := tr.Owners(st, transcript.Message{Turn: 1, CWD: notepad}, nil); !reflect.DeepEqual(o, []string{R}) || r != RulePaths {
			t.Errorf("%s %s: owners %v %s, want [%s] paths", c.Name, c.Input, o, r, R)
		}
	}
}
