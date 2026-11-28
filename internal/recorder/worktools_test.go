// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// askedAfter runs one turn with the given tool calls (name, input, tool_use_id), each a PreToolUse then a PostToolUse
// as Claude Code sends them, and says whether the Stop hook asked.
func askedAfter(t *testing.T, s Store, calls ...[3]any) bool {
	t.Helper()
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "go"})
	for _, c := range calls {
		p := map[string]any{"tool_name": c[0], "tool_input": c[1]}
		if id, _ := c[2].(string); id != "" {
			p["tool_use_id"] = id
		}
		answer(t, s, "PreToolUse", p)
		p["tool_response"] = map[string]any{}
		answer(t, s, "PostToolUse", p)
	}
	out := answer(t, s, "Stop", map[string]any{"last_assistant_message": "Done."})
	return strings.Contains(string(out), `"decision":"block"`)
}

func bash(cmd, id string) [3]any { return [3]any{"Bash", map[string]any{"command": cmd}, id} }

func askOn(t *testing.T, s Store) {
	t.Helper()
	c := LoadConfig(s)
	c.ClaimsAsk = true
	if err := SaveConfig(s, c); err != nil {
		t.Fatal(err)
	}
}

// A Bash call that cannot change anything (ls, cat, grep, git log) is not work; one that can is.
func TestBashCountsOnlyWhenItCanChangeSomething(t *testing.T) {
	s := store(t)
	askOn(t, s)
	for i, cmd := range []string{"ls -la", "cat a.go", "grep -n foo a.go", "git log --oneline -3", "git status"} {
		if askedAfter(t, s, bash(cmd, "toolu_ro"+string(rune('a'+i)))) {
			t.Errorf("asked after %q", cmd)
		}
	}
	for i, cmd := range []string{"rm a.go", "go test ./...", "echo x > a.go", "git commit -m x", "sed -i s/a/b/ a.go"} {
		if !askedAfter(t, s, bash(cmd, "toolu_rw"+string(rune('a'+i)))) {
			t.Errorf("not asked after %q", cmd)
		}
	}
}

// The judgement is made on the whole command, never on the cut or one-line summary the record keeps: a change past the
// summary's cut, or on a second line, is work.
func TestBashIsJudgedOnTheWholeCommand(t *testing.T) {
	s := store(t)
	askOn(t, s)
	long := "ls " + strings.Repeat("x", 5000) + "; rm a.go"
	if !askedAfter(t, s, bash(long, "toolu_long")) {
		t.Error("a change past the summary's cut was not work")
	}
	if !askedAfter(t, s, bash("ls\nrm a.go", "toolu_nl")) {
		t.Error("a change on a second line was not work")
	}
	// hash mode keeps no command text at all: still judged
	c := LoadConfig(s)
	c.Text, c.HashText = ModeHash, true
	SaveConfig(s, c)
	if askedAfter(t, s, bash("ls", "toolu_h1")) {
		t.Error("hash mode: asked after ls")
	}
	if !askedAfter(t, s, bash("rm a.go", "toolu_h2")) {
		t.Error("hash mode: not asked after rm")
	}
}

// What is not known to be harmless counts: a Bash call with no tool_use_id, or whose note could not be written.
func TestBashThatCannotBeTiedToItsNoteCounts(t *testing.T) {
	s := store(t)
	askOn(t, s)
	if !askedAfter(t, s, bash("ls", "")) {
		t.Error("a Bash call without a tool_use_id did not count")
	}
	if !askedAfter(t, s, bash("ls", "../../config")) {
		t.Error("a tool_use_id that walks a path did not count")
	}
	// the notes folder is a symlink: never written through, so the call counts
	s2 := store(t)
	askOn(t, s2)
	elsewhere := t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(s2.Dir, "claims-readonly")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if !askedAfter(t, s2, bash("ls", "toolu_sym")) {
		t.Error("a read-only call noted through a symlinked folder did not count")
	}
	if fs, _ := os.ReadDir(elsewhere); len(fs) != 0 {
		t.Errorf("wrote through the symlink: %v", fs)
	}
}

