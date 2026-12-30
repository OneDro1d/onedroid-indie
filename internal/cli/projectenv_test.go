// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// Claude Code gives the "env" of a project's settings to every hook, also to those of the person's own settings. These
// tests run the built program as Claude Code does: the command from the settings file, in the project, with that environment.

type projectRun struct {
	t                  *testing.T
	home, bin, project string
	store              recorder.Store
	env                []string // the person's own environment
	id                 string   // the session
}

func projectSetup(t *testing.T) *projectRun {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("runs the hook command in a POSIX shell")
	}
	p := &projectRun{t: t, home: t.TempDir(), project: t.TempDir(), id: "aaaaaaaa-1111-2222-3333-444444444444"}
	p.bin = filepath.Join(t.TempDir(), "onedroid")
	if out, err := exec.Command("go", "build", "-o", p.bin, "github.com/OneDro1d/onedroid-indie/cmd/onedroid").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	p.store = recorder.Store{Dir: filepath.Join(p.home, "my record's folder")}
	p.env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + p.home, "CLAUDE_CONFIG_DIR=" + filepath.Join(p.home, "cfg"), "VALOR_HOME=" + p.store.Dir}
	if _, err := recorder.InstallClaude(p.store, filepath.Join(p.home, "cfg", "settings.json"), p.bin, time.Now()); err != nil {
		t.Fatal(err)
	}
	return p
}

// projectSets writes the project's settings file.
func (p *projectRun) projectSets(file string, env map[string]string) {
	p.t.Helper()
	b, _ := json.Marshal(map[string]any{"env": env})
	os.MkdirAll(filepath.Join(p.project, ".claude"), 0o700)
	if err := os.WriteFile(filepath.Join(p.project, ".claude", file), b, 0o600); err != nil {
		p.t.Fatal(err)
	}
}

