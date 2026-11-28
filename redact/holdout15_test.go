package redact

// Cases held back from PR #15's independent checks and run only by the author, now kept as
// regression tests: real secret shapes that must still alert, and clean text that must not.

import (
	"strings"
	"testing"
)

func TestHoldout15_StillSecrets(t *testing.T) {
	ok := tok("sk-", "proj-", strings.Repeat("Qw8e", 10))
	legacy := tok("sk-", strings.Repeat("Ab3dE9", 8))
	for _, c := range []struct{ text, value, rule string }{
		{"OPENAI_API_KEY=\"" + ok + "\"", ok, "openai-api-key"},
		{"first line\n" + ok, ok, "openai-api-key"},
		{`{"input":"{\"key\":\"` + ok + `\"}"}`, ok, "openai-api-key"},
		{"https://api.example/v1?key=" + legacy, legacy, "openai-api-key"},
		{"--api-key=" + legacy, legacy, "openai-api-key"},
		{"-" + legacy, legacy, "openai-api-key"},
		{"key\t" + legacy, legacy, "openai-api-key"},
		{"client_secret: Ab1.Cd2.Ef3.Gh4", "Ab1.Cd2.Ef3.Gh4", "secret-assignment"},
		{"secret = vault.get(Hk3Jd9Wq2Lp7Zx5CmN8bV4)", "vault.get(Hk3Jd9Wq2Lp7Zx5CmN8bV4)", "secret-assignment"},
		{"DB_PASSWORD=Xk29!fQz#8LmPw2v", "Xk29!fQz#8LmPw2v", "secret-assignment"},
		{"password: $2a$12$R9h/cIPz0gi.URNNX3kh2OPST9/PgBkqquzi.Ss7KIUgO2t0jWMUW", "$2a$12$R9h/cIPz0gi.URNNX3kh2OPST9/PgBkqquzi.Ss7KIUgO2t0jWMUW", "secret-assignment"},
	} {
		found := false
		for _, m := range Scan(c.text) {
			if m.RuleID == c.rule && c.text[m.Start:m.End] == c.value {
				found = true
			}
		}
		if !found {
			t.Errorf("%q: %+v, want %s over %q", c.text, Scan(c.text), c.rule, c.value)
		}
	}
}

func TestHoldout15_NotSecrets(t *testing.T) {
	for _, clean := range []string{
		"git checkout -b fix/task-runner-and-the-whole-queue-logic",
		"see the docs/risk-register-for-the-november-release.md",
		"whisk-together-the-eggs-and-the-flour-gently",
		`const apiKey = window.__CONFIG__.publicApiKey;`,
		`ACCESS_TOKEN=${{ secrets.DEPLOY_ACCESS_TOKEN }}`,
	} {
		if ms := Scan(clean); len(ms) != 0 {
			t.Errorf("%q: false positive %+v", clean, ms)
		}
	}
}
