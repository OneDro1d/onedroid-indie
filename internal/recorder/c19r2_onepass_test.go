// SPDX-License-Identifier: Apache-2.0

package recorder

// Independent check, round 2, of PR #19 (358034c). Every credential below is synthetic and built
// by concatenation, so this file never holds one whole.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/OneDro1d/onedroid-indie/redact"
)

func c19j(xs ...string) string { return strings.Join(xs, "") }

var (
	c19Own2    = "pwb_" + c19j("Zr4Kp9Qm", "Tn2Wx7Ld", "Gh5Vc8Bs")
	c19Tail    = c19j("Hx7Lq2Wv", "9Rt4Mz6K")
	c19JwtH    = "eyJ" + c19j("hbGciOiJ", "IUzI1NiJ9")
	c19JwtP    = "eyJ" + c19j("zdWIiOiJ", "xMjM0NTYifQ")
	c19OwnEq   = c19j("Sg7Kp2Lm", "9Qx4") + "=" + c19j("Vt8Rn3Wz", "6YbQ")   // an own key with '=': a JWT's signature stops at it
	c19OwnPw   = c19j("Kp2_pass", "word") + "=" + c19j("Vt8Rn3Wz", "6YbLc2") // an own key holding an assignment
	c19PwTail  = c19j("Qm4Hx9Lc", "2ZtR")
	c19Labels  = map[string]string{"work-token": ownKeyV, "other-key": c19Own2, "eq-key": c19OwnEq, "pw-key": c19OwnPw}
	c19Secrets = []string{ownKeyV, c19Own2, c19Tail, c19JwtH, c19JwtP, c19OwnEq, c19OwnPw, c19PwTail, fakeKey}
)

type c19Shape struct {
	name, text string
	labels     []string // own keys it holds
	whole      string   // what g.line must return exactly, "" = not checked
}

func c19Shapes() []c19Shape {
	jwtOwn := c19JwtH + "." + c19JwtP + "." + ownKeyV
	return []c19Shape{
		{"bearer", "Authorization: Bearer " + ownKeyV + "." + c19Tail, []string{"work-token"}, "Authorization: Bearer [REDACTED:own-key]"},
		{"assignment", "export API_KEY=" + ownKeyV + "." + c19Tail, []string{"work-token"}, "export API_KEY=[REDACTED:own-key]"},
		{"url-credential", "git clone https://deploy:" + ownKeyV + "." + c19Tail + "@git.example.org/r.git", []string{"work-token"}, "git clone https://deploy:[REDACTED:own-key]@git.example.org/r.git"},
		{"jwt", "token " + jwtOwn + " end", []string{"work-token"}, "token [REDACTED:own-key] end"},
		{"bearer(jwt(own))", "Authorization: Bearer " + jwtOwn, []string{"work-token"}, "Authorization: Bearer [REDACTED:own-key]"},
		{"bearer(jwt(own).tail)", "Authorization: Bearer " + jwtOwn + "." + c19Tail, []string{"work-token"}, "Authorization: Bearer [REDACTED:own-key]"},
		{"two own keys in one bearer", "Authorization: Bearer " + ownKeyV + "." + c19Own2, []string{"work-token", "other-key"}, "Authorization: Bearer [REDACTED:own-key]"},
		{"partial, generic first (jwt sig into own key)", "id " + c19JwtH + "." + c19JwtP + "." + c19OwnEq + " end", []string{"eq-key"}, ""},
		{"partial, own first (own key into assignment)", "set " + c19OwnPw + "." + c19PwTail + " end", []string{"pw-key"}, ""},
		{"own key beside aws", "key " + ownKeyV + " and AWS_ACCESS_KEY_ID=" + fakeKey, []string{"work-token"}, ""},
	}
}

