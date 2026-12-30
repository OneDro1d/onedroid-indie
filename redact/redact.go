// SPDX-License-Identifier: Apache-2.0

// Package redact is the one deterministic secret rule set for the agent record. The kit redacts
// summaries with it and its credential monitor raises alerts from it. PWW's scenario-test suite imports the
// same package, so a secret one copy misses is never one the other also leaks.
//
// It is a rewrite of the earlier PWW session recorder's secrets package. The rules and their ids and versions are unchanged.
//
// Standard library only: it is compiled into the kit's binary, which runs on developer machines.
package redact

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Match is one detected secret.
type Match struct {
	RuleID      string
	RuleVersion int
	Severity    string
	Start, End  int // byte offsets into the scanned text
}

type rule struct {
	id         string
	version    int
	severity   string
	re         *regexp.Regexp
	group      int            // capture group holding the secret; 0 = whole match
	minEntropy float64        // bits per character the secret must reach; 0 = no check
	notValue   *regexp.Regexp // a secret matching this is a shape the rule misreads, not a secret; nil = no check
	// notValueKey limits notValue to matches whose capture group 1 (the key word) matches it; nil = any key
	notValueKey *regexp.Regexp
	// notCode: a secret that is code (a member chain, a call, a variable read; see isCode) names a
	// secret without holding one, so it is not reported.
	notCode bool
	// gluedWord: a match right after an ASCII letter is reported only when it looks random (see
	// looksRandomKey), so the end of a word such as "task-and-the-next" is not.
	gluedWord bool
	// wordStart: the expression starts at a word boundary, which an escaped line break takes away: in raw JSON the line
	// break before a token is the two characters \n, and "n" and the token read as one word. Such a rule reads the text a
	// second time with the escapes blanked (blankEscapes).
	wordStart bool
}

