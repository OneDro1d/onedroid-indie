package redact

// The seventh independent check of #15 found shapes that main reports and this branch lost:
// capitals and digits in a dotted, '_', call or index token (`K7QZ2.M4XP9.B8RT3`), taken for code
// because a digit before a capital counted as a camelCase hump; `${` or `$(` followed by random
// letters of one case, taken for a variable read; and glued `sk-` keys of 20 digits or 21+ lower
// case letters, taken for a slug part.

import (
	"strings"
	"testing"
)

func TestScan_Round7SecretsStaySecrets(t *testing.T) {
	for _, v := range []string{
		"K7QZ2.M4XP9.B8RT3",
		"MZXW6.YTBOI.QX7AB.K2LMN",
		"QX7MZ2KP4WRT(493821)",
		"QX7MZ2KP4WRT[493821]",
		"ABCD7_K2MZQ9.X4RTW8",
		"${QX7MZ2KP4WRTB8VN3LKD",
		"${qwmzrtkxplhbvnfgdsjc",
		"${QWMZRTKXPLHBVNFGDSJC",
		"$(qwmzrtkxplhbvnfgdsjc",
		"${qobavetinurexaxomipuvy", // pronounceable, but longer than a variable name
		"$ABC_X7K2MZQ9PL4W",
	} {
		for _, k := range []string{"password", "secret", "api_key"} {
			text := k + "=" + v
			if !hasRuleOver(text, v, "secret-assignment") {
				t.Errorf("%s=<%d chars>: not reported: %+v", k, len(v), Scan(text))
			}
		}
	}
	for _, key := range []string{
		tok("sk-", "48213907561238409572"),
		tok("sk-", "qobavetinurexaxomipuvy"),
		tok("sk-", "Qobavetinurexaxomipuvy"),
		tok("sk-", "x8k2q", "-", "m4p7z", "-", "b9r3t", "-", "w5n1c", "-", "h6j8d"),
	} {
		for _, p := range []string{"x", "OPENAI_API_KEY=", "disk"} {
			text := p + key
			if !hasRuleOver(text, key, "openai-api-key") {
				t.Errorf("%q + key of %d chars: not reported: %+v", p, len(key), Scan(text))
			}
		}
	}
}

func TestScan_Round7CodeAndSlugsStayQuiet(t *testing.T) {
	for _, clean := range []string{
		"password=${PASSWORD}",
		"api_key=${OPENAIAPIKEY}",
		"token=${secrets.GITHUB_TOKEN}",
		"token=${GITHUB_TOKEN}",
		"secret=crypto.SHA256(data)",
		"token=config.HTTP2_URL",
		"token=settings.AWS_S3_BUCKET",
		"secret=getSecretValueFromStore(name)",
		"token=window.XMLHttpRequest.DONE",
		"handoffs/task-1795376037034-notes-for-the-next-session.md",
		"Whisk-Q3-2024-planning-notes-final.md",
		"see the risk-internationalization-of-the-whole-quarter",
		"/tmp/task-x86-utf8-md5-k8s-notes-here.txt",
	} {
		if ms := Scan(clean); len(ms) != 0 {
			t.Errorf("%q: false alert %+v", clean, ms)
		}
	}
	if strings.Contains(Redact("password=${PASSWORD}"), "REDACTED") {
		t.Errorf("a variable read was redacted")
	}
}
