package redact

// The review of #131 (2026-10-06): the rule set must catch the
// shapes agent traffic actually has (JSON), hide a private key whole, and cost O(matches) per
// entry — one noisy entry must not stall screening for every hub.

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

var keyBody = strings.Repeat(tok("MIIEow", "IBAAKCAQEA", "x9Kq"), 3) // base64-looking, synthetic

// Tool inputs and hook payloads are JSON, so `"password":"…"` is the common shape.
func TestScan_JSONQuotedSecrets(t *testing.T) {
	cases := []struct{ text, value string }{
		{`{"password":"hunter2hunter2xyz"}`, "hunter2hunter2xyz"},
		{`{"client_secret": "Qz8!kLm2#pRt9wXv"}`, "Qz8!kLm2#pRt9wXv"},
		{`{'api_key': 'Zr7Yq2Lm9Xc4Vb8N'}`, "Zr7Yq2Lm9Xc4Vb8N"},
		// a JSON document inside a JSON string (hook payloads): the quotes arrive escaped
		{`{"input":"{\"access_token\":\"Hk3Jd9Wq2Lp7Zx5C\"}"}`, "Hk3Jd9Wq2Lp7Zx5C"},
	}
	for _, c := range cases {
		ms := Scan(c.text)
		if len(ms) != 1 || ms[0].RuleID != "secret-assignment" || c.text[ms[0].Start:ms[0].End] != c.value {
			t.Errorf("%s: got %+v, want one secret-assignment over %q", c.text, ms, c.value)
			continue
		}
		if r := Redact(c.text); strings.Contains(r, c.value) {
			t.Errorf("%s: redacted text still holds the value: %s", c.text, r)
		}
	}
	// still not a secret: low entropy, too short, or no value at all
	for _, clean := range []string{`{"password":"aaaaaaaaaaaaaaaa"}`, `{"token":"short"}`, `{"password":""}`,
		`{"token":"***************"}`} {
		if ms := Scan(clean); len(ms) != 0 {
			t.Errorf("%s: false positive %+v", clean, ms)
		}
	}
}

// Codex parity test (2026-10-14): Codex's code mode sends its tool calls as JavaScript, so a
// token COUNT sits under a "token" key with no quotes to stop the value — the rule read
// `4000}),tools.exec_command({cmd:` as a secret, raised ten high findings on one session and
// redacted the tool calls out of the evidence. A short number closed by code punctuation is a
// number, not a secret.
func TestScan_TokenCountInCodeIsNotASecret(t *testing.T) {
	for _, clean := range []string{
		`await Promise.allSettled([tools.exec_command({cmd:"ls -la",max_output_tokens:4000}),tools.exec_command({cmd:"cat README.md",max_output_tokens:4000})]);for(let i=0;i<results.length;i++)text(i)`,
		`{"code":"tools.exec_command({cmd:\"ls -la\",max_output_tokens:4000}),tools.exec_command({cmd:\"cat README.md\",max_output_tokens:4000})]);for(let i=0;"}`,
		`client.messages.create(model=m,max_tokens=1024);print(response.content[0].text)`,
		`run({num_tokens:12},{retries:3,backoff:exp})`,
		`openai.responses.create({max_output_tokens:2048,temperature:0.2,stop:null})`,
	} {
		if ms := Scan(clean); len(ms) != 0 {
			t.Errorf("%s: false positive %+v", clean, ms)
		}
	}
	// still secrets: a long numeric value, a value that only starts with digits, and — the review
	// of #175 — a password, secret or key that starts with a short number closed by code punctuation:
	// the exception is for token COUNTS, so it applies under a "token" key only.
	for _, c := range []struct{ text, value string }{
		{`API_TOKEN=839201746592837465;`, "839201746592837465;"},
		{`{"password":"2024!Wq8zLm#4Rt"}`, "2024!Wq8zLm#4Rt"},
		{`{"password":"1234,Xk9#mQ2!Lp"}`, "1234,Xk9#mQ2!Lp"},
		{`client_secret=99);Qz8!kLm2#pRt`, "99);Qz8!kLm2#pRt"},
		{`api_key: 7]Zr7Yq2Lm9Xc4Vb8N`, "7]Zr7Yq2Lm9Xc4Vb8N"},
		{`ACCESS_KEY=42}Hk3Jd9Wq2Lp7Zx5C`, "42}Hk3Jd9Wq2Lp7Zx5C"},
	} {
		ms := Scan(c.text)
		if len(ms) != 1 || ms[0].RuleID != "secret-assignment" || c.text[ms[0].Start:ms[0].End] != c.value {
			t.Errorf("%s: got %+v, want one secret-assignment over %q", c.text, ms, c.value)
		}
	}
}

