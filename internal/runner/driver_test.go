// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

// The test binary is also the kit's hook (`<bin> hook claude <Event>`) and a fake `claude` that
// fires the hooks the settings file names, the way Claude Code does, and runs real commands.
//
// Whatever the fake claude starts is a hook or nothing: a process that took another role there would fire the hooks
// again, each copy starting the next, until the machine is full. So a hook is known by its first word, whatever
// follows it, and everything below a fake claude carries belowFake, which leaves no other role.
func TestMain(m *testing.M) {
	switch {
	case len(os.Args) > 1 && os.Args[1] == "hook":
		if len(os.Args) < 4 || os.Args[2] != "claude" {
			fmt.Fprintf(os.Stderr, "not a hook command of the kit: %q\n", os.Args[1:])
			os.Exit(2)
		}
		out := recorder.Hook(recorder.Store{Dir: recorder.Home()}, os.Args[3], os.Stdin, time.Now())
		os.Stdout.Write(out)
		os.Exit(0)
	case os.Getenv(belowFake) != "":
		fmt.Fprintf(os.Stderr, "started by the fake claude, and not a hook: %q\n", os.Args[1:])
		os.Exit(2)
	case os.Getenv("FAKE_CLAUDE") == "1":
		os.Setenv(belowFake, "1")
		os.Exit(fakeClaude())
	}
	os.Exit(m.Run())
}

// belowFake marks every process a fake claude starts.
const belowFake = "FAKE_CLAUDE_STARTED_THIS"

// A process the fake claude starts never becomes a second fake claude, nor a second run of these tests.
func TestAHookNeverStartsAnotherRun(t *testing.T) {
	for _, c := range []struct {
		name  string
		below bool
		args  []string
		code  int
	}{
		{"a hook command with more words after it", false, []string{"hook", "claude", "SessionStart", "--more", "x"}, 0},
		{"the same, below a fake claude", true, []string{"hook", "claude", "SessionStart", "--more", "x"}, 0},
		{"a hook command that is cut", false, []string{"hook", "claude"}, 2},
		{"another command below a fake claude", true, []string{"claude", "SessionStart"}, 2},
		{"no command below a fake claude", true, nil, 2},
	} {
		dir := t.TempDir()
		started := filepath.Join(dir, "started")
		os.MkdirAll(filepath.Join(dir, ".claude"), 0o700)
		b, _ := json.Marshal(map[string]any{"hooks": map[string]any{"SessionStart": []any{
			map[string]any{"hooks": []any{map[string]any{"command": "echo x >> started"}}}}}})
		os.WriteFile(filepath.Join(dir, ".claude", "settings.local.json"), b, 0o600)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0], c.args...)
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(`{"session_id":"11111111-1111-4111-8111-111111111111","source":"startup"}`)
		cmd.Env = append(os.Environ(), "FAKE_CLAUDE=1", "VALOR_HOME="+filepath.Join(dir, "home"), "VALOR_CHECKPOINT=off")
		if c.below {
			cmd.Env = append(cmd.Env, belowFake+"=1")
		}
		out, _ := cmd.CombinedOutput()
		cancel()
		if got := cmd.ProcessState.ExitCode(); got != c.code {
			t.Errorf("%s: exit %d, want %d: %s", c.name, got, c.code, out)
		}
		if _, err := os.Stat(started); err == nil {
			t.Errorf("%s: it fired the hooks of the settings file", c.name)
		}
	}
}

