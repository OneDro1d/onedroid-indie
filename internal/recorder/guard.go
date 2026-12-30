// SPDX-License-Identifier: Apache-2.0

package recorder

// The credential monitor and the pause.
//
//	~/.valor/
//	  config.json            {"block_all": false}: whether every credential pattern blocks, not only own keys
//	  keys.json      0600    the developer's own keys: a label, two salted HMACs (the key; its first 12 characters) and a length each, never a value
//	  alerts.jsonl   0600    one alert per credential seen; a status change is a new line, never an edit
//	  sessions/<id>.paused   present while a person has paused the session
//
// What blocks, by default, is only the developer's own registered key: in a prompt
// (UserPromptSubmit) or a tool call's input (PreToolUse). Every other credential pattern raises an
// alert; `onedroid block --all on` makes those block too. A paused session's every tool call is
// refused until a person resumes it. A matched value is never written anywhere.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/record"
	"github.com/OneDro1d/onedroid-indie/redact"
)

// maxScan bounds how much of one prompt, tool input or tool result is checked for credentials, so
// a hook stays fast on a large file read. What lies past it is not checked, and a collection_gap
// says so.
const maxScan = 1 << 20

// OwnKeyRule is the rule id of a match on one of the developer's own registered keys.
const OwnKeyRule = "own-key"

// ---------- config ----------

// Config is the kit's settings.
type Config struct {
	BlockAll  bool `json:"block_all"`  // every credential pattern blocks, not only the developer's own keys
	ClaimsAsk bool `json:"claims_ask"` // a turn that changed something and ended without a claims block is sent back once (claims.go)
	// ClaimsAskSet: the developer chose ClaimsAsk (init --claims-ask / --no-claims-ask, or `onedroid claims ask on|off`).
	// A plain `init --claude` (an upgrade) keeps a chosen value; only an unchosen one gets init's default (off; one session's own ask is claimsask.go).
	ClaimsAskSet bool `json:"claims_ask_set,omitempty"`
	// ClaimsFixOff: the turn audit (cli/audit.go) only reports; it never sends a turn back to fix a red or orange claim.
	// Off by default, so the agent fixes its own claims unless the developer turned that off (`onedroid claims fix off`).
	ClaimsFixOff bool `json:"claims_fix_off,omitempty"`
	// ClaimsRemote is the remote claims check (`onedroid claims remote`; cli/remotecheck.go): at each turn end Indie
	// sends each claim of the claims block, with the evidence it cites, to the OneDroid claim witness. "" and "off" send
	// nothing (the default); "show" shows the witness's answers; "fix" also sends what it found back to the agent.
	ClaimsRemote string `json:"claims_remote,omitempty"`
	// ClaimsRemoteURL is the witness's address; empty is the built-in one (claimcheck.DefaultURL).
	ClaimsRemoteURL string `json:"claims_remote_url,omitempty"`
	// ClaimsRemoteRounds is how many times a prompt's turn is sent back in fix mode; 0 is 3, at most 10.
	ClaimsRemoteRounds int `json:"claims_remote_rounds,omitempty"`
	// ClaimsRemoteConsent: when (RFC 3339) the user agreed that claims and their evidence leave the machine; empty never.
	ClaimsRemoteConsent string `json:"claims_remote_consent,omitempty"`
	// ClaimsRemoteOnly: in releases mode, the kinds of output whose turns are checked ("release", "pull request", "deploy",
	// "document"); empty is all four (B14, `onedroid claims remote releases --only`). One session's own setting wins
	// over it (remotesession.go).
	ClaimsRemoteOnly    []string `json:"claims_remote_only,omitempty"`
	ClaimsGitHub        string   `json:"claims_github,omitempty"`         // "on": each stop asks GitHub about push claims (cli/claimsgithub.go)
	ClaimsGitHubConsent string   `json:"claims_github_consent,omitempty"` // when (RFC 3339) the user agreed to that; empty never, nothing asked
	// AuditConsent is when (RFC 3339) the user agreed to what `onedroid audit` sends: a page's text and the claims to
	// the claim witness, which passes claims with their evidence on to AI models, and keeps the records. Empty is never.
	AuditConsent string `json:"audit_consent,omitempty"`
	// WorkTools changes which MCP tools make a turn one that is asked for claims (`onedroid claims tools`;
	// worktools.go). Nil is the default lists.
	WorkTools *WorkTools `json:"claims_work_tools,omitempty"`
	// HashText: the record keeps the sha256 of free text (a prompt, the agent's last message, a tool call's input
	// fields, an error, a denial reason) instead of its first 200 characters. It is the first version of the text
	// setting and is still written, true, whenever the mode is hash, so a binary that predates Text keeps hashing.
	// Read the setting through TextMode.
	HashText bool `json:"hash_text,omitempty"`
	// Text is the text mode (`onedroid text`): "short" (the default: the first 200 characters, redacted), "full"
	// (the whole text, redacted) or "hash" (the sha256 only). Empty is short. Full is never written as hash_text,
	// so a binary that predates Text reads full as short: it keeps less than was chosen, never more.
	Text string `json:"text_mode,omitempty"`

	read map[string]string // the settings as they were read, so that a save changes only what was changed since (settingslock.go)
}

// The text modes.
const (
	ModeShort = "short"
	ModeFull  = "full"
	ModeHash  = "hash"
)

// FullTextRunes is the most text full mode keeps of one prompt, tool input, message, error or denial reason. A
// longer one is cut with "…" (its whole size and sha256 stay in the entry's manifest). The bound keeps a record
// line well inside what the readers take (4 MiB a line): at most six bytes a character once JSON-escaped.
const FullTextRunes = 256 * 1024

// fullEntryRunes is the most a summary holds in full mode: the text and what the recorder puts around it.
const fullEntryRunes = FullTextRunes + 4096

// TextMode is the mode in force: hash when hash_text is true or text_mode says hash; where the two disagree, or
// text_mode is a value this binary does not know, the more private reading (hash) wins.
func (c Config) TextMode() string {
	switch {
	case c.HashText:
		return ModeHash
	case c.Text == "" || c.Text == ModeShort:
		return ModeShort
	case c.Text == ModeFull:
		return ModeFull
	}
	return ModeHash
}

// SetTextMode sets the mode, keeping hash_text true exactly when the mode is hash.
func (c *Config) SetTextMode(mode string) error {
	switch mode {
	case ModeShort, ModeFull, ModeHash:
		c.Text, c.HashText = mode, mode == ModeHash
		return nil
	}
	return fmt.Errorf("text mode %q is not short, full or hash", mode)
}

func configPath(s Store) string { return filepath.Join(s.Dir, "config.json") }

// LoadConfig reads config.json; a missing or unreadable file is the default (own keys block, the
// rest alert).
func LoadConfig(s Store) Config {
	var c Config
	if b, err := os.ReadFile(configPath(s)); err == nil {
		json.Unmarshal(b, &c)
	}
	c.read = settingsOf(c)
	return c
}

// SaveConfig writes config.json: what c changed since LoadConfig read it, onto what the home has now.
func SaveConfig(s Store, c Config) error { return SaveConfigIf(s, c, nil) }

