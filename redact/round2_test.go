package redact

// The second independent check of #15 found real-secret shapes the first fix still lost: a key
// after an escape or an encoding that ends in a letter (`\u003d`, `%3D`, `\x1b`), a key glued to a
// key word (`OPENAI_API_KEYsk-…`, `Bearersk-…`), and passwords taken for code
// (`hunter_two.three`, `$SUPERSECRETPASS99`, `hunter(twothree)`, `this.is.mypass1word`).

import (
	"strings"
	"testing"
)

func hasRuleOver(text, secret, rule string) bool {
	for _, m := range Scan(text) {
		if m.RuleID == rule && strings.Contains(text[m.Start:m.End], secret) {
			return true
		}
	}
	return false
}

// A key that follows a letter is still a key when it looks random: real keys do, and the
// words that end in "sk-" (task-, risk-, disk-) are followed by words, not by a random string.
func TestScan_KeyAfterAnEscapeOrEncodingEndingInALetter(t *testing.T) {
	for _, p := range []string{
		`\u003d`, `\u003e`, `\u003c`, `\u001b`, `\u000b`, `\x1b`, `%3D`, `%3A`, `%0A`, `%3d`,
		"OPENAI_API_KEY", "DEEPSEEK_API_KEY", "Bearer", "apikey", "key", `\n`, `\t`,
	} {
		for _, c := range []struct{ key, rule string }{
			{openaiKey, "openai-api-key"},
			{anthropicKey, "anthropic-api-key"},
			// round 3: lower case hex keys (DeepSeek sk-<32 hex>, OpenRouter sk-or-v1-<64 hex>) have
			// no upper case letter
			{tok("sk-", strings.Repeat("3f9a", 8)), "openai-api-key"},
			{tok("sk-", "or-v1-", strings.Repeat("0c7e", 16)), "openai-api-key"},
			// round 4: lower case letters only (SiliconFlow sk-<48 a-z>) and a UUID body
			// (Langfuse sk-lf-<uuid>) have no long run with a digit and no capital
			{tok("sk-", strings.Repeat("qwmzrtkx", 6)), "openai-api-key"},
			{tok("sk-", "lf-", "3f9a0c7e-1b2d-4e5f-8a9b-0c1d2e3f4a5b"), "openai-api-key"},
			{tok("sk-", strings.Repeat("QWMZRTKXPLHB", 4)), "openai-api-key"},
			// 20 random lower case letters, and random 6-letter groups: not words
			{tok("sk-", "qwmzrtkxplhbvcnfgdsj"), "openai-api-key"},
			{tok("sk-", "qwmzrt-kxplhb-vcnfgd-sjwqzm-rtkxpl"), "openai-api-key"},
			// round 5: a provider tag or a UUID is a key even when every group happens to read as
			// a slug part (Helicone sk-helicone-<7>-<7>-<7>-<7>, Langfuse sk-lf-<uuid>)
			{tok("sk-", "helicone-", "banana1-orange2-tomato3-potato4"), "openai-api-key"},
			{tok("sk-", "lf-", "12345678-1234-1234-1234-abcdefab1234"), "openai-api-key"},
			{tok("sk-", "12345678-1234-1234-1234-abcdefab1234"), "openai-api-key"},
			// random letters around one digit group read as "word2word" unless each run is checked
			{tok("sk-", "qwmzrtkxplhb7vcnfgdsjwqzmrtkxpl"), "openai-api-key"},
			// round 6: LiteLLM sk-<22 urlsafe> cut by hyphens into short parts that each pass as
			// a tag; random letter case (`AaaA`) is not how a slug is written
			{tok("sk-", "ab-12Cd-EfgH-34IJk-lmno5p"), "openai-api-key"},
		} {
			text := `"x` + p + c.key + `"`
			if !hasRuleOver(text, c.key, c.rule) {
				t.Errorf("%q + key: got %+v, want %s", p, Scan(text), c.rule)
			}
			if strings.Contains(Redact(text), c.key) {
				t.Errorf("%q + key: redacted text still holds the key", p)
			}
		}
	}
	// a file name running into a key: the match starts at the first "sk-" (round 5)
	glued := "disk-and-" + tok("sk-", "helicone-", "banana1-orange2-tomato3-potato4")
	if !hasRuleOver(glued, tok("sk-", "helicone-"), "openai-api-key") || strings.Contains(Redact(glued), "potato4") {
		t.Errorf("file name into a Helicone key: got %+v", Scan(glued))
	}
	url := "https://h/p?k%3D" + openaiKey
	if !hasRuleOver(url, openaiKey, "openai-api-key") {
		t.Errorf("URL-encoded query: got %+v", Scan(url))
	}
}

