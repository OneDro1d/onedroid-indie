// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// doctor finds the kit's hooks whatever the binary is called (a review of #33: a copy named kitx was told "none
// of the kit's hooks").
func TestDoctorUnderAnotherName(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	cfg := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	bin := filepath.Join(t.TempDir(), "kitx")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	if _, err := recorder.InstallClaude(recorder.Store{Dir: home}, filepath.Join(cfg, "settings.json"), bin, time.Now()); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"doctor"}, nil, &out, &errb); code != 0 || strings.Contains(out.String(), "none of the kit's hooks") {
		t.Fatalf("doctor under the name kitx: %d\n%s", code, out.String())
	}
}

// A tool call Claude Code refused before it ran (a <tool_use_error> result, no hook event) is shown on its own line
// and is not a gap: doctor exits 0 and writes nothing into the record.
func TestDoctorShowsRefusedCallsApart(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	cfg := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	bin := filepath.Join(t.TempDir(), "valor")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	st := recorder.Store{Dir: home}
	if _, err := recorder.InstallClaude(st, filepath.Join(cfg, "settings.json"), bin, time.Now()); err != nil {
		t.Fatal(err)
	}
	const sid = "99999999-2222-3333-4444-555555555555"
	line := func(typ string, block map[string]any) string {
		l := map[string]any{"type": typ, "message": map[string]any{"role": typ, "content": []any{block}}}
		if typ == "user" { // the result Claude Code writes itself beside the message for a call it turned down
			l["toolUseResult"] = "Error: String to replace not found in file."
		}
		b, _ := json.Marshal(l)
		return string(b)
	}
	proj := filepath.Join(cfg, "projects", "-x")
	os.MkdirAll(proj, 0o700)
	tr := line("assistant", map[string]any{"type": "tool_use", "id": "toolu_e", "name": "Edit", "input": map[string]any{}}) + "\n" +
		line("user", map[string]any{"type": "tool_result", "tool_use_id": "toolu_e", "is_error": true,
			"content": "<tool_use_error>String to replace not found in file.</tool_use_error>"}) + "\n"
	if err := os.WriteFile(filepath.Join(proj, sid+".jsonl"), []byte(tr), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []string{"SessionStart", "SessionEnd"} {
		p, _ := json.Marshal(map[string]any{"session_id": sid, "hook_event_name": ev, "source": "startup", "reason": "exit"})
		recorder.Hook(st, ev, bytes.NewReader(p), time.Now())
	}
	var out, errb bytes.Buffer
	if code := run([]string{"doctor"}, nil, &out, &errb); code != 0 {
		t.Fatalf("doctor exit %d, want 0 (a refused call is not a gap):\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "1 tool call(s) refused by Claude Code before they ran (not gaps)") {
		t.Fatalf("no refused line:\n%s", out.String())
	}
	if strings.Contains(out.String(), "gap(s) in the record") || strings.Contains(out.String(), "never reached") {
		t.Fatalf("a gap was reported:\n%s", out.String())
	}
}

// doctor's exit code, and its closing line only when a finding is about a session's record.
func TestDoctorCommand(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	cfg := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	bin := filepath.Join(t.TempDir(), "valor")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)

	var out, errb bytes.Buffer
	if code := run([]string{"doctor"}, nil, &out, &errb); code != 1 || !strings.Contains(out.String(), "no Claude Code settings") {
		t.Fatalf("no settings: %d\n%s", code, out.String())
	}
	if strings.Contains(out.String(), "written into that session's record") {
		t.Errorf("closing line printed with no session finding:\n%s", out.String())
	}
	// The test binary is not named valor, so install as `onedroid init --claude` would from a real one.
	if _, err := recorder.InstallClaude(recorder.Store{Dir: home}, filepath.Join(cfg, "settings.json"), bin, time.Now()); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := run([]string{"doctor"}, nil, &out, &errb); code != 0 || !strings.HasPrefix(strings.Split(out.String(), "\n\n")[1], "OK:") {
		t.Fatalf("after init: %d\n%s", code, out.String())
	}
}