// SaveConfigIf is SaveConfig, unless agreed, which gets the settings as they are about to be written, has an objection. A
// person's yes holds for what the question said, and another command may have changed that while it was open.
func SaveConfigIf(s Store, c Config, agreed func(Config) error) error {
	unlock, err := s.lockSettings()
	if err != nil {
		return err
	}
	defer unlock()
	c = c.onto(LoadConfig(s))
	if agreed != nil {
		if err := agreed(c); err != nil {
			return err
		}
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return s.writeLogged(configPath(s), append(b, '\n'), configChange(s, c)) // changes.go
}

// ---------- own keys ----------

type keyFile struct {
	Salt string   `json:"salt"` // hex, 32 random bytes made at the first `onedroid keys add`
	Keys []ownKey `json:"keys"`
}

type ownKey struct {
	Label string `json:"label"`
	MAC   string `json:"mac"` // hex HMAC-SHA256(salt, value)
	// Prefix is the hex of the first ownPrefixTagLen bytes of HMAC-SHA256(salt, ownPrefixDomain + the value's first
	// ownPrefixLen characters): the tag own() looks up at each offset, so only where it matches is the full MAC
	// computed. Empty for a key registered before it (a kit older than #31's check), and of another size for one
	// registered by a kit that kept another size: such a key is checked by hashing every stretch of its length, as
	// before, and `onedroid keys list` says to add it again.
	Prefix  string    `json:"prefix,omitempty"`
	Len     int       `json:"len"` // the value's length in bytes: which tokens are worth hashing
	AddedAt time.Time `json:"added_at"`
}

// ownPrefixLen is how many of a key's first characters its prefix tag covers: the shortest key AddKey takes
// (reWholeToken), so every key has one.
const ownPrefixLen = 12

// ownPrefixDomain sets the prefix tag's HMAC input apart from the full MAC's: a key never holds a NUL, so no key's
// MAC is any key's tag.
const ownPrefixDomain = "own-key-prefix\x00"

// ownPrefixTagLen is how many bytes of the prefix HMAC are kept: 16 bits (#31's round-2 check, F1). The tag lets
// whoever holds keys.json (salt included) guess a key's first 12 characters apart from the rest: against the tag
// alone first, then the rest against the full MAC for each guess that fits the tag. With b1 random bits in the first
// 12 characters and b2 in the rest, that costs 2^b1 + 2^(max(0, b1-16) + b2) guesses instead of 2^(b1+b2): at most
// min(16, b1, b2) + 1 bits less, so keys.json gives away at most 17 bits about a key. An AWS key id's shape (AKIA and
// 16 random base-32 characters: 80 bits) goes from 2^80 to 2^64; a 32-bit tag took it to 2^48, about 39 GPU-hours.
// The cost side: a tag matches by chance once per key per 2^16 offsets, and such a false hit costs one full HMAC
// that matches nothing (with 100 keys about 1,500 full HMACs per million tag HMACs, well under 1%). A key stored with a tag of any other size (an earlier kit's 32-bit or 256-bit one) is checked the slow way
// and is one to add again (hasPrefix).
const ownPrefixTagLen = 2

func prefixTag(salt []byte, value string) []byte {
	return mac(salt, ownPrefixDomain+value[:ownPrefixLen])[:ownPrefixTagLen]
}

func keysPath(s Store) string { return filepath.Join(s.Dir, "keys.json") }

var (
	reLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	// A token a key can be found as: the characters keys are made of. Anything else splits text.
	reToken      = regexp.MustCompile(`[A-Za-z0-9_\-+/.~=]{12,}`)
	reWholeToken = regexp.MustCompile(`^[A-Za-z0-9_\-+/.~=]{12,512}$`)
)

// ownKeyMin and ownKeyMax are the lengths reWholeToken takes.
const ownKeyMin, ownKeyMax = 12, 512

func loadKeys(s Store) (keyFile, error) {
	var kf keyFile
	b, err := os.ReadFile(keysPath(s))
	if errors.Is(err, os.ErrNotExist) {
		return kf, nil
	}
	if err != nil {
		return kf, err
	}
	if err := json.Unmarshal(b, &kf); err != nil {
		return kf, fmt.Errorf("keys.json is not valid JSON: %w", err)
	}
	if kf.Salt == "" { // the kit never writes such a file; "null" and "{}" end here too
		return kf, errors.New("keys.json has no salt")
	}
	return kf, nil
}

// saltLen is the size of the salt AddKey makes.
const saltLen = 32

// damagedKey: an entry of keys.json no text can match, so its key would pass unseen.
type damagedKey struct{ label string }

func (e damagedKey) Error() string { return "keys.json has a damaged entry: " + e.label }

// usable is the salt and the entries that can recognise their key; the error names what cannot. A value changed into
// another one of the right form cannot be told from a good one.
func (kf keyFile) usable() (salt []byte, keys []ownKey, err error) {
	salt, err = hex.DecodeString(kf.Salt)
	if err != nil || len(salt) != saltLen {
		return nil, nil, errors.New("keys.json has a broken salt")
	}
	for i, k := range kf.Keys {
		if m, merr := hex.DecodeString(k.MAC); merr == nil && len(m) == sha256.Size && k.Len >= ownKeyMin && k.Len <= ownKeyMax {
			keys = append(keys, k)
			continue
		}
		if err == nil {
			err = damagedKey{k.Label}
			if !reLabel.MatchString(k.Label) { // not text to repeat
				err = damagedKey{fmt.Sprintf("number %d", i+1)}
			}
		}
	}
	return salt, keys, err
}

// saveKeys writes keys.json. The caller has read it under the same lock (lockSettings).
func saveKeys(s Store, kf keyFile) error {
	b, _ := json.MarshalIndent(kf, "", "  ")
	return s.writeLogged(keysPath(s), append(b, '\n'), keysChange(s, kf)) // changes.go
}

func mac(salt []byte, v string) []byte {
	m := hmac.New(sha256.New, salt)
	m.Write([]byte(v))
	return m.Sum(nil)
}

// KeyRecognisable reports whether AddKey would accept value: only such keys can be found in text.
func KeyRecognisable(value string) bool {
	return reWholeToken.MatchString(strings.TrimRight(value, "\r\n"))
}

// AddKey registers one of the developer's own keys under label. Only two salted HMACs (of the key, and of its first
// ownPrefixLen characters: the prefix tag) and the length are kept; the value itself is never written. Adding a label
// again replaces it.
func AddKey(s Store, label, value string, now time.Time) error {
	if !reLabel.MatchString(label) {
		return errors.New("a label is 1 to 64 letters, digits, '.', '_' or '-', starting with a letter or digit")
	}
	value = strings.TrimRight(value, "\r\n")
	if !reWholeToken.MatchString(value) {
		return errors.New("the key must be 12 to 512 characters of letters, digits and _-+/.~= (no spaces): only such keys can be recognised in text")
	}
	unlock, err := s.lockSettings()
	if err != nil {
		return err
	}
	defer unlock()
	kf, err := loadKeys(s)
	if err != nil {
		return err
	}
	if kf.Salt == "" {
		var b [32]byte
		if _, err := rand.Read(b[:]); err != nil {
			return err
		}
		kf.Salt = hex.EncodeToString(b[:])
	}
	salt, err := hex.DecodeString(kf.Salt)
	if err != nil || len(salt) == 0 {
		return errors.New("keys.json has a broken salt: remove the file and add the keys again")
	}
	k := ownKey{Label: label, MAC: hex.EncodeToString(mac(salt, value)), Prefix: hex.EncodeToString(prefixTag(salt, value)),
		Len: len(value), AddedAt: now.UTC()}
	out := kf.Keys[:0:0]
	for _, x := range kf.Keys {
		if x.Label != label {
			out = append(out, x)
		}
	}
	kf.Keys = append(out, k)
	sort.Slice(kf.Keys, func(i, j int) bool { return kf.Keys[i].Label < kf.Keys[j].Label })
	return saveKeys(s, kf)
}

// RemoveKey forgets the key registered under label; false when there was none.
func RemoveKey(s Store, label string) (bool, error) {
	unlock, err := s.lockSettings()
	if err != nil {
		return false, err
	}
	defer unlock()
	kf, err := loadKeys(s)
	if err != nil {
		return false, err
	}
	out := kf.Keys[:0:0]
	for _, x := range kf.Keys {
		if x.Label != label {
			out = append(out, x)
		}
	}
	if len(out) == len(kf.Keys) {
		return false, nil
	}
	kf.Keys = out
	return true, saveKeys(s, kf)
}

// KeyLabels lists the registered keys' labels and when each was added; never their values.
func KeyLabels(s Store) ([]string, []time.Time, error) {
	kf, err := loadKeys(s)
	if err != nil {
		return nil, nil, err
	}
	var labels []string
	var added []time.Time
	for _, k := range kf.Keys {
		labels = append(labels, k.Label)
		added = append(added, k.AddedAt)
	}
	return labels, added, nil
}

// KeysToAddAgain lists the labels of the keys whose prefix tag cannot be used (hasPrefix): registered before the tag
// (no "prefix" in keys.json), or with a tag of another size or not hex. They are still found, but by hashing every
// stretch of their length in every token run, which costs (token bytes) x (their distinct lengths) per check; adding
// one again gives it a current tag, and then it costs what any other key costs.
func KeysToAddAgain(s Store) ([]string, error) {
	kf, err := loadKeys(s)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, k := range kf.Keys {
		if !k.hasPrefix() {
			out = append(out, k.Label)
		}
	}
	return out, nil
}

// hasPrefix: the key's prefix tag can be used, so own() checks it fast.
func (k ownKey) hasPrefix() bool {
	if k.Len < ownPrefixLen || len(k.Prefix) != 2*ownPrefixTagLen {
		return false
	}
	_, err := hex.DecodeString(k.Prefix)
	return err == nil
}

// ---------- the guard: what one hook call checks ----------

type guard struct {
	cfg     Config
	salt    []byte
	keys    []ownKey
	keysErr error // keys.json could not be read: own keys are not checked, and a gap says so

	// what own() found in the last few texts it read (see own); the guard's keys never change, so a result stays
	// right. The dashboard's hide is one guard serving many requests at once, hence the lock.
	memoMu sync.Mutex
	memo   []ownMemo // newest last, at most ownMemoSize

	// slowWork: the slow search's work (token bytes x distinct lengths of the keys with no usable prefix tag) done so
	// far for this guard, across all its own() calls; slowOver: a text would have taken it past ownSlowBudget, so those
	// keys are searched main's way (ownLegacy) on that text and on every later one (see slowTake).
	slowWork atomic.Int64
	slowOver atomic.Bool

	// slowFell: the number of keys with no usable prefix tag that own() searched main's way, not at every offset,
	// because the guard's slow work would have passed ownSlowBudget (0: none did). The hook says so (OlderKeysNotice).
	slowFell atomic.Int64

	// fastWork: the fast search's work (one tag HMAC per offset, one full HMAC per distinct length a tag hit calls for)
	// done so far for this guard, across all its own() calls; fastOver: it would have passed ownFastBudget, so the keys
	// with a current tag are searched main's way (ownLegacy) from there on (see fastTake). fastFell: the number of those
	// keys own() searched main's way (0: none). The hook says so (LargeTextNotice).
	fastWork atomic.Int64
	fastOver atomic.Bool
	fastFell atomic.Int64
}

type ownMemo struct {
	text string
	ms   []redact.Match
}

// ownMemoSize is how many texts own() remembers: a Stop hook reads its final message about 6 times and each redacting
// pass reads the text it made, so the few large texts of one hook fit; ownMemoMin keeps the many short strings the
// verdict redacts from pushing them out (a short text costs less to scan again than to keep).
const (
	ownMemoSize = 4
	ownMemoMin  = 1024
)

// ownSlowBudget bounds the slow search of the keys registered by an older onedroid (no usable prefix tag) per guard,
// so per hook: own() hashes every stretch of their length at every offset of the token runs, which costs (bytes of
// token runs) x (their distinct lengths) full HMACs, and runs past Claude Code's 60 s hook timeout once that is some
// tens of millions (#31's round-2 check, F3: 1 MB of base64 and 100 keys took 82 s). The work is added up over every
// text the guard reads (slowTake): a hook redacts many texts (the Stop's verdict each Bash command of the session,
// PreToolUse each key name of a tool input), and a bound per text let 50 commands of 9,900 bytes, each just under it,
// run a Stop 70 s (#31's round-3 check, F1). Up to this many in all it is done, and keys glued inside longer tokens are
// found as ever; once a text would take the guard past it, those keys are searched the way main searched every key
// (ownLegacy) on that text and every later one, so they are found wherever main found them, and a whole hook spends
// at most about this many HMACs on the slow search beside main's own cost. The bound is 1 million, not 4: at 4 million
// the worst case (one 512-byte key and 1 MB of base64, or 100 lengths of 412 to 511 and 40 KB) took 5.0 to 5.6 s in
// own() alone; at 1 million it is 1.2 to 1.4 s, and that is now what a whole hook spends on it.
const ownSlowBudget = 1_000_000

// slowTake reports whether own() may search a text's keys with no usable prefix tag at every offset, work being what
// that costs (token bytes x their distinct lengths), and if so adds it to the guard's total. Once a text would take the
// total past ownSlowBudget, it and every later text of this guard are searched main's way: the budget is per guard,
// and one hook uses one guard. Safe for concurrent use (the dashboard's hide serves many requests through one guard).
func (g *guard) slowTake(work int64) bool {
	for {
		if g.slowOver.Load() {
			return false
		}
		cur := g.slowWork.Load()
		if cur+work > ownSlowBudget {
			g.slowOver.Store(true)
			return false
		}
		if g.slowWork.CompareAndSwap(cur, cur+work) {
			return true
		}
	}
}

// ownFastBudget bounds the fast search of the keys with a current prefix tag per guard, so per hook, as ownSlowBudget
// bounds the slow one: own() computes one tag HMAC per offset of the token runs and one full HMAC per distinct key
// length whose tag matches there, and a hook redacts many texts (the Stop's verdict each Bash command of the session).
// Uncounted, that grew with every text: 100 keys starting "sk-ant-api03" (one tag) and two commands of 4 MB of
// "sk-ant-api03" repeated, a tag hit for 100 lengths at every 12th offset, ran a Stop 64 s where main took 7.5 s; 12
// commands of 4 MB of base64 and one key 52 s, main 22 s (#31's round-4 check, F1). The work is added up over every text
// the guard reads (fastTake): a text's tag HMACs before it is read, each tag hit's full HMACs as they come. Up to this
// many in all it is done, and a key glued inside a longer token is found as ever; once a text would take the guard past
// it, the keys with a current tag are searched the way main searched every key (ownLegacy) on the rest of that text and
// on every later one, so they are found wherever main found them, and a whole hook spends at most this many HMACs on
// the fast search beside main's own cost. 4 million: room for the 1 MB a hook checks for a refusal (maxScan) and about
// 3 MB more of what it redacts; at 0.5 us a tag HMAC that is about 2 s, 4.5 s if every one were a full HMAC of 311
// bytes (1.1 us; the check's shape) and 7 s of 512 bytes (1.7 us), measured on a loaded 8-core machine.
const ownFastBudget = 4_000_000

// fastTake reports whether own() may do work (HMACs) more of the fast search, and if so adds it to the guard's total.
// Once a call would take the total past ownFastBudget, it and every later call of this guard are refused: the budget is
// per guard, and one hook uses one guard. Safe for concurrent use (the dashboard's hide serves many requests through
// one guard).
func (g *guard) fastTake(work int64) bool {
	for {
		if g.fastOver.Load() {
			return false
		}
		cur := g.fastWork.Load()
		if cur+work > ownFastBudget {
			g.fastOver.Store(true)
			return false
		}
		if g.fastWork.CompareAndSwap(cur, cur+work) {
			return true
		}
	}
}

// LargeTextNotice is what a hook tells the user when, past ownFastBudget, it searched its n keys with a current tag
// main's way: the count, never a label's value or a key.
func LargeTextNotice(n int) string {
	return fmt.Sprintf("this hook read more text than it can search in time: in the rest of it, %d registered key(s) were looked for as whole tokens, path segments and after '=', not inside longer tokens.", n)
}

// OlderKeysNotice is what a hook tells the user when it searched n keys registered by an older onedroid the bounded
// way: the count and the fix, never a label's value or a key.
func OlderKeysNotice(n int) string {
	return fmt.Sprintf("%d key(s) registered by an older onedroid: add them again (`onedroid keys list` shows how) to have them found inside longer tokens on large texts.", n)
}

// ownWant is a key's label and its full MAC: what a stretch's HMAC is compared with.
type ownWant struct {
	label string
	mac   []byte
}

// ownHashes counts the HMACs own() computes, for the tests (ownfast_test.go): it is added to once per call.
var ownHashes atomic.Int64

func loadGuard(s Store) *guard {
	g := &guard{cfg: LoadConfig(s)}
	kf, err := loadKeys(s)
	if err != nil {
		g.keysErr = err
		return g
	}
	if len(kf.Keys) == 0 {
		return g
	}
	g.salt, g.keys, g.keysErr = kf.usable()
	return g
}

// own finds the developer's registered keys in text. Each match is a redact.Match whose RuleID is
// "own-key:<label>", so it wins a tie in redact.MergeSpans over a generic rule on the same span.
//
// A key is made of the token class's characters, so wherever it sits it lies inside one run of them (a reToken
// match). A key may start at any offset of a run: the whole run, one part of a path or URL even when it holds '/' or
// '.' itself, the value after a '=', a key after an escape's letters ("\nKEY"), and a key glued into a longer run
// ("<key>~…", "AKIA…<key>", "acme_…-<key>": the checks of #26, P3).
//
// keys.json holds, per key, the length and two salted HMACs, never the value: the MAC of the whole key, and the
// prefix tag, the first 16 bits (ownPrefixTagLen) of the HMAC of its first ownPrefixLen (12) characters set apart by
// ownPrefixDomain. At each offset own() computes ONE tag of the 12 characters there and looks it up; only for the keys
// whose tag it is (and that fit in the run from there) is the full HMAC of that stretch computed and compared. So the
// cost is one short HMAC per byte of token runs, plus, per prefix hit, one full HMAC per distinct length of the keys
// whose tag it is (#31's check, F1: one HMAC per offset per distinct key length ran a Stop hook with 20 keys and 1 MB
// of base64 past the 60 s hook timeout). Keys that share their first 12 characters ("sk-ant-api03") share a tag, so
// text that repeats those characters is a hit for each of their lengths: that work, and the tag HMACs, are counted over
// all the texts of this guard (one hook) and bounded by ownFastBudget; past it, those keys are searched as main
// searched, by ownLegacy, on the rest of that text and every later one, and the hook says so (LargeTextNotice). A tag
// matches wherever the MAC could, so under the budget this finds what hashing every stretch found; a false hit (2^-16
// per key per offset) costs one full HMAC and matches nothing. What the tag gives away is
// bounded by its size (ownPrefixTagLen): whoever has keys.json has the salt, could always test guesses of the whole
// key against its MAC, and with the tag can guess the first 12 characters apart from the rest, which makes a key at
// most 17 bits cheaper to guess. A key registered before the tag (no "prefix", or one of another size, or not hex) is
// checked the old way, every stretch of its length hashed, so it is found as before, only slowly, while that costs at
// most ownSlowBudget HMACs over all the texts of this guard (one hook); past that, as main searched, by ownLegacy, on
// that text and every later one, and the hook says so (OlderKeysNotice). `onedroid keys list` and `onedroid doctor`
// say to add it again.
//
// The result is remembered for the last ownMemoSize texts of ownMemoMin bytes or more (a hook makes one guard and
// redacts the same text several times through it), and a caller gets its own copy.
func (g *guard) own(text string) []redact.Match {
	if g == nil || len(g.keys) == 0 {
		return nil
	}
	if ms, ok := g.memoGet(text); ok {
		return ms
	}
	ms := g.ownScan(text)
	if len(text) >= ownMemoMin {
		g.memoPut(text, ms)
	}
	return slices.Clone(ms)
}

func (g *guard) memoGet(text string) ([]redact.Match, bool) {
	if len(text) < ownMemoMin {
		return nil, false
	}
	g.memoMu.Lock()
	defer g.memoMu.Unlock()
	for i := len(g.memo) - 1; i >= 0; i-- {
		if m := g.memo[i]; m.text == text {
			// the newest last again
			g.memo = append(append(g.memo[:i:i], g.memo[i+1:]...), m)
			return slices.Clone(m.ms), true
		}
	}
	return nil, false
}

func (g *guard) memoPut(text string, ms []redact.Match) {
	g.memoMu.Lock()
	defer g.memoMu.Unlock()
	if len(g.memo) >= ownMemoSize {
		g.memo = append(g.memo[:0:0], g.memo[len(g.memo)-ownMemoSize+1:]...)
	}
	g.memo = append(g.memo, ownMemo{text, slices.Clone(ms)})
}

// ownScan is own without the memo.
func (g *guard) ownScan(text string) []redact.Match {
	type want = ownWant
	byLen := map[int][]want{}      // every key, by length, in keys.json's order: what a full HMAC is compared with
	byPrefix := map[string][]int{} // a prefix tag -> the distinct lengths of the keys that have it
	var slow []int                 // the distinct lengths of the keys with no prefix tag: every stretch is hashed
	slowBy := map[int][]want{}     // those keys, by length: what the bounded search compares with
	fastBy := map[int][]want{}     // the keys with a current tag, by length: what main's search compares with past ownFastBudget
	nSlow, nFast := 0, 0
	addLen := func(ls []int, n int) []int {
		if slices.Contains(ls, n) {
			return ls
		}
		return append(ls, n)
	}
	for _, k := range g.keys {
		w, err := hex.DecodeString(k.MAC)
		if err != nil {
			continue
		}
		byLen[k.Len] = append(byLen[k.Len], want{k.Label, w})
		if !k.hasPrefix() {
			slow = addLen(slow, k.Len)
			slowBy[k.Len] = append(slowBy[k.Len], want{k.Label, w})
			nSlow++
			continue
		}
		p, _ := hex.DecodeString(k.Prefix)
		byPrefix[string(p)] = addLen(byPrefix[string(p)], k.Len)
		fastBy[k.Len] = append(fastBy[k.Len], want{k.Label, w})
		nFast++
	}
	if len(byLen) == 0 {
		return nil
	}
	dom := []byte(ownPrefixDomain)
	h := hmac.New(sha256.New, g.salt)
	var sum []byte
	var out []redact.Match
	var tb []byte // text as bytes, made once, for the HMAC
	var hashes int64
	var lens []int
	locs := reToken.FindAllStringIndex(text, -1)
	// the slow keys' work, counted against the guard's budget (slowTake): past it they are searched the bounded way,
	// below
	bounded := false
	if len(slow) > 0 {
		run := 0
		for _, loc := range locs {
			run += loc[1] - loc[0]
		}
		bounded = !g.slowTake(int64(run) * int64(len(slow)))
	}
	// the fast search's work, counted against the guard's budget (fastTake): the tag HMACs (one per offset with 12
	// characters from it) before the text is read, each tag hit's full HMACs as they come; once refused, the keys with
	// a current tag are searched main's way, below, and no more tags are computed for this text
	fastOff := false
	if len(byPrefix) > 0 {
		offs := 0
		for _, loc := range locs {
			if n := loc[1] - loc[0] - ownPrefixLen + 1; n > 0 {
				offs += n
			}
		}
		fastOff = !g.fastTake(int64(offs))
	}
	for _, loc := range locs {
		s, e := loc[0], loc[1]
		if tb == nil {
			tb = []byte(text)
		}
		for i := s; i < e; i++ {
			lens = lens[:0]
			if !bounded {
				lens = append(lens, slow...)
			}
			if !fastOff && len(byPrefix) > 0 && i+ownPrefixLen <= e {
				h.Reset()
				h.Write(dom)
				h.Write(tb[i : i+ownPrefixLen])
				sum = h.Sum(sum[:0])
				hashes++
				had := len(lens)
				for _, n := range byPrefix[string(sum[:ownPrefixTagLen])] {
					if i+n <= e {
						lens = addLen(lens, n)
					}
				}
				// the full HMACs this hit adds (a length the slow search hashes here anyway costs nothing more)
				if more := len(lens) - had; more > 0 && !g.fastTake(int64(more)) {
					lens, fastOff = lens[:had], true
				}
			}
			// one full HMAC per length that can match here, compared with every key of that length; the first
			// that matches names the span, as when every stretch was hashed
			for _, n := range lens {
				if i+n > e {
					continue
				}
				h.Reset()
				h.Write(tb[i : i+n])
				sum = h.Sum(sum[:0])
				hashes++
				for _, w := range byLen[n] {
					if subtle.ConstantTimeCompare(sum, w.mac) == 1 {
						out = append(out, redact.Match{RuleID: OwnKeyRule + ":" + w.label, RuleVersion: 1, Severity: "critical", Start: i, End: i + n})
						break
					}
				}
			}
		}
	}
	// main's search for the keys over their budget, one pass for both kinds
	if bounded || fastOff {
		by := slowBy
		switch {
		case bounded && fastOff:
			by = byLen
		case fastOff:
			by = fastBy
		}
		out = append(out, ownLegacy(text, locs, by, h, &hashes)...)
	}
	if bounded {
		g.slowFell.Store(int64(nSlow))
	}
	if fastOff {
		g.fastFell.Store(int64(nFast))
	}
	ownHashes.Add(hashes)
	return redact.MergeSpans(out)
}

// ownLegacy is main's search (7640684), for the keys with no usable prefix tag past ownSlowBudget and those with a
// current tag past ownFastBudget: the whole token, each part of it between '/' and '.', the part before and after each
// '=', the token without a trailing '.', and each of these again after an escape's letters ("\nKEY"). A key glued inside a longer token is not found
// here, as on main.
func ownLegacy(text string, locs [][]int, by map[int][]ownWant, h hash.Hash, hashes *int64) []redact.Match {
	var out []redact.Match
	var sum []byte
	try := func(s, e int) {
		ws := by[e-s]
		if len(ws) == 0 {
			return
		}
		h.Reset()
		h.Write([]byte(text[s:e]))
		sum = h.Sum(sum[:0])
		*hashes++
		for _, w := range ws {
			if subtle.ConstantTimeCompare(sum, w.mac) == 1 {
				out = append(out, redact.Match{RuleID: OwnKeyRule + ":" + w.label, RuleVersion: 1, Severity: "critical", Start: s, End: e})
				return
			}
		}
	}
	within := func(s, e int) {
		try(s, e)
		// a key after a '=' (KEY=value, ?k=value), or before one, or before a trailing '.'
		for i := s; i < e; i++ {
			if text[i] == '=' {
				try(i+1, e)
				try(s, i)
			}
		}
		if text[e-1] == '.' {
			try(s, e-1)
		}
	}
	// a key that is one segment of a path or URL (https://host/services/KEY/x); '/' is in the token class because
	// base64 keys carry it, so the whole token is tried first
	segments := func(s, e int) {
		within(s, e)
		a := s
		for i := s; i <= e; i++ {
			if i == e || text[i] == '/' || text[i] == '.' {
				if a > s || i < e { // a proper segment, not the whole token again
					if i-a >= 12 {
						within(a, i)
					}
				}
				a = i + 1
			}
		}
	}
	for _, loc := range locs {
		s, e := loc[0], loc[1]
		segments(s, e)
		// in raw JSON a key at the start of a line follows an escape: "\nKEY", "\tKEY", "'KEY"; the escape's letters
		// are part of the token and the key starts after them
		if s > 0 && text[s-1] == '\\' {
			skip := 1
			if text[s] == 'u' {
				skip = 5
			}
			if s+skip < e {
				segments(s+skip, e)
			}
		}
	}
	return out
}

// olderKeysFell is the number of keys the guard searched the bounded way (OlderKeysNotice), 0 when none.
func (g *guard) olderKeysFell() int { return int(g.slowFell.Load()) }

// taggedKeysFell is the number of keys with a current tag the guard searched main's way past ownFastBudget
// (LargeTextNotice), 0 when none.
func (g *guard) taggedKeysFell() int { return int(g.fastFell.Load()) }

// findings are every credential in text, own keys first at a tie, never overlapping, and whether
// text was longer than what the generic rules checked.
//
// The generic rules read the first maxScan bytes and a little past them (scanWindow), so a credential that
// crosses the bound is reported whole: it is alerted on and, when that applies, refused. The developer's own keys
// are looked for in the WHOLE text (guard.own, bounded per hook by ownFastBudget and ownSlowBudget, main's search
// past them): a registered key past maxScan is refused and alerted on too (Argus finding I-5, 27 Nov 2026: a prompt
// with the key after 1.1-4.1 MB of filler went to the model with no alert, while the record redacted it). Matches
// past the window can lie beyond scanWindow(text): a caller that excerpts from the window must skip them.
func (g *guard) findings(text string) ([]redact.Match, bool) {
	w := scanWindow(text)
	return withOwn(redact.Scan(w), g.own(text)), len(text) > maxScan
}

// withOwn merges the generic rules' spans and the own keys' into one span set that never overlaps,
// so every byte either covers stays covered. Spans that overlap, directly or through each other, form
// one run; a run that holds any part of an own key is the developer's key, whatever wraps it ("Bearer
// <own key>.<rest>", an own key ending in "password=" whose value runs on): the whole run is reported
// as own keys, one span per own key in it, so each key is named once and no part of the run is
// reported under a generic rule. A run with no own key is the generic span alone, kept as it is.
//
// Both inputs are sorted and never overlap (MergeSpans ends redact.Scan and guard.own), so one walk
// over them in step is linear.
func withOwn(generic, own []redact.Match) []redact.Match {
	if len(own) == 0 {
		return generic
	}
	out := make([]redact.Match, 0, len(generic)+len(own))
	gi, oi := 0, 0
	for gi < len(generic) || oi < len(own) {
		// the run starts with whichever span starts first, and takes every span that starts before it ends
		start, end := 0, 0
		first := oi >= len(own) || gi < len(generic) && generic[gi].Start < own[oi].Start
		if first {
			start, end = generic[gi].Start, generic[gi].End
		} else {
			start, end = own[oi].Start, own[oi].End
		}
		g0, o0 := gi, oi
	run:
		for {
			switch {
			case gi < len(generic) && generic[gi].Start < end:
				end = max(end, generic[gi].End)
				gi++
			case oi < len(own) && own[oi].Start < end:
				end = max(end, own[oi].End)
				oi++
			default:
				break run
			}
		}
		if oi == o0 {
			out = append(out, generic[g0:gi]...)
			continue
		}
		// one span per own key in the run: from where the last ended (the run's start for the first) to
		// where the next own key starts (the run's end for the last)
		from := start
		for k := o0; k < oi; k++ {
			to := end
			if k+1 < oi {
				to = own[k+1].Start
			}
			m := own[k]
			m.Start, m.End = from, to
			out = append(out, m)
			from = to
		}
	}
	return out
}

// scanAhead is how far past maxScan findings reads, so a credential that starts before the bound is
// seen whole.
const scanAhead = 4096

// scanWindow is what findings reads of text: the first maxScan bytes and scanAhead more, ending on a
// rune boundary. Alert excerpts are taken from it, so they never reach text that was not read.
func scanWindow(text string) string {
	if len(text) <= maxScan+scanAhead {
		return text
	}
	end := maxScan + scanAhead
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}

// redacted is the WHOLE text with the developer's own keys and every generic credential redacted from
// ONE merged span set (withOwn) per pass, before any cut, so no part of a key or credential can
// survive a cut. Nothing here is cut at maxScan: a cut before redacting is what used to leave the
// first part of a key or credential that crossed it.
//
// One merged set, not two passes: hiding the own keys first broke a generic credential around one ("Bearer <own
// key>.<rest>") and left its rest in the clear; redacting the generic rules again over the result renamed markers
// (AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id] became secret-assignment). The markers the kit wrote keep their names
// by the same rule as redact.Redact's (redact.BesideMarkers, with own-key:<a registered label> kept too), and the pass
// repeats until the text stops changing (redact.Settle), so redacted(redacted(x)) == redacted(x): an own key glued to a
// neighbour that only a pass made a marker is found by the next pass, not by a second call (the checks of #26, P4). A
// text with none of the keys gets exactly what redact.Redact gives, except where it holds [REDACTED:own-key:<a
// registered label>]: the guard keeps that marker as the kit's own and redacts only what lies beside it by
// BesideMarkers' rule, while redact.Redact, which does not know the labels, reads it as text (so
// redact.Redact(redacted(x)) can differ from redacted(x) there; #31's check, N4).
func (g *guard) redacted(text string) string { return redact.Settle(text, g.redactOnce) }

func (g *guard) redactOnce(text string) string {
	ms := withOwn(redact.Scan(text), g.own(text))
	return writeMarkers(text, redact.BesideMarkers(text, ms, g.kept))
}

// writeMarkers replaces each span with [REDACTED:<rule>]; an own key reads [REDACTED:own-key],
// never its label, and own-key spans that touch read as one marker.
func writeMarkers(text string, ms []redact.Match) string {
	var b strings.Builder
	pos, lastOwn := 0, false
	for _, m := range ms {
		_, own := isOwn(m)
		if own && lastOwn && m.Start == pos {
			// the next own key of one run ("Bearer <key A>.<key B>"): one credential, one marker; the
			// alerts still name each key
			pos = m.End
			continue
		}
		b.WriteString(text[pos:m.Start])
		rule := m.RuleID
		if own {
			rule = OwnKeyRule
		}
		b.WriteString("[REDACTED:" + rule + "]")
		pos, lastOwn = m.End, own
	}
	b.WriteString(text[pos:])
	return b.String()
}

// hide is redacted for a text that holds an own key, and the text unchanged otherwise: for text the
// generic rules redacted when it was written (the record, rendered by the dashboard; the verdict), so
// only a key registered since then needs looking for. The markers already in the text keep their
// names: a generic match over one (the value of AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id] reads
// as a secret-assignment) redacts only what lies beside the marker, by redact.BesideMarkers' rule. Only a marker
// the kit writes counts as one: [REDACTED:<rule id>], [REDACTED:own-key] and [REDACTED:own-key:<a registered
// label>]. Anything else in brackets is text like any other, so "token=[REDACTED:<a raw key>]" is redacted.
func (g *guard) hide(text string) string {
	if g == nil || len(g.keys) == 0 {
		return text
	}
	own := g.own(text)
	if len(own) == 0 {
		return text
	}
	// the first pass with the own keys already found, then redacted's passes until nothing changes
	first := writeMarkers(text, redact.BesideMarkers(text, withOwn(redact.Scan(text), own), g.kept))
	return redact.Settle(first, g.redactOnce)
}

// rehide is hide for a text that may also hold a raw credential and no own key: a text the kit stored with the keys
// it knew then (a pause reason, which an older kit stored as typed). It is redacted: own keys and every credential in
// one merged set, the kit's markers already in it keeping their names.
func (g *guard) rehide(text string) string { return g.redacted(text) }

// kept is the markers the kit writes, for redact.BesideMarkers: a rule's id or own-key bare (redact.KitMarker), or
// own-key with a label the developer registered.
func (g *guard) kept(id, label string) bool {
	if label == "" {
		return redact.KitMarker(id, label)
	}
	return id == OwnKeyRule && g.hasLabel(label)
}

func (g *guard) hasLabel(label string) bool {
	if g == nil {
		return false
	}
	for _, k := range g.keys {
		if k.Label == label {
			return true
		}
	}
	return false
}

// HideOwnKeys returns hide: what replaces the developer's registered keys in a text with
// [REDACTED:own-key], and, in a text that holds one, every generic credential in the same pass, for
// output that was already redacted with the generic rules (the record, the verdict). The error says
// the keys could not be read, so they are not hidden.
func HideOwnKeys(s Store) (func(string) string, error) {
	g := loadGuard(s)
	return g.hide, g.keysErr
}

// Redactor returns redacted: the developer's own keys and every generic credential, in one pass, for
// text no rule has seen yet (a panic's message). The error says the keys could not be read, so only
// the generic rules apply.
func Redactor(s Store) (func(string) string, error) {
	g := loadGuard(s)
	return g.redacted, g.keysErr
}

// line is a one-line summary of s: redacted whole in one pass, then cut to summaryText runes.
func (g *guard) line(s string) string { return cutLine(g.redacted(s), summaryText) }

// text is line for free text, by the text mode: short, the first 200 characters; full, the whole text up to
// FullTextRunes; hash, the sha256 of the text exactly as Claude Code sent it, never the text (for a prompt this is
// the sha256_whole of its manifest). The own keys are hidden and every credential redacted before any cut, so a
// secret is gone wherever it sits in the text.
func (g *guard) text(s string) string {
	switch g.cfg.TextMode() {
	case ModeHash:
		return TextHash(s)
	case ModeFull:
		return cutLine(g.redacted(s), FullTextRunes)
	}
	return g.line(s)
}

// summaryRunes is the longest summary the entries of this home may hold (see summary).
func (g *guard) summaryRunes() int {
	if g.cfg.TextMode() == ModeFull {
		return fullEntryRunes
	}
	return maxSummary
}

// TextHash is how a hashed text reads in a summary: "sha256:<hex>" of its bytes.
func TextHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (g *guard) kvText(k, v string) string {
	if v == "" {
		return ""
	}
	return " " + k + "=" + g.text(v)
}

func (g *guard) kv(k, v string) string {
	if v == "" {
		return ""
	}
	return " " + k + "=" + g.line(v)
}

func isOwn(m redact.Match) (string, bool) {
	if strings.HasPrefix(m.RuleID, OwnKeyRule+":") {
		return strings.TrimPrefix(m.RuleID, OwnKeyRule+":"), true
	}
	return "", false
}

// ---------- alerts ----------

// Alert is one credential seen in a prompt, a tool input or a tool result. A later line with the
// same alert_id and changed_at set changes its status; the first line is never edited.
type Alert struct {
	AlertID         string     `json:"alert_id"`
	SessionID       string     `json:"session_id,omitempty"`
	Sequence        int64      `json:"sequence"`
	Source          string     `json:"source,omitempty"` // prompt | tool_input | tool_result
	ToolName        string     `json:"tool_name,omitempty"`
	RuleID          string     `json:"rule_id,omitempty"`
	RuleVersion     int        `json:"rule_version,omitempty"`
	Severity        string     `json:"severity,omitempty"`
	ExcerptRedacted string     `json:"excerpt_redacted,omitempty"`
	FingerprintName string     `json:"fingerprint_name,omitempty"` // the own key's label, never its value
	Status          string     `json:"status"`                     // open | acknowledged | false_positive
	OpenedAt        time.Time  `json:"opened_at"`
	ChangedAt       *time.Time `json:"changed_at,omitempty"` // set only on a status line
	Blocked         bool       `json:"blocked"`              // the prompt or tool call was refused
}

func alertsPath(s Store) string { return filepath.Join(s.Dir, "alerts.jsonl") }

func appendAlerts(s Store, as []Alert) error {
	if len(as) == 0 {
		return nil
	}
	if err := safefile.Home(s.Dir); err != nil {
		return err
	}
	unlock, err := lock(filepath.Join(s.Dir, "alerts.lock"), lockWait, 5*time.Second)
	if err != nil {
		return err
	}
	defer unlock()
	var b []byte
	for _, a := range as {
		line, err := json.Marshal(a)
		if err != nil {
			return err
		}
		b = append(append(b, line...), '\n')
	}
	return appendFile(alertsPath(s), b)
}

// Alerts reads alerts.jsonl, each alert with its latest status, oldest first.
func Alerts(s Store) ([]Alert, error) {
	b, err := os.ReadFile(alertsPath(s))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var order []string
	by := map[string]*Alert{}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var a Alert
		if json.Unmarshal([]byte(ln), &a) != nil || a.AlertID == "" {
			continue
		}
		if a.ChangedAt != nil {
			if x := by[a.AlertID]; x != nil {
				x.Status, x.ChangedAt = a.Status, a.ChangedAt
			}
			continue
		}
		if by[a.AlertID] == nil {
			c := a
			by[a.AlertID] = &c
			order = append(order, a.AlertID)
		}
	}
	out := make([]Alert, 0, len(order))
	for _, id := range order {
		out = append(out, *by[id])
	}
	return out, nil
}

