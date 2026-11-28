package redact

// Validator holdout (not the author's). Derived from two review findings (JSON-quoted secrets; "Match
// through the END line" — the whole key is the secret) and the rule that no detected secret appears
// in a finding, alert, report or log line. Key material below is synthetic random base64, not
// a real key.

import (
	"strings"
	"testing"
	"time"
)

// 64-char base64 lines of a synthetic PEM body, and a short final line as real PEMs have.
var pemLines = []string{
	"MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC7VJTUt9Us8cKj",
	"MzEfYyjiWA4R4/M2bS1GB4t7NXp98C3SC6dVMvDuictGeurT8jNbvJZHtCSuYEvu",
	"NMoSfm76oqFvAp8Gy0iz5sxjZmSnXyCdPEovGhLa0VzMaQ8s+CLOyS56YyCFGeJZ",
	"qgtzJ6GR3eqoYSW9b9UMvkBpZODSctWSNGj3P7jRFDO5VoTwCQAWbFnOjDfH5Ulg",
	"p2PKSQnSJP3AJLQNFNe7br1XbrhV//eO+t51mIpGSDCUv3E0DDFcWDTH9cXDTTlR",
	"ZVEiR2BwpZOOkE/Z0/BVnhZYL71oZV34bKfWjQIt6V/isSMahdsAASACp4ZTGtwi",
	"VuNd9tybAgMBAAECggEBAKTmjaS6tkK8BlPXClTQ2vpz/N6uxDeS35mXpqasqskV",
	"laAidgg/sWqpjXDbXr93otIMLlWsM+X0CqMDgSXKejLS2jx4GDjI1ZTXg++0AMJ8",
	"Ab3xQ9=",
}

func TestHoldout_PrivateKeyBodyRedactedWhole(t *testing.T) {
	for name, text := range map[string]string{
		"complete":                             "key:\n-----BEGIN PRIVATE KEY-----\n" + strings.Join(pemLines, "\n") + "\n-----END PRIVATE KEY-----\nafter",
		"json-escaped":                         `{"key":"-----BEGIN RSA PRIVATE KEY-----\n` + strings.Join(pemLines, `\n`) + `\n-----END RSA PRIVATE KEY-----\n"}`,
		"cut off before END (short last line)": "-----BEGIN OPENSSH PRIVATE KEY-----\n" + strings.Join(pemLines, "\n"),
	} {
		out := Redact(text)
		for _, l := range pemLines {
			if strings.Contains(out, l) {
				t.Errorf("%s: key material %q survives redaction:\n%s", name, l, out)
			}
		}
	}
}

func TestHoldout_JSONQuotedSecretsMatched(t *testing.T) {
	for _, text := range []string{
		`{"password":"hunter2hunter2xyz"}`,
		`{"client_secret": "Zq8vL2mW9xR4tY7u"}`,
		`{\"api_key\":\"Zq8vL2mW9xR4tY7u\"}`,
		`{'access_key': 'Zq8vL2mW9xR4tY7u'}`,
		`password: "hunter2hunter2xyz"`,
	} {
		if strings.Contains(Redact(text), "hunter2hunter2xyz") || strings.Contains(Redact(text), "Zq8vL2mW9xR4tY7u") {
			t.Errorf("not redacted: %s → %s", text, Redact(text))
		}
	}
}

// MergeSpans drops a span that only PARTLY overlaps one kept before it. A secret-assignment
// value that runs into a PEM header (no separator) is kept, and the private key that starts
// inside it — and runs far past it — is dropped, so its body is not redacted. (Contrived
// adjacency; reported as a lead.)
func TestHoldout_PartlyOverlappingSecretsBothRedacted(t *testing.T) {
	text := "TOKEN=Xa9Qz2Lm7Pw4-----BEGIN PRIVATE KEY-----\n" + strings.Join(pemLines[:3], "\n") + "\n-----END PRIVATE KEY-----"
	out := Redact(text)
	for _, l := range pemLines[:3] {
		if strings.Contains(out, l) {
			t.Fatalf("key body survives because its span partly overlapped another: %s", out)
		}
	}
}

// The excerpts for one entry share one scan; a 20,000-match entry is screened in bounded
// time (the run timeout is 5 minutes for every hub).
func TestHoldout_ManyMatchesExcerptsLinear(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 20000; i++ {
		b.WriteString("token=Xa9Qz2Lm7Pw4Rt6Y")
		b.WriteString(strings.Repeat("k", i%7))
		b.WriteString(" ")
	}
	text := b.String()
	start := time.Now()
	ms := Scan(text)
	for i := 0; i < 26 && i < len(ms); i++ {
		ExcerptOf(text, ms, ms[i], 60)
	}
	if d := time.Since(start); d > 5*time.Second || len(ms) != 20000 {
		t.Fatalf("%d matches screened in %v", len(ms), d)
	}
}
