// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// A synthetic AWS-style access key id, split so this file never holds it whole.
var (
	keyTail = strings.Join([]string{"QX7Z3R9K", "2M4P6T8V"}, "")
	fakeKey = "AKIA" + keyTail
)

func store(t *testing.T) Store { return Store{Dir: filepath.Join(t.TempDir(), "valor")} }

func fire(t *testing.T, s Store, event string, p map[string]any) {
	t.Helper()
	if _, ok := p["session_id"]; !ok {
		p["session_id"] = "11111111-2222-3333-4444-555555555555"
	}
	p["hook_event_name"] = event
	b, _ := json.Marshal(p)
	Hook(s, event, bytes.NewReader(b), time.Now())
}

func entries(t *testing.T, s Store, session string) []record.Entry {
	t.Helper()
	ss, err := Find(s, session)
	if err != nil {
		t.Fatal(err)
	}
	es, err := Entries(ss)
	if err != nil {
		t.Fatal(err)
	}
	return es
}

// Every registered event is recorded as one valid entry, in sequence order, with the kind the
// mapping names; a SessionEnd adds the transcript's hash.
func TestEveryEventRecorded(t *testing.T) {
	s := store(t)
	tp := filepath.Join(t.TempDir(), "t.jsonl")
	os.WriteFile(tp, []byte(`{"type":"user"}`+"\n"), 0o600)
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": "use key " + fakeKey + " to list the bucket"})
	fire(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1",
		"tool_input": map[string]any{"command": "curl -H 'k: " + fakeKey + "' https://api.example.org/v1/x"}})
	fire(t, s, "PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1",
		"tool_input": map[string]any{"command": "ls"}, "tool_response": map[string]any{"stdout": "id " + fakeKey}})
	fire(t, s, "PostToolUseFailure", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_2", "error": "exit 1"})
	fire(t, s, "PermissionDenied", map[string]any{"tool_name": "Write", "reason": "denied by user"})
	fire(t, s, "SubagentStart", map[string]any{"agent_id": "a1", "agent_type": "Explore"})
	fire(t, s, "SubagentStop", map[string]any{"agent_id": "a1", "agent_type": "Explore"})
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "Done. The key " + fakeKey + " works."})
	fire(t, s, "ConfigChange", map[string]any{"source": "user_settings", "file_path": "/home/u/.claude/settings.json"})
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})

	es := entries(t, s, "1111")
	want := []record.Kind{record.KindSessionStart, record.KindPrompt, record.KindToolCall, record.KindToolResult,
		record.KindToolFailure, record.KindPermissionDenied, record.KindSubagentStart, record.KindSubagentStop,
		record.KindAssistantMessage, record.KindConfigChange, record.KindSessionEnd, record.KindTranscript}
	if len(es) != len(want) {
		t.Fatalf("%d entries, want %d: %+v", len(es), len(want), es)
	}
	for i, e := range es {
		if e.Sequence != int64(i) || e.Kind != want[i] {
			t.Errorf("entry %d: seq %d kind %s, want seq %d kind %s", i, e.Sequence, e.Kind, i, want[i])
		}
		if err := record.ValidateEntry(e); err != nil {
			t.Errorf("entry %d invalid: %v", i, err)
		}
	}
	if got := es[2].Hosts; len(got) != 1 || got[0] != "api.example.org" {
		t.Errorf("hosts %v", got)
	}
	if es[6].AgentInstanceID != "a1" {
		t.Errorf("sub-agent id %q", es[6].AgentInstanceID)
	}
	if !strings.Contains(es[1].Summary, "[REDACTED:aws-access-key-id]") {
		t.Errorf("prompt summary not redacted: %q", es[1].Summary)
	}
	ss, _ := Find(s, "1111")
	if !ss.Ended || ss.Gaps != 0 {
		t.Errorf("session %+v", ss)
	}
}

