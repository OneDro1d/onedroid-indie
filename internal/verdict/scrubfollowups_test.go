// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/redact"
)

// Found by the independent check of #20 (F1): Scrub rewrote map VALUES only, so a tool name that holds the developer's
// own key (an MCP server named with it, say) stayed whole as a key of tools_used in the saved verdict.
func TestScrubRedactsMapKeys(t *testing.T) {
	const key = "pww_q8Lz2WkT7nYb3Hm9"
	red := Redact(func(s string) string { return strings.ReplaceAll(s, key, "[REDACTED:own-key]") })
	v := Verdict{Tools: map[string]int{"mcp__" + key + "__get": 2, "mcp__" + key + "__get ": 0, key: 3, "Bash": 1}}
	v.Tools["mcp__"+key+"__get "] = 4 // a second name that becomes the same once scrubbed
	Scrub(&v, red)
	b, _ := json.Marshal(v.Tools)
	if strings.Contains(string(b), key[:8]) {
		t.Fatalf("a tool name keeps the own key: %s", b)
	}
	total := 0
	for _, n := range v.Tools {
		total += n
	}
	if total != 10 || v.Tools["Bash"] != 1 || v.Tools["[REDACTED:own-key]"] != 3 {
		t.Fatalf("the counts are not kept (names that become the same add up): %s", b)
	}
}

// Found by the independent check of #20 (F3): Scrub redacts every string again after Build, and the second pass renamed
// a marker ("AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]" became "…=[REDACTED:secret-assignment]").
func TestScrubKeepsMarkerNames(t *testing.T) {
	const key = "pww_q8Lz2WkT7nYb3Hm9"
	own := Redact(func(s string) string { return redact.Redact(strings.ReplaceAll(s, key, "[REDACTED:own-key]")) })
	text := "All tests pass. AWS_ACCESS_KEY_ID=" + "AKIA" + "Q7RZ2W4X6Y8T3M5N" + " " + key + " end"
	for _, red := range []Redact{nil, own} {
		var v Verdict
		UseFinalMessageRedacted(&v, text, red)
		Scrub(&v, red)
		b, _ := json.Marshal(v)
		if !strings.Contains(v.FinalMessage, "AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]") || strings.Contains(string(b), "secret-assignment") {
			t.Fatalf("a marker lost its name in a second pass: %s", v.FinalMessage)
		}
	}
}

// Found by the independent check of #20 (F2): claims were split into sentences, one per line, BEFORE the redaction,
// so a credential over several lines (a private key) was redacted line by line, and a body line that also reads as a
// claim stayed in the claim's text. The whole text is redacted first now.
func TestClaimsRedactAMultiLineCredentialWhole(t *testing.T) {
	body := "MIIEowIBAAKCAQEA7bq3ZzXxQw9Lk2PnRt5VvYy8Hh4Jj6Bb"
	begin, end := "-----BEGIN RSA "+"PRIVATE KEY-----", "-----END RSA "+"PRIVATE KEY-----"
	text := "Done.\n" + begin + "\nMIIBOgIBAAJBAKj34GkxFhD90vcNLYLInFEX6Ppy1tPf9Cnzj4p4WGeKLs1Pt8Qu\n" +
		"I ran go test and all tests pass " + body + "\n" + end + "\nAll tests pass."
	// nil (the generic rules) and a redactor like recorder.Redactor: the own keys and the generic rules in one pass
	own := func(s string) string {
		return redact.Redact(strings.ReplaceAll(s, "pww_q8Lz2WkT7nYb3Hm9", "[REDACTED:own-key]"))
	}
	for _, red := range []Redact{nil, own} {
		var v Verdict
		UseFinalMessageRedacted(&v, text, red)
		Scrub(&v, red)
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), body[:16]) || strings.Contains(string(b), "MIIBOgIBAAJBAKj3") {
			shown := strings.NewReplacer(body, "<BODY-LINE-2>", "MIIBOgIBAAJBAKj34GkxFhD90vcNLYLInFEX6Ppy1tPf9Cnzj4p4WGeKLs1Pt8Qu", "<BODY-LINE-1>",
				"BEGIN RSA PRIVATE", "BEGIN-RSA-PRIV", "END RSA PRIVATE", "END-RSA-PRIV").Replace(string(b))
			t.Fatalf("a line of the private key stays in the verdict: %s", shown)
		}
		if len(v.Claims) == 0 {
			t.Fatalf("the claim after the key is lost: %s", b)
		}
	}
}