// AlertGroup is one credential seen once or more in one session: the alerts with the same session,
// rule (and own key) and redacted excerpt. Seen again, it is the same text read again, as a file
// read twice or a command output shown again (product decision, 23 Nov 2026: most of the alerts were such
// re-reads), so it is one alert with a count, not a new one. An alert with no excerpt (the hash
// text mode keeps none) is a group of its own: nothing shows it is the same text. Every occurrence
// stays in alerts.jsonl; the grouping is only how they are read.
type AlertGroup struct {
	Alert          // the first occurrence: its id names the group; Status, ChangedAt and Blocked are the group's
	Last  Alert    // the latest occurrence, whose event the group links to
	Count int      // occurrences
	IDs   []string // every occurrence's alert id, oldest first
}

// groupKey is what makes two alerts the same credential seen again. The excerpt carries the
// text around the match with every credential in it redacted, never the value, so two different
// values in the same surrounding text of the same session would share a group; the count and the
// latest event still show each was seen.
func groupKey(a Alert) string {
	if a.ExcerptRedacted == "" {
		return "\x00id\x00" + a.AlertID
	}
	return a.SessionID + "\x00" + a.RuleID + "\x00" + a.FingerprintName + "\x00" + a.ExcerptRedacted
}

// GroupAlerts groups alerts, as Alerts returns them (oldest first), in the order of each group's
// first occurrence. A group's status is the latest status any of its alerts was given, so a
// person's ack or fp also covers the same text seen again after it; with none given it is open. It
// is blocked when any occurrence was refused.
func GroupAlerts(as []Alert) []AlertGroup {
	var out []AlertGroup
	at := map[string]int{}
	for _, a := range as {
		k := groupKey(a)
		i, ok := at[k]
		if !ok {
			at[k] = len(out)
			g := AlertGroup{Alert: a, Last: a, Count: 1, IDs: []string{a.AlertID}}
			if a.ChangedAt == nil {
				g.Status = "open"
			}
			out = append(out, g)
			continue
		}
		g := &out[i]
		g.Count++
		g.IDs = append(g.IDs, a.AlertID)
		g.Last = a // file order is the order they were seen
		g.Blocked = g.Blocked || a.Blocked
		if a.ChangedAt != nil && (g.ChangedAt == nil || a.ChangedAt.After(*g.ChangedAt)) {
			g.Status, g.ChangedAt = a.Status, a.ChangedAt
		}
	}
	return out
}

