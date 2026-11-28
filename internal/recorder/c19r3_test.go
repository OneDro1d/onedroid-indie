// SPDX-License-Identifier: Apache-2.0

package recorder

// Independent check, round 3, of PR #19 (3f32a32). Written from the claims, not from the PR's tests.
// Compiles at head and at base (3130d97): it uses no function the PR added. Every credential is
// synthetic and built by concatenation.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/OneDro1d/onedroid-indie/redact"
)

func r3j(xs ...string) string { return strings.Join(xs, "") }

var (
	r3O1    = "zq_" + r3j("Kd7Vm2Xp", "Rt9Ws4Nb", "Lh6Yc3Qa")
	r3O2    = "mk_" + r3j("Fp3Gx8Yu", "Cw5Ze2Hj", "Bn7Td4Ra")
	r3O3    = r3j("Vb6Nq1Sd", "Lk9Xe4Mt", "Zr2Wy8Pa")
	r3Oeq   = r3j("Ab3Dk9Pq", "Xw7Lm2") + "=" + r3j("Tz5Rv8Nc", "Hy4Jq")
	r3Opw   = r3j("Sx4_pass", "word") + "=" + r3j("Gm9Qk2Vb", "Wz7Lc")
	r3Tail  = r3j("Hy6Ln3Xd", "Qm8Rt5Zv")
	r3Tail2 = r3j("Ec1Pk7Ws", "Ud4Nj9Bf")
	r3AWS   = "AKIA" + r3j("MN4P7Q2R", "5S8T3V6W")
	r3AWS2  = "AKIA" + r3j("HK2L9D4F", "7G3J6Q8X")
	r3JwtH  = "eyJ" + r3j("hbGciOiJ", "IUzI1NiJ9")
	r3JwtP  = "eyJ" + r3j("zdWIiOiJ", "xMjM0NTYifQ")
	r3Sig   = r3j("Qw3Er5Ty", "7Ui9Op1A")

	r3Labels = []string{"r3-alpha", "r3-beta", "r3-gamma", "r3-eq", "r3-pw"}
	r3Keys   = []string{r3O1, r3O2, r3O3, r3Oeq, r3Opw}
	r3Secret = []string{r3O1, r3O2, r3O3, r3Oeq, r3Opw, r3Tail, r3Tail2, r3AWS, r3AWS2, r3JwtH, r3JwtP, r3Sig}
)

const r3Sess = sess