// The third check of #22 (N6): another PreToolUse hook may rewrite the command, so the note made for what PreToolUse
// saw must not clear what ran. PostToolUse judges the command again and drops the note.
func TestRewrittenCommandIsJudgedAtPostToolUse(t *testing.T) {
	s := store(t)
	askOn(t, s)
	turnRaw := func(pre, post json.RawMessage, id string) bool {
		answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "go"})
		answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": pre, "tool_use_id": id})
		answer(t, s, "PostToolUse", map[string]any{"tool_name": "Bash", "tool_input": post, "tool_use_id": id, "tool_response": map[string]any{}})
		out := answer(t, s, "Stop", map[string]any{"last_assistant_message": "Done."})
		return strings.Contains(string(out), `"decision":"block"`)
	}
	turn := func(pre, post map[string]any, id string) bool {
		answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "go"})
		answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": pre, "tool_use_id": id})
		p := map[string]any{"tool_name": "Bash", "tool_use_id": id, "tool_response": map[string]any{}}
		if post != nil {
			p["tool_input"] = post
		}
		answer(t, s, "PostToolUse", p)
		out := answer(t, s, "Stop", map[string]any{"last_assistant_message": "Done."})
		return strings.Contains(string(out), `"decision":"block"`)
	}
	if !turn(map[string]any{"command": "ls"}, map[string]any{"command": "rm a.go"}, "toolu_rw1") {
		t.Error("PreToolUse ls, PostToolUse rm a.go: not asked")
	}
	if !turn(map[string]any{"command": "ls"}, nil, "toolu_rw2") {
		t.Error("PreToolUse ls, PostToolUse with no command: not asked")
	}
	if turn(map[string]any{"command": "ls"}, map[string]any{"command": "ls"}, "toolu_rw3") {
		t.Error("PreToolUse ls, PostToolUse ls: asked")
	}
	// The fourth check of #22 (N2): Go's JSON reading ignores key case, so {"command":"rm a.go","Command":"ls"} read as
	// "ls". Only the exact key counts, and a second spelling of it makes the input unreadable: work.
	twoKeys := json.RawMessage(`{"command":"rm a.go","Command":"ls"}`) // raw: a map would sort the keys
	if !turnRaw(twoKeys, twoKeys, "toolu_rw4") {
		t.Error(`{"command":"rm a.go","Command":"ls"}: not asked`)
	}
}

// The fourth check of #22 (N1): a call that got no PostToolUse (interrupted) kept the note PreToolUse made. Only a
// PostToolUse that judges the command that ran as harmless clears the call now.
func TestBashWithoutPostToolUseCounts(t *testing.T) {
	s := store(t)
	askOn(t, s)
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "go"})
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}, "tool_use_id": "toolu_np1"})
	out := answer(t, s, "Stop", map[string]any{"last_assistant_message": "Done."})
	if !strings.Contains(string(out), `"decision":"block"`) {
		t.Error("PreToolUse ls with no PostToolUse: not asked")
	}
}

// A read-only note of one tool call does not clear a changing one in the same turn.
func TestOneReadOnlyCallDoesNotClearTheTurn(t *testing.T) {
	s := store(t)
	askOn(t, s)
	if !askedAfter(t, s, bash("rm a.go", "toolu_1"), bash("ls", "toolu_2")) {
		t.Error("ls after rm cleared the turn")
	}
}