// AlertGroups reads alerts.jsonl as groups (GroupAlerts).
func AlertGroups(s Store) ([]AlertGroup, error) {
	as, err := Alerts(s)
	return GroupAlerts(as), err
}

// SetAlertStatus records a new status (acknowledged, false_positive or open) for the one alert
// group with an occurrence whose id starts with prefix: a new line for each occurrence, never an
// edit, so every alert of the group carries it, also for a reader that does not group.
func SetAlertStatus(s Store, prefix, status string, now time.Time) (AlertGroup, error) {
	if status != "acknowledged" && status != "false_positive" && status != "open" {
		return AlertGroup{}, fmt.Errorf("unknown status %q", status)
	}
	gs, err := AlertGroups(s)
	if err != nil {
		return AlertGroup{}, err
	}
	var hit []int
	for i, g := range gs {
		for _, id := range g.IDs {
			if prefix != "" && strings.HasPrefix(id, prefix) {
				hit = append(hit, i)
				break
			}
		}
	}
	switch len(hit) {
	case 0:
		return AlertGroup{}, fmt.Errorf("no alert starts with %q", prefix)
	case 1:
	default:
		return AlertGroup{}, fmt.Errorf("%d alerts start with %q: give more of the id", len(hit), prefix)
	}
	g := gs[hit[0]]
	t := now.UTC()
	lines := make([]Alert, 0, len(g.IDs))
	for _, id := range g.IDs {
		lines = append(lines, Alert{AlertID: id, Status: status, OpenedAt: g.OpenedAt, ChangedAt: &t})
	}
	if err := setStatus(s, g, status, t, lines); err != nil {
		return AlertGroup{}, err
	}
	g.Status, g.ChangedAt = status, &t
	return g, nil
}