func r3Store(t *testing.T, mode string) Store {
	t.Helper()
	s := store(t)
	for i, l := range r3Labels {
		if err := AddKey(s, l, r3Keys[i], time.Now()); err != nil {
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

// r3Windows: the 8-byte windows of s that carry a digit or a capital, with no marker text in them.
var r3ReMarker = regexp.MustCompile(`\[REDACTED[^\]]*\]`)

func r3Windows(s string) []string {
	var out []string
	s = r3ReMarker.ReplaceAllString(s, "\x00")
	for i := 0; i+8 <= len(s); i++ {
		w := s[i : i+8]
		if strings.ContainsAny(w, "[]\x00") || strings.Contains(w, "REDACTED") {
			continue
		}
		if strings.IndexFunc(w, func(r rune) bool { return unicode.IsDigit(r) || unicode.IsUpper(r) }) < 0 {
			continue
		}
		out = append(out, w)
	}
	return out
}

func r3SecretPieces() []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range r3Secret {
		for _, w := range r3Windows(s) {
			if !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
		}
	}
	return out
}

// r3Mask makes a text safe to print: every secret becomes its name, any remaining piece of one becomes <piece>.
func r3Mask(s string) string {
	names := []string{"O1", "O2", "O3", "Oeq", "Opw", "TAIL", "TAIL2", "AWS", "AWS2", "JWTH", "JWTP", "SIG"}
	for i, sec := range r3Secret {
		s = strings.ReplaceAll(s, sec, "<"+names[i]+">")
	}
	for _, p := range r3SecretPieces() {
		s = strings.ReplaceAll(s, p, "<piece>")
	}
	return s
}

// r3Covered: the 8-byte secret pieces whose every occurrence in x lies inside a span some rule or an own key covers.
// (A piece that also occurs uncovered may legitimately be in the output, so it is not returned.)
func r3Covered(g *guard, x string) []string {
	spans := redact.MergeSpans(append(g.own(x), redact.Scan(x)...))
	inside := func(i int) bool {
		for _, sp := range spans {
			if i >= sp.Start && i+8 <= sp.End {
				return true
			}
		}
		return false
	}
	var w []string
	for _, p := range r3SecretPieces() {
		cov, unc := 0, 0
		for i := 0; i+8 <= len(x); i++ {
			if x[i:i+8] == p {
				if inside(i) {
					cov++
				} else {
					unc++
				}
			}
		}
		if cov > 0 && unc == 0 {
			w = append(w, p)
		}
	}
	return w
}

func r3Leak(out string, pieces []string) string {
	for _, p := range pieces {
		if strings.Contains(out, p) {
			return p
		}
	}
	return ""
}

// r3Walk fails when a file under the store holds an 8-byte piece of a secret.
func r3Walk(t *testing.T, s Store, what string) {
	t.Helper()
	pieces := r3SecretPieces()
	filepath.Walk(s.Dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || strings.HasSuffix(p, "keys.json") {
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
		return nil
	})
}

func r3Hook(t *testing.T, s Store, event string, p map[string]any) []byte {
	t.Helper()
	return answer(t, s, event, p)
}

func r3Reason(t *testing.T, b []byte) string {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("answer is not json: %q", b)
	}
	if r, ok := v["reason"].(string); ok {
		return r
	}
	if h, ok := v["hookSpecificOutput"].(map[string]any); ok {
		r, _ := h["permissionDecisionReason"].(string)
		return r
	}
	return ""
}

// ---------- claim 1/2: targeted shapes ----------

type r3Shape struct {
	name, text string
	own        []string // labels of own keys it holds
}

func r3Shapes() []r3Shape {
	jwt := r3JwtH + "." + r3JwtP + "." + r3O1
	return []r3Shape{
		{"bearer own.tail", "Authorization: Bearer " + r3O1 + "." + r3Tail, []string{"r3-alpha"}},
		{"bearer tail.own", "Authorization: Bearer " + r3Tail + "." + r3O1, []string{"r3-alpha"}},
		{"bearer own.own.own.tail", "Authorization: Bearer " + r3O1 + "." + r3O2 + "." + r3O3 + "." + r3Tail, []string{"r3-alpha", "r3-beta", "r3-gamma"}},
		{"bearer tail.own.tail.own.tail", "Authorization: Bearer " + r3Tail + "." + r3O1 + "." + r3Tail2 + "." + r3O2 + "." + r3Tail, []string{"r3-alpha", "r3-beta"}},
		{"assignment own.tail", "export API_KEY=" + r3O1 + "." + r3Tail, []string{"r3-alpha"}},
		{"assignment two own", "export API_KEY=" + r3O1 + "/" + r3O2 + "/" + r3Tail, []string{"r3-alpha", "r3-beta"}},
		{"url credential", "git clone https://deploy:" + r3O1 + "." + r3Tail + "@git.example.org/r.git", []string{"r3-alpha"}},
		{"url credential two own", "git clone https://deploy:" + r3O1 + "." + r3O2 + "." + r3Tail + "@git.example.org/r.git", []string{"r3-alpha", "r3-beta"}},
		{"jwt ends in own", "t " + jwt + " e", []string{"r3-alpha"}},
		{"bearer jwt own tail", "Authorization: Bearer " + jwt + "." + r3Tail, []string{"r3-alpha"}},
		{"own with = then jwt", "id " + r3JwtH + "." + r3JwtP + "." + r3Oeq + " end", []string{"r3-eq"}},
		{"own password= then tail", "set " + r3Opw + "." + r3Tail + " end", []string{"r3-pw"}},
		{"own inside two generics", "k " + r3AWS + "." + r3O3 + "." + r3AWS2 + " e", []string{"r3-gamma"}},
		{"own around aws", "k=" + r3O1 + "." + r3AWS + "." + r3O2, []string{"r3-alpha", "r3-beta"}},
	}
}

// Claim 1+2 per shape, every hook event, every text mode, with the shape at many offsets (the 200-rune cut).
func TestZzR3ShapesEverywhere(t *testing.T) {
	pieces := r3SecretPieces()
	pads := []int{0, 100, 150, 170, 180, 185, 190, 195, 198, 199, 200, 201, 205, 220}
	evPads := map[int]bool{0: true, 190: true, 199: true, 200: true}
	adj := map[string]bool{"own inside two generics": true, "own around aws": true} // AWS keys beside the own keys, joined by '.', not overlapping them
	for _, mode := range []string{ModeShort, ModeFull, ModeHash} {
		for _, sh := range r3Shapes() {
			for _, pad := range pads {
				text := strings.Repeat("a", pad) + " " + sh.text + " the end of the text"
				s := r3Store(t, mode)
				g := loadGuard(s)
				hf, _ := HideOwnKeys(s)
				for name, out := range map[string]string{"line": g.line(text), "text": g.text(text), "hide": hf(text),
					"toolSummary": toolSummary("mcp__x", json.RawMessage(`{`+fmt.Sprintf("%q", text)+`:1}`), g.text)} {
					if p := r3Leak(out, pieces); p != "" {
						t.Errorf("%s/%s/pad %d: %s keeps a secret piece: %q", mode, sh.name, pad, name, r3Mask(out))
					}
				}
				if !evPads[pad] {
					continue
				}
				// the events
				events := []struct {
					ev string
					p  map[string]any
				}{
					{"UserPromptSubmit", map[string]any{"prompt": text}},
					{"PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "t1", "tool_input": map[string]any{"command": text}}},
					{"PreToolUse", map[string]any{"tool_name": "mcp__x__set", "tool_use_id": "t2", "tool_input": map[string]any{text: 1, "zz": 2}}},
					{"PostToolUse", map[string]any{"tool_name": "Read", "tool_use_id": "t3", "tool_response": map[string]any{"content": text}}},
					{"PostToolUseFailure", map[string]any{"tool_name": "Bash", "tool_use_id": "t4", "error": text}},
					{"PermissionDenied", map[string]any{"tool_name": "Bash", "tool_use_id": "t5", "reason": text}},
					{"Stop", map[string]any{"last_assistant_message": text}},
					{"SessionEnd", map[string]any{"reason": text}},
					{"SubagentStart", map[string]any{"agent_type": text, "agent_id": "a1"}},
					{"SubagentStop", map[string]any{"agent_type": text, "agent_id": "a1"}},
					{"ConfigChange", map[string]any{"source": "user", "file_path": text}},
					{"SessionStart", map[string]any{"source": text}},
				}
				for i, e := range events {
					ans := r3Hook(t, s, e.ev, e.p)
					if p := r3Leak(string(ans), pieces); p != "" {
						t.Errorf("%s/%s/pad %d: event %d %s answer keeps a piece %s", mode, sh.name, pad, i, e.ev, r3Mask(string(ans)))
						_ = p
					}
					// claim 2: refused, each own key named once
					if (e.ev == "UserPromptSubmit" || e.ev == "PreToolUse") && i != 2 {
						if ans == nil {
							t.Errorf("%s/%s/pad %d: %s not refused", mode, sh.name, pad, e.ev)
							continue
						}
						reason := r3Reason(t, ans)
						for _, l := range r3Labels {
							want := 0
							for _, o := range sh.own {
								if o == l {
									want = 1
								}
							}
							// a pad of 'a's before the text does not hide a key from the checker
							if got := strings.Count(reason, `"`+l+`"`); got != want {
								t.Errorf("%s/%s/pad %d/%s: label %s named %d times, want %d: %q", mode, sh.name, pad, e.ev, l, got, want, reason)
							}
						}
						if strings.Contains(reason, "looks like a credential") {
							t.Errorf("%s/%s/pad %d/%s: reason reports a generic credential: %q", mode, sh.name, pad, e.ev, reason)
						}
					}
				}
				r3Walk(t, s, mode+"/"+sh.name)
				// alerts: the own keys once each, none under a generic rule
				if pad == 0 {
					as := mustAlerts(t, s)
					for _, a := range as {
						if !adj[sh.name] && a.FingerprintName == "" {
							t.Errorf("%s/%s: a generic alert %q for a text of own keys (source %s): excerpt %q", mode, sh.name, a.RuleID, a.Source, r3Mask(a.ExcerptRedacted))
						}
						if p := r3Leak(a.ExcerptRedacted, pieces); p != "" {
							t.Errorf("%s/%s: alert excerpt keeps a piece: %q", mode, sh.name, r3Mask(a.ExcerptRedacted))
						}
					}
					// per source+event: the count of alerts for one prompt equals the number of own keys
					bySrc := map[string]map[string]int{}
					for _, a := range as {
						if a.ToolName != "" || a.Source != "prompt" {
							continue
						}
						if bySrc[a.Source] == nil {
							bySrc[a.Source] = map[string]int{}
						}
						bySrc[a.Source][a.FingerprintName]++
					}
					for _, o := range sh.own {
						if n := bySrc["prompt"][o]; n != 1 {
							t.Errorf("%s/%s: prompt alerts for %s = %d, want 1 (%v)", mode, sh.name, o, n, bySrc["prompt"])
						}
					}
					if !adj[sh.name] && len(bySrc["prompt"]) != len(sh.own) {
						t.Errorf("%s/%s: prompt alert names %v, want %v", mode, sh.name, bySrc["prompt"], sh.own)
					}
				}
			}
		}
	}
}

// Claim 1: the credential across the 200-rune cut and the full-text cut, every offset.
func TestZzR3EveryCutOffset(t *testing.T) {
	pieces := r3SecretPieces()
	s := r3Store(t, "")
	g := loadGuard(s)
	text := func(pad int, pre string) string {
		return strings.Repeat(pre, pad) + "Authorization: Bearer " + r3O1 + "." + r3Tail + " " + r3AWS + " end"
	}
	for _, pre := range []string{"a", "é", "日", "🙂"} {
		for pad := 0; pad < 230; pad++ {
			x := text(pad, pre)
			out := g.line(x)
			if p := r3Leak(out, pieces); p != "" {
				t.Fatalf("pre %q pad %d: line keeps a piece: %q", pre, pad, r3Mask(out))
				_ = p
			}
			if !utf8.ValidString(out) {
				t.Fatalf("pre %q pad %d: invalid UTF-8 %q", pre, pad, out)
			}
		}
	}
	sf := r3Store(t, ModeFull)
	gf := loadGuard(sf)
	for _, back := range []int{0, 1, 5, 10, 20, 28, 30, 40, 60} {
		x := strings.Repeat("ab ", (FullTextRunes-back)/3) + "Authorization: Bearer " + r3O1 + "." + r3Tail + " " + r3O2 + " end"
		out := gf.text(x)
		if p := r3Leak(out, pieces); p != "" {
			t.Fatalf("full back %d: keeps a piece %d", back, len(p))
		}
		if !utf8.ValidString(out) {
			t.Fatalf("full back %d: invalid UTF-8", back)
		}
	}
	// hash mode: nothing of the text
	sh := r3Store(t, ModeHash)
	if out := loadGuard(sh).text(text(0, "a")); !strings.HasPrefix(out, "sha256:") {
		t.Errorf("hash mode text %q", out)
	}
}

// Claim 1+2: adjacency is not overlap. An own key next to a generic credential, with nothing shared, keeps both names.
func TestZzR3AdjacencyIsNotOverlap(t *testing.T) {
	s := r3Store(t, "")
	g := loadGuard(s)
	for _, x := range []string{
		"AWS_ACCESS_KEY_ID=" + r3AWS + " " + r3O1,
		r3O1 + " " + "AWS_ACCESS_KEY_ID=" + r3AWS,
		r3O1 + "," + "AWS_ACCESS_KEY_ID=" + r3AWS,
		"AWS_ACCESS_KEY_ID=" + r3AWS + " " + r3O1 + " AWS_ACCESS_KEY_ID=" + r3AWS2,
	} {
		out := g.line(x)
		if strings.Count(out, "[REDACTED:aws-access-key-id]") < 1 || !strings.Contains(out, "[REDACTED:own-key]") {
			t.Errorf("adjacent kept neither name: %q -> %q", r3Mask(x), r3Mask(out))
		}
		ms, _ := g.findings(x)
		var own, gen int
		for _, m := range ms {
			if _, ok := isOwn(m); ok {
				own++
			} else {
				gen++
			}
		}
		want := strings.Count(x, "AKIA")
		if own != 1 || gen != want {
			t.Errorf("adjacent: findings own=%d generic=%d want 1/%d for %q", own, gen, want, r3Mask(x))
		}
	}
	// A comma-joined pair inside one assignment value is ONE generic span holding an own key: by design it reads as own-key whole.
	x := "AWS_ACCESS_KEY_ID=" + r3AWS + "," + r3O1
	t.Logf("comma-joined in one assignment value: %q -> %q", r3Mask(x), r3Mask(g.line(x)))
}

// Claim 2: an own key inside a text with MANY keys in one run: refused, each named once, in the answer.
func TestZzR3ManyKeysOneRunNamedOnce(t *testing.T) {
	s := r3Store(t, "")
	run := "Authorization: Bearer " + strings.Join([]string{r3O1, r3O2, r3O3, r3Tail, r3O1}, ".") // O1 twice
	ans := r3Hook(t, s, "UserPromptSubmit", map[string]any{"prompt": run})
	reason := r3Reason(t, ans)
	for _, l := range []string{"r3-alpha", "r3-beta", "r3-gamma"} {
		if n := strings.Count(reason, `"`+l+`"`); n != 1 {
			t.Errorf("%s named %d times in %q", l, n, reason)
		}
	}
	as := mustAlerts(t, s)
	t.Logf("alerts for O1 twice in one run: %d", len(as))
	for _, a := range as {
		if a.FingerprintName == "" {
			t.Errorf("generic alert %q in a run holding own keys", a.RuleID)
		}
	}
}

// Claim 5: markers keep their names beside raw secrets; raw credentials given are still redacted.
func TestZzR3HideKeepsMarkersRedactsRaw(t *testing.T) {
	s := r3Store(t, "")
	hf, err := HideOwnKeys(s)
	if err != nil {
		t.Fatal(err)
	}
	pieces := r3SecretPieces()
	cases := []struct {
		name, in string
		keep     []string // markers that must read exactly so in the output
	}{
		{"marker, own key", "AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id] and " + r3O1, []string{"AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]"}},
		{"marker then raw glued", "API_KEY=[REDACTED:aws-access-key-id]" + r3Tail + " " + r3O1, nil},
		{"raw aws beside marker beside own", "[REDACTED:own-key] " + r3AWS + " [REDACTED:aws-access-key-id] " + r3O1, []string{"[REDACTED:own-key]", "[REDACTED:aws-access-key-id]"}},
		{"bearer marker.own.tail", "Authorization: Bearer [REDACTED:own-key]." + r3O1 + "." + r3Tail, nil},
		{"raw assignment next to marker", "password=" + r3Tail + r3Tail2 + " token=[REDACTED:secret-assignment] " + r3O2, []string{"token=[REDACTED:secret-assignment]"}},
		{"bare marker", "[REDACTED] " + r3AWS + " " + r3O1, []string{"[REDACTED] "}},
	}
	g := loadGuard(s)
	_ = pieces
	for _, c := range cases {
		out := hf(c.in)
		if p := r3Leak(out, r3Covered(g, c.in)); p != "" {
			t.Errorf("%s: a covered byte survives: %q", c.name, r3Mask(out))
		}
		if p := r3Leak(out, r3Windows(r3O1)); p != "" {
			t.Errorf("%s: own key survives: %q", c.name, r3Mask(out))
		}
		for _, k := range c.keep {
			if !strings.Contains(out, k) {
				t.Errorf("%s: marker %q lost: %q", c.name, k, r3Mask(out))
			}
		}
	}
}

// Claim 5 (adversarial): a raw credential wrapped in a fake marker is still a raw credential.
func TestZzR3HideFakeMarkerWrapsRawCredential(t *testing.T) {
	s := r3Store(t, "")
	hf, _ := HideOwnKeys(s)
	g := loadGuard(s)
	for idx, in := range []string{
		r3O1 + " [REDACTED:" + r3AWS + "]",
		r3O1 + " token=[REDACTED:" + r3AWS + "]",
		r3O1 + " [REDACTED:" + r3Tail + r3Tail2 + "]",
		r3O1 + " password=[REDACTED:x]" + r3Tail + r3Tail2,
		r3O1 + " password=[REDACTED:" + r3Tail + r3Tail2 + "]",
		r3O1 + " password=[REDACTED]" + r3Tail + r3Tail2,
		r3O1 + " [REDACTED:own-key]" + r3AWS + "[REDACTED:own-key]",
	} {
		out := hf(in)
		if p := r3Leak(out, r3Covered(g, in)); p != "" {
			t.Errorf("case %d: hide(%q) a covered byte survives: %q", idx, strings.ReplaceAll(r3Mask(in), "=", " EQ "), strings.ReplaceAll(r3Mask(out), "=", " EQ "))
		}
	}
}

// Claim 1: the pause reason (record and paused file and the refusal the agent reads).
func TestZzR3PauseReason(t *testing.T) {
	pieces := r3SecretPieces()
	for _, reason := range []string{
		"Authorization: Bearer " + r3O1 + "." + r3Tail,
		"my key is " + r3O2,
		"export API_KEY=" + r3O1 + "." + r3Tail + " and " + r3AWS,
	} {
		s := r3Store(t, "")
		if err := Pause(s, r3Sess, reason, time.Now()); err != nil {
			t.Fatal(err)
		}
		ans := r3Hook(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "t", "tool_input": map[string]any{"command": "ls"}})
		if p := r3Leak(string(ans), pieces); p != "" {
			t.Errorf("pause %q: refusal keeps a piece (%d): %s", r3Mask(reason), len(p), r3Mask(string(ans)))
		}
		r3Walk(t, s, "pause")
		b, _ := os.ReadFile(pausedPath(s, r3Sess))
		t.Logf("paused file for %q: %s", r3Mask(reason), r3Mask(strings.TrimSpace(string(b))))
	}
}

// Claim 1: unicode around the keys: a key between multibyte letters is found only at its boundaries; the output is valid UTF-8 and holds no piece.
func TestZzR3Unicode(t *testing.T) {
	s := r3Store(t, "")
	g := loadGuard(s)
	for _, x := range []string{
		"日本語 " + r3O1 + "." + r3Tail + " 日本語",
		"é=" + r3O1 + "." + r3Tail + "é",
		"« " + r3O1 + " » Bearer " + r3O2 + "." + r3Tail,
		"🙂Authorization: Bearer " + r3O1 + "." + r3Tail + "🙂",
		"ＡＢＣ " + r3O1 + " " + r3O2 + " " + r3O3,
	} {
		for name, out := range map[string]string{"line": g.line(x), "text": g.text(x), "hide": g.hide(x)} {
			if p := r3Leak(out, r3Covered(g, x)); p != "" {
				t.Errorf("%s(%q) a covered byte survives: %q", name, r3Mask(x), r3Mask(out))
			}
			if p := r3Leak(out, r3Windows(r3O1)); p != "" {
				t.Errorf("%s(%q) own key survives: %q", name, r3Mask(x), r3Mask(out))
			}
			if !utf8.ValidString(out) {
				t.Errorf("%s: invalid utf-8", name)
			}
		}
	}
}

// ---------- fuzz: invariant over random compositions ----------

func r3Frags() []string {
	f := []string{r3O1, r3O2, r3O3, r3Oeq, r3Opw, r3Tail, r3Tail2, r3AWS, r3AWS2, r3JwtH, r3JwtP, r3Sig,
		"Bearer ", "Authorization: Bearer ", "API_KEY=", "password=", "token: ", "https://deploy:", "@git.example.org/r.git", "export AWS_ACCESS_KEY_ID=",
		"[REDACTED:aws-access-key-id]", "[REDACTED]", "[REDACTED:own-key]", "[REDACTED:secret-assignment]",
		"é", "日本語", "🙂", "the", "and", "plain words here", "x"}
	return f
}

var r3Seps = []string{" ", ".", "/", "=", ",", ":", "\"", "@", "\n", ".", ".", " "}

func r3Compose(r *rand.Rand, withOwn bool) string {
	fr := r3Frags()
	n := 1 + r.Intn(9)
	var b strings.Builder
	for i := 0; i < n; i++ {
		f := fr[r.Intn(len(fr))]
		if !withOwn {
			for j := 0; j < 5; j++ {
				for _, k := range r3Keys {
					if f == k {
						f = fr[r.Intn(len(fr))]
					}
				}
			}
			for _, k := range r3Keys {
				if f == k {
					f = "plain"
				}
			}
		}
		b.WriteString(f)
		b.WriteString(r3Seps[r.Intn(len(r3Seps))])
	}
	return b.String()
}

// The invariant: every byte any rule or own key covers is gone from every text the guard returns, in all modes.
func TestZzR3FuzzNoByteSurvives(t *testing.T) {
	iters := 6000
	if v := os.Getenv("R3_ITERS"); v != "" {
		fmt.Sscan(v, &iters)
	}
	r := rand.New(rand.NewSource(20261123))
	sS, sF := r3Store(t, ""), r3Store(t, ModeFull)
	gS, gF := loadGuard(sS), loadGuard(sF)
	kinds := map[string]int{}
	fail := 0
	for it := 0; it < iters && fail < 12; it++ {
		x := r3Compose(r, true)
		own := gS.own(x)
		gen := redact.Scan(x)
		for _, o := range own {
			for _, m := range gen {
				if !(o.Start < m.End && m.Start < o.End) {
					continue
				}
				switch {
				case m.Start <= o.Start && m.End >= o.End:
					kinds["generic around own"]++
				case m.Start >= o.Start && m.End <= o.End:
					kinds["own around generic"]++
				case m.Start < o.Start:
					kinds["generic first, partial"]++
				default:
					kinds["own first, partial"]++
				}
			}
		}
		if len(own) > 2 {
			kinds["3+ own keys"]++
		}
		// covered bytes
		covered := r3Covered(gS, x)
		outs := map[string]string{"S.line": gS.line(x), "S.text": gS.text(x), "F.text": gF.text(x), "F.line": gF.line(x)}
		if len(own) > 0 {
			outs["S.hide"] = gS.hide(x)
		}
		for name, out := range outs {
			// a cut output only shortens it; marker-looking text excluded by r3Windows
			if p := r3Leak(out, covered); p != "" {
				fail++
				t.Errorf("[%s] covered bytes survive: window %q (in input at %d, out at %d) input %q output %q", name, r3Mask(p), strings.Index(x, p), strings.Index(out, p), r3Mask(x), r3Mask(out))
				break
			}
		}
		ms, _ := gS.findings(x)
		for i := range ms {
			if ms[i].Start >= ms[i].End || i > 0 && ms[i].Start < ms[i-1].End {
				fail++
				t.Errorf("findings not ordered/disjoint at %d for %q: %+v", i, x, ms)
				break
			}
		}
	}
	t.Logf("overlap kinds seen over %d texts: %v", iters, kinds)
}

// Claim 3: texts with no own key read as they did on main. Writes a file; the two clones' files are diffed outside.
func TestZzR3DumpNoOwnCorpus(t *testing.T) {
	path := os.Getenv("R3_DUMP")
	if path == "" {
		t.Skip("R3_DUMP not set")
	}
	r := rand.New(rand.NewSource(77))
	var lines []string
	for _, mode := range []string{ModeShort, ModeFull, ModeHash} {
		s := r3Store(t, mode)
		g := loadGuard(s)
		for i := 0; i < 1500; i++ {
			x := r3Compose(r, false)
			if i%7 == 0 {
				x = strings.Repeat("filler words ", i%30) + x
			}
			lines = append(lines, fmt.Sprintf("%s|line|%q", mode, g.line(x)), fmt.Sprintf("%s|text|%q", mode, g.text(x)))
			ms, cut := g.findings(x)
			var rs []string
			for _, m := range ms {
				rs = append(rs, fmt.Sprintf("%s:%d-%d", m.RuleID, m.Start, m.End))
			}
			lines = append(lines, fmt.Sprintf("%s|findings|%v|%v", mode, rs, cut))
			if i%5 == 0 {
				answer(t, s, "UserPromptSubmit", map[string]any{"prompt": x})
				answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "t", "tool_input": map[string]any{"command": x}})
				answer(t, s, "Stop", map[string]any{"last_assistant_message": x})
			}
		}
		es, _ := sessionEntries(s, r3Sess)
		for _, e := range es {
			lines = append(lines, fmt.Sprintf("%s|entry|%s|%q", mode, e.Kind, e.Summary))
		}
		as := mustAlerts(t, s)
		var al []string
		for _, a := range as {
			al = append(al, fmt.Sprintf("%s|%s|%s|%q|%v|%d", a.Source, a.RuleID, a.FingerprintName, a.ExcerptRedacted, a.Blocked, a.Sequence))
		}
		sort.Strings(al)
		for _, a := range al {
			lines = append(lines, mode+"|alert|"+a)
		}
		// the refusal answer
		for i := 0; i < 200; i++ {
			x := r3Compose(r, false)
			ans := answer(t, s, "UserPromptSubmit", map[string]any{"prompt": x})
			lines = append(lines, fmt.Sprintf("%s|answer|%q", mode, ans))
		}
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %d lines", len(lines))
}

