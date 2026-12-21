// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
)

// B12, "What happens at that turn's end", 1: a turn that made a release, a pull request, a deploy or a document, and has
// no claims block, is asked for one exactly as if the claims ask were on (the ask is off here: nothing sets it).

const wsBlock = "Released.\n```onedroid-claims\n" +
	`{"id":"C-001","text":"v0.7.0 is tagged","kind":"rule","evidence":[{"file":"a.go","line":1}]}` + "\n```"

// wsTurn starts a session and one prompt, then makes the calls (tool, id, input), each as a PreToolUse.
func wsTurn(t *testing.T, s Store, cwd string, calls ...[3]any) {
	t.Helper()
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	wsPrompt(t, s)
	for _, c := range calls {
		preCall(t, s, c[0].(string), c[1].(string), cwd, c[2])
	}
}

func wsPrompt(t *testing.T, s Store) {
	t.Helper()
	time.Sleep(5 * time.Millisecond) // the notes and the prompt are told apart by their times
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": "do it"})
	time.Sleep(5 * time.Millisecond)
}

func wsStop(t *testing.T, s Store, extra map[string]any) map[string]string {
	t.Helper()
	p := map[string]any{"last_assistant_message": "Done."}
	for k, v := range extra {
		p[k] = v
	}
	out := answer(t, s, "Stop", p)
	m := map[string]string{}
	if len(out) > 0 {
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatalf("Stop answer is not JSON: %q", out)
		}
	}
	return m
}

var wsRelease = [3]any{"Bash", "toolu_rel", map[string]any{"command": "gh release create v0.7.0 --notes x"}}

func TestStopAsksForClaimsAtAReleaseTurnWithTheAskOff(t *testing.T) {
	s := store(t)
	if LoadConfig(s).ClaimsAsk {
		t.Fatal("setup: the ask is on")
	}
	wsTurn(t, s, t.TempDir(), wsRelease)
	m := wsStop(t, s, nil)
	if m["decision"] != "block" || !strings.HasPrefix(m["reason"], claims.AskText) {
		t.Fatalf("a release turn without a block must be asked for one: %v", m)
	}
	for _, want := range []string{"onedroid claims footer", "witness record", "pull request"} {
		if !strings.Contains(m["reason"], want) {
			t.Errorf("the ask lacks %q: %s", want, m["reason"])
		}
	}
	// the ask is counted in the turn's line, as any ask
	var asked bool
	for _, l := range lastClaims(t, s) {
		asked = asked || l.Asked
	}
	if !asked {
		t.Error("the claims line does not say it asked")
	}
}

func lastClaims(t *testing.T, s Store) []ClaimsLine {
	t.Helper()
	ls, err := Claims(s, sess)
	if err != nil {
		t.Fatal(err)
	}
	return ls
}

func TestStopAsksForEachKindOfWitnessedTurn(t *testing.T) {
	cwd := t.TempDir()
	for name, c := range map[string][3]any{
		"pull request": {"Bash", "toolu_a", map[string]any{"command": "gh pr create --title x"}},
		"deploy":       {"Bash", "toolu_b", map[string]any{"command": "kubectl apply -f x.yaml"}},
		"document":     {"Write", "toolu_c", map[string]any{"file_path": filepath.Join(cwd, "docs", "guide.md")}},
		"mcp release":  {"mcp__x__create_release", "toolu_d", map[string]any{}},
	} {
		s := store(t)
		wsTurn(t, s, cwd, c)
		if m := wsStop(t, s, nil); m["decision"] != "block" {
			t.Errorf("%s: not asked: %v", name, m)
		}
	}
}

func TestStopDoesNotForceTheAskForOtherTurns(t *testing.T) {
	cwd := t.TempDir()
	s := store(t)
	wsTurn(t, s, cwd, [3]any{"Bash", "toolu_ls", map[string]any{"command": "ls -la"}},
		[3]any{"Write", "toolu_n", map[string]any{"file_path": filepath.Join(cwd, "NOTES.md")}})
	if m := wsStop(t, s, nil); len(m) != 0 {
		t.Fatalf("a turn of none of the kinds is not asked (ask off): %v", m)
	}
}