// Order matters only as a tie-break: when two rules match the same span, the earlier wins
// (so an Anthropic key is never also reported as an OpenAI key).
var rules = []rule{
	// v2: the whole key is the secret, not its BEGIN line. The first form runs
	// to the END line (also across JSON-escaped "\n"); the second covers a key cut off before its
	// END line — the BEGIN line plus every base64 line after it. Same id: Scan keeps the longer.
	{id: "private-key", version: 2, severity: "critical",
		re: regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)},
	// v3: also its short final line (a PEM's last line is often a few
	// characters) — the key alone is captured (group 1), never the character after it.
	{id: "private-key", version: 3, severity: "critical", group: 1,
		re: regexp.MustCompile(`(-----BEGIN [A-Z ]*PRIVATE KEY-----(?:(?:\s|\\[nr])*[A-Za-z0-9+/=]{16,})*(?:(?:\r?\n|\\n)[A-Za-z0-9+/=]{1,15})?)(?:[^A-Za-z0-9+/=]|$)`)},
	// v4 (the checks of #26, P1): a key cut off before its END line whose body lines also hold prose ("I ran go test
	// and all tests pass <base64>") kept those lines, since v3 takes pure base64 lines only. This form runs from the
	// BEGIN line over every following line that holds a base64 run of 16 or more, prose and all, to the end of the last
	// such line (or of the text). It redacts more than the key on purpose: a line beside a key's body is not worth the
	// risk. A line ends at a line break or a JSON-escaped one. Same id: Scan keeps the longer.
	{id: "private-key", version: 4, severity: "critical",
		re: regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----(?:(?:\r?\n|(?:\\r)?\\n)(?:[^\n\\]|\\[^nr\n])*?[A-Za-z0-9+/=]{16,}(?:[^\n\\]|\\[^nr\n])*)+`)},
	// v3 (22 Nov 2026): "ta" + "sk-and-the-next-…" in a file name was reported as a key
	// (891 of 949 openai-api-key alerts on one machine). A key glued to a letter is still a key
	// when it looks random (see looksRandomKey): real keys do, and "task-", "risk-", "disk-" are
	// followed by words. v2 ruled out any letter before "sk-" and so lost a key after an escape or
	// an encoding that ends in one (a JSON \u escape, %3D, \x1b) and a key glued to its key word
	// (`OPENAI_API_KEYsk-…`, `Bearersk-…`): the second review of #15.
	{id: "anthropic-api-key", version: 3, severity: "critical", gluedWord: true,
		re: regexp.MustCompile(`sk-ant-[A-Za-z0-9_\-]{20,}`)},
	{id: "openai-api-key", version: 3, severity: "critical", gluedWord: true,
		re: regexp.MustCompile(`sk-(?:proj-|svcacct-)?[A-Za-z0-9_\-]{20,}`)},
	// v2 of this rule, google-api-key, stripe-secret-key, jwt and bearer-token (25 Dec 2026): a token after an escaped line
	// break or tab is found too (wordStart). A widening: every token v1 found is still found.
	{id: "github-token", version: 2, severity: "critical", wordStart: true,
		re: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{50,})\b`)},
	// v2 (the checks of #26, P2): an id glued after a word character ("mcp__AKIA…" in a tool name) or followed by a
	// lower case letter ("AKIA…sk-ant-…") was not found, because \b needs a non-word character on each side. It is
	// found now wherever 20 upper case letters and digits start with AKIA or ASIA and none follows: a widening, every
	// id v1 found is still found.
	{id: "aws-access-key-id", version: 2, severity: "high", group: 1,
		re: regexp.MustCompile(`((?:AKIA|ASIA)[0-9A-Z]{16})(?:[^0-9A-Z]|$)`)},
	// v2 (the third check of #26, P2): a token after a JSON-escaped line break ("\nxoxb-…") was not found (\b between
	// "n" and "x"). No \b before it now: a widening.
	{id: "slack-token", version: 2, severity: "high",
		re: regexp.MustCompile(`xox[abprs]-[A-Za-z0-9-]{10,}`)},
	{id: "google-api-key", version: 2, severity: "high", wordStart: true,
		re: regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}\b`)},
	// Stripe secret and restricted keys (a `curl -H 'Authorization: Bearer sk_live_…'`
	// reached the summary whole). Listed before bearer-token so the specific label wins a tie.
	{id: "stripe-secret-key", version: 2, severity: "critical", wordStart: true,
		re: regexp.MustCompile(`\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}`)},
	{id: "jwt", version: 2, severity: "high", wordStart: true,
		re: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)},
	// Any token after "Bearer": the header has no key word for secret-assignment, so a
	// credential of a shape no rule knows went through. The word Bearer stays; only the token
	// (group 1) goes. After the specific rules, so a JWT or a Stripe key keeps its own label.
	{id: "bearer-token", version: 2, severity: "high", group: 1, minEntropy: 3.0, wordStart: true,
		re: regexp.MustCompile(`(?i)\bbearer\s+([A-Za-z0-9._~+/=-]{16,})`)},
	// v2: the key may be quoted, as in JSON — `"password":"…"`, also with the
	// quotes escaped when the JSON sits inside a JSON string (hook payloads, tool inputs).
	// v3 (Codex parity test): in code the value has no quotes to stop it, so a token COUNT
	// (`max_output_tokens:4000}),tools.exec_command(…`) ran on into the code after it. A number
	// too short to be a secret on its own, closed by code punctuation, is that number.
	// v4 (the review of #175): only under a "token" key — that is where the counts are. A
	// password, secret or key that starts with `1234,` is still a secret.
	// v5 (22 Nov 2026): a value that is code names a secret without holding one
	// (`process.env.X`, `sub.subStrategy.token`, `$GITHUB_TOKEN`): most of 15,994 alerts on one
	// machine. See isCode for what still counts.
	// v6 (the second review of #15): narrower isCode; see its comment.
	{id: "secret-assignment", version: 6, severity: "high", group: 2, minEntropy: 3.0, notCode: true,
		notValue:    regexp.MustCompile(`^\d{1,11}[,;)}\]]`),
		notValueKey: regexp.MustCompile(`(?i)^token$`),
		re:          regexp.MustCompile(`(?i)\b[A-Z0-9_]*(password|passwd|secret|api[_-]?key|access[_-]?key|token)[A-Z0-9_]*\\?["']?\s*[:=]\s*\\?["']?([^\s"'\\]{12,})`)},
	// The password in a connection URL (scheme://user:password@host).
	{id: "url-credential", version: 1, severity: "high", group: 1, minEntropy: 2.5,
		re: regexp.MustCompile(`\b[A-Za-z][A-Za-z0-9+.\-]{1,15}://[^\s/:@"'\\]{1,64}:([^\s/@"'\\]{8,128})@[A-Za-z0-9.\-\[\]]`)},
}

// RuleIDs are the ids of every rule, each once: the names a [REDACTED:<rule>] marker written by Redact can carry.
func RuleIDs() []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range rules {
		if !seen[r.id] {
			seen[r.id] = true
			out = append(out, r.id)
		}
	}
	return out
}