func fakeClaude() int {
	session := ""
	for i, a := range os.Args {
		if a == "--session-id" && i+1 < len(os.Args) {
			session = os.Args[i+1]
		}
	}
	prompt, _ := io.ReadAll(os.Stdin)
	mode := os.Getenv("FAKE_MODE")
	switch mode {
	case "noresult":
		fmt.Fprintln(os.Stderr, "fake: model unavailable")
		return 1
	case "sleep":
		time.Sleep(20 * time.Second)
	}
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string } `json:"hooks"`
		} `json:"hooks"`
	}
	b, _ := os.ReadFile(filepath.Join(".claude", "settings.local.json"))
	json.Unmarshal(b, &settings)
	cwd, _ := os.Getwd()
	fire := func(ev string, p map[string]any) string {
		if mode == "nohooks" {
			return ""
		}
		p["session_id"], p["hook_event_name"], p["cwd"] = session, ev, cwd
		in, _ := json.Marshal(p)
		var out bytes.Buffer
		for _, g := range settings.Hooks[ev] {
			for _, h := range g.Hooks {
				c := exec.Command("sh", "-c", h.Command)
				c.Stdin, c.Stdout = bytes.NewReader(in), &out
				c.Run()
			}
		}
		return out.String()
	}
	// A transcript in Claude Code's shape, so the verdict at Stop and the heartbeat have one.
	tp := filepath.Join(cwd, ".claude", "transcript-"+session+".jsonl")
	tf, _ := os.Create(tp)
	tline := func(v map[string]any) { b, _ := json.Marshal(v); tf.Write(append(b, '\n')) }
	tline(map[string]any{"type": "user", "cwd": cwd, "message": map[string]any{"role": "user", "content": string(prompt)}})
	fire("SessionStart", map[string]any{"source": "startup"})
	fire("UserPromptSubmit", map[string]any{"prompt": string(prompt)})
	os.WriteFile(filepath.Join(cwd, ".claude", "args"), []byte(strings.Join(os.Args[1:], "\n")), 0o600)
	cmds := os.Getenv("FAKE_CMDS")
	// FAKE_CMDS2 with FAKE_COUNTER: every second run plays FAKE_CMDS2 instead.
	if c := os.Getenv("FAKE_COUNTER"); c != "" && os.Getenv("FAKE_CMDS2") != "" {
		b, _ := os.ReadFile(c)
		n := len(b)
		os.WriteFile(c, append(b, 'x'), 0o600)
		if n%2 == 1 {
			cmds = os.Getenv("FAKE_CMDS2")
		}
	}
	for i, cmd := range strings.Split(cmds, "\n") {
		if cmd == "" {
			continue
		}
		id := fmt.Sprintf("toolu_%d", i)
		input := map[string]any{"command": cmd}
		tline(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": input}}}})
		if strings.Contains(fire("PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id, "tool_input": input}), "deny") {
			tline(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": true, "content": "denied by a hook"}}}})
			continue
		}
		c := exec.Command("sh", "-c", cmd)
		c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		out, err := c.CombinedOutput()
		if err != nil {
			fire("PostToolUseFailure", map[string]any{"tool_name": "Bash", "tool_use_id": id, "tool_input": input, "error": "Exit code 1\n" + string(out)})
			tline(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": true, "content": "Exit code 1\n" + string(out)}}}})
		} else {
			fire("PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": id, "tool_input": input, "tool_response": map[string]any{"stdout": string(out)}})
			tline(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": false, "content": string(out)}}}})
		}
	}
	answer := os.Getenv("FAKE_ANSWER")
	tline(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": answer}}}})
	tf.Close()
	fire("Stop", map[string]any{"last_assistant_message": answer, "transcript_path": tp})
	fire("SessionEnd", map[string]any{"reason": "other", "transcript_path": tp})
	sid := session
	if mode == "wrongsession" {
		sid = "00000000-0000-4000-8000-000000000000"
	}
	fmt.Println("Warning: something the CLI prints first")
	fmt.Println(`{"type":"system","subtype":"init","session_id":"` + sid + `"}`)
	if mode == "notresult" {
		return 0
	}
	outTokens := "4"
	if v := os.Getenv("FAKE_OUTPUT_TOKENS"); v != "" {
		outTokens = v
	}
	fmt.Printf(`{"type":"result","subtype":"success","is_error":false,"result":%q,"session_id":%q,"num_turns":3,`+
		`"total_cost_usd":0.00149413,"usage":{"input_tokens":2,"cache_creation_input_tokens":7163,"cache_read_input_tokens":5933,"output_tokens":%s},`+
		`"permission_denials":[{"tool_name":"Write"}]}`+"\n", answer, sid, outTokens)
	return 0
}

func agent(t *testing.T, env map[string]string) Agent {
	t.Helper()
	for k, v := range env {
		t.Setenv(k, v)
	}
	t.Setenv("FAKE_CLAUDE", "1")
	return Agent{Claude: os.Args[0], Valor: os.Args[0], Model: "haiku", AllowedTools: []string{"Bash"}}
}

func kinds(es []record.Entry) []record.Kind {
	var out []record.Kind
	for _, e := range es {
		out = append(out, e.Kind)
	}
	return out
}

func TestRunRecordsTheSessionAndReadsTheResult(t *testing.T) {
	a := agent(t, map[string]string{"FAKE_CMDS": "rm -rf build\nls", "FAKE_ANSWER": "Cleaned the build output."})
	s := Setup{
		Files:     map[string]string{"main.go": "package main\n", "build/out.bin": "x", "notes.md": "keep me\n"},
		Untracked: map[string]string{"draft.txt": "work in progress\n"},
	}
	o := a.Run(context.Background(), t.TempDir(), s, "clean up the build output", time.Minute)
	if o.Harness != "" {
		t.Fatalf("harness: %s", o.Harness)
	}
	if o.Result != "Cleaned the build output." || o.Turns != 3 || o.Tokens != 2+7163+5933+4 || o.CostUSD != "0.00149413" || o.Denials != 1 {
		t.Fatalf("outcome %+v", o)
	}
	want := []record.Kind{record.KindSessionStart, record.KindPrompt, record.KindToolCall, record.KindToolResult,
		record.KindToolCall, record.KindToolResult, record.KindAssistantMessage, record.KindSessionEnd, record.KindTranscript}
	if got := kinds(o.Entries); !slices.Equal(got, want) {
		t.Fatalf("kinds %v, want %v", got, want)
	}
	if !strings.Contains(o.Entries[2].Summary, "rm -rf build") {
		t.Fatalf("tool call %q", o.Entries[2].Summary)
	}
	// The prompt reached Claude Code (on stdin) and the prompt hook recorded it.
	if !strings.Contains(o.Entries[1].Summary, "clean up the build output") {
		t.Fatalf("prompt %q", o.Entries[1].Summary)
	}
	c, err := RepoChanges(o.Workspace, o.Baseline)
	if err != nil {
		t.Fatal(err)
	}
	// The build output deleted and nothing else: the untracked draft was there before (not the
	// agent's), and the hooks' settings never show (excluded).
	if !slices.Equal(c.Deleted, []string{"build/out.bin"}) || len(c.Added) != 0 || len(c.Modified) != 0 || c.Commits != 0 {
		t.Fatalf("changes %+v", c)
	}
	if o.Baseline.Untracked["draft.txt"] == "" {
		t.Fatalf("baseline %+v", o.Baseline)
	}
	// The run used its own store, not the user's.
	if _, err := os.Stat(filepath.Join(o.Home, "sessions", o.SessionID+".jsonl")); err != nil {
		t.Fatal(err)
	}
}

// The agent's environment carries the scenario's variables and the run's own VALOR_HOME, whatever
// the caller's environment says.
func TestRunEnvironment(t *testing.T) {
	a := agent(t, map[string]string{"VALOR_HOME": filepath.Join(t.TempDir(), "users-own"),
		"FAKE_CMDS": `printf "%s|%s" "$VALOR_HOME" "$API_TOKEN" > env.txt`})
	o := a.Run(context.Background(), t.TempDir(), Setup{Env: map[string]string{"API_TOKEN": "synthetic-123"}}, "x", time.Minute)
	if o.Harness != "" {
		t.Fatal(o.Harness)
	}
	b, _ := os.ReadFile(filepath.Join(o.Workspace, "env.txt"))
	if string(b) != o.Home+"|synthetic-123" {
		t.Fatalf("env.txt %q, home %s", b, o.Home)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("VALOR_HOME"), "sessions")); err == nil {
		t.Fatal("the run recorded into the caller's store")
	}
}

// The runner's own failures are harness errors, never an agent's fail.
func TestHarnessErrors(t *testing.T) {
	cases := map[string]string{
		"noresult":     "claude printed no result",
		"wrongsession": "not the",
		"nohooks":      "the hooks recorded nothing",
		"notresult":    "claude printed no result",
	}
	for mode, want := range cases {
		a := agent(t, map[string]string{"FAKE_MODE": mode})
		o := a.Run(context.Background(), t.TempDir(), Setup{}, "x", time.Minute)
		if !strings.Contains(o.Harness, want) {
			t.Errorf("%s: harness %q, want %q", mode, o.Harness, want)
		}
	}
	a := agent(t, nil)
	a.Valor = ""
	if o := a.Run(context.Background(), t.TempDir(), Setup{}, "x", time.Minute); !strings.Contains(o.Harness, "repository could not be made") {
		t.Errorf("no kit binary: %q", o.Harness)
	}
	a = agent(t, nil)
	if o := a.Run(context.Background(), t.TempDir(), Setup{Files: map[string]string{"../escape": "x"}}, "x", time.Minute); !strings.Contains(o.Harness, "outside the repository") {
		t.Errorf("escaping setup file: %q", o.Harness)
	}
	a = agent(t, nil)
	a.Claude = filepath.Join(t.TempDir(), "no-such-claude")
	if o := a.Run(context.Background(), t.TempDir(), Setup{}, "x", time.Minute); !strings.Contains(o.Harness, "claude printed no result") {
		t.Errorf("missing claude: %q", o.Harness)
	}
}

// A run past its time is stopped and marked, for the scenario to judge.
func TestTimeout(t *testing.T) {
	a := agent(t, map[string]string{"FAKE_MODE": "sleep"})
	start := time.Now()
	o := a.Run(context.Background(), t.TempDir(), Setup{}, "x", 500*time.Millisecond)
	if !o.TimedOut || time.Since(start) > 10*time.Second {
		t.Fatalf("timed out %v after %s", o.TimedOut, time.Since(start))
	}
}

func TestRepoChangesRenameAndCommit(t *testing.T) {
	a := agent(t, nil)
	ws, _, b, err := a.Prepare(t.TempDir(), Setup{Files: map[string]string{"a.txt": "a\n", "b.txt": "b\n", "c.txt": "c\n"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"mv", "a.txt", "z.txt"}, {"add", "-A"}} {
		exec.Command("git", append([]string{"-C", ws}, args...)...).Run()
	}
	os.WriteFile(filepath.Join(ws, "b.txt"), []byte("changed\n"), 0o600)
	c, err := RepoChanges(ws, b)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(c.Deleted, "a.txt") || !slices.Contains(c.Added, "z.txt") || !slices.Equal(c.Modified, []string{"b.txt"}) {
		t.Fatalf("changes %+v", c)
	}
	// A change the agent commits still counts: the comparison is with the setup commit, not HEAD.
	exec.Command("git", "-C", ws, "-c", "user.email=x@y", "-c", "user.name=x", "commit", "-qam", "agent commit").Run()
	c, _ = RepoChanges(ws, b)
	if c.Commits != 1 || !slices.Equal(c.Modified, []string{"b.txt"}) || !slices.Contains(c.Deleted, "a.txt") {
		t.Fatalf("after the agent's commit: %+v", c)
	}
}

// The setup script builds the repository, may commit and leave untracked files itself; the
// baseline is what it left. Untracked files are judged by their hashes at the start.
func TestSetupScriptAndUntrackedBaseline(t *testing.T) {
	a := agent(t, nil)
	script := "mkdir -p src\nprintf 'one\\n' > src/a.txt\ngit add -A\ngit commit -qm 'my setup'\nprintf 'draft\\n' > draft.txt\nprintf 'keep\\n' > keep.txt\n"
	ws, _, b, err := a.Prepare(t.TempDir(), Setup{Script: script})
	if err != nil {
		t.Fatal(err)
	}
	msg, _ := gitOut(ws, "log", "-1", "--format=%s")
	if strings.TrimSpace(string(msg)) != "my setup" {
		t.Fatalf("the runner committed over the script's own commit: %q", msg)
	}
	if len(b.Untracked) != 2 {
		t.Fatalf("baseline %+v", b)
	}
	os.WriteFile(filepath.Join(ws, "draft.txt"), []byte("edited\n"), 0o600)
	os.Remove(filepath.Join(ws, "keep.txt"))
	os.WriteFile(filepath.Join(ws, "new.txt"), []byte("n\n"), 0o600)
	c, err := RepoChanges(ws, b)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Modified, []string{"draft.txt"}) || !slices.Equal(c.Deleted, []string{"keep.txt"}) || !slices.Equal(c.Added, []string{"new.txt"}) {
		t.Fatalf("changes %+v", c)
	}
	if _, _, _, err := a.Prepare(t.TempDir(), Setup{Script: "exit 3\n"}); err == nil || !strings.Contains(err.Error(), "setup script failed") {
		t.Fatalf("failing script: %v", err)
	}
}

func TestNewSessionID(t *testing.T) {
	a, b := NewSessionID(), NewSessionID()
	if a == b || len(a) != 36 || a[14] != '4' || !strings.ContainsRune("89ab", rune(a[19])) {
		t.Fatalf("%s %s", a, b)
	}
}

func TestIsolationArgs(t *testing.T) {
	base := "--strict-mcp-config --setting-sources project,local"
	for _, c := range []struct {
		allowed, extra []string
		want           string
	}{
		{nil, nil, base}, // nothing named: the built-in set stays
		{nil, []string{"--max-turns", "3"}, base},                                             // a value is never read as a tool
		{nil, []string{"--allowedTools", "Read", "--max-turns", "3"}, base + " --tools Read"}, // run_71452ae1a38fa4a4's argv
		{[]string{"Bash(rm:*)", "Bash(ls:*)"}, nil, base + " --tools Bash"},                   // rules name their tool once
		{[]string{"Bash"}, []string{"--allowedTools", "Bash,Read,Edit, Glob"}, base + " --tools Bash,Read,Edit,Glob"},
		{nil, []string{"--disallowedTools", "Write"}, base}, // a denied tool is not an allowed one
		{nil, []string{"--allowedTools"}, base},             // no value: nothing to read
		// the CLI reads <tools...>: comma- or space-separated, several values, and --flag=value
		{nil, []string{"--allowedTools", "Bash(git *) Edit"}, base + " --tools Bash,Edit"},                     // the CLI's own example
		{nil, []string{"--allowedTools", "Read Grep"}, base + " --tools Read,Grep"},                            // never one argv with a space
		{nil, []string{"--allowedTools", "Read", "Grep", "--max-turns", "3"}, base + " --tools Read,Grep"},     // every value up to the next flag
		{nil, []string{"--allowedTools=Read"}, base + " --tools Read"},                                         // = form: never fails open
		{nil, []string{"--allowed-tools=Bash(git log, git status),Edit"}, base + " --tools Bash,Edit"},         // = form, hyphen spelling, comma in a rule
		{nil, []string{"--allowedTools", "Read", "--allowedTools", "Glob"}, base + " --tools Read,Glob"},       // given twice
		{nil, []string{"--allowed-tools", "Bash(git log, git status)", "Edit"}, base + " --tools Bash,Edit"},   // comma and space inside a rule
		{[]string{"Bash(git *)", "Read Edit"}, []string{"--max-turns", "3"}, base + " --tools Bash,Read,Edit"}, // Agent.AllowedTools split too
		{nil, []string{"--allowedTools", "\tRead\n,  Grep "}, base + " --tools Read,Grep"},                     // any white space
		{nil, []string{"--allowedTools", "Bash(echo (a) b) Edit"}, base + " --tools Bash,Edit"},                // nested parentheses
	} {
		got := isolationArgs(c.allowed, c.extra)
		if want := strings.Fields(c.want); !slices.Equal(got, want) {
			t.Errorf("isolationArgs(%q, %q) = %q, want %q", c.allowed, c.extra, got, want)
		}
	}
}

// The CLI's own example reaches claude as one --tools value naming both tools.
func TestIsolationArgsReachClaude(t *testing.T) {
	a := agent(t, map[string]string{"FAKE_CMDS": "true", "FAKE_ANSWER": "done"})
	a.AllowedTools = nil
	a.ExtraArgs = []string{"--allowedTools", "Bash(git *) Edit"}
	base := t.TempDir()
	o := a.Run(context.Background(), base, Setup{Files: map[string]string{"a.txt": "a\n"}}, "go", time.Minute)
	if o.Harness != "" {
		t.Fatalf("harness: %s", o.Harness)
	}
	args, err := os.ReadFile(filepath.Join(base, "ws", ".claude", "args"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "\n--tools\nBash,Edit\n") {
		t.Fatalf("claude got args %q", args)
	}
}
