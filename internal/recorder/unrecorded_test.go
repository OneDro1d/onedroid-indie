// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A session Claude Code ran and no hook recorded has no line in the record. doctor finds it in Claude Code's transcripts,
// and says when a project's settings switched the hooks off.
func TestDoctorNamesASessionNoHookRecorded(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	project := t.TempDir()
	os.MkdirAll(filepath.Join(project, ".claude"), 0o700)
	os.MkdirAll(filepath.Join(project, "sub"), 0o700)
	ran := func(id, cwd string, at time.Time, kind string) {
		dir := filepath.Join(filepath.Dir(settings), "projects", "-w")
		os.MkdirAll(dir, 0o700)
		line := fmt.Sprintf(`{"type":%q,"cwd":%q,"timestamp":%q,"message":{"role":%q,"content":[]}}`+"\n", kind, cwd, at.UTC().Format(time.RFC3339Nano), kind)
		p := filepath.Join(dir, id+".jsonl")
		os.WriteFile(p, []byte(line), 0o600)
		os.Chtimes(p, at.Add(time.Second), at.Add(time.Second))
	}
	later := time.Now().Add(time.Minute)
	const a, b = "aaaaaaaa-0000-0000-0000-000000000001", "aaaaaaaa-0000-0000-0000-000000000002"
	ran(a, filepath.Join(project, "sub"), later, "assistant")
	ran("before-the-install", project, time.Now().Add(-time.Hour), "assistant")
	// one that began before the install and went on after it: its file is new, the session is not
	ran("before-and-after", project, time.Now().Add(-time.Hour), "assistant")
	os.Chtimes(filepath.Join(filepath.Dir(settings), "projects", "-w", "before-and-after.jsonl"), later, later)
	ran("no-answer-yet", project, later, "user")
	ran(hbSession, project, later, "assistant")
	fire(t, s, "SessionStart", map[string]any{"source": "startup"}) // hbSession is recorded

	found := func() []Finding {
		var out []Finding
		for _, f := range Inspect(s, settings, "", time.Now()).Findings {
			if strings.Contains(f.Text, "nothing of it is recorded") {
				out = append(out, f)
			}
		}
		return out
	}
	fs := found()
	if len(fs) != 1 || fs[0].Session != a || fs[0].Severity != "problem" || !strings.Contains(fs[0].Text, "The hooks did not run") {
		t.Fatalf("%+v", fs)
	}
	for _, name := range []string{"settings.json", "settings.local.json"} {
		p := filepath.Join(project, ".claude", name)
		os.WriteFile(p, []byte(`{"disableAllHooks":true}`), 0o600)
		if fs = found(); len(fs) != 1 || !strings.Contains(fs[0].Text, p+" switches every hook off") {
			t.Errorf("%s: %+v", name, fs)
		}
		os.WriteFile(p, []byte(`{"disableAllHooks":false}`), 0o600)
	}
	ran(b, project, later.Add(time.Minute), "assistant")
	if fs = found(); len(fs) != 2 || fs[0].Session != b {
		t.Errorf("two sessions: %+v", fs)
	}
	// Claude Code wrote down that the kit's hook ran: the record is in another home, and nothing is missing
	p := filepath.Join(filepath.Dir(settings), "projects", "-w", b+".jsonl")
	old, _ := os.ReadFile(p)
	for command, want := range map[string]int{"'/opt/onedroid' hook claude Stop --home '/other/.valor'": 1, "/opt/other-tool --stop": 2} {
		l := fmt.Sprintf(`{"type":"system","subtype":"stop_hook_summary","hookCount":1,"hookInfos":[{"command":%q,"durationMs":5}]}`+"\n", command)
		os.WriteFile(p, append(append([]byte{}, old...), l...), 0o600)
		os.Chtimes(p, later.Add(time.Minute), later.Add(time.Minute))
		if fs = found(); len(fs) != want {
			t.Errorf("%s ran at the turn's end: %+v", command, fs)
		}
	}
	// asked about one session, doctor looks at that one only
	for _, f := range Inspect(s, settings, "1111", time.Now()).Findings {
		if strings.Contains(f.Text, "nothing of it is recorded") {
			t.Errorf("another session was named: %+v", f)
		}
	}
}