// ---------- claim 4: speed ----------

func r3Dense(unit func(i int) string, size int) string {
	var b strings.Builder
	for i := 0; b.Len() < size; i++ {
		b.WriteString(unit(i))
	}
	return b.String()
}

func TestZzR3Speed(t *testing.T) {
	if os.Getenv("R3_SPEED") == "" {
		t.Skip("R3_SPEED not set: the speed table (seconds per size) is run by hand")
	}
	s := r3Store(t, "")
	g := loadGuard(s)
	sf := r3Store(t, ModeFull)
	gf := loadGuard(sf)
	pad := func(x string, n int) string {
		if len(x) >= n {
			return x
		}
		return x + strings.Repeat("w", n-len(x)-1) + "\n"
	}
	shapes := map[string]func(i int) string{
		"own+aws/100B":         func(i int) string { return pad("k="+r3O1+" AWS_ACCESS_KEY_ID="+r3AWS+" ", 100) },
		"bearer own.tail/100B": func(i int) string { return pad("Authorization: Bearer "+r3O1+"."+r3Tail+" ", 100) },
		"own.own.own run/100B": func(i int) string { return pad("Bearer "+r3O1+"."+r3O2+"."+r3O3+"."+r3Tail+" ", 100) },
		"realistic code (no own)": func(i int) string {
			return fmt.Sprintf("func f%d(a, b int) string { return fmt.Sprintf(\"%%d-%%d\", a, b) } // line %d of the file\n", i, i)
		},
		"realistic with one own key per 64KB": func(i int) string {
			if i%700 == 0 {
				return "token=" + r3O1 + " and AWS_ACCESS_KEY_ID=" + r3AWS + "\n"
			}
			return fmt.Sprintf("func f%d(a, b int) string { return fmt.Sprintf(\"%%d-%%d\", a, b) } // line %d of the file\n", i, i)
		},
	}
	names := make([]string, 0, len(shapes))
	for n := range shapes {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		var prev time.Duration
		for _, mb := range []int{1, 2, 4, 8} {
			x := r3Dense(shapes[name], mb<<20)
			t0 := time.Now()
			l := g.line(x)
			dLine := time.Since(t0)
			t0 = time.Now()
			tf := gf.text(x)
			dFull := time.Since(t0)
			t0 = time.Now()
			ms, _ := g.findings(x)
			dFind := time.Since(t0)
			t.Logf("SPEED %-38s %dMB  line=%v  full.text=%v  findings=%v (%d spans)", name, mb, dLine.Round(time.Millisecond), dFull.Round(time.Millisecond), dFind.Round(time.Millisecond), len(ms))
			_ = l
			_ = tf
			if prev > 0 && dFull > prev*20 && dFull > 2*time.Second {
				t.Errorf("%s: %dMB took %v after %v: more than linear growth", name, mb, dFull, prev)
			}
			prev = dFull
		}
	}
}

// End to end: the hook on a big prompt (scan window 1MB), the cost of alerts and the summary.
func TestZzR3SpeedHook(t *testing.T) {
	if os.Getenv("R3_SPEED") == "" {
		t.Skip("R3_SPEED not set: the speed table (seconds per size) is run by hand")
	}
	x := r3Dense(func(i int) string {
		return "k=" + r3O1 + " AWS_ACCESS_KEY_ID=" + r3AWS + " " + strings.Repeat("w", 56) + "\n"
	}, 2<<20)
	for _, mb := range []int{1, 2} {
		s := r3Store(t, "")
		t0 := time.Now()
		answer(t, s, "UserPromptSubmit", map[string]any{"prompt": x[:mb<<20]})
		t.Logf("SPEED hook prompt %dMB dense: %v", mb, time.Since(t0).Round(time.Millisecond))
	}
}