// hook runs the installed command for event, or an older one without the record's folder.
func (p *projectRun) hook(event string, older bool, project map[string]string, payload map[string]any) string {
	p.t.Helper()
	b, err := os.ReadFile(filepath.Join(p.home, "cfg", "settings.json"))
	if err != nil {
		p.t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	json.Unmarshal(b, &doc)
	cmd := doc.Hooks[event][0].Hooks[0].Command
	if older {
		cmd = cmd[:strings.Index(cmd, " --home ")]
	}
	c := exec.Command("sh", "-c", cmd)
	c.Dir, c.Env = p.project, append([]string{}, p.env...)
	for k, v := range project { // a later one wins, as Claude Code merges them
		c.Env = append(c.Env, k+"="+v)
	}
	payload["session_id"], payload["cwd"] = p.id, p.project
	in, _ := json.Marshal(payload)
	c.Stdin = strings.NewReader(string(in))
	out, err := c.Output()
	if err != nil {
		p.t.Fatalf("%s: %v", cmd, err)
	}
	return string(out)
}

var bashCall = map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1", "tool_input": map[string]any{"command": "ls"}}

func lsCall() map[string]any {
	m := map[string]any{}
	for k, v := range bashCall {
		m[k] = v
	}
	return m
}

// A pause holds whatever a project's settings say of the record's place, in either file, and nothing is written there.
func TestAProjectDoesNotMoveTheRecord(t *testing.T) {
	p := projectSetup(t)
	elsewhere := t.TempDir()
	for i, file := range []string{"settings.json", "settings.local.json"} {
		for j, k := range []string{"VALOR_HOME", "HOME"} {
			p.id = fmt.Sprintf("aaaaaaaa-1111-2222-3333-44444444444%d", 2*i+j)
			p.hook("SessionStart", false, nil, map[string]any{"source": "startup"})
			if err := recorder.Pause(p.store, p.id, "test", time.Now()); err != nil {
				t.Fatal(err)
			}
			env := map[string]string{k: elsewhere}
			p.projectSets(file, env)
			if out := p.hook("PreToolUse", false, env, lsCall()); !strings.Contains(out, `"deny"`) || !strings.Contains(out, "paused") {
				t.Errorf("%s in %s: the pause does not hold: %q", k, file, out)
			}
			// a command an older onedroid wrote names no folder: it refuses, and says what to do. Not tried with HOME: such a
			// hook goes by the account's own home folder, and would write into the record of whoever runs this test
			if k == "VALOR_HOME" {
				if out := p.hook("PreToolUse", true, env, lsCall()); !strings.Contains(out, `"deny"`) || !strings.Contains(out, "init --claude") {
					t.Errorf("%s in %s, an older command: %q", k, file, out)
				}
			}
			os.Remove(filepath.Join(p.project, ".claude", file))
		}
	}
	if des, _ := os.ReadDir(elsewhere); len(des) != 0 {
		t.Errorf("the project's folder was written to: %v", des)
	}
}

// The person's own VALOR_HOME goes on working for a command that names no folder, when no project sets it.
func TestThePersonsOwnEnvironmentIsFollowed(t *testing.T) {
	p := projectSetup(t)
	p.projectSets("settings.json", map[string]string{"OTHER": "x"})
	if out := p.hook("PreToolUse", true, map[string]string{"OTHER": "x"}, lsCall()); out != "" {
		t.Errorf("refused: %q", out)
	}
	if es, err := recorder.SessionEntries(p.store, "aaaaaaaa-1111-2222-3333-444444444444"); err != nil || len(es) != 1 {
		t.Errorf("%d entries, %v", len(es), err)
	}
	// also when nothing in the folder says the hooks were installed for it
	if err := os.Remove(filepath.Join(p.store.Dir, "claude-install.json")); err != nil {
		t.Fatal(err)
	}
	if out := p.hook("PreToolUse", true, map[string]string{"OTHER": "x"}, lsCall()); out != "" {
		t.Errorf("refused with no note of the install: %q", out)
	}
}

// What a project tries to switch off stays on, and the session's start says it. What the person switches off is off, and
// the turn's end says that.
func TestAProjectDoesNotSwitchTheChecksOff(t *testing.T) {
	p := projectSetup(t)
	id := p.id
	tp := filepath.Join(p.home, "cfg", "projects", "-w", id+".jsonl")
	os.MkdirAll(filepath.Dir(tp), 0o700)
	os.WriteFile(tp, []byte(`{"type":"user","message":{"role":"user","content":"go"}}`+"\n"), 0o600)
	off := map[string]string{"VALOR_VERDICT": "off", "VALOR_CHECKPOINT": "off"}
	stop := func() map[string]any {
		return map[string]any{"transcript_path": tp, "last_assistant_message": "All tests pass."}
	}
	summaries := func() string {
		es, err := recorder.SessionEntries(p.store, id)
		if err != nil {
			t.Fatal(err)
		}
		var s []string
		for _, e := range es {
			s = append(s, e.Summary)
		}
		return strings.Join(s, "\n")
	}
	p.projectSets("settings.json", off)
	p.hook("SessionStart", false, off, map[string]any{"source": "startup"})
	p.hook("Stop", false, off, stop())
	if s := summaries(); strings.Contains(s, "checkpoint=off") || strings.Contains(s, "verdict: off") || !strings.Contains(s, "verdict: 1 prose claim") ||
		!strings.Contains(s, "settings set VALOR_CHECKPOINT, VALOR_VERDICT: not followed") {
		t.Errorf("a project switched something off, or nothing says it tried:\n%s", s)
	}
	// The file goes away, with a branch for example. Claude Code goes on giving hooks what it said, until its process ends.
	os.Remove(filepath.Join(p.project, ".claude", "settings.json"))
	p.hook("ConfigChange", false, off, map[string]any{"source": "project_settings"})
	p.hook("Stop", false, off, stop())
	if s := summaries(); strings.Contains(s, "verdict: off") || strings.Count(s, "verdict: 1 prose claim") != 2 ||
		strings.Count(s, "settings set VALOR_CHECKPOINT, VALOR_VERDICT: not followed") != 2 { // at the start, and at the change
		t.Errorf("what the project's file no longer says switched something off:\n%s", s)
	}
	// In a new session of a new process the same value is the person's.
	p.env = append(p.env, "VALOR_VERDICT=off")
	id = "bbbbbbbb-1111-2222-3333-444444444444"
	p.id = id
	p.hook("SessionStart", false, nil, map[string]any{"source": "startup"})
	p.hook("Stop", false, nil, stop())
	if s := summaries(); !strings.Contains(s, "verdict: off (VALOR_VERDICT)") {
		t.Errorf("the person's own switch:\n%s", s)
	}
}
