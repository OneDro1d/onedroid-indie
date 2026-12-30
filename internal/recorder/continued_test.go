// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

const (
	parentSession = "22222222-2222-3333-4444-555555555555"
	grandSession  = "33333333-2222-3333-4444-555555555555"
)

// copied is a transcript line as Claude Code copies it into the session that continues from.
func copied(line, from string) string {
	return strings.TrimSuffix(line, "}") + `,"forkedFrom":{"sessionId":"` + from + `","messageUuid":"u"}}`
}

// continuedEnv: hooks installed an hour ago, and transcripts by session.
func continuedEnv(t *testing.T, transcripts map[string][]string) (Store, string) {
	t.Helper()
	s := store(t)
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	bin := filepath.Join(t.TempDir(), "onedroid")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	settings := filepath.Join(cfg, "settings.json")
	if _, err := InstallClaude(s, settings, bin, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(cfg, "projects", "p")
	if err := os.MkdirAll(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	for id, lines := range transcripts {
		if err := os.WriteFile(filepath.Join(proj, id+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return s, settings
}

// has writes what the hooks recorded of whole tool calls in a session.
func has(t *testing.T, s Store, session string, ids ...string) {
	t.Helper()
	var es []record.Entry
	for _, id := range ids {
		for _, k := range []record.Kind{record.KindToolCall, record.KindToolResult} {
			es = append(es, record.Entry{Agent: Agent, SessionID: session, Kind: k, ToolName: "Bash", ToolUseID: id, TSAgent: time.Now().UTC(), Summary: "Bash"})
		}
	}
	if err := s.Append(session, es, nil); err != nil {
		t.Fatal(err)
	}
}

func pair(id string) []string {
	at := time.Now().Add(-10 * time.Minute)
	return []string{tAt(tUse(id, "Bash", false), at), tAt(tResult(id, false), at)}
}

func copies(from string, lines []string) []string {
	var out []string
	for _, l := range lines {
		out = append(out, copied(l, from))
	}
	return out
}

// A session continued under a new id begins with a copy of the earlier one's calls. Their hooks ran there: a call that the
// record of an earlier session holds is no gap, also when that one was continued itself. Any other copied call is one.
func TestCallsOfAnEarlierSessionAreNoGap(t *testing.T) {
	g, p, own := pair("toolu_grand"), pair("toolu_parent"), pair("toolu_own")
	parent := append(copies(grandSession, g), p...)
	child := append(copies(parentSession, append(append([]string{}, g...), p...)), own...)
	for _, c := range []struct {
		name          string
		grand, parent []string // what their records hold
		noParentFile  bool
		want          string // the first missed call, "" for no gap
	}{
		{"both recorded", []string{"toolu_grand"}, []string{"toolu_parent"}, false, ""},
		{"the parent's was missed", []string{"toolu_grand"}, []string{"toolu_other"}, false, "toolu_parent"},
		{"the first session's was missed", []string{"toolu_other"}, []string{"toolu_parent"}, false, "toolu_grand"},
		{"no record of the parent", []string{"toolu_grand"}, nil, false, "toolu_parent"},
		{"nothing says where the parent is from", []string{"toolu_grand"}, []string{"toolu_parent"}, true, "toolu_grand"},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string][]string{hbSession: child, parentSession: parent, grandSession: g}
			if c.noParentFile {
				delete(files, parentSession)
			}
			s, settings := continuedEnv(t, files)
			has(t, s, grandSession, c.grand...)
			if len(c.parent) > 0 {
				has(t, s, parentSession, c.parent...)
			}
			has(t, s, hbSession, "toolu_own")
			out := texts(Doctor(s, settings, hbSession, time.Now()))
			gap := "1 of 3 tool calls in Claude Code's transcript never reached the PreToolUse hook (first: " + c.want + " "
			if c.want == "" {
				if strings.Contains(out, "never reached") || !strings.Contains(out, "note: 2 tool calls in Claude Code's transcript are from the session it continues") {
					t.Errorf("doctor said:\n%s", out)
				}
			} else if !strings.Contains(out, gap) {
				t.Errorf("want %q, doctor said:\n%s", gap, out)
			}
		})
	}
}

// commandLineFork is what `claude -p --resume ID --fork-session` writes of a call and its result: the call's line names the
// session that made the request, and the result's names none.
func commandLineFork(from string, lines []string) []string {
	out := append([]string{}, lines...)
	for i, l := range out {
		if strings.Contains(l, `"assistant"`) {
			out[i] = strings.TrimSuffix(l, "}") + `,"requestSessionId":"` + from + `"}`
		}
	}
	return out
}

// The same for a fork made on the command line, a fork of such a fork, and one of a session continued the other way.
func TestCallsOfACommandLineForkAreNoGap(t *testing.T) {
	g, p, own := pair("toolu_grand"), pair("toolu_parent"), pair("toolu_own")
	join := func(parts ...[]string) []string {
		var out []string
		for _, x := range parts {
			out = append(out, x...)
		}
		return out
	}
	for _, c := range []struct {
		name          string
		child, parent []string
		grand         string // the call that the first session's record holds
		want          string // the first missed call, "" for no gap
	}{
		{"a fork of a fork", join(commandLineFork(grandSession, g), commandLineFork(parentSession, p), own), join(commandLineFork(grandSession, g), p), "toolu_grand", ""},
		{"every line names the last", join(commandLineFork(parentSession, g), commandLineFork(parentSession, p), own), join(commandLineFork(grandSession, g), p), "toolu_grand", ""},
		{"both marks, two sessions", join(copies(parentSession, commandLineFork(grandSession, g)), copies(parentSession, p), own), p, "toolu_grand", ""},
		{"no record holds it", join(commandLineFork(grandSession, g), commandLineFork(parentSession, p), own), join(commandLineFork(grandSession, g), p), "toolu_other", "toolu_grand"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, settings := continuedEnv(t, map[string][]string{hbSession: c.child, parentSession: c.parent, grandSession: g})
			has(t, s, grandSession, c.grand)
			has(t, s, parentSession, "toolu_parent")
			has(t, s, hbSession, "toolu_own")
			out := texts(Doctor(s, settings, hbSession, time.Now()))
			gap := "1 of 3 tool calls in Claude Code's transcript never reached the PreToolUse hook (first: " + c.want + " "
			if c.want == "" {
				if strings.Contains(out, "never reached") || !strings.Contains(out, "note: 2 tool calls in Claude Code's transcript are from the session it continues") {
					t.Errorf("doctor said:\n%s", out)
				}
			} else if !strings.Contains(out, gap) {
				t.Errorf("want %q, doctor said:\n%s", gap, out)
			}
		})
	}
	// a refusal in the copied part is not written again
	at := time.Now().Add(-10 * time.Minute)
	lines := []string{tAt(tUse("toolu_no", "Bash", false), at), strings.Replace(tAt(tResult("toolu_no", true), at), `{`, `{"toolDenialKind":"user-rejected",`, 1)}
	s, _ := continuedEnv(t, map[string][]string{hbSession: commandLineFork(parentSession, lines), parentSession: lines})
	has(t, s, parentSession, "toolu_no")
	if got := transcriptRefusals(s, &guard{}, "Stop", payload{SessionID: hbSession, TranscriptPath: transcriptFor(hbSession)}, time.Now()); len(got) != 0 {
		t.Errorf("written again: %q", got[0].Summary)
	}
}

// A copied call that the hooks refused in the earlier session has no result there, by design. One that ran and whose result is
// not in that record is a missing result here too.
func TestACopiedCallKeepsWhatItsRecordSays(t *testing.T) {
	p := pair("toolu_x")
	for summary, missed := range map[string]int{"refused Bash: a key": 0, "Bash": 1} {
		s, _ := continuedEnv(t, map[string][]string{hbSession: copies(parentSession, p), parentSession: p})
		e := record.Entry{Agent: Agent, SessionID: parentSession, Kind: record.KindToolCall, ToolName: "Bash", ToolUseID: "toolu_x", TSAgent: time.Now().UTC(), Summary: summary}
		if err := s.Append(parentSession, []record.Entry{e}, nil); err != nil {
			t.Fatal(err)
		}
		has(t, s, hbSession, "toolu_own")
		_, c := heartbeat(s, entries(t, s, "1111"), hbSession, transcriptFor(hbSession), time.Now(), false)
		if c.missCalls != 0 || c.missResults != missed || c.continued != 1 {
			t.Errorf("%q: missed calls %d, results %d (want %d), continued %d", summary, c.missCalls, c.missResults, missed, c.continued)
		}
	}
}

// What only a line's own text says excuses nothing: a session that names itself, or a circle of them.
func TestAForkedLineAloneIsNoExcuse(t *testing.T) {
	for name, from := range map[string]string{"itself": hbSession, "a circle": parentSession, "a path": "../" + parentSession, "nobody": "nobody"} {
		p := pair("toolu_x")
		s, settings := continuedEnv(t, map[string][]string{hbSession: copies(from, p), parentSession: copies(hbSession, p)})
		has(t, s, hbSession, "toolu_own")
		has(t, s, parentSession, "toolu_other")
		if out := texts(Doctor(s, settings, hbSession, time.Now())); !strings.Contains(out, "1 of 1 tool calls") {
			t.Errorf("%s: doctor said:\n%s", name, out)
		}
	}
}

// A refusal in the copied part is the earlier session's: it is not written into this one's record, where its old time would
// make everything after it look missed. An entry that an earlier version wrote there does not say since when the hooks run.
func TestACopiedRefusalIsNotWrittenAgain(t *testing.T) {
	at := time.Now().Add(-10 * time.Minute)
	refusal := strings.Replace(tAt(tResult("toolu_no", true), at), `{`, `{"toolDenialKind":"user-rejected",`, 1)
	lines := []string{tAt(tUse("toolu_no", "Bash", false), at), refusal}
	s, _ := continuedEnv(t, map[string][]string{hbSession: copies(parentSession, lines), parentSession: lines})
	tp := transcriptFor(hbSession)
	h := payload{SessionID: hbSession, TranscriptPath: tp}
	if got := transcriptRefusals(s, &guard{}, "Stop", h, time.Now()); len(got) != 1 {
		t.Fatalf("no record of the earlier session has it: %d entries, want 1", len(got))
	}
	has(t, s, parentSession, "toolu_no")
	if got := transcriptRefusals(s, &guard{}, "Stop", h, time.Now()); len(got) != 0 {
		t.Errorf("written again: %q", got[0].Summary)
	}

	// hooks entered by hand: no install time is known
	s2 := store(t)
	old := record.Entry{Agent: Agent, SessionID: hbSession, Kind: record.KindPermissionDenied, ToolName: "Bash", ToolUseID: "toolu_no",
		TSAgent: at.Add(-time.Minute).UTC(), Summary: "Bash" + afterTheFact + " kind=user-rejected"}
	if err := s2.Append(hbSession, []record.Entry{old}, nil); err != nil {
		t.Fatal(err)
	}
	has(t, s2, hbSession, "toolu_own")
	_, c := heartbeat(s2, entries(t, s2, "1111"), hbSession, writeTranscript(t, t.TempDir(), pair("toolu_before")...), time.Now(), false)
	if c.missCalls != 0 || c.before != 1 {
		t.Errorf("missed %d, before %d, want 0 and 1", c.missCalls, c.before)
	}

	// the same words in a call's own summary: a hook wrote that entry when the call ran
	for kind, there := range map[record.Kind]bool{record.KindPermissionDenied: false, record.KindToolCall: true, record.KindToolResult: true} {
		e := record.Entry{Kind: kind, TSAgent: at.UTC(), Summary: "Bash" + afterTheFact + " x"}
		if hookWasThere(e) != there {
			t.Errorf("%s: hookWasThere = %v", kind, !there)
		}
	}
}