// Scan returns every secret in text, ordered by position, never overlapping.
func Scan(text string) []Match {
	var all []Match
	blanked := blankEscapes(text)
	for _, r := range rules {
		locs := r.re.FindAllStringSubmatchIndex(text, -1)
		if r.wordStart && blanked != text {
			locs = append(locs, r.re.FindAllStringSubmatchIndex(blanked, -1)...)
		}
		for _, loc := range locs {
			s, e := loc[2*r.group], loc[2*r.group+1]
			if s < 0 {
				continue
			}
			if r.minEntropy > 0 && entropy(text[s:e]) < r.minEntropy-entropyTolerance {
				continue
			}
			if r.notValue != nil && r.notValue.MatchString(text[s:e]) &&
				(r.notValueKey == nil || loc[2] >= 0 && r.notValueKey.MatchString(text[loc[2]:loc[3]])) {
				continue
			}
			if r.notCode && isCode(text[s:e]) {
				continue
			}
			if r.gluedWord && s > 0 && isASCIILetter(text[s-1]) && !looksRandomKey(text[s:e]) {
				continue
			}
			all = append(all, Match{RuleID: r.id, RuleVersion: r.version, Severity: r.severity,
				Start: s, End: e})
		}
	}
	return MergeSpans(all)
}

var reEscape = regexp.MustCompile(`\\+(?:[nrtbf]|u[0-9A-Fa-f]{4})`)

