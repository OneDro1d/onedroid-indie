// SPDX-License-Identifier: Apache-2.0

package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

// Synthetic credentials, one per shape, put together here so that no scanner takes this file for a leak.
var escapeSamples = map[string]string{
	"github-token":      "gh" + "p_" + strings.Repeat("a1B2c3", 6),
	"google-api-key":    "AI" + "za" + strings.Repeat("Sy7Kd", 7),
	"stripe-secret-key": "sk" + "_live_" + strings.Repeat("4eC39H", 4),
	"jwt":               "ey" + "JhbGciOiJIUzI1NiJ9.ey" + "JzdWIiOiJzeW50aGV0aWMifQ." + strings.Repeat("s1G", 8),
	"bearer-token":      "Bearer " + "q7Rz2Lm9Xc4" + "Vb8Nk1Wp6Ty3",
	"slack-token":       "xo" + "xb-" + strings.Repeat("12345-", 4) + "abcDEF",
	"aws-access-key-id": "AK" + "IA" + "QX7Z3R9K2M4P6T8V",
	"anthropic-api-key": "sk-" + "ant-api03-" + strings.Repeat("x9Yz", 8),
	"openai-api-key":    "sk-" + "proj-" + strings.Repeat("T3bl", 8),
	"url-credential":    "postgres://app:" + "Zx81kQpw77@db.example.com",
	"secret-assignment": "DB_PASSWORD=" + "Zx81kQpw77vR",
	"private-key":       "-----BEGIN " + "PRIVATE KEY-----\n" + strings.Repeat("MIIB", 12) + "\n-----END " + "PRIVATE KEY-----",
}

func ids(ms []Match) string {
	var out []string
	for _, m := range ms {
		out = append(out, m.RuleID)
	}
	return strings.Join(out, " ")
}

// A hook scans raw JSON, where a line break is two characters. A credential at the start of a line is found there as it is
// in the plain text, whatever escape stands before it, and the span holds no part of the escape.
func TestACredentialAfterAnEscapedLineBreak(t *testing.T) {
	for id, secret := range escapeSamples {
		for _, before := range []string{"", "x", "x\n", "x\t", "x\r\n", "x\f", "x\b", "x\v"} {
			plain := before + secret + "\nend"
			want := ids(Scan(plain))
			if before != "x" && !strings.Contains(want, id) {
				t.Fatalf("%s after %q is not found in plain text: %q", id, before, want)
			}
			raw := plain
			for depth := 1; depth <= 2; depth++ { // JSON, and JSON inside JSON
				b, _ := json.Marshal(raw)
				raw = string(b)
				if before == "x" {
					continue
				}
				ms := Scan(raw)
				if !strings.Contains(ids(ms), id) {
					t.Errorf("%s after %q, %d time(s) as JSON: found %q", id, before, depth, ids(ms))
				}
				for _, m := range ms {
					if m.RuleID == id && raw[m.Start] == '\\' {
						t.Errorf("%s after %q: the span starts in the escape", id, before)
					}
				}
			}
			tail := strings.TrimSuffix(secret, "@db.example.com") // the host of an address is no secret
			if r := Redact(raw); before != "x" && strings.Contains(r, tail[len(tail)-8:]) && id != "private-key" {
				t.Errorf("%s after %q is left in %q", id, before, r)
			}
		}
	}
}

// What is no escape stays as it was: the letters before a token still make it part of a word.
func TestALetterBeforeATokenIsNoEscape(t *testing.T) {
	token := escapeSamples["github-token"]
	for _, s := range []string{"n" + token, `\d` + token, `\u00zz` + token, "path/n" + token} {
		if ms := Scan(s); len(ms) != 0 {
			t.Errorf("%.12q…: %s", s, ids(ms))
		}
	}
}