func TestWorkTool(t *testing.T) {
	var c Config
	for name, want := range map[string]bool{
		"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true,
		"Read": false, "Grep": false, "Glob": false, "TodoWrite": false, "WebFetch": false, "Task": false,
		"mcp__onedroid__engram-prod__engram_update":                true,
		"mcp__onedroid__gmail_create_draft":                        true,
		"mcp__onedroid__slack-pww__slack_update_list_record":       true,
		"mcp__optima__trello-optima__trelloWriteCard":              true,
		"mcp__onedroid__supabase__delete_branch":                   true,
		"mcp__onedroid__gdrive_upload_file":                        true,
		"mcp__onedroid__engram-prod__engram_set_object_visibility": true,
		"mcp__onedroid__slack-pww__slack_send_message":             false,
		"mcp__onedroid__social__ayrshare_post_to_twitter":          false,
		"mcp__onedroid__gmail_reply_to_email":                      false,
		"mcp__onedroid__get_file_upload_url":                       false,
		"mcp__onedroid__supabase__get_publishable_keys":            false,
		"mcp__onedroid__supabase__list_edge_functions":             false,
		"mcp__onedroid__engram-prod__engram_search":                false,
		"mcp__onedroid__slack-pww__slack_read_canvas":              false,
		"mcp__onedroid__start_here":                                false,
		"mcp__onedroid__gsheets_offset":                            false, // "set" is a word, not a substring
		// writes the second check of #22 found uncounted (N4): their verb was on no list
		"mcp__onedroid__router_call_tool":                      true, // proxies any tool, a write among them
		"mcp__onedroid__jira_transition_issue":                 true,
		"mcp__onedroid__monday-pww__change_item_column_values": true,
		"mcp__optima__betterstack__resolve_incident":           true,
		"mcp__onedroid__engram-prod__engram_link":              true,
		"mcp__onedroid__hub_clone":                             true,
		"mcp__onedroid__supabase-onedroid__pause_project":      true,
		"mcp__optima__betterstack__upsert_catalog_records":     true,
		"mcp__onedroid__gsheets_reset":                         true,
		"mcp__onedroid__engram-prod__engram_create_token":      true,
		"mcp__onedroid__nuntius-public__rotate_key":            true,
		"mcp__onedroid__gmail_forward_email":                   false, // a message sent, like send and reply
		"mcp__onedroid__gsheets_clear_cells":                   true,  // third check (N5)
		"mcp__onedroid__supabase-onedroid__rebase_branch":      true,
		"mcp__onedroid__supabase-onedroid__submit_feedback":    true,
	} {
		if got := WorkTool(c, name); got != want {
			t.Errorf("WorkTool(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestWorkToolConfig(t *testing.T) {
	c := Config{WorkTools: &WorkTools{
		Count: []string{"send", "mcp__x__start_here"},
		Skip:  []string{"mcp__x__engram_update", "delete"},
	}}
	for name, want := range map[string]bool{
		"mcp__x__slack_send_message": true,  // a counted word
		"mcp__x__start_here":         true,  // a counted tool
		"mcp__x__engram_update":      false, // a skipped tool beats its word
		"mcp__y__engram_update":      true,  // only that tool
		"mcp__x__delete_branch":      false, // a skipped word
		"Edit":                       true,  // the file tools always count
	} {
		if got := WorkTool(c, name); got != want {
			t.Errorf("WorkTool(%q) = %v, want %v", name, got, want)
		}
	}
	// a built-in file tool cannot be skipped, and Bash is judged by its command, never by a list
	c.WorkTools.Skip = append(c.WorkTools.Skip, "Edit", "Bash")
	if !WorkTool(c, "Edit") {
		t.Error("Edit was skipped")
	}
}

func TestMCPWriteIsWorkAndSendIsNot(t *testing.T) {
	s := store(t)
	askOn(t, s)
	if !askedAfter(t, s, [3]any{"mcp__onedroid__engram-prod__engram_update", map[string]any{"object_id": "x"}, "toolu_m1"}) {
		t.Error("an MCP update was not work")
	}
	if askedAfter(t, s, [3]any{"mcp__onedroid__engram-prod__engram_search", map[string]any{"query": "x"}, "toolu_m2"},
		[3]any{"mcp__nuntius__nuntius_send", map[string]any{"text": "x"}, "toolu_m3"}) {
		t.Error("an MCP search and a send were work")
	}
	c := LoadConfig(s)
	c.WorkTools = &WorkTools{Count: []string{"send"}}
	SaveConfig(s, c)
	if !askedAfter(t, s, [3]any{"mcp__nuntius__nuntius_send", map[string]any{"text": "x"}, "toolu_m4"}) {
		t.Error("send counted in the config was not work")
	}
}

func TestSessionEndRemovesTheNotes(t *testing.T) {
	s := store(t)
	askOn(t, s)
	askedAfter(t, s, bash("ls", "toolu_e1"))
	d := filepath.Join(s.Dir, "claims-readonly", sess)
	if _, err := os.Stat(filepath.Join(d, "toolu_e1")); err != nil {
		t.Fatalf("no note: %v", err)
	}
	answer(t, s, "SessionEnd", map[string]any{"reason": "exit"})
	if _, err := os.Stat(d); !os.IsNotExist(err) {
		t.Fatalf("the session's notes are still there: %v", err)
	}
}

func TestWorkToolWord(t *testing.T) {
	for _, w := range []string{"send", "update", "a1"} {
		if err := ValidWorkToolEntry(w); err != nil {
			t.Errorf("%q: %v", w, err)
		}
	}
	for _, w := range []string{"", "Send ", "up date", "mcp__x", "../x", strings.Repeat("a", 200)} {
		if err := ValidWorkToolEntry(w); err == nil {
			t.Errorf("%q accepted", w)
		}
	}
	if err := ValidWorkToolEntry("mcp__x__slack_send_message"); err != nil {
		t.Error(err)
	}
}
