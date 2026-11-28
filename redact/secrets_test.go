package redact

import (
	"strings"
	"testing"
)

// Synthetic tokens are assembled at run time so no token-shaped literal sits in the source
// (keeps secret scanners on the repo quiet, and makes clear none of these is real).
func tok(parts ...string) string { return strings.Join(parts, "") }

var (
	anthropicKey = tok("sk-", "ant-", "api03-", strings.Repeat("Ab3_", 12))
	openaiKey    = tok("sk-", "proj-", strings.Repeat("Zx9", 12))
	awsKeyID     = tok("AK", "IA", "QWERTYUIOPASDFGH")
	githubToken  = tok("gh", "p_", strings.Repeat("a1B2", 9))
	slackToken   = tok("xo", "xb-", "1234567890-abcdefghij")
	privateKey   = tok("-----BEGIN ", "RSA PRIVATE KEY-----")
	jwt          = tok("ey", "JhbGciOiJIUzI1NiJ9.", "ey", "JzdWIiOiIxMjM0NTY3ODkwIn0.", "c2lnbmF0dXJlc2lnbmF0dXJl")
	googleKey    = tok("AI", "za", strings.Repeat("Q", 35))
)

// Each rule finds its own kind of secret, with the rule id cited.
func TestScan_FindsEachKind(t *testing.T) {
	cases := []struct {
		rule, secret string
	}{
		{"anthropic-api-key", anthropicKey},
		{"openai-api-key", openaiKey},
		{"aws-access-key-id", awsKeyID},
		{"github-token", githubToken},
		{"slack-token", slackToken},
		{"private-key", privateKey},
		{"jwt", jwt},
		{"google-api-key", googleKey},
		{"secret-assignment", "export DB_PASSWORD=Xk29!fQz#8LmPw2v"},
	}
	for _, c := range cases {
		t.Run(c.rule, func(t *testing.T) {
			text := "before " + c.secret + " after"
			ms := Scan(text)
			if len(ms) != 1 {
				t.Fatalf("want 1 match, got %d: %+v", len(ms), ms)
			}
			m := ms[0]
			if m.RuleID != c.rule || m.RuleVersion < 1 {
				t.Fatalf("rule = %s v%d, want %s", m.RuleID, m.RuleVersion, c.rule)
			}
			if m.Severity != "high" && m.Severity != "critical" {
				t.Fatalf("severity %q", m.Severity)
			}
			if got := text[m.Start:m.End]; !strings.Contains(c.secret, got) && !strings.Contains(got, "Xk29") {
				t.Fatalf("span %q is not the secret", got)
			}
		})
	}
}

// An Anthropic key must not ALSO be reported as an OpenAI key (one finding per secret).
func TestScan_NoDoubleReport(t *testing.T) {
	if ms := Scan(anthropicKey); len(ms) != 1 || ms[0].RuleID != "anthropic-api-key" {
		t.Fatalf("got %+v", ms)
	}
}

// Ordinary prose, code and low-entropy assignments are not secrets.
func TestScan_NoFalsePositivesOnOrdinaryText(t *testing.T) {
	for _, s := range []string{
		"func main() { fmt.Println(\"hello\") }",
		"password: changeme",           // too short / low entropy
		"token = aaaaaaaaaaaaaaaaaaaa", // no entropy
		"see https://github.com/org/repo",
		"the AKIA prefix alone",
		"ghp_short",
	} {
		if ms := Scan(s); len(ms) != 0 {
			t.Errorf("%q: unexpected %+v", s, ms)
		}
	}
}

// Redact replaces every secret with a marker naming the rule, and nothing else changes.
func TestRedact(t *testing.T) {
	in := "key " + anthropicKey + " and " + awsKeyID + " end"
	got := Redact(in)
	if strings.Contains(got, anthropicKey) || strings.Contains(got, awsKeyID) {
		t.Fatalf("secret survived: %q", got)
	}
	want := "key [REDACTED:anthropic-api-key] and [REDACTED:aws-access-key-id] end"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// Excerpt gives context around a match with EVERY secret in the window redacted.
func TestExcerpt_NeverContainsASecret(t *testing.T) {
	in := strings.Repeat("x", 100) + " " + githubToken + " near " + slackToken + " " + strings.Repeat("y", 100)
	ms := Scan(in)
	if len(ms) != 2 {
		t.Fatalf("want 2 matches, got %d", len(ms))
	}
	ex := Excerpt(in, ms[0], 40)
	if strings.Contains(ex, githubToken) || strings.Contains(ex, slackToken) {
		t.Fatalf("excerpt leaks: %q", ex)
	}
	if !strings.Contains(ex, "[REDACTED:github-token]") {
		t.Fatalf("excerpt lacks the marker: %q", ex)
	}
	if len(ex) > 40*2+len("[REDACTED:github-token]")+len("[REDACTED:slack-token]")+8 {
		t.Fatalf("excerpt too long (%d): %q", len(ex), ex)
	}
}

// A second secret cut by the window edge must not leave a fragment behind: it is pulled wholly
// into the window and redacted.
func TestExcerpt_NoFragmentAtTheEdge(t *testing.T) {
	in := githubToken + strings.Repeat(" ", 30) + "x" + strings.Repeat(" ", 5) + slackToken
	ms := Scan(in)
	gh := ms[0]
	if gh.RuleID != "github-token" {
		t.Fatalf("%+v", ms)
	}
	// 40 bytes of context after the github token reaches into the middle of the slack token.
	ex := Excerpt(in, gh, 40)
	for i := 0; i+8 <= len(slackToken); i++ {
		if strings.Contains(ex, slackToken[i:i+8]) {
			t.Fatalf("fragment %q of a secret in excerpt %q", slackToken[i:i+8], ex)
		}
	}
	if !strings.Contains(ex, "[REDACTED:slack-token]") {
		t.Fatalf("straddling secret not redacted: %q", ex)
	}
}

// Matches are reported in order of position and never overlap.
func TestScan_OrderedNonOverlapping(t *testing.T) {
	in := slackToken + " " + awsKeyID + " " + jwt
	ms := Scan(in)
	for i := 1; i < len(ms); i++ {
		if ms[i].Start < ms[i-1].End {
			t.Fatalf("overlap/order: %+v", ms)
		}
	}
	if len(ms) != 3 {
		t.Fatalf("want 3, got %+v", ms)
	}
}
