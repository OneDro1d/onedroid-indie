package redact

// Product decision, 22 Nov 2026: 119 open alerts on a dashboard, among them
// `…packager-closed-real-ta[REDACTED:openai-api-key].md`. On the kit author's own machine 891 of
// 949 openai-api-key alerts were the end of a word ("ta" + "sk-…"), and most of 15,994
// secret-assignment alerts were code that names a secret without holding one
// (`process.env.X`, `sub.subStrategy.token`). A monitor that cries wolf is not read.

import (
	"strings"
	"testing"
)

// `sk-` inside a word is not the start of a key: task-, risk-, disk-, mask-.
func TestScan_SkInsideAWordIsNotAKey(t *testing.T) {
	for _, clean := range []string{
		"handoffs/2026-11-13-packager-closed-real-task-and-the-next-action-is-to.md",
		"see the risk-assessment-for-the-whole-quarter-and-beyond",
		"df: the disk-space-on-node-pool-a-is-almost-full",
		"mask-every-credential-before-writing-the-record",
		"BRISK-2026-11-22-and-a-long-tail-of-words",
	} {
		if ms := Scan(clean); len(ms) != 0 {
			t.Errorf("%q: false positive %+v", clean, ms)
		}
	}
	// still keys: at the start, after a space, a quote, '=', ':', '(' or '_'
	legacy := tok("sk-", strings.Repeat("Ab3dE9", 8))
	for _, c := range []struct{ text, key, rule string }{
		{openaiKey, openaiKey, "openai-api-key"},
		{"key " + openaiKey + " here", openaiKey, "openai-api-key"},
		{`{"k":"` + openaiKey + `"}`, openaiKey, "openai-api-key"},
		{"OPENAI_API_KEY=" + openaiKey, openaiKey, "openai-api-key"},
		{"key:" + legacy, legacy, "openai-api-key"},
		{"call(" + legacy + ")", legacy, "openai-api-key"},
		{"MY_" + legacy, legacy, "openai-api-key"},
		// the review of #15: after a JSON escape (hook payloads are JSON) and after a digit
		{`{"text":"export it\n` + openaiKey + `\nnext"}`, openaiKey, "openai-api-key"},
		{`a\t` + anthropicKey, anthropicKey, "anthropic-api-key"},
		{"port 8080" + anthropicKey, anthropicKey, "anthropic-api-key"},
		{"KEY2" + anthropicKey, anthropicKey, "anthropic-api-key"},
		{anthropicKey, anthropicKey, "anthropic-api-key"},
		{"ANTHROPIC_API_KEY=" + anthropicKey, anthropicKey, "anthropic-api-key"},
	} {
		ms := Scan(c.text)
		found := false
		for _, m := range ms {
			if m.RuleID == c.rule && c.text[m.Start:m.End] == c.key {
				found = true
			}
		}
		if !found {
			t.Errorf("%q: got %+v, want %s over the key", c.text, ms, c.rule)
		}
		if r := Redact(c.text); strings.Contains(r, c.key) {
			t.Errorf("%q: redacted text still holds the key: %s", c.text, r)
		}
	}
}

// A value that is code, not a secret: a member chain, a call, an environment variable read.
func TestScan_CodeExpressionIsNotASecret(t *testing.T) {
	for _, clean := range []string{
		`const secretKey = process.env.ADMIN_SECRET_KEY;`,
		`token: sub.subStrategy.tokenSymbol || "UNKNOWN",`,
		`const TOKENS = config.tokens.whitelistedList ? a : b`,
		`password = settings.database.passwordFromVault()`,
		`api_key: getApiKeyForProvider(providerName),`,
		`access_token = self.session.accessTokenValue`,
		`apiKey: import.meta.env.VITE_PUBLIC_API_KEY,`,
		`secret: opts?.auth?.clientSecretRef,`,
		`export GH_TOKEN=$GITHUB_TOKEN_FROM_THE_CI`,
		`SECRET=${VAULT_SECRET_VALUE_FOR_PROD}`,
		`TOKEN=$(gh_auth_token_for_the_bot)`,
		`password: row[passwordColumnIndex].trim()`,
		`DB_PASSWORD=env.DATABASE_PASSWORD,`,
		`secret: process.env.PORT`,
	} {
		if ms := Scan(clean); len(ms) != 0 {
			t.Errorf("%s: false positive %+v", clean, ms)
		}
	}
	// still secrets: random values, also with dots or a '$' in them
	sendgrid := tok("SG", ".", "aB3dE9fG1hJ2kL4mN5pQ6r", ".", "Zx9Wv8Ut7Sr6Qp5On4Ml3Kj2Ih1Gf0Ed9Cb8Az7Yx6W")
	for _, c := range []struct{ text, value string }{
		{`password = Xk29!fQz#8LmPw2v`, "Xk29!fQz#8LmPw2v"},
		{`api_key: Zr7Yq2Lm9Xc4Vb8N`, "Zr7Yq2Lm9Xc4Vb8N"},
		{`SENDGRID_API_KEY=` + sendgrid, sendgrid},
		{`password=$2b$10$Qz8kLm2pRt9wXvN3hB7cDe`, "$2b$10$Qz8kLm2pRt9wXvN3hB7cDe"},
		{`token=v1.Hk3Jd9Wq2Lp7Zx5CmN8bV4`, "v1.Hk3Jd9Wq2Lp7Zx5CmN8bV4"},
		{`password: Zq3.Xw9.Lp2.Mn8.Rt5`, "Zq3.Xw9.Lp2.Mn8.Rt5"},
		// the review of #15: a '$' before a password, a random value before an index or a call,
		// a passphrase of dotted words
		{`password=$Up3rS3cr3tValu3x9Q`, "$Up3rS3cr3tValu3x9Q"},
		{`api_key=Zq3Xw9Lp2Mn8[0]`, "Zq3Xw9Lp2Mn8[0]"},
		{`api_key=k3Jd9XmQ2pLw()`, "k3Jd9XmQ2pLw()"},
		{`password=correct.horse.battery.staple`, "correct.horse.battery.staple"},
		// code that looks random is reported: a false alert is cheaper than a missed key
		{`token : isHip3Coin(tokenName),`, "isHip3Coin(tokenName),"},
	} {
		ms := Scan(c.text)
		if len(ms) != 1 || ms[0].RuleID != "secret-assignment" || c.text[ms[0].Start:ms[0].End] != c.value {
			t.Errorf("%s: got %+v, want one secret-assignment over %q", c.text, ms, c.value)
		}
	}
}
