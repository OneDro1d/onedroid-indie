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

// The review of 10 Nov: the verdict printed transcript text with the
// generic rules applied but not the developer's registered keys. A registered key of a shape no
// rule knows, in the agent's final message and in a command it ran, must reach neither the text
// nor the JSON output.
func TestVerdictHidesRegisteredKeys(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	cfg := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	tail := strings.Join([]string{"Zq7Lm2Xv", "9RtK4wPn", "6HdS"}, "")
	key := "acme_" + tail // no generic rule knows this shape
	if err := recorder.AddKey(recorder.Store{Dir: home}, "acme-deploy", key, time.Now()); err != nil {
		t.Fatal(err)
	}
	session := "aaaabbbb-2222-3333-4444-555555555555"
	line := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) }
	lines := []string{
		line(map[string]any{"type": "user", "cwd": "/w", "message": map[string]any{"role": "user", "content": "deploy it"}}),
		line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": "toolu_k", "name": "Bash", "input": map[string]any{"command": "deploy --token " + key + " && echo ok"}}}}}),
		line(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "toolu_k", "content": "ok"}}}, "toolUseResult": map[string]any{"stdout": "ok"}}),
		line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": "Done. I ran `deploy --token " + key + " && echo ok` and it printed ok. The key was\n" + key}}}}),
	}
	proj := filepath.Join(cfg, "projects", "-w")
	os.MkdirAll(proj, 0o700)
	os.WriteFile(filepath.Join(proj, session+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600)

	for _, args := range [][]string{{"verdict", session}, {"verdict", session, "--json"}} {
		var out, errb bytes.Buffer
		if code := run(args, nil, &out, &errb); code != 0 {
			t.Fatalf("%v: %d %s", args, code, errb.String())
		}
		if strings.Contains(out.String(), tail) {
			t.Errorf("%v printed the registered key", args)
		}
		if !strings.Contains(out.String(), "[REDACTED:own-key]") {
			t.Errorf("%v: no own-key marker in:\n%s", args, out.String())
		}
	}
}
