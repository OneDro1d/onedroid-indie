// SPDX-License-Identifier: Apache-2.0

package recorder

// Independent check, round 2, of PR #19: no regression for texts without an own key, the
// performance of line on large texts, and paths that still handle own keys apart.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

// c19Gen is a text of no own key: words, white space, unicode, every generic credential shape, markers
// and near misses, by a fixed seed. The random tokens are synthetic.
func c19Gen(r *rand.Rand) string {
	const al = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz0123456789"
	tok := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = al[r.Intn(len(al))]
		}
		return string(b)
	}
	up := func(n int) string {
		const u = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
		b := make([]byte, n)
		for i := range b {
			b[i] = u[r.Intn(len(u))]
		}
		return string(b)
	}
	frags := []func() string{
		func() string {
			return []string{"deploy", "the", "build", "task-and-the-next", "risk-free", "zażółć", "日本語", "ok"}[r.Intn(8)]
		},
		func() string { return []string{" ", "  ", "\n", "\t", " \n "}[r.Intn(5)] },
		func() string { return "AKIA" + up(16) },
		func() string { return "AWS_ACCESS_KEY_ID=" + "AKIA" + up(16) },
		func() string { return "gh" + "p_" + tok(36) },
		func() string { return "Authorization: Bearer " + tok(24) },
		func() string { return "Bearer " + tok(10) + "." + tok(12) },
		func() string { return "eyJ" + tok(14) + ".eyJ" + tok(14) + "." + tok(16) },
		func() string { return "postgres://app:" + tok(14) + "@db.example.org/x" },
		func() string {
			return []string{"password", "API_KEY", "secret", "token", "x_access_key"}[r.Intn(5)] + "=" + tok(18)
		},
		func() string { return `{\"token\":\"` + tok(20) + `\"}` },
		func() string { return "sk-" + "proj-" + tok(28) },
		func() string { return "xo" + "xb-" + tok(20) },
		func() string { return "AI" + "za" + tok(35) },
		func() string { return "sk_" + "live_" + tok(20) },
		func() string {
			return "-----BEGIN " + "PRIVATE KEY-----\n" + tok(40) + "\n" + tok(10) + "\n-----END " + "PRIVATE KEY-----"
		},
		func() string { return "[REDACTED:jwt]" },
		func() string { return "API_KEY=[REDACTED:aws-access-key-id]" },
		func() string { return "process.env.TOKEN" },
		func() string { return "token=1234," },
		func() string { return tok(1 + r.Intn(30)) },
		func() string { return strings.Repeat("a", r.Intn(220)) },
	}
	var b strings.Builder
	for n := 1 + r.Intn(25); n > 0; n-- {
		b.WriteString(frags[r.Intn(len(frags))]())
		if r.Intn(3) > 0 {
			b.WriteString(" ")
		}
	}
	return b.String()
}