func TestStopDoesNotAskAgainOrWhenABlockIsThere(t *testing.T) {
	cwd := t.TempDir()
	s := store(t)
	wsTurn(t, s, cwd, wsRelease)
	if m := wsStop(t, s, map[string]any{"stop_hook_active": true}); len(m) != 0 {
		t.Fatalf("after the ask the turn ends: %v", m)
	}
	s2 := store(t)
	wsTurn(t, s2, cwd, wsRelease)
	if m := wsStop(t, s2, map[string]any{"last_assistant_message": wsBlock}); len(m) != 0 {
		t.Fatalf("a claims block in the reply is used as it is: %v", m)
	}
}

func TestAReleaseOfAnEarlierTurnDoesNotMakeThisTurnCount(t *testing.T) {
	cwd := t.TempDir()
	s := store(t)
	wsTurn(t, s, cwd, wsRelease)
	if m := wsStop(t, s, map[string]any{"last_assistant_message": wsBlock}); len(m) != 0 {
		t.Fatalf("turn 1: %v", m)
	}
	wsPrompt(t, s) // the next prompt: the note of turn 1 is not this turn's
	if m := wsStop(t, s, nil); len(m) != 0 {
		t.Fatalf("turn 2 made nothing: not asked, got %v", m)
	}
}

func TestARefusedCallDoesNotMakeTheTurnCount(t *testing.T) {
	cwd := t.TempDir()
	at := time.Now().UTC()
	deny := "Permission to use Bash with command gh release create v0.7.0 has been denied."
	// refused after the hook let it through: Claude Code's transcript is the only place that says so
	s := store(t)
	tp := writeTranscript(t, t.TempDir(), tUse("toolu_rel", "Bash", false), tRefused("toolu_rel", "permission-rule", deny, "Error: "+deny, at))
	wsTurn(t, s, cwd, wsRelease)
	if m := wsStop(t, s, map[string]any{"transcript_path": tp}); len(m) != 0 {
		t.Fatalf("a refused release must not make the turn count: %v", m)
	}
	// the same call, not refused: the turn counts
	s2 := store(t)
	tp2 := writeTranscript(t, t.TempDir(), tUse("toolu_rel", "Bash", false), tResult("toolu_rel", false))
	wsTurn(t, s2, cwd, wsRelease)
	if m := wsStop(t, s2, map[string]any{"transcript_path": tp2}); m["decision"] != "block" {
		t.Fatalf("an allowed release counts: %v", m)
	}
	// one refused, one made: the turn counts through the call that was made
	s3 := store(t)
	tp3 := writeTranscript(t, t.TempDir(), tUse("toolu_rel", "Bash", false), tRefused("toolu_rel", "permission-rule", deny, "Error: "+deny, at),
		tUse("toolu_pr", "Bash", false), tResult("toolu_pr", false))
	wsTurn(t, s3, cwd, wsRelease, [3]any{"Bash", "toolu_pr", map[string]any{"command": "gh pr create --title x"}})
	if m := wsStop(t, s3, map[string]any{"transcript_path": tp3}); m["decision"] != "block" {
		t.Fatalf("a made call counts beside a refused one: %v", m)
	}
}

func TestTheAskOnStillAsksAndNamesTheFooterOnlyForAWitnessedTurn(t *testing.T) {
	cwd := t.TempDir()
	c := LoadConfig(store(t))
	c.ClaimsAsk, c.ClaimsAskSet = true, true
	// a work turn that is not a witnessed one: the ask as it always was
	s := store(t)
	if err := SaveConfig(s, c); err != nil {
		t.Fatal(err)
	}
	wsTurn(t, s, cwd, [3]any{"Write", "toolu_w", map[string]any{"file_path": filepath.Join(cwd, "main.go")}})
	m := wsStop(t, s, nil)
	if m["decision"] != "block" || m["reason"] != claims.AskText {
		t.Fatalf("ask on, ordinary work: %v", m)
	}
	// a witnessed turn with the ask on: one ask, with the footer line
	s2 := store(t)
	SaveConfig(s2, c)
	wsTurn(t, s2, cwd, wsRelease)
	if m := wsStop(t, s2, nil); m["decision"] != "block" || !strings.Contains(m["reason"], "onedroid claims footer") {
		t.Fatalf("ask on, release: %v", m)
	}
}