// blankEscapes is text with each escaped control character (\n, \t, \u000a, also escaped twice) made spaces of the same
// length, so every offset stays.
func blankEscapes(text string) string {
	if !strings.Contains(text, `\`) {
		return text
	}
	return reEscape.ReplaceAllStringFunc(text, func(e string) string { return strings.Repeat(" ", len(e)) })
}

func isASCIILetter(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

// wordPart is one hyphen-separated part of a file name or slug: nothing (`--`), a word of up to 20
// letters (`and`, `Planning`, `internationalization`), an acronym (`PR`), a number, id or date part
// of up to 13 digits (`2026`, a Unix time in ms), a short tag of up to 4 (`k8s`, `md5`, `Q3`,
// `utf8`), a short hash of up to 10 hex (`9bf1868`), a tag with a number (`Plan2`, `v12`), a digit
// inside a word (`release2notes`), snake_case words, or a timestamp (`20241122T153000Z`). What
// stays a key: a part of more random characters than that, such as a UUID's last 12 hex, a 32-hex
// key, base62 or base64url, 14+ digits or 21+ letters. Round 7: words of 21-24 letters, 20 digits
// and groups of 5 let invented key shapes through (`sk-<20 digits>` 98.7%), and the 5-character
// tag was the likeliest way for a LiteLLM key's random parts to read as a slug.
var wordPart = regexp.MustCompile(`^(?:|[a-z]{1,20}|[A-Z][a-z]{0,19}|[A-Z]{1,6}|[0-9]{1,13}(?:_[0-9]{1,13})*|[A-Za-z0-9]{1,4}|[a-f0-9]{6,10}|[A-Za-z][a-z]{0,10}[0-9]{1,4}|[a-z]{1,20}[0-9]{1,4}[a-z]{1,20}|[a-z]{1,15}(?:_+[a-z]{1,15})+|[0-9]{8}T[0-9]{4,6}Z?)$`)

// looksRandomKey: a key glued to a letter is reported unless it reads as words joined by
// hyphens, as the end of a file name or slug does (`task-and-the-next-…`,
// `Whisk-Q3-2024-planning-notes`, `Task-Plan2-v2-…`).
//
// Round 4 of the #15 review: rounds 2 and 3 asked instead whether the key looked random (an
// upper case letter, then a run holding a digit), and each time a real provider's alphabet failed
// it: lower case hex (DeepSeek, OpenRouter), lower case letters only (SiliconFlow), a UUID body
// (Langfuse `sk-lf-<uuid>`). The words are the thing to recognise; any other shape stays a key.
//
// A part of letters only must also read as a word: random letters (`qwmzrtkxplhb`) have few vowels
// and long runs of consonants. On one machine's 7,326 glued matches this leaves 341 alerts, and it
// catches about 96% of keys made only of random lower case letters (see pronounceable).
func looksRandomKey(k string) bool {
	if providerTag.MatchString(k) || uuidIn.MatchString(k) {
		return true
	}
	body := strings.TrimPrefix(k, "sk-")
	for _, p := range strings.Split(body, "-") {
		if !wordPart.MatchString(p) || !regularCase.MatchString(nonLetter.ReplaceAllString(p, "")) {
			return true
		}
		for _, w := range letterRun.FindAllString(p, -1) { // each run of letters, also between digits
			if len(w) >= 6 && !pronounceable(w) {
				return true
			}
		}
	}
	return false
}

// providerTag and uuidIn decide without the word test (round 5 of the #15 review): a key whose
// random groups each happen to read as a slug part (Helicone `sk-helicone-<7>-<7>-<7>-<7>`, about
// 2-5% of them; a UUID's parts about 0.5%) is still a key when it carries a provider's own tag or
// a UUID.
var (
	// anywhere in the match: in `disk-and-sk-helicone-…` the match starts at the first "sk-"
	providerTag = regexp.MustCompile(`sk-(?:ant-(?:api|admin|oat)[0-9]{2}-|proj-|svcacct-|or-v[0-9]+-|lf-|helicone-)`)
	uuidIn      = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
)

var letterRun = regexp.MustCompile(`[A-Za-z]+`)

// regularCase: a slug part's letters are lower case, capitals or Title Case (`Q3`, `Plan2`, `PR`).
// Random letter case (`AaaA` in a LiteLLM `sk-<22 urlsafe>` cut by hyphens) is a key (round 6:
// LiteLLM misses 50 -> 3 in 2,000,000; real-data alerts 347 -> 356 of 7,462).
var (
	regularCase = regexp.MustCompile(`^(?:[a-z]*|[A-Z]*|[A-Z][a-z]*)$`)
	nonLetter   = regexp.MustCompile(`[^A-Za-z]`)
)

// pronounceable: at least one vowel (a, e, i, o, u, y) per six letters, and never four consonants
// in a row. English words in file names mostly are (`assessment`, `screenshots`); random letters
// mostly are not. Words such as `instructions` are not, and are reported: a false alert is cheaper.
func pronounceable(w string) bool {
	vowels, run := 0, 0
	for i := 0; i < len(w); i++ {
		switch w[i] | 0x20 {
		case 'a', 'e', 'i', 'o', 'u', 'y':
			vowels++
			run = 0
		default:
			run++
			if run >= 4 {
				return false
			}
		}
	}
	return 6*vowels >= len(w)
}

// codeExpr is a member chain, call or index on an identifier, with closing punctuation after it:
// `process.env.X;`, `opts?.auth?.ref,`, `getKey(name)`, `row[i].trim()`. At least one '.', '(' or
// '['. A call cut open by a quote (`os.environ.get(` in `os.environ.get("NAME")`) also counts.
var codeExpr = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:(?:\?\.|\.)[A-Za-z_][A-Za-z0-9_]*|\([^()]*\)|\[[^\[\]]*\])+\(?[,;:)}\]]*$`)

// varRead is a shell or template variable read: `${…}`, `$(command`, or an environment variable
// in capitals, `$NAME` and nothing after it. `$Up3r…` (a password starting with '$') and a bcrypt
// hash (`$2b$…`) are not one (the review of #15), nor is `$SUPERSECRETPASS99`: a digit in the
// name counts only with an '_' (`$TOKEN_V2`), as environment variables are written (round 2).
// Capitals need an '_', as environment variables are written: `$UPERSECRETPASSWORD` and
// `$SUPERSECRETPW` are passwords (rounds 4 and 5); `$OPENAIAPIKEY` is an accepted false alert.
// `${` and `$(` count only when an identifier or a lower case command follows (`${DB_PASSWORD}`,
// `$(gcloud`): a password manager's `$(` + random characters is a password (round 6).
var varRead = regexp.MustCompile(`^(?:\$\{[A-Za-z_][A-Za-z0-9_.]*\}?[,;)}\]]*$|\$\([a-z][a-z0-9_.-]*[,;)}\]]*$|\$[A-Z_][A-Z0-9_]*_[A-Z0-9_]*[,;)}\]]*$)`)

var identRun = regexp.MustCompile(`[A-Za-z0-9_]+`)

// camel is a part written in camelCase or PascalCase: humps of a capital and 2+ lower case letters,
// capital acronyms, digits, and at most a short last hump (`subStrategy`, `getAPIKeyFromVault`,
// `XMLHttpRequest`, `userId`, `base64Url`). Random mixed case (`qWeRtY`, `aBQxzK`) is rarely so
// (round 5: a random dotted token with a mixed-case part was taken for code). constName is a
// constant in capitals with an '_' (`API_KEY`). A lower case '_' (`hunter_two`) alone is not
// code: it is how people write passwords too (round 2), except as a function name
// (`read_secret(path)`).
var (
	camel     = regexp.MustCompile(`^(?:[a-z]+|[A-Z][a-z]{2,}|[A-Z]{2,})(?:[A-Z][a-z]{2,}|[A-Z]{2,}|[0-9]+)*(?:[A-Z][a-z]?)?$`)
	constName = regexp.MustCompile(`^[A-Z][A-Z0-9]*_[A-Z0-9_]*$`)
	// wordDigitWord is a digit between lower case letters, `mypass1word`: a password word.
	wordDigitWord = regexp.MustCompile(`[a-z][0-9]+[a-z]`)
	// capDigitCap is its twin in capitals, `X7K`: random capitals and digits (round 7). A constant
	// keeps its digits next to an '_' or at the end (`HTTP2_URL`, `SHA256`, `AWS_S3_BUCKET`).
	capDigitCap = regexp.MustCompile(`[A-Z][0-9]+[A-Z]`)
)

// plainVarName: a `${…}` or `$(…` read names a variable or a command, not random letters. A name
// with '.' or '_' (`${secrets.GITHUB_TOKEN}`, `${DB_PASSWORD}`) is one. Without them it must be at
// most 16 characters and every run of 6+ letters pronounceable (`${PASSWORD}`, `${OPENAIAPIKEY}`,
// `$(kubectl`): round 7 found `${` or `$(` + random letters of one case 100% missed, main 0.
func plainVarName(v string) bool {
	if !strings.HasPrefix(v, "${") && !strings.HasPrefix(v, "$(") {
		return true
	}
	name := identRun.FindString(v[2:])
	if strings.ContainsAny(name, "_") || strings.HasPrefix(v[2+len(name):], ".") {
		return true
	}
	if len(name) > 16 {
		return false
	}
	for _, w := range letterRun.FindAllString(name, -1) {
		if len(w) >= 6 && !pronounceable(w) {
			return false
		}
	}
	return true
}

// rootMembers: roots that are English words too start code only with their real member
// (`process.env`, `import.meta`, `os.environ`), so `process.improvement.plan` and
// `os.is.windows.again` are passphrases (round 5).
var rootMembers = map[string]map[string]bool{
	"process": {"env": true, "argv": true},
	"import":  {"meta": true},
	"os":      {"environ": true, "getenv": true, "path": true},
}

func rootMember(parts []string) bool {
	m, ok := rootMembers[parts[0]]
	return !ok || len(parts) > 1 && m[parts[1]]
}

// codeRoots start a member chain in code: `process.env.PORT`, `config.db.host`.
var codeRoots = map[string]bool{"process": true, "import": true, "os": true, "window": true, "globalThis": true,
	"self": true, "this": true, "config": true, "cfg": true, "conf": true, "settings": true, "opts": true,
	"options": true, "props": true, "ctx": true, "req": true, "res": true, "env": true, "secrets": true,
	"vars": true, "params": true, "args": true}

// isCamel: camel's shape with a hump inside the word (`subStrategy`, `XMLHttpRequest`): not one
// Title Case word (`Bunny` in `fluffy.Bunny.Rabbits` is a password word, round 5), not `api`, not
// `API`.
func isCamel(w string) bool {
	return camel.MatchString(w) && innerHump.MatchString(w)
}

// A hump needs a lower case letter: a digit before a capital (`K7QZ2`, `QX7MZ2KP4WRT`) is how
// random capitals and digits look, not camelCase (round 7: such dotted, call and index tokens were
// 30-62% missed, main about 12%).
var innerHump = regexp.MustCompile(`[a-z][A-Z]|[A-Z]{2}[a-z]`)

// flipsCase: a part of 8+ characters whose case flips between at least half its neighbouring
// letters looks random (`aBcDeFgHiJkLmNo`, `GfDsAqWeRtYuIoPl`: round 3). camelCase code flips about
// twice a word (`getSecretValueFromStore` 8 of 22, `XMLHttpRequest` 3 of 13).
func flipsCase(w string) bool {
	if len(w) < 8 {
		return false
	}
	flips, pairs := 0, 0
	for i := 1; i < len(w); i++ {
		a, b := w[i-1], w[i]
		if !isASCIILetter(a) || !isASCIILetter(b) {
			continue
		}
		pairs++
		if (a >= 'a') != (b >= 'a') {
			flips++
		}
	}
	return pairs >= 7 && 2*flips >= pairs
}

// isCode reports whether an assigned value is code that names a secret, not a secret.
//
//   - A part mixing a digit with a lower and an upper case letter looks random: the value is a
//     secret (`Zq3.Xw9.Lp2`, `Zq3Xw9Lp2Mn8[0]`, `SG.<random>.<random>`, `v1.<random>`). So is code
//     that happens to look so, `isHip3Coin(t)`: a false alert is cheaper than a missed key.
//     So is a part with a digit between lower case letters, `mypass1word` (round 2), and one
//     whose case flips at most letters, `aBcDeFgHiJkLmNo` (round 3, see flipsCase).
//   - `?.` or a known root (`process.env.PORT`, `config.db.host`) makes it code.
//   - So does a camelCase part or a constant (`sub.subStrategy.token`, `getKey(name)`,
//     `settings.API_KEY`), and a lower case '_' in a call (`read_secret(path)`).
//   - A call or index is code on a member chain (`row[i].trim()`, `sys.argv[1]`), not on one bare
//     word: `hunter(twothree)` is a secret (round 2).
//   - Anything else is a secret: `correct.horse.battery`, `hunter_two.three`.
//
// Known gap: a password of words after a known root, or written like code (`config.hunter.two`,
// `env.hunterTwoPass`, `Hunter.twoThree`), is taken for code.
func isCode(v string) bool {
	parts := identRun.FindAllString(v, -1)
	for _, w := range parts { // before varRead too: `${Xk9mZ2vQw` is a secret
		if strings.ContainsAny(w, "0123456789") && strings.ToLower(w) != w && strings.ToUpper(w) != w {
			return false
		}
		if wordDigitWord.MatchString(w) || capDigitCap.MatchString(w) || flipsCase(w) {
			return false
		}
	}
	if varRead.MatchString(v) {
		return plainVarName(v)
	}
	if !codeExpr.MatchString(v) || len(parts) == 0 {
		return false
	}
	if strings.Contains(v, "?.") || codeRoots[parts[0]] && rootMember(parts) {
		return true
	}
	call := strings.ContainsAny(v, "([")
	for _, w := range parts {
		if isCamel(w) || constName.MatchString(w) || call && strings.Contains(w, "_") {
			return true
		}
	}
	return call && strings.Contains(v, ".")
}

// rulePrio orders rule ids for the tie-break (first listed wins). Ids not in the rule set — a
// caller's own spans, such as hub credentials found by fingerprint — win a tie: they name the
// exact credential, which is more useful in "[REDACTED:…]" than the pattern that also matched.
var rulePrio = func() map[string]int {
	p := map[string]int{}
	for i, r := range rules {
		if _, ok := p[r.id]; !ok {
			p[r.id] = i
		}
	}
	return p
}()

func prioOf(id string) int {
	if p, ok := rulePrio[id]; ok {
		return p
	}
	return -1
}

// MergeSpans orders spans by position and never lets two overlap: a span inside one already kept
// is dropped (at the same start the longer wins, then the earlier rule); a span that starts inside
// one already kept but runs past it is kept from where that one ends, with its own rule — so every
// byte either covered stays covered (a private key starting inside a
// secret-assignment value was dropped, its body left in the clear). Scan's output is already
// merged; a caller combining it with spans of its own merges again before redacting.
func MergeSpans(ms []Match) []Match {
	all := append([]Match(nil), ms...)
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		if a.End-a.Start != b.End-b.Start {
			return a.End-a.Start > b.End-b.Start
		}
		return prioOf(a.RuleID) < prioOf(b.RuleID)
	})
	out := make([]Match, 0, len(all))
	end := -1
	for _, m := range all {
		if m.End <= end {
			continue // inside a span already kept
		}
		if m.Start < end {
			m.Start = end // partly overlapping: keep the part past the kept span
		}
		out = append(out, m)
		end = m.End
	}
	return out
}