// No text the agent saw is kept: the key is in no file under the store, while every prompt, tool
// input and result has a hash-only manifest the entry points to.
func TestNoPayloadKept(t *testing.T) {
	s := store(t)
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": "deploy with " + fakeKey})
	fire(t, s, "PreToolUse", map[string]any{"tool_name": "Write", "tool_input": map[string]any{"file_path": "/r/.env", "content": "K=" + fakeKey}})
	fire(t, s, "PostToolUse", map[string]any{"tool_name": "Read", "tool_response": map[string]any{"content": "K=" + fakeKey}})
	filepath.Walk(s.Dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			if b, _ := os.ReadFile(p); bytes.Contains(b, []byte(keyTail)) {
				t.Errorf("%s holds the key", p)
			}
		}
		return nil
	})
	b, err := os.ReadFile(filepath.Join(s.sessions(), "11111111-2222-3333-4444-555555555555.manifests.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	refs := map[string]bool{}
	for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var m record.Manifest
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatal(err)
		}
		if !m.HashOnly() || len(m.SHA256Whole) != 64 {
			t.Errorf("manifest not hash-only: %s", line)
		}
		if err := record.ValidateManifest(m); err != nil {
			t.Errorf("manifest invalid: %v", err)
		}
		refs[m.EvidenceRef] = true
	}
	for _, e := range entries(t, s, "1111") {
		if !refs[e.EvidenceRef] {
			t.Errorf("entry %d evidence_ref %q has no manifest", e.Sequence, e.EvidenceRef)
		}
	}
}

// A Bash command sending a key in a bearer header put the whole key in the
// summary. Neither a Stripe-shaped key nor an opaque bearer token may reach any file now.
func TestBearerHeaderKeyNotKept(t *testing.T) {
	stripeTail := strings.Join([]string{"9fLq2WxZ", "7dRt4KmP", "3vHs"}, "")
	opaqueTail := strings.Join([]string{"Q2w-E3r_", "T4y.U5i~", "O6p"}, "")
	s := store(t)
	fire(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1",
		"tool_input": map[string]any{"command": "curl -H 'Authorization: Bearer sk_" + "live_" + stripeTail + "' https://api.stripe.com/v1/charges"}})
	fire(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_2",
		"tool_input": map[string]any{"command": "curl -H \"authorization: bearer " + opaqueTail + "\" https://api.example.org/"}})
	filepath.Walk(s.Dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			b, _ := os.ReadFile(p)
			for _, tail := range []string{stripeTail, opaqueTail} {
				if bytes.Contains(b, []byte(tail)) {
					t.Errorf("%s holds a key", p)
				}
			}
		}
		return nil
	})
	es := entries(t, s, "1111")
	if len(es) != 2 || !strings.Contains(es[0].Summary, "[REDACTED:stripe-secret-key]") ||
		!strings.Contains(es[1].Summary, "[REDACTED:bearer-token]") {
		t.Fatalf("summaries: %+v", es)
	}
}

// A payload that cannot be read as a hook event is a collection_gap, never silence.
func TestUnparseableIsGap(t *testing.T) {
	s := store(t)
	Hook(s, "PreToolUse", strings.NewReader("{not json"), time.Now())
	es := entries(t, s, Unattributed)
	if len(es) != 1 || es[0].Kind != record.KindCollectionGap {
		t.Fatalf("%+v", es)
	}
}

// An event the kit does not register writes nothing.
func TestUnknownEventIgnored(t *testing.T) {
	s := store(t)
	Hook(s, "Notification", strings.NewReader(`{"session_id":"s"}`), time.Now())
	if list, _ := Sessions(s); len(list) != 0 {
		t.Fatalf("%+v", list)
	}
}

// A session silent for StaleAfter with no session_end gets one collection_gap; an ended session,
// a recent one and the excepted one get none, and a flagged session is not flagged twice.
func TestFlagOpen(t *testing.T) {
	s := store(t)
	for _, id := range []string{"old-open", "old-ended", "recent-open", "current"} {
		fire(t, s, "SessionStart", map[string]any{"session_id": id})
	}
	fire(t, s, "SessionEnd", map[string]any{"session_id": "old-ended"})
	past := time.Now().Add(-2 * StaleAfter)
	for _, id := range []string{"old-open", "old-ended", "current"} {
		os.Chtimes(filepath.Join(s.sessions(), id+".jsonl"), past, past)
	}
	if n := FlagOpen(s, time.Now(), "current"); n != 1 {
		t.Fatalf("flagged %d, want 1", n)
	}
	if n := FlagOpen(s, time.Now(), "current"); n != 0 {
		t.Fatalf("flagged again: %d", n)
	}
	got := map[string]Session{}
	list, _ := Sessions(s)
	for _, ss := range list {
		got[ss.ID] = ss
	}
	if !got["old-open"].Flagged || got["old-open"].Gaps != 1 {
		t.Errorf("old-open %+v", got["old-open"])
	}
	for _, id := range []string{"old-ended", "recent-open", "current"} {
		if got[id].Gaps != 0 {
			t.Errorf("%s flagged: %+v", id, got[id])
		}
	}
}