func TestScan_PasswordsThatLookLikeCodeAreSecrets(t *testing.T) {
	for _, v := range []string{
		"hunter_two.three",
		"my_super_pw.zq",
		"correct_horse.battery_staple",
		"$SUPERSECRETPASS99",
		"hunter(twothree)",
		"this.is.mypass1word",
		"$(Xk9mZ2vQw7Lp", // 11 characters would be under the rule's floor of 12, at base too
		"${Xk9mZ2vQw7Lp",
		"user.api_key", // a false alert, accepted: lower case '_' alone is not code
		// round 3: random letters with no digit, the case flipping at most letters
		"aBcDeFgHiJkLmNo.pQrStUvWxYzAbCd",
		"kJh.GfDsAqWeRtYuIoPlKjHgFdSa",
		"$(kqzr!wpml#xvtb", // round 6: a password manager's '$(' + random is not a command
		"${kqzr!wpml#xvtb",
		"$UPERSECRETPASSWORD",  // round 4: capitals with no '_' are not a variable read
		"$SUPERSECRETPW",       // round 5: nor at 13 letters
		"fluffy.Bunny.Rabbits", // round 5: Title Case words are not camelCase code
		"Welcome.To.The.Jungle",
		"process.improvement.plan", // round 5: a root word without its real member
		"os.is.windows.again",
	} {
		for _, k := range []string{"password", "secret", "api_key"} {
			text := k + "=" + v
			if !hasRuleOver(text, v, "secret-assignment") {
				t.Errorf("%s=<%d chars>: not reported: %+v", k, len(v), Scan(text))
			}
		}
	}
}

// What the fix must not bring back: code that names a secret, and file names (round 3: an upper
// case letter and a digit in a short file name is not a key).
func TestScan_CodeStaysQuietAfterRound2(t *testing.T) {
	for _, clean := range []string{
		"Whisk-Q3-2024-planning-notes-final.md",
		"/tmp/Task-Plan2-v2-everything-here",
		"handoffs/task-2026-11-20-notes-for-the-next-session.md",
		"see the risk-assessment-for-the-whole-quarter-and-beyond-v2",
		"weighing the risk-or-reward-of-shipping-it-tonight",
		"token=$GITHUB_TOKEN",
		"token=$TOKEN_V2;",
		"password=${DB_PASSWORD}",
		"secret=getSecretValue(name)",
		"api_key=settings.OPENAI_API_KEY",
		"token=sub.subStrategy.token",
		"password=read_secret(path)",
		"token=sys.argv[1].strip()",
		"secret=row[i].trim()",
		`token = os.environ.get("MY_TOKEN_NAME")`,
		`token = req.headers.authorization.split(" ")[1]`,
		"api_key=process.env.OPENAI_API_KEY",
		"api_key=getAPIKeyFromVault()",
		"secret=getSecretValueFromStore(name)",
		"token=window.XMLHttpRequest.DONE",
	} {
		if ms := Scan(clean); len(ms) != 0 {
			t.Errorf("%q: false alert %+v", clean, ms)
		}
	}
}