// Redact replaces every secret with [REDACTED:<rule>]. A marker it wrote before is not a secret: redacting a text twice
// gives what redacting it once gives (the verdict redacts what it cuts, then every string again: "AWS_ACCESS_KEY_ID=
// [REDACTED:aws-access-key-id]" read as a secret-assignment the second time and lost its name). One pass can leave what
// a second finds (a value grows past the entropy bar once a part of it is a marker; an AWS id glued to another key),
// so Redact passes again until nothing changes (the check of #26, F2; see Settle).
func Redact(text string) string { return Settle(text, redactOnce) }

// Settle is once run until the text stops changing: once when the first pass changes nothing, at most 65 times. Redact
// and the recorder's own-key redactor both end with it. Each pass that changes the text turns at least one character
// that is not a kept marker into one (BesideMarkers never redacts a kept marker without the text beside it), so it
// ends well before the cap.
func Settle(text string, once func(string) string) string {
	out := once(text)
	if out == text {
		return out // nothing changed, so a second pass would find nothing either (the second check of #26, N1)
	}
	for i := 0; i < 64; i++ {
		next := once(out)
		if next == out {
			break
		}
		out = next
	}
	return out
}

func redactOnce(text string) string {
	return redactMatches(text, BesideMarkers(text, Scan(text), KitMarker), 0)
}