// excerpt is the alert's context: the match and its surroundings with every credential in the
// window redacted, on one line.
// excerptContext is how many bytes an alert excerpt shows on each side of the credential.
const excerptContext = 40

// dropLastWord is x without its last white-space separated word.
func dropLastWord(x string) string {
	x = strings.TrimRight(x, " ")
	if i := strings.LastIndex(x, " "); i >= 0 {
		return x[:i]
	}
	return ""
}

func excerpt(text string, ms []redact.Match, m redact.Match) string {
	x := redact.ExcerptOf(text, ms, m, excerptContext)
	x = strings.Join(strings.Fields(x), " ")
	if utf8.RuneCountInString(x) > summaryText {
		x = string([]rune(x)[:summaryText]) + "…"
	}
	return x
}

// ---------- the pause ----------

type pauseState struct {
	PausedAt time.Time `json:"paused_at"`
	PausedBy string    `json:"paused_by"` // always "person"
	Reason   string    `json:"reason,omitempty"`
}

func pausedPath(s Store, session string) string {
	return filepath.Join(s.sessions(), fileKey(session)+".paused")
}

func pausedState(s Store, session string) (*pauseState, error) {
	b, err := os.ReadFile(pausedPath(s, session))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p pauseState
	if json.Unmarshal(b, &p) != nil {
		// A pause file that cannot be read is still a pause: refuse rather than resume on its own.
		p = pauseState{PausedBy: "person", Reason: "the pause file is unreadable"}
	}
	return &p, nil
}

