// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The verdict file is redacted in one pass too, own keys and generic credentials together, and only
// then cut (#19 check, P1). It used to redact the generic rules and cut at 600 characters first and
// hide the own keys after, so a generic match inside an own key, or the cut, broke the own key and
// the rest of it was kept in verdicts/<id>.json.
func TestVerdictFileRedactedInOnePass(t *testing.T) {
	secret := strings.Join([]string{"Wq3Rt7Yp", "2Lk8Zx5Nv4Bm"}, "")
	pair := fakeKey + "/" + secret // an "id/secret" own key whose id is an AWS key id
	for name, c := range map[string]struct{ own, msg, part string }{
		"id-slash-secret": {pair, "All tests pass. key " + pair + " used", secret},
		"own-past-600":    {ownKeyV, "All tests pass. " + words(600-16-10) + " " + ownKeyV + " end", "pww_q8Lz"},
	} {
		s := store(t)
		if err := AddKey(s, "work-token", c.own, time.Now()); err != nil {
			t.Fatal(err)
		}
		answer(t, s, "Stop", map[string]any{"last_assistant_message": c.msg, "transcript_path": stopTranscript(t, c.msg)})
		vs, _ := filepath.Glob(filepath.Join(s.Dir, "verdicts", "*.json"))
		if len(vs) == 0 {
			t.Fatalf("%s: no verdict file", name)
		}
		for _, p := range vs {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), c.part) {
				t.Errorf("%s: %s keeps part %q of the own key", name, filepath.Base(p), c.part)
			}
		}
		nowhere(t, s, c.part)
	}
}