// c19Pieces are the 8-byte pieces of every secret that carry a digit or a capital (a piece of
// plain lower case letters, such as "password", is a word, not a secret's).
func c19Pieces() []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range c19Secrets {
		for i := 0; i+8 <= len(s); i++ {
			p := s[i : i+8]
			if strings.IndexFunc(p, func(r rune) bool { return unicode.IsDigit(r) || unicode.IsUpper(r) }) < 0 {
				continue
			}
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

func c19Leak(s string) string {
	for _, p := range c19Pieces() {
		if strings.Contains(s, p) {
			return p
		}
	}
	return ""
}

// c19Walk fails when any file under the store holds an 8-byte piece of a secret, or a session file
// holds an own key's label.
func c19Walk(t *testing.T, s Store, what string) {
	t.Helper()
	pieces := c19Pieces()
	filepath.Walk(s.Dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, x := range pieces {
			if bytes.Contains(b, []byte(x)) {
				rel, _ := filepath.Rel(s.Dir, p)
				t.Errorf("%s: %s holds the secret piece %q", what, rel, x)
				return nil
			}
		}
		if strings.HasPrefix(p, s.sessions()) {
			for l := range c19Labels {
				if bytes.Contains(b, []byte(l)) {
					rel, _ := filepath.Rel(s.Dir, p)
					t.Errorf("%s: session file %s holds the label %q", what, rel, l)
				}
			}
		}
		return nil
	})
}

func c19Store(t *testing.T, mode string) Store {
	t.Helper()
	s := store(t)
	for l, v := range c19Labels {
		if err := AddKey(s, l, v, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if mode != "" {
		if err := SaveConfig(s, Config{Text: mode, HashText: mode == ModeHash}); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func c19Overlaps(a, b redact.Match) bool { return a.Start < b.End && b.Start < a.End }

// The shapes are what they claim: each partial overlap really is one, on the side it names.
func TestC19r2ShapesAreReal(t *testing.T) {
	g := loadGuard(c19Store(t, ""))
	for _, sh := range c19Shapes() {
		own, gen := g.own(sh.text), redact.Scan(sh.text)
		if len(own) != len(sh.labels) {
			t.Errorf("%s: own() finds %d keys, want %d", sh.name, len(own), len(sh.labels))
		}
		var kind string
		for _, o := range own {
			for _, m := range gen {
				switch {
				case !c19Overlaps(o, m):
				case m.Start <= o.Start && m.End >= o.End:
					kind += " inside:" + m.RuleID
				case m.Start < o.Start:
					kind += " generic-first:" + m.RuleID
				default:
					kind += " own-first:" + m.RuleID
				}
			}
		}
		t.Logf("%s:%s", sh.name, kind)
		if strings.HasPrefix(sh.name, "partial, generic first") && !strings.Contains(kind, "generic-first:") ||
			strings.HasPrefix(sh.name, "partial, own first") && !strings.Contains(kind, "own-first:") {
			t.Errorf("%s is not the overlap it names:%s", sh.name, kind)
		}
	}
}

// Claim 1: no part of an own key or a generic credential survives, in any text mode, any event that
// records text, with the credential put across the 200-character cut, in any file under the store.
func TestC19r2NoPieceSurvivesAnyEventAnyModeAnyCut(t *testing.T) {
	type ev struct {
		event string
		p     func(text string) map[string]any
	}
	events := []ev{
		{"UserPromptSubmit", func(x string) map[string]any { return map[string]any{"prompt": x} }},
		{"PreToolUse", func(x string) map[string]any {
			return map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1", "tool_input": map[string]any{"command": x}}
		}},
		{"PreToolUse", func(x string) map[string]any { // key names only
			return map[string]any{"tool_name": "mcp__x__set", "tool_use_id": "toolu_2", "tool_input": map[string]any{x: 1, "zz": 2}}
		}},
		{"PostToolUse", func(x string) map[string]any {
			return map[string]any{"tool_name": "Read", "tool_use_id": "toolu_3", "tool_response": map[string]any{"content": x}}
		}},
		{"PostToolUseFailure", func(x string) map[string]any {
			return map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_4", "error": x}
		}},
		{"PermissionDenied", func(x string) map[string]any {
			return map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_5", "reason": x}
		}},
		{"SessionEnd", func(x string) map[string]any { return map[string]any{"reason": x} }},
		{"SubagentStart", func(x string) map[string]any { return map[string]any{"agent_type": x, "agent_id": "a1"} }},
		{"ConfigChange", func(x string) map[string]any { return map[string]any{"source": "user", "file_path": x} }},
	}
	pads := []int{0, 150, 182, 186, 190, 194, 198, 199, 200, 210}
	for _, mode := range []string{ModeShort, ModeFull, ModeHash} {
		for _, sh := range c19Shapes() {
			for _, pad := range pads {
				text := strings.Repeat("a", pad) + " " + sh.text + " tail words"
				s := c19Store(t, mode)
				for _, e := range events {
					answer(t, s, e.event, e.p(text))
				}
				g := loadGuard(s)
				hideFn, _ := HideOwnKeys(s)
				for name, out := range map[string]string{"line": g.line(text), "text": g.text(text), "hide": g.hide(text),
					"HideOwnKeys": hideFn(text), "toolSummary": toolSummary("mcp__x", json.RawMessage(`{"`+text+`":1}`), g.text)} {
					if p := c19Leak(out); p != "" {
						t.Errorf("%s/%s/pad %d: %s keeps %q: %q", mode, sh.name, pad, name, p, out)
					}
				}
				c19Walk(t, s, mode+"/"+sh.name)
			}
		}
	}
}

// Claim 1, the full-text cut: in full mode the credential put across FullTextRunes is gone too.
func TestC19r2NoPieceSurvivesTheFullTextCut(t *testing.T) {
	for _, sh := range c19Shapes() {
		for _, back := range []int{1, 8, 20, 40} {
			text := strings.Repeat("ab ", (FullTextRunes-back)/3) + sh.text + " end"
			s := c19Store(t, ModeFull)
			answer(t, s, "UserPromptSubmit", map[string]any{"prompt": text})
			g := loadGuard(s)
			if p := c19Leak(g.text(text)); p != "" {
				t.Errorf("%s/back %d: text keeps %q", sh.name, back, p)
			}
			c19Walk(t, s, "full/"+sh.name)
		}
	}
}

// Claim 1: a generic credential beside an own key keeps the rule that names it, in the record too.
func TestC19r2GenericMarkerKeptBesideOwnKeyInRecord(t *testing.T) {
	for _, mode := range []string{ModeShort, ModeFull} {
		s := c19Store(t, mode)
		g := loadGuard(s)
		alone := g.line("AWS_ACCESS_KEY_ID=" + fakeKey)
		if alone != "AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]" {
			t.Errorf("%s: alone %q", mode, alone)
		}
		for _, x := range []string{"key " + ownKeyV + " and AWS_ACCESS_KEY_ID=" + fakeKey,
			"Bearer " + ownKeyV + "." + c19Tail + " and AWS_ACCESS_KEY_ID=" + fakeKey} {
			if got := g.text(x); !strings.HasSuffix(got, " and "+alone) {
				t.Errorf("%s: text %q", mode, got)
			}
			answer(t, s, "UserPromptSubmit", map[string]any{"prompt": x})
		}
		answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "AWS_ACCESS_KEY_ID=" + fakeKey})
		es, err := sessionEntries(s, sess)
		if err != nil || len(es) != 3 {
			t.Fatalf("%s: entries %d %v", mode, len(es), err)
		}
		// In the record, the summary is redacted again (summaryMax): the AWS key beside an own key must
		// read as it reads alone there.
		recAlone := strings.TrimPrefix(es[2].Summary, "prompt: ")
		t.Logf("%s: the record alone %q, beside %q", mode, recAlone, es[0].Summary)
		for _, e := range es[:2] {
			if !strings.HasSuffix(e.Summary, " and "+recAlone) {
				t.Errorf("%s: the record's summary %q, alone %q", mode, e.Summary, recAlone)
			}
		}
	}
}

// Claim 2: a prompt or a tool input with an own key inside a generic credential is refused, the alert
// names the own key, the whole span reads [REDACTED:own-key], the label is in no session file, and
// the refusal names the label but holds no piece of any value.
func TestC19r2OwnKeyInsideGenericRefusedNamed(t *testing.T) {
	for _, sh := range c19Shapes() {
		for _, event := range []string{"UserPromptSubmit", "PreToolUse"} {
			s := c19Store(t, "")
			p := map[string]any{"prompt": sh.text}
			if event == "PreToolUse" {
				p = map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_r", "tool_input": map[string]any{"command": sh.text}}
			}
			out := string(answer(t, s, event, p))
			want := `"decision":"block"`
			if event == "PreToolUse" {
				want = `"permissionDecision":"deny"`
			}
			if !strings.Contains(out, want) {
				t.Errorf("%s/%s: not refused: %q", sh.name, event, out)
			}
			if !strings.Contains(out, `\"`+sh.labels[0]+`\"`) {
				t.Errorf("%s/%s: the refusal does not name %q: %q", sh.name, event, sh.labels[0], out)
			}
			if x := c19Leak(out); x != "" {
				t.Errorf("%s/%s: the refusal holds %q", sh.name, event, x)
			}
			named := false
			for _, a := range mustAlerts(t, s) {
				if a.RuleID == OwnKeyRule && a.FingerprintName == sh.labels[0] && a.Blocked {
					named = true
				}
				if x := c19Leak(a.ExcerptRedacted); x != "" {
					t.Errorf("%s/%s: excerpt holds %q", sh.name, event, x)
				}
			}
			if !named {
				t.Errorf("%s/%s: no blocked alert names %q: %+v", sh.name, event, sh.labels[0], mustAlerts(t, s))
			}
			if sh.whole != "" {
				if got := loadGuard(s).line(sh.text); got != sh.whole {
					t.Errorf("%s: line %q, want %q", sh.name, got, sh.whole)
				}
				for _, a := range mustAlerts(t, s) {
					if a.RuleID != OwnKeyRule {
						t.Errorf("%s/%s: a generic alert %s for a span that holds an own key", sh.name, event, a.RuleID)
					}
				}
			}
			c19Walk(t, s, sh.name+"/"+event)
		}
	}
}

// Claim 2, two own keys in one generic span: both are named, in the refusal and in the alerts.
func TestC19r2TwoOwnKeysInOneSpanBothNamed(t *testing.T) {
	s := c19Store(t, "")
	text := "Authorization: Bearer " + ownKeyV + "." + c19Own2
	out := string(answer(t, s, "UserPromptSubmit", map[string]any{"prompt": text}))
	for _, l := range []string{"work-token", "other-key"} {
		if !strings.Contains(out, `\"`+l+`\"`) {
			t.Errorf("the refusal does not name %q: %s", l, out)
		}
		named := false
		for _, a := range mustAlerts(t, s) {
			if a.FingerprintName == l {
				named = true
			}
		}
		if !named {
			t.Errorf("no alert names %q", l)
		}
	}
	c19Walk(t, s, "two own keys")
}

// Claim 2, partial overlaps: the whole of the overlapping credential is hidden, nothing is reported
// under a generic rule, and every marker is the own key's.
func TestC19r2PartialOverlapReadsOwnKey(t *testing.T) {
	for _, sh := range c19Shapes() {
		if !strings.HasPrefix(sh.name, "partial") {
			continue
		}
		s := c19Store(t, "")
		answer(t, s, "UserPromptSubmit", map[string]any{"prompt": sh.text})
		got := loadGuard(s).line(sh.text)
		t.Logf("%s: line %q", sh.name, got)
		for _, a := range mustAlerts(t, s) {
			t.Logf("%s: alert rule=%s fp=%s", sh.name, a.RuleID, a.FingerprintName)
			if a.RuleID != OwnKeyRule {
				t.Errorf("%s: an alert under the generic rule %s for a span that held part of an own key", sh.name, a.RuleID)
			}
		}
		if strings.Count(got, "[REDACTED:") != strings.Count(got, "[REDACTED:own-key]") {
			t.Errorf("%s: a generic marker on a span that held part of an own key: %q", sh.name, got)
		}
	}
}

// Claim 3: a tool input's key names go through the same redaction, across the 200-character cut.
func TestC19r2ToolInputKeyNames(t *testing.T) {
	for _, mode := range []string{ModeShort, ModeFull, ModeHash} {
		for pad := 0; pad < 12; pad++ {
			s := c19Store(t, mode)
			in := map[string]any{}
			for i := 0; i < pad; i++ {
				in[strings.Repeat(string(rune('a'+i)), 15)] = i // sorted before the credentials, pushing them toward the cut
			}
			in[ownKeyV] = "v"
			in["Bearer "+c19JwtH+"."+c19JwtP+"."+c19Own2+"."+c19Tail] = 1
			in["AWS_ACCESS_KEY_ID="+fakeKey] = "w"
			in[c19OwnPw+"."+c19PwTail] = 2
			out := string(answer(t, s, "PreToolUse", map[string]any{"tool_name": "mcp__x__set", "tool_use_id": "toolu_k", "tool_input": in}))
			if !strings.Contains(out, "deny") {
				t.Errorf("%s/pad %d: not refused", mode, pad)
			}
			c19Walk(t, s, "key names "+mode)
		}
	}
	g := loadGuard(c19Store(t, ""))
	got := toolSummary("mcp__x__set", json.RawMessage(`{"AWS_ACCESS_KEY_ID=`+fakeKey+`":1,"`+ownKeyV+`":2}`), g.line)
	t.Logf("toolSummary of two key names: %q", got)
	if c19Leak(got) != "" || !strings.HasSuffix(got, "[REDACTED:own-key])") || strings.Contains(got, "work-token") {
		t.Errorf("toolSummary %q", got)
	}
}