// TestC19r2RegressionDump writes what every summary function and the hooks make of 1500 generated
// texts of no own key, so two heads can be compared byte for byte (C19R2_OUT names the file).
func TestC19r2RegressionDump(t *testing.T) {
	out := os.Getenv("C19R2_OUT")
	if out == "" {
		t.Skip("C19R2_OUT not set")
	}
	r := rand.New(rand.NewSource(19))
	texts := make([]string, 1500)
	for i := range texts {
		texts[i] = c19Gen(r)
	}
	var w bytes.Buffer
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	for _, keys := range []bool{false, true} {
		for _, mode := range []string{ModeShort, ModeFull, ModeHash} {
			s := store(t)
			if keys {
				if err := AddKey(s, "work-token", ownKeyV, now); err != nil {
					t.Fatal(err)
				}
			}
			if err := SaveConfig(s, Config{Text: mode, HashText: mode == ModeHash}); err != nil {
				t.Fatal(err)
			}
			g := loadGuard(s)
			hide, _ := HideOwnKeys(s)
			tag := fmt.Sprintf("keys=%v mode=%s", keys, mode)
			for i, x := range texts {
				fmt.Fprintf(&w, "%s #%d line %q\n", tag, i, g.line(x))
				fmt.Fprintf(&w, "%s #%d text %q\n", tag, i, g.text(x))
				fmt.Fprintf(&w, "%s #%d hide %q\n", tag, i, g.hide(x))
				fmt.Fprintf(&w, "%s #%d HideOwnKeys %q\n", tag, i, hide(x))
				fmt.Fprintf(&w, "%s #%d kv %q\n", tag, i, g.kv("k", x))
				cmd, _ := json.Marshal(map[string]any{"command": x})
				fmt.Fprintf(&w, "%s #%d toolSummary %q\n", tag, i, toolSummary("Bash", cmd, g.text))
				var ans [][]byte
				for _, e := range []struct {
					event string
					p     map[string]any
				}{
					{"UserPromptSubmit", map[string]any{"prompt": x}},
					{"PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1", "tool_input": map[string]any{"command": x}}},
					{"PostToolUse", map[string]any{"tool_name": "Read", "tool_use_id": "toolu_2", "tool_response": map[string]any{"content": x}}},
					{"PostToolUseFailure", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_3", "error": x}},
				} {
					e.p["session_id"] = sess
					e.p["hook_event_name"] = e.event
					b, _ := json.Marshal(e.p)
					ans = append(ans, Hook(s, e.event, bytes.NewReader(b), now))
				}
				fmt.Fprintf(&w, "%s #%d answers %q\n", tag, i, ans)
			}
			es, err := sessionEntries(s, sess)
			if err != nil {
				t.Fatal(err)
			}
			for i, e := range es {
				fmt.Fprintf(&w, "%s entry %d kind=%s summary=%q\n", tag, i, e.Kind, e.Summary)
			}
			as := mustAlerts(t, s)
			for i, a := range as {
				fmt.Fprintf(&w, "%s alert %d seq=%d src=%s rule=%s v=%d sev=%s fp=%q blocked=%v ex=%q\n", tag, i, a.Sequence, a.Source,
					a.RuleID, a.RuleVersion, a.Severity, a.FingerprintName, a.Blocked, a.ExcerptRedacted)
			}
			gs := GroupAlerts(as)
			for i, gr := range gs {
				fmt.Fprintf(&w, "%s group %d rule=%s fp=%q count=%d blocked=%v status=%s ex=%q\n", tag, i, gr.RuleID, gr.FingerprintName,
					gr.Count, gr.Blocked, gr.Status, gr.ExcerptRedacted)
			}
		}
	}
	if err := os.WriteFile(out, w.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %d bytes for %d texts", w.Len(), len(texts))
}

// TestC19r2LinePerf times line and text (full mode) on 1 MB and 4 MB texts with own keys, best of 3
// (C19R2_PERF=1). "few" is prose with generic credentials and an own key at the start, middle and
// end; "many" is an own key and an AWS key every 120 bytes.
func TestC19r2LinePerf(t *testing.T) {
	if os.Getenv("C19R2_PERF") == "" {
		t.Skip("C19R2_PERF not set")
	}
	s := store(t)
	if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	g := loadGuard(s)
	prose := "the build ran and deploy finished with AWS_ACCESS_KEY_ID=" + fakeKey + " then more words follow here; "
	for _, size := range []int{1 << 20, 4 << 20} {
		var few strings.Builder
		few.WriteString("start " + ownKeyV + " ")
		for few.Len() < size/2 {
			few.WriteString(prose)
		}
		few.WriteString(" mid Bearer " + ownKeyV + ".abcdefghij ")
		for few.Len() < size-64 {
			few.WriteString(prose)
		}
		few.WriteString(" end " + ownKeyV)
		var many strings.Builder
		for many.Len() < size {
			many.WriteString("key " + ownKeyV + " and AWS_ACCESS_KEY_ID=" + fakeKey + " then plain words to fill it up ok; ")
		}
		for name, x := range map[string]string{"few": few.String(), "many": many.String()} {
			for _, fn := range []struct {
				n string
				f func(string) string
			}{{"line", g.line}, {"hide", g.hide}} {
				var ds []time.Duration
				for i := 0; i < 3; i++ {
					t0 := time.Now()
					fn.f(x)
					ds = append(ds, time.Since(t0))
				}
				sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
				t.Logf("PERF %s size=%dMB %s best=%v all=%v", fn.n, size>>20, name, ds[0].Round(time.Millisecond), ds)
			}
		}
	}
}

// A paused session's reason is written to the session record: an own key in it is hidden too.
func TestC19r2PauseReasonHidesOwnKey(t *testing.T) {
	s := c19Store(t, "")
	if err := Pause(s, sess, "stop: "+ownKeyV+" leaked", time.Now()); err != nil {
		t.Fatal(err)
	}
	c19Walk(t, s, "pause reason")
}

// The dashboard hides own keys in a record written before the key was registered; generic markers
// already in that record keep their names.
func TestC19r2HideKeepsRecordMarkers(t *testing.T) {
	s := c19Store(t, "")
	g := loadGuard(s)
	rec := "AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id] and " + ownKeyV
	got := g.hide(rec)
	t.Logf("hide %q", got)
	if got != "AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id] and [REDACTED:own-key]" {
		t.Errorf("hide renames a marker already in the record: %q", got)
	}
}