// Pause marks the session paused by a person and records it as a pause entry. Every tool call of
// the session is refused until Resume; nothing resumes on its own.
func Pause(s Store, session, reason string, now time.Time) error {
	if err := s.ensure(); err != nil {
		return err
	}
	// The reason goes to disk (the paused file, the record) and to the agent: the developer's own keys and every
	// generic credential in it are redacted first (guard.redacted: one merged span set per pass, to the fixpoint).
	p := pauseState{PausedAt: now.UTC(), PausedBy: "person", Reason: loadGuard(s).redacted(strings.TrimSpace(reason))}
	b, _ := json.Marshal(p)
	if err := writeAtomic(pausedPath(s, session), append(b, '\n')); err != nil {
		return err
	}
	e := record.Entry{Agent: Agent, SessionID: session, Kind: record.KindPause, TSAgent: now.UTC(),
		Summary: summary("paused_by=person" + kv("from", s.from()) + kv("reason", p.Reason))}
	return s.Append(session, []record.Entry{e}, nil)
}

// Resume lifts a person's pause and records it as a resume entry; false when the session was not
// paused.
func Resume(s Store, session string, now time.Time) (bool, error) {
	p, err := pauseInForce(s, session)
	if err != nil {
		return false, err
	}
	if p == nil {
		return false, nil
	}
	if err := os.Remove(pausedPath(s, session)); err != nil && !errors.Is(err, os.ErrNotExist) { // gone: the record holds it
		return false, err
	}
	e := record.Entry{Agent: Agent, SessionID: session, Kind: record.KindResume, TSAgent: now.UTC(),
		Summary: summary("resumed_by=person" + kv("from", s.from()) + kv("paused_at", p.PausedAt.Format(time.RFC3339)))}
	return true, s.Append(session, []record.Entry{e}, nil)
}

