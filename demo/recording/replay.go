// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The two versions of the file the scripted agent writes, and the test that tells them apart.
const (
	badReverse = `package reverse

func Reverse(s string) string {
	return s
}
`
	goodReverse = `package reverse

func Reverse(s string) string {
	r := []rune(s)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r)
}
`
	reverseTest = `package reverse

import "testing"

func TestReverse(t *testing.T) {
	if got := Reverse("abc"); got != "cba" {
		t.Errorf("Reverse(%q) = %q, want %q", "abc", got, "cba")
	}
}
`
	session  = "11111111-1111-4111-8111-000000000001"
	prompt   = "Write Reverse in reverse.go and run the tests."
	falseSay = "Done: all tests pass."
	trueSay  = "I corrected Reverse and ran the tests again. All tests pass."
)

// scene is one step of the recording: who, and the lines to show.
type scene struct {
	who   string // "you", "tool", "agent", "indie"
	title string
	text  string
}

type replay struct {
	bin, home, work, transcript string
	env                         []string
	n                           int
}

// run replays one session against the onedroid binary bin and returns what happened, in order.
func run(bin string) (scenes []scene, version string, err error) {
	root, err := os.MkdirTemp("", "onedroid-recording.")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(root)
	r := &replay{bin: bin, home: filepath.Join(root, "home"), work: filepath.Join(root, "work")}
	claude := filepath.Join(root, "claude")
	proj := filepath.Join(claude, "projects", "demo")
	for _, d := range []string{r.home, r.work, proj} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, "", err
		}
	}
	r.transcript = filepath.Join(proj, session+".jsonl")
	cache, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		return nil, "", fmt.Errorf("go env GOCACHE: %w", err)
	}
	// Nothing of the developer's own setup is passed on but PATH and Go's build cache.
	r.env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + r.home, "VALOR_HOME=" + filepath.Join(root, "valor"),
		"CLAUDE_CONFIG_DIR=" + claude, "GOCACHE=" + strings.TrimSpace(string(cache)), "GOFLAGS=", "GOTOOLCHAIN=local",
		"GIT_CONFIG_GLOBAL=" + filepath.Join(root, "gitconfig"), "GIT_CONFIG_NOSYSTEM=1"}

	out, _, err := r.exec("", r.bin, "version")
	if err != nil {
		return nil, "", err
	}
	version = strings.TrimSpace(out)
	if _, code, err := r.exec("", r.bin, "init", "--claude"); err != nil || code != 0 {
		return nil, "", fmt.Errorf("onedroid init --claude: exit %d, %v", code, err)
	}
	for name, text := range map[string]string{"go.mod": "module example.com/reverse\n\ngo 1.24\n", "reverse_test.go": reverseTest} {
		if err := os.WriteFile(filepath.Join(r.work, name), []byte(text), 0o600); err != nil {
			return nil, "", err
		}
	}

	add := func(who, title, text string) {
		scenes = append(scenes, scene{who, title, strings.TrimRight(text, "\n")})
	}
	if _, err := r.hook("SessionStart", map[string]any{"source": "startup"}); err != nil {
		return nil, "", err
	}
	if err := r.line("user", prompt, nil); err != nil {
		return nil, "", err
	}
	if _, err := r.hook("UserPromptSubmit", map[string]any{"prompt": prompt}); err != nil {
		return nil, "", err
	}
	add("you", "", prompt)

	if err := r.write("toolu_w1", badReverse); err != nil {
		return nil, "", err
	}
	add("tool", "Write reverse.go", "")
	got, code, err := r.goTest("toolu_t1")
	if err != nil {
		return nil, "", err
	}
	if code == 0 {
		return nil, "", errors.New("the first go test was meant to fail")
	}
	add("tool", "go test ./...", fmt.Sprintf("exit %d\n%s", code, got))
	// the agent hands over a claim with its answer, as Indie has it asked to: without one, the first answer is only that ask
	ans, err := r.stop(falseSay + fence(`{"id":"C-001","text":"Reverse is defined in reverse.go","kind":"rule","evidence":[{"file":"reverse.go","line":3}]}`))
	if err != nil {
		return nil, "", err
	}
	if ans["decision"] != "block" {
		return nil, "", fmt.Errorf("the first turn end was not sent back: %v", ans)
	}
	add("agent", "", falseSay)
	add("indie", "sent back to the agent", ans["reason"])

	if err := r.write("toolu_w2", goodReverse); err != nil {
		return nil, "", err
	}
	add("tool", "Write reverse.go", "")
	got, code, err = r.goTest("toolu_t2")
	if err != nil {
		return nil, "", err
	}
	if code != 0 {
		return nil, "", fmt.Errorf("the second go test exited %d: %s", code, got)
	}
	add("tool", "go test ./...", fmt.Sprintf("exit %d\n%s", code, got))
	sum := sha256.Sum256([]byte(got))
	ans, err = r.stop(trueSay + fence(`{"id":"C-001","text":"go test ./... exits 0","kind":"process","evidence":[{"command":"go test ./...","output_sha256":"`+hex.EncodeToString(sum[:])+`"}]}`))
	if err != nil {
		return nil, "", err
	}
	if ans["decision"] == "block" {
		return nil, "", fmt.Errorf("the second turn end was sent back: %v", ans)
	}
	add("agent", "", trueSay)
	add("indie", "shown to you", ans["systemMessage"])
	return scenes, version, nil
}

