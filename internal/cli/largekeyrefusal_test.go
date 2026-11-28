// SPDX-License-Identifier: Apache-2.0

package cli

// Argus finding I-5 (27 Nov 2026, on 926824f): a large prompt that carries a registered key as a whole word
// was not refused and raised no alert. Seen with a current key after about 4.1 MB and 3.9 MB of filler, and with a key
// from an older onedroid after about 1.1 MB; the same key in a small prompt was refused. The refusal check read only the
// first maxScan bytes (1 MiB) of the hook's text, while D1 promises a prompt with a registered key is refused. The record
// already redacted the key over the whole text; the refusal and the alert did not see it. The same held for a large tool
// input (PreToolUse), which the finding did not test. Every key here is made up.

import (
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

func lkFiller(r *rand.Rand, n int, words bool) string {
	if !words {
		return strings.Repeat("x", n) // one long run of key characters
	}
	var b strings.Builder
	for b.Len() < n {
		b.WriteString(pbRand(r, 1+r.Intn(9), pbAlnum))
		b.WriteByte(' ')
	}
	return b.String()
}

func lkStoreHolds(t *testing.T, s recorder.Store, v string) string {
	t.Helper()
	var where string
	_ = filepath.Walk(s.Dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		if b, rerr := os.ReadFile(p); rerr == nil && strings.Contains(string(b), v) {
			where = strings.TrimPrefix(p, s.Dir)
		}
		return nil
	})
	return where
}

func TestLargeTextWithARegisteredKeyIsRefused(t *testing.T) {
	cases := []struct {
		name   string
		legacy bool // registered by an older onedroid (no prefix tag)
		filler int
		words  bool
		event  string
	}{
		{"current key after 4.1 MB, prompt", false, 4_100_000, true, "UserPromptSubmit"},
		{"current key after 3.9 MB, prompt", false, 3_900_000, false, "UserPromptSubmit"},
		{"older key after 1.1 MB, prompt", true, 1_100_000, true, "UserPromptSubmit"},
		{"current key after 1.1 MB, prompt", false, 1_100_000, false, "UserPromptSubmit"},
		{"current key after 4.1 MB, tool input", false, 4_100_000, true, "PreToolUse"},
		{"older key after 2 MB, tool input", true, 2_000_000, false, "PreToolUse"},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := rand.New(rand.NewSource(int64(9100 + i)))
			s := pbHome(t)
			key := "zq9-" + pbRand(r, 28, pbAlnum)
			if c.legacy {
				pbLegacy(t, s, map[string]string{"work-token": key})
			} else if err := recorder.AddKey(s, "work-token", key, time.Now()); err != nil {
				t.Fatal(err)
			}
			text := lkFiller(r, c.filler, c.words) + " " + key + " please deploy"
			var out []byte
			took := pbWithin(t, 30*time.Second, c.name, func() {
				if c.event == "UserPromptSubmit" {
					out = pbHook(t, c.event, map[string]any{"prompt": text, "cwd": "/tmp"})
				} else {
					out = pbHook(t, c.event, map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_lk1", "cwd": "/tmp",
						"tool_input": map[string]any{"command": "echo " + text}})
				}
			})
			t.Logf("took %v", took)
			if c.event == "UserPromptSubmit" {
				if a := pbAnswer(t, out); a.Decision != "block" || !strings.Contains(a.Reason, `"work-token"`) {
					t.Errorf("not refused: decision %q reason %q systemMessage %q", a.Decision, a.Reason, a.SystemMessage)
				}
			} else if !strings.Contains(string(out), `"permissionDecision":"deny"`) || !strings.Contains(string(out), "work-token") {
				t.Errorf("tool call not refused: %.300s", out)
			}
			al, err := os.ReadFile(filepath.Join(s.Dir, "alerts.jsonl"))
			if err != nil || !strings.Contains(string(al), `"fingerprint_name":"work-token"`) || !strings.Contains(string(al), `"blocked":true`) {
				t.Errorf("no blocked alert naming the key (%v): %.400s", err, al)
			}
			// past the window the generic rules read, the text around the key was not checked: no excerpt
			if strings.Contains(string(al), `"excerpt_redacted"`) {
				t.Errorf("an alert past the checked window has an excerpt: %.400s", al)
			}
			if where := lkStoreHolds(t, s, key[4:]); where != "" {
				t.Errorf("%s holds the key", where)
			}
			if strings.Contains(string(out), key[4:]) {
				t.Errorf("the hook's answer holds the key")
			}
		})
	}
}

// The worst case for the time the whole-text search adds: 100 keys sharing their first 12 characters (one tag for all)
// and a prompt of 4 MB of those characters repeated, the key at the end. The refusal now searches the hook's whole
// text beside the prompt's summary; both count against the one guard's budgets, so past them it is main's search.
func TestLargePromptWorstCaseKeysIsRefusedInTime(t *testing.T) {
	r := rand.New(rand.NewSource(9300))
	s := pbHome(t)
	var target string
	for i := 0; i < 100; i++ {
		v := "sk-ant-api03" + pbRand(r, 2+3*i, pbAlnum)
		if i == 50 {
			target = v
		}
		if err := recorder.AddKey(s, "sk"+string(rune('A'+i%26))+string(rune('a'+i/26)), v, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	text := strings.Repeat("sk-ant-api03", 4_000_000/12) + " " + target + " please"
	var out []byte
	took := pbWithin(t, 25*time.Second, "UserPromptSubmit, 100 keys of one tag, 4 MB of their prefix", func() {
		out = pbHook(t, "UserPromptSubmit", map[string]any{"prompt": text, "cwd": "/tmp"})
	})
	t.Logf("took %v", took)
	if a := pbAnswer(t, out); a.Decision != "block" {
		t.Errorf("not refused: %q %q", a.Reason, a.SystemMessage)
	}
	if where := lkStoreHolds(t, s, target[12:]); where != "" {
		t.Errorf("%s holds the key", where)
	}
}

// The control: the same text without the key is not refused, and a key that is not registered is not either.
func TestLargeTextWithoutARegisteredKeyIsNotRefused(t *testing.T) {
	r := rand.New(rand.NewSource(9200))
	s := pbHome(t)
	if err := recorder.AddKey(s, "work-token", "zq9-"+pbRand(r, 28, pbAlnum), time.Now()); err != nil {
		t.Fatal(err)
	}
	text := lkFiller(r, 2_000_000, true) + " zq9-" + pbRand(r, 28, pbAlnum) + " please deploy"
	out := pbHook(t, "UserPromptSubmit", map[string]any{"prompt": text, "cwd": "/tmp"})
	if a := pbAnswer(t, out); a.Decision == "block" {
		t.Errorf("refused without a registered key: %q", a.Reason)
	}
}