// The whole key is the secret, not its BEGIN line.
func TestScan_PrivateKeyWholeBlock(t *testing.T) {
	begin, end := tok("-----BEGIN ", "RSA PRIVATE KEY-----"), tok("-----END ", "RSA PRIVATE KEY-----")
	cases := map[string]string{
		"pem":                "cfg:\n" + begin + "\n" + keyBody + "\n" + keyBody + "\nAB==\n" + end + "\nnext line",
		"json-escaped":       `{"key":"` + begin + `\n` + keyBody + `\n` + keyBody + `\nAB==\n` + end + `\n"}`,
		"truncated (no END)": "out: " + begin + "\n" + keyBody + "\n" + keyBody + "\n",
	}
	for name, text := range cases {
		r := Redact(text)
		if strings.Contains(r, "MIIEow") || strings.Contains(r, "AB==") {
			t.Errorf("%s: key body survived redaction: %q", name, r)
		}
		if !strings.Contains(r, "[REDACTED:private-key]") {
			t.Errorf("%s: no private-key redaction: %q", name, r)
		}
	}
	// what follows the END line is ordinary text and stays
	if r := Redact(cases["pem"]); !strings.HasSuffix(r, "\nnext line") || !strings.HasPrefix(r, "cfg:\n") {
		t.Errorf("redaction swallowed surrounding text: %q", r)
	}
}

// A password in a connection URL is a secret too.
func TestScan_URLCredential(t *testing.T) {
	pw := "S3cr3tPassw0rd9"
	text := "DATABASE_URL_OLD postgres://admin:" + pw + "@db.example.com:5432/app"
	ms := Scan(text)
	if len(ms) != 1 || ms[0].RuleID != "url-credential" || text[ms[0].Start:ms[0].End] != pw {
		t.Fatalf("got %+v", ms)
	}
	for _, clean := range []string{"https://user@example.com/x", "http://localhost:8080/path", "see https://example.com:443/a@b"} {
		if ms := Scan(clean); len(ms) != 0 {
			t.Errorf("%s: false positive %+v", clean, ms)
		}
	}
}

// Excerpts from one scan. 2,000 matches in one entry took ~42 s with a rescan per excerpt;
// with the scan shared it must be well under a second.
func TestExcerpt_LinearInMatches(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&b, "token=Xa9Qz2Lm7Pw4Rt6Y%04d ", i) // high-entropy values, as real secrets have
	}
	text := b.String()
	start := time.Now()
	ms := Scan(text)
	if len(ms) != 2000 {
		t.Fatalf("setup: %d matches", len(ms))
	}
	for _, m := range ms {
		_ = ExcerptOf(text, ms, m, 60)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("2,000 excerpts took %v — screening cost must be linear in the matches", d)
	}
}

// ExcerptOf with the scan's own matches is exactly Excerpt (one behaviour, two costs).
func TestExcerptOf_SameAsExcerpt(t *testing.T) {
	text := "a " + githubToken + " b " + anthropicKey + " c token=Kq7ZKq7ZKq7Z1234 d"
	ms := Scan(text)
	for _, m := range ms {
		if a, b := Excerpt(text, m, 20), ExcerptOf(text, ms, m, 20); a != b {
			t.Fatalf("Excerpt %q != ExcerptOf %q", a, b)
		}
	}
}

// Extra spans the caller knows about (hub credentials found by fingerprint) are hidden in
// every excerpt, not only the one that matched them; overlapping spans are merged first.
func TestExcerptOf_HidesEveryKnownSpan(t *testing.T) {
	other := "OtherHubCredValue99"
	text := "x=" + githubToken + " y=" + other + " z"
	ms := Scan(text)
	o := strings.Index(text, other)
	spans := MergeSpans(append(ms, Match{RuleID: "hub-credential:jira", Start: o, End: o + len(other)},
		Match{RuleID: "hub-credential:dup", Start: o + 2, End: o + 6})) // overlaps the first: merged away
	ex := ExcerptOf(text, spans, ms[0], 60)
	if strings.Contains(ex, other) || strings.Contains(ex, githubToken) {
		t.Fatalf("excerpt leaks a known secret: %q", ex)
	}
	if !strings.Contains(ex, "[REDACTED:hub-credential:jira]") {
		t.Fatalf("hub credential not labelled: %q", ex)
	}
}