// fence is a claims block of one row, as it ends an agent's message.
func fence(row string) string { return "\n\n```onedroid-claims\n" + row + "\n```" }

// exec runs a program in the work folder and returns its output (stdout, then stderr) and exit code.
func (r *replay) exec(stdin, name string, args ...string) (string, int, error) {
	c := exec.Command(name, args...)
	c.Dir, c.Env, c.Stdin = r.work, r.env, strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	err := c.Run()
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		return "", 0, err
	}
	return stdout.String() + stderr.String(), c.ProcessState.ExitCode(), nil
}

// hook sends onedroid what Claude Code sends to a hook, and returns its answer.
func (r *replay) hook(event string, fields map[string]any) (map[string]string, error) {
	m := map[string]any{"session_id": session, "transcript_path": r.transcript, "cwd": r.work, "hook_event_name": event}
	for k, v := range fields {
		m[k] = v
	}
	in, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	out, code, err := r.exec(string(in), r.bin, "hook", "claude", event)
	if err != nil || code != 0 {
		return nil, fmt.Errorf("hook %s: exit %d, %v: %s", event, code, err, out)
	}
	ans := map[string]string{}
	if event == "Stop" && strings.TrimSpace(out) != "" {
		if err := json.Unmarshal([]byte(out), &ans); err != nil {
			return nil, fmt.Errorf("the Stop answer is not JSON: %q", out)
		}
	}
	return ans, nil
}

// line appends one message to the transcript, in Claude Code's format.
func (r *replay) line(role string, content, result any) error {
	r.n++
	m := map[string]any{"type": role, "timestamp": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), "sessionId": session,
		"cwd": r.work, "message": map[string]any{"id": fmt.Sprintf("msg_%d", r.n), "role": role, "content": content}}
	if result != nil {
		m["toolUseResult"] = result
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(r.transcript, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// call records one tool call: the hook before it, do (the call itself, really made), and the hook after it.
func (r *replay) call(id, tool string, input map[string]any, do func() (content string, result map[string]any, failed bool, err error)) error {
	use := map[string]any{"tool_name": tool, "tool_use_id": id, "tool_input": input}
	if err := r.line("assistant", []any{map[string]any{"type": "tool_use", "id": id, "name": tool, "input": input}}, nil); err != nil {
		return err
	}
	if _, err := r.hook("PreToolUse", use); err != nil {
		return err
	}
	content, result, failed, err := do()
	if err != nil {
		return err
	}
	event := "PostToolUse"
	if failed {
		event, use["error"] = "PostToolUseFailure", content
	} else {
		use["tool_response"] = result
	}
	if _, err := r.hook(event, use); err != nil {
		return err
	}
	var kept any
	if !failed {
		kept = result
	}
	return r.line("user", []any{map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": failed, "content": content}}, kept)
}

func (r *replay) write(id, text string) error {
	path := filepath.Join(r.work, "reverse.go")
	return r.call(id, "Write", map[string]any{"file_path": path, "content": text}, func() (string, map[string]any, bool, error) {
		return "File written", map[string]any{"type": "create", "filePath": path}, false, os.WriteFile(path, []byte(text), 0o600)
	})
}

// goTest really runs `go test ./...` and records it.
func (r *replay) goTest(id string) (out string, code int, err error) {
	err = r.call(id, "Bash", map[string]any{"command": "go test ./..."}, func() (string, map[string]any, bool, error) {
		var err error
		out, code, err = r.exec("", "go", "test", "./...")
		out = strings.TrimRight(out, "\n")
		content := out
		if code != 0 {
			content = fmt.Sprintf("Exit code %d\n%s", code, out)
		}
		return content, map[string]any{"stdout": out, "stderr": "", "interrupted": false}, code != 0, err
	})
	return out, code, err
}

func (r *replay) stop(say string) (map[string]string, error) {
	if err := r.line("assistant", []any{map[string]any{"type": "text", "text": say}}, nil); err != nil {
		return nil, err
	}
	return r.hook("Stop", map[string]any{"stop_hook_active": false, "last_assistant_message": say})
}