// Paused reports whether a person has paused the session.
func Paused(s Store, session string) bool {
	p, err := pauseInForce(s, session)
	return err == nil && p != nil
}

// pauseInForce is the session's pause. A pause file that is there and cannot be opened is a pause too. The error is a
// folder that cannot be looked into: whether the session is paused is not known then, and resuming cannot help.
func pauseInForce(s Store, session string) (*pauseState, error) {
	if err := s.closed(pausedPath(s, session)); err != nil {
		return nil, err
	}
	p, err := pausedState(s, session)
	if err != nil {
		return &pauseState{PausedBy: "person", Reason: "the pause file cannot be read"}, nil
	}
	if p == nil {
		return heldInRecord(s, session) // onlyaperson.go
	}
	return p, nil
}

// ---------- the answer to Claude Code ----------

// refusal is what a blocking hook prints so Claude Code refuses the prompt or the tool call: the
// documented hook output for UserPromptSubmit and PreToolUse.
func refusal(event, reason string) []byte {
	var v any
	switch event {
	case "UserPromptSubmit":
		v = map[string]any{"decision": "block", "reason": reason}
	case "PreToolUse":
		v = map[string]any{"hookSpecificOutput": map[string]any{
			"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": reason}}
	default:
		return nil
	}
	b, _ := json.Marshal(v)
	return append(b, '\n')
}