// MarkerKept says whether a marker-shaped text, [REDACTED:<id>] or [REDACTED:<id>:<label>], is one the kit wrote, so
// that it keeps its name. KitMarker is Redact's; the recorder's adds own-key with a label the developer registered.
type MarkerKept func(id, label string) bool

// KitMarker is a marker Redact writes: a rule's id, or own-key (the developer's own keys), with no label.
func KitMarker(id, label string) bool { return label == "" && markerIDs[id] }

var (
	// reMarker is a marker-shaped text: an id of the shape rule ids have, and a label of the shape the recorder's
	// labels have, when there is one. Which of them are kept is the caller's MarkerKept.
	reMarker  = regexp.MustCompile(`\[REDACTED:([a-z0-9-]{1,64})(?::([A-Za-z0-9][A-Za-z0-9._-]{0,63}))?\]`)
	markerIDs = func() map[string]bool {
		m := map[string]bool{"own-key": true} // what the kit writes for the developer's own keys
		for _, id := range RuleIDs() {
			m[id] = true
		}
		return m
	}()
	// reWordChar is a letter or a digit: a piece beside a kept marker that holds one is redacted however short it is.
	reWordChar = regexp.MustCompile(`[\p{L}\p{N}]`)
)

const (
	// minRuleValue is the shortest value any rule accepts (url-credential's password, {8,}); fewer runes are never a
	// credential by the rules' own bars.
	minRuleValue = 8
	// keptJoiners is how many runes, in all, a match may keep beside its markers. More could be a credential made of
	// joiners or symbols (",;:=-_./,;:=-_./": the second check of #26, F1), whole or split by markers.
	keptJoiners = minRuleValue - 1
)

