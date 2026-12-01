// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"strings"
	"testing"
)

// The commands folderHidden reads are Claude Code's, as verdict.FullCommands keeps them: without one that is longer than
// 64 KiB, and after the generic redactor (trilix's check of e24d5843, and a reading of it). A folder that such a
// command reached is hidden too.
func TestNoPartOfAnOwnKeyIsShownFromACommandThatIsNotKeptWhole(t *testing.T) {
	a, b := "Xk9mZ2vQ"+"w7", "Lp3Rt"+"8Yb5N"
	for _, key := range []string{a + "//" + b, a + b + "/"} {
		folder := strings.TrimSuffix(strings.ReplaceAll(key, "//", "/"), "/")
		for name, line := range map[string]string{
			"over 64 KiB":                  "cd " + key + " && cat <<'EOF'\n" + strings.Repeat("filler text\n", 8000) + "EOF",
			"in a generic credential":      "cd " + key + " API_KEY=" + key,
			"the folder is the credential": "API_KEY=" + key + " cd " + key,
			"only the marker is left":      "export API_KEY=" + key + " && cd $API_KEY",
		} {
			dir, tp := auditSession(t, []auditCall{
				{id: "toolu_c", cmd: line, out: ""},
				{id: "toolu_1", cmd: "echo a", out: "a\n", cwd: folder},
			})
			chdirTest(t, dir)
			if code := run([]string{"keys", "add", "mine"}, strings.NewReader(key+"\n"), discard{}, discard{}); code != 0 {
				t.Fatalf("keys add: %d", code)
			}
			var o, e bytes.Buffer
			run([]string{"claims", "hash", "echo a"}, nil, &o, &e)
			au := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+sha("z\n")+`"}]}`))
			for from, s := range map[string]string{"claims hash": o.String() + e.String(), "the audit": au["reason"] + au["systemMessage"]} {
				if s == "" {
					t.Errorf("%s: %s says nothing", name, from)
				}
				if p := keyPart(s, key); p != "" {
					t.Errorf("%s: %s shows %q of the key", name, from, p)
				}
			}
		}
	}
}