// Hook calls arriving together never share or skip a sequence number.
func TestConcurrentSequence(t *testing.T) {
	s := store(t)
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := `{"session_id":"11111111-2222-3333-4444-555555555555","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"true"}}`
			if _, err := HookChecked(s, "PreToolUse", strings.NewReader(b), time.Now()); err != nil {
				t.Errorf("not recorded: %v", err)
			}
		}()
	}
	wg.Wait()
	es := entries(t, s, "1111")
	if len(es) != 40 {
		t.Fatalf("%d entries", len(es))
	}
	for i, e := range es {
		if e.Sequence != int64(i) {
			t.Fatalf("entry %d has sequence %d", i, e.Sequence)
		}
	}
}

const userSettings = `{
  "model": "opus",
  "hooks": {
    "PreToolUse": [
      { "matcher": "Bash", "hooks": [ { "type": "command", "command": "/usr/local/bin/my-guard" } ] }
    ]
  }
}
`

// Install keeps the user's own settings and hooks, adds each event once however often it runs,
// and uninstall puts the file back byte for byte.
func TestInstallUninstallRoundTrip(t *testing.T) {
	s := store(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(settings, []byte(userSettings), 0o600)
	added, err := InstallClaude(s, settings, "/opt/kit/valor", time.Now())
	if err != nil || len(added) != len(ClaudeEvents) {
		t.Fatalf("added %v, %v", added, err)
	}
	again, err := InstallClaude(s, settings, "/opt/kit/valor", time.Now())
	if err != nil || len(again) != 0 {
		t.Fatalf("second install added %v, %v", again, err)
	}
	b, _ := os.ReadFile(settings)
	var doc map[string]any
	json.Unmarshal(b, &doc)
	if doc["model"] != "opus" || !strings.Contains(string(b), "/usr/local/bin/my-guard") {
		t.Fatalf("user settings lost:\n%s", b)
	}
	if n := strings.Count(string(b), "hook claude PreToolUse"); n != 1 {
		t.Fatalf("PreToolUse hook %d times", n)
	}
	removed, err := UninstallClaude(s, settings)
	if err != nil || len(removed) != len(ClaudeEvents) {
		t.Fatalf("removed %v, %v", removed, err)
	}
	if after, _ := os.ReadFile(settings); string(after) != userSettings {
		t.Fatalf("not restored:\n%s", after)
	}
}

// The rename: hooks installed by `valor` are the kit's too. Installing from `onedroid` moves
// each of them to the new binary in place (none added twice), so they stop running the old binary,
// and uninstall still restores the file byte for byte.
func TestInstallMovesHooksToTheNewBinary(t *testing.T) {
	s := store(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(settings, []byte(userSettings), 0o600)
	if _, err := InstallClaude(s, settings, "/home/dev/go/bin/valor", time.Now()); err != nil {
		t.Fatal(err)
	}
	moved, err := InstallClaude(s, settings, "/home/dev/go/bin/onedroid", time.Now())
	if err != nil || len(moved) != len(ClaudeEvents) {
		t.Fatalf("moved %v, %v", moved, err)
	}
	b, _ := os.ReadFile(settings)
	q := "'" // the POSIX form quotes the program word; the Windows form quotes only when it must
	if runtime.GOOS == "windows" {
		q = ""
	}
	if strings.Contains(string(b), "bin/valor"+q+" hook") || strings.Count(string(b), "bin/onedroid"+q+" hook claude PreToolUse") != 1 ||
		!strings.Contains(string(b), `"onFailure": "block"`) {
		t.Fatalf("after the move:\n%s", b)
	}
	if again, _ := InstallClaude(s, settings, "/home/dev/go/bin/onedroid", time.Now()); len(again) != 0 {
		t.Errorf("a third install changed %v", again)
	}
	if removed, err := UninstallClaude(s, settings); err != nil || len(removed) != len(ClaudeEvents) {
		t.Fatalf("removed %v, %v", removed, err)
	}
	if after, _ := os.ReadFile(settings); string(after) != userSettings {
		t.Fatalf("not restored:\n%s", after)
	}
}

// Under any other name the kit still finds its own hooks: a second install adds none, uninstall removes them all.
func TestInstallUnderAnotherName(t *testing.T) {
	s := store(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(settings, []byte(userSettings), 0o600)
	if added, err := InstallClaude(s, settings, "/opt/tools/kitx", time.Now()); err != nil || len(added) != len(ClaudeEvents) {
		t.Fatalf("added %v %v", added, err)
	}
	if again, _ := InstallClaude(s, settings, "/opt/tools/kitx", time.Now()); len(again) != 0 {
		t.Errorf("a second install changed %v", again)
	}
	b, _ := os.ReadFile(settings)
	if n := strings.Count(string(b), "hook claude PreToolUse"); n != 1 {
		t.Errorf("PreToolUse %d times", n)
	}
	if removed, err := UninstallClaude(s, settings); err != nil || len(removed) != len(ClaudeEvents) {
		t.Fatalf("removed %v %v", removed, err)
	}
	if after, _ := os.ReadFile(settings); string(after) != userSettings {
		t.Fatalf("not restored:\n%s", after)
	}
}

// When the user changed their settings after the install, uninstall removes only the kit's hooks
// and keeps the change.
func TestUninstallKeepsLaterChanges(t *testing.T) {
	s := store(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(settings, []byte(userSettings), 0o600)
	InstallClaude(s, settings, "/opt/kit/valor", time.Now())
	b, _ := os.ReadFile(settings)
	var doc map[string]any
	json.Unmarshal(b, &doc)
	doc["theme"] = "dark"
	nb, _ := json.Marshal(doc)
	os.WriteFile(settings, nb, 0o600)
	if _, err := UninstallClaude(s, settings); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(settings)
	if strings.Contains(string(after), "hook claude") || !strings.Contains(string(after), `"theme": "dark"`) ||
		!strings.Contains(string(after), "my-guard") {
		t.Fatalf("after uninstall:\n%s", after)
	}
}

// With no settings file, install creates one and uninstall removes it again.
func TestInstallCreatesAndRemoves(t *testing.T) {
	s := store(t)
	settings := filepath.Join(t.TempDir(), "claude", "settings.json")
	if _, err := InstallClaude(s, settings, "/opt/kit/valor", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := UninstallClaude(s, settings); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(settings); !os.IsNotExist(err) {
		t.Fatalf("settings left behind: %v", err)
	}
}

// A settings file that is not JSON is left alone.
func TestInstallRefusesBrokenSettings(t *testing.T) {
	s := store(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(settings, []byte("{ not json"), 0o600)
	if _, err := InstallClaude(s, settings, "/opt/kit/valor", time.Now()); err == nil {
		t.Fatal("installed into a broken file")
	}
	if b, _ := os.ReadFile(settings); string(b) != "{ not json" {
		t.Fatalf("file changed: %s", b)
	}
}

// The command matcher recognises the kit's hook wherever the binary lives, and nothing else.
func TestOursMatcher(t *testing.T) {
	for _, c := range []string{"/opt/kit/valor hook claude Stop", `"/home/a b/valor" hook claude Stop`,
		`C:\tools\valor.exe hook claude Stop`, "onedroid hook claude SessionEnd", `'/a b/onedroid' hook claude Stop --home '/it'\''s/.valor'`,
		`C:/t/onedroid.exe hook claude Stop --home C:/Users/x/.valor`} {
		if !reOurs.MatchString(c) {
			t.Errorf("not recognised: %s", c)
		}
	}
	// The kit's hooks are known by their shape, `<program> hook claude <one of the kit's events>`, whatever the
	// binary is called (a review of #33: a copy named kitx installed twice and could not uninstall).
	for _, c := range []string{"/opt/tools/kitx hook claude PreToolUse", "notvalor hook claude Stop"} {
		if !reOurs.MatchString(c) {
			t.Errorf("a renamed binary's hook not recognised: %s", c)
		}
	}
	for _, c := range []string{"/usr/local/bin/my-guard", "onedroid hook prepare-commit-msg", "/x/other hook claude NotAnEvent",
		"/x/other hook claude Stop --extra", "hook claude Stop", "/x/o hook claude Stop --home", "/x/o hook claude Stop --home '/a' x", "/x/o hook claude Stop --home /a; rm x"} {
		if reOurs.MatchString(c) {
			t.Errorf("wrongly recognised: %s", c)
		}
	}
	want := `'/home/a b/valor' hook claude Stop`
	if got := hookCommand("/home/a b/valor", "Stop"); got != want {
		t.Errorf("quoted command %s", got)
	}
}

// A session id that is not a plain name cannot name a file outside the store.
func TestSessionIDNeverAPath(t *testing.T) {
	s := store(t)
	fire(t, s, "SessionStart", map[string]any{"session_id": "../../etc/passwd"})
	files, _ := filepath.Glob(filepath.Join(s.sessions(), "*.jsonl"))
	if len(files) != 1 || !strings.HasPrefix(filepath.Base(files[0]), "h-") {
		t.Fatalf("%v", files)
	}
}