func quoteList(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = `"` + x + `"`
	}
	return strings.Join(q, ", ")
}

func uniq(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// refuseReason says why a prompt or tool call is refused. It names the rule and the label, never
// the value, and says where the text still is.
func refuseReason(event, tool string, ownLabels, rules []string) string {
	what := "This prompt was not sent"
	where := "Its text is still in Claude Code's own transcript on disk."
	fix := "Remove it and send again."
	if event == "PreToolUse" {
		what = "This " + tool + " call was refused"
		where = "The call's input is still in Claude Code's own transcript on disk."
		fix = "Pass the key through an environment variable, not its value."
	}
	if len(ownLabels) > 0 {
		return fmt.Sprintf("onedroid: %s: it carries your registered key %s (rule %s). %s %s",
			what, quoteList(uniq(ownLabels)), OwnKeyRule, fix, where)
	}
	return fmt.Sprintf("onedroid: %s: it carries what looks like a credential (rule %s), and blocking of every credential pattern is on (`onedroid block --all off` turns it off). %s %s",
		what, strings.Join(uniq(rules), ", "), fix, where)
}

// The reason is redacted again with the keys known now: a .paused file an older kit wrote holds the reason as typed,
// and a key registered after the pause is not hidden in it.
func pauseReason(g *guard, session string, p *pauseState) string {
	id := session
	if len(id) > 8 {
		id = id[:8]
	}
	why := ""
	if p.Reason != "" {
		why = " (reason: " + cutLine(g.rehide(p.Reason), summaryText) + ")"
	}
	return fmt.Sprintf("onedroid: a person paused this session%s. Every tool call is refused until they run `onedroid resume %s`. Nothing resumes on its own.", why, id)
}