// BesideMarkers splits each match that holds a marker kept says the kit wrote into the parts beside the markers: the
// marker keeps its name, and anything glued to it is still redacted. A part with no letter or digit (joiners, closing
// punctuation such as ")." or "!") stays only while the parts of the match hold at most keptJoiners runes in all; past
// that, or when a part holds a letter or digit, it is redacted. The parts of one match that are redacted become ONE
// span, from the first to the last, over the markers between them, so a long value of markers and joiners does not
// grow by a marker per part (the third check of #26, N2). A marker-shaped text that kept refuses is redacted as before.
// A span whose rule is not one of Redact's (a caller's own, such as own-key:<label>) names an exact credential and
// stays whole.
//
// It is the one rule for every path that keeps markers: Redact, and the recorder's redacted, hide and rehide.
func BesideMarkers(text string, ms []Match, kept MarkerKept) []Match {
	out := make([]Match, 0, len(ms))
	for _, m := range ms {
		if _, ok := rulePrio[m.RuleID]; !ok {
			out = append(out, m)
			continue
		}
		var locs [][]int
		for _, l := range reMarker.FindAllStringSubmatchIndex(text[m.Start:m.End], -1) {
			label := ""
			if l[4] >= 0 {
				label = text[m.Start+l[4] : m.Start+l[5]]
			}
			if kept(text[m.Start+l[2]:m.Start+l[3]], label) {
				locs = append(locs, l[:2])
			}
		}
		if locs == nil {
			out = append(out, m)
			continue
		}
		var pieces [][2]int
		runes := 0
		from := m.Start
		for _, l := range append(locs, []int{m.End - m.Start, m.End - m.Start}) {
			if s := m.Start + l[0]; s > from {
				pieces = append(pieces, [2]int{from, s})
				runes += utf8.RuneCountInString(text[from:s])
			}
			from = m.Start + l[1]
		}
		first, last := -1, -1
		for _, p := range pieces {
			if runes > keptJoiners || reWordChar.MatchString(text[p[0]:p[1]]) {
				if first < 0 {
					first = p[0]
				}
				last = p[1]
			}
		}
		if first >= 0 {
			p := m
			p.Start, p.End = first, last
			out = append(out, p)
		}
	}
	return out
}

func redactMatches(text string, ms []Match, offset int) string {
	var b strings.Builder
	pos := 0
	for _, m := range ms {
		s, e := m.Start-offset, m.End-offset
		b.WriteString(text[pos:s])
		b.WriteString("[REDACTED:" + m.RuleID + "]")
		pos = e
	}
	b.WriteString(text[pos:])
	return b.String()
}

// Cut is the first n runes of s, and whether s was longer. The cut never ends inside a marker-shaped text
// ([REDACTED:<id>] or [REDACTED:<id>:<label>]) that s closes past it: it ends just before the marker instead, so the
// marker is dropped whole, never kept half. Redacting the cut text again (the verdict scrubs every string) read the open
// half "[REDACTED:aws-acc" as a credential and renamed it [REDACTED:secret-assignment] (the check of #26, N2). The cut
// text is never longer than n runes, so nothing past the cut is kept either way.
func Cut(s string, n int) (string, bool) {
	if utf8.RuneCountInString(s) <= n {
		return s, false
	}
	b, i := 0, 0
	for b < len(s) && i < n {
		_, size := utf8.DecodeRuneInString(s[b:])
		b += size
		i++
	}
	if at := strings.LastIndexByte(s[:b], '['); at >= 0 {
		if loc := reMarkerAt.FindStringIndex(s[at:]); loc != nil && at+loc[1] > b {
			b = at
		}
	}
	return s[:b], true
}

// reMarkerAt is a marker-shaped text at the start of a string, with any label (a cut keeps no half of one).
var reMarkerAt = regexp.MustCompile(`^\[REDACTED:[a-z0-9-]{1,64}(?::[^\]\s\[]{1,128})?\]`)

// Excerpt returns up to ctx bytes of context either side of m, with every secret in the window
// redacted. A secret cut by the window edge is pulled wholly into the window first, so no
// fragment of a secret can be left behind. Control characters become spaces.
//
// It scans text itself; a caller cutting several excerpts from one text uses ExcerptOf with one
// shared scan — rescanning per excerpt made screening quadratic in the matches (2,000 matches in one entry took ~42 s and stalled screening for every hub).
func Excerpt(text string, m Match, ctx int) string { return ExcerptOf(text, Scan(text), m, ctx) }

// ExcerptOf is Excerpt with the spans to hide supplied: ms must be ordered and non-overlapping
// (Scan's output, or MergeSpans of it plus the caller's own spans). Every span in the window is
// redacted, labelled with its RuleID.
func ExcerptOf(text string, ms []Match, m Match, ctx int) string {
	lo, hi := m.Start-ctx, m.End+ctx
	if lo < 0 {
		lo = 0
	}
	if hi > len(text) {
		hi = len(text)
	}
	for _, o := range ms { // widen to whole secrets that straddle an edge
		if o.Start < lo && o.End > lo {
			lo = o.Start
		}
		if o.Start < hi && o.End > hi {
			hi = o.End
		}
	}
	for lo > 0 && !utf8.RuneStart(text[lo]) {
		lo--
	}
	for hi < len(text) && !utf8.RuneStart(text[hi]) {
		hi++
	}
	var in []Match
	for _, o := range ms {
		if o.Start >= lo && o.End <= hi {
			in = append(in, o)
		}
	}
	out := redactMatches(text[lo:hi], in, lo)
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, out)
}

// Entropy is the Shannon entropy of s in bits per character.
func Entropy(s string) float64 { return entropy(s) }

// entropy is the Shannon entropy of s in bits per character.
func entropy(s string) float64 {
	if s == "" {
		return 0
	}
	counts := map[rune]int{}
	n := 0
	for _, r := range s {
		counts[r]++
		n++
	}
	// Summed in a fixed order: a Go map's order changes from call to call, and so did the float's last bit, so a value
	// at a rule's bar was redacted on some calls and kept on others (the third check of #26, P6).
	cs := make([]int, 0, len(counts))
	for _, c := range counts {
		cs = append(cs, c)
	}
	sort.Ints(cs)
	var h float64
	for _, c := range cs {
		p := float64(c) / float64(n)
		h -= p * math.Log2(p)
	}
	return h
}

// entropyTolerance absorbs float rounding at a rule's bar: a value whose entropy is the bar in exact arithmetic
// reaches it.
const entropyTolerance = 1e-9
