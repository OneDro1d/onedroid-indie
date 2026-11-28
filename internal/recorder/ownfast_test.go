// SPDX-License-Identifier: Apache-2.0

package recorder

// guard.own's cost (#31's check, F1): own() hashed a window of every distinct registered key length at every offset
// of every token run, so it cost (token bytes) x (sum of the distinct key lengths), and a hook calls it several times
// on the same text: 20 keys and a 1 MB base64 final message ran a Stop hook past Claude Code's 60 s hook timeout.
// Now one HMAC of a key's first ownPrefixLen characters per offset, a full HMAC only where that tag matches, and the
// result kept for the last few texts. These tests count the HMACs, check that it finds exactly what the old search
// found (ownBefore, a copy of it, is the oracle), and that a key registered before the prefix tag is still found and
// is reported as one to add again. Every key here is made up, and no message prints one whole.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/redact"
)

// ownBefore is guard.own as it was at 3c1bec0, kept whole as the oracle: every stretch of every token run that has a
// registered key's length is hashed and compared.
func ownBefore(g *guard, text string) []redact.Match {
	if g == nil || len(g.keys) == 0 {
		return nil
	}
	type want struct {
		label string
		mac   []byte
	}
	byLen := map[int][]want{}
	var lens []int
	for _, k := range g.keys {
		w, err := hex.DecodeString(k.MAC)
		if err != nil {
			continue
		}
		if _, ok := byLen[k.Len]; !ok {
			lens = append(lens, k.Len)
		}
		byLen[k.Len] = append(byLen[k.Len], want{k.Label, w})
	}
	sort.Ints(lens)
	h := hmac.New(sha256.New, g.salt)
	var sum []byte
	var out []redact.Match
	tb := []byte(text)
	for _, loc := range reToken.FindAllStringIndex(text, -1) {
		s, e := loc[0], loc[1]
		for _, n := range lens {
			for i := s; i+n <= e; i++ {
				h.Reset()
				h.Write(tb[i : i+n])
				sum = h.Sum(sum[:0])
				for _, w := range byLen[n] {
					if hmac.Equal(sum, w.mac) {
						out = append(out, redact.Match{RuleID: OwnKeyRule + ":" + w.label, RuleVersion: 1, Severity: "critical", Start: i, End: i + n})
						break
					}
				}
			}
		}
	}
	return redact.MergeSpans(out)
}

const ofB64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

func ofRand(r *rand.Rand, n int, alphabet string) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = alphabet[r.Intn(len(alphabet))]
	}
	return string(b)
}

// ofMask shows a key's first and last 3 characters only.
func ofMask(k string) string {
	if len(k) <= 8 {
		return "<" + fmt.Sprint(len(k)) + ">"
	}
	return k[:3] + "…<" + fmt.Sprint(len(k)) + ">…" + k[len(k)-3:]
}

type ofKey struct{ label, key string }

// ofGuard registers keys with AddKey and loads the guard a hook would.
func ofGuard(t *testing.T, keys []ofKey) (*guard, Store) {
	t.Helper()
	s := store(t)
	for _, k := range keys {
		if err := AddKey(s, k.label, k.key, time.Now()); err != nil {
			t.Fatalf("AddKey(%s, %s): %v", k.label, ofMask(k.key), err)
		}
	}
	return loadGuard(s), s
}

// ofHits is how many full checks a prefix tag can call for in text: for every offset, the distinct lengths of the
// keys whose first ownPrefixLen characters are there and that fit in the text from it (text is one token run).
func ofHits(text string, keys []ofKey) int {
	hits := 0
	for i := 0; i+12 <= len(text); i++ {
		lens := map[int]bool{}
		for _, k := range keys {
			if text[i:i+12] == k.key[:12] && i+len(k.key) <= len(text) {
				lens[len(k.key)] = true
			}
		}
		hits += len(lens)
	}
	return hits
}

// ofTagHits is how many full checks the stored tags call for in text (one token run): for every offset, the distinct
// lengths of the keys whose stored tag is the tag of the 12 characters there and that fit from it. falseHits is how
// many of those lengths no key whose first 12 characters are there accounts for: a false hit, other characters with
// the same tag (one per key per 2^(tag bits) offsets).
func ofTagHits(g *guard, text string, keys []ofKey) (all, falseHits int) {
	byLabel := map[string]string{}
	for _, k := range keys {
		byLabel[k.label] = k.key
	}
	for i := 0; i+12 <= len(text); i++ {
		m := hmac.New(sha256.New, g.salt)
		m.Write([]byte("own-key-prefix\x00" + text[i:i+12]))
		sum := m.Sum(nil)
		lens, trueLens := map[int]bool{}, map[int]bool{}
		for _, k := range g.keys {
			tag, err := hex.DecodeString(k.Prefix)
			if err != nil || len(tag) == 0 || !hmac.Equal(sum[:len(tag)], tag) || i+k.Len > len(text) {
				continue
			}
			lens[k.Len] = true
			if text[i:i+12] == byLabel[k.Label][:12] {
				trueLens[k.Len] = true
			}
		}
		all += len(lens)
		for n := range lens {
			if !trueLens[n] {
				falseHits++
			}
		}
	}
	return all, falseHits
}

// The count: own() on a text of N token bytes computes at most N HMACs plus one per tag hit, for 1 key and for 21
// keys of 21 distinct lengths (12..31 and 512). The old search computed about N x (sum of the distinct lengths) / ...
// one per length per offset: 21 keys, N x 21. A tag hit is true (the key's first 12 characters are there) or false
// (other characters with the same tag: one per key per 2^(tag bits) offsets); the false ones cost under 1% of the
// tag HMACs.
func TestOwnHashesAtMostOnePerByteAndPrefixHit(t *testing.T) {
	r := rand.New(rand.NewSource(3101))
	var many []ofKey
	for n := 12; n <= 31; n++ {
		many = append(many, ofKey{fmt.Sprintf("k%02d", n), ofRand(r, n, ofB64)})
	}
	many = append(many, ofKey{"k512", ofRand(r, 512, ofB64)})
	for _, keys := range [][]ofKey{many[:1], many} {
		g, _ := ofGuard(t, keys)
		const n = 64 << 10
		b := []byte(ofRand(r, n, ofB64))
		// plant every key a few times, and the first 12 characters of each a few more (a prefix hit, no key)
		for j, k := range keys {
			for c := 0; c < 3; c++ {
				at := r.Intn(n - len(k.key))
				copy(b[at:], k.key)
			}
			at := (j*997 + 13) % (n - 20)
			copy(b[at:], k.key[:12])
		}
		text := string(b)
		hits, falseHits := ofTagHits(g, text, keys)
		if trueHits := ofHits(text, keys); hits-falseHits != trueHits {
			t.Errorf("%d keys: %d tag hits less %d false ones is not the %d true prefix hits", len(keys), hits, falseHits, trueHits)
		}
		before := ownHashes.Load()
		got := g.own(text)
		count := ownHashes.Load() - before
		if count > int64(n+hits) || count < int64(n-11) {
			t.Errorf("%d keys: own() on %d token bytes computed %d HMACs, want between %d and N + tag hits = %d + %d = %d",
				len(keys), n, count, n-11, n, hits, n+hits)
		}
		// the cost side of a short tag: the false hits' full HMACs are under 1% of the tag HMACs
		if 100*falseHits >= n {
			t.Errorf("%d keys: %d false tag hits on %d offsets: 1%% or more", len(keys), falseHits, n)
		}
		t.Logf("%2d keys: %d tag hits, %d of them false", len(keys), hits, falseHits)
		if want := ownBefore(g, text); !reflect.DeepEqual(got, want) {
			t.Errorf("%d keys: own() found %d matches, the old search %d", len(keys), len(got), len(want))
		}
		if len(got) == 0 {
			t.Errorf("%d keys: nothing found in a text that holds every key", len(keys))
		}
		t.Logf("%2d keys, N=%d token bytes: %d HMACs (N + %d tag hits = %d), %d matches", len(keys), n, count, hits, n+hits, len(got))
	}
}

// The memo: a hook redacts the same text several times through one guard; own() computes it once.
func TestOwnComputesASameTextOnce(t *testing.T) {
	r := rand.New(rand.NewSource(3102))
	keys := []ofKey{{"a", ofRand(r, 20, ofB64)}, {"b", ofRand(r, 40, ofB64)}}
	g, _ := ofGuard(t, keys)
	text := "x " + ofRand(r, 20000, ofB64) + keys[1].key + ofRand(r, 300, ofB64) + " " + keys[0].key + " y"
	first := g.own(text)
	c1 := ownHashes.Load()
	second := g.own(text)
	third := g.own(strings.Clone(text)) // equal text, another string
	if c := ownHashes.Load(); c != c1 {
		t.Errorf("three calls on one text computed %d more HMACs after the first, want 0", c-c1)
	}
	if len(first) != 2 || !reflect.DeepEqual(first, second) || !reflect.DeepEqual(first, third) {
		t.Errorf("own() gave %d / %d / %d matches on the same text, want 2 each time", len(first), len(second), len(third))
	}
	// a caller changing what it got does not change what the next call gets
	if len(second) > 0 {
		second[0].Start, second[0].RuleID = -1, "changed"
	}
	if again := g.own(text); !reflect.DeepEqual(again, first) {
		t.Errorf("changing a result changed the next: %+v", again)
	}
}

// ofPlant is one piece of a generated text: a key whole, in a context, or a near miss of one.
func ofPlant(r *rand.Rand, k string) string {
	tok := func(n int) string { return ofRand(r, n, ofB64+"_-.~=") }
	switch r.Intn(16) {
	case 0:
		return k // whole
	case 1:
		return tok(1+r.Intn(20)) + k // glued after token characters
	case 2:
		return k + tok(1+r.Intn(20)) // glued before them
	case 3:
		return tok(1+r.Intn(9)) + k + tok(1+r.Intn(9))
	case 4:
		return "https://h.example/a/" + k + "/x?q=" + tok(5)
	case 5:
		return "/home/u/" + k + ".txt"
	case 6:
		return "KEY=" + k
	case 7:
		return `\n` + k + `\t`
	case 8:
		return "Bearer " + k + "." + tok(10)
	case 9:
		return k[:12] + tok(len(k)-12) // the prefix, then something else: not the key
	case 10:
		return k[:len(k)-1] // cut short
	case 11:
		b := []byte(k) // one character changed past the prefix
		i := 12 + r.Intn(len(k)-12+1)
		if i >= len(k) {
			i = len(k) - 1
		}
		if b[i] == 'Q' {
			b[i] = 'R'
		} else {
			b[i] = 'Q'
		}
		return string(b)
	case 12:
		return k + k // twice, glued
	case 13:
		return k[:12] + k // the prefix, then the key
	case 14:
		return "x=" + k + "&y=" + tok(12)
	}
	return tok(r.Intn(40)) + k // at a run's end
}

var ofSeps = []string{" ", "\n", `"`, ",", ":", "@", "[", "]", "é", "\t", "", "", "-", "/", ".", "="}

func ofText(r *rand.Rand, keys []ofKey) string {
	var b strings.Builder
	for j, n := 0, 1+r.Intn(8); j < n; j++ {
		if j > 0 {
			b.WriteString(ofSeps[r.Intn(len(ofSeps))])
		}
		switch r.Intn(3) {
		case 0:
			b.WriteString(ofRand(r, r.Intn(60), ofB64+"_-.~="))
		default:
			b.WriteString(ofPlant(r, keys[r.Intn(len(keys))].key))
		}
	}
	return b.String()
}

// ofKeys: 12 and 512 characters, three sharing one 12-character prefix (two of one length), keys holding '/', '.',
// '~', '=', one that repeats itself, and two labels with the same value.
func ofKeys(r *rand.Rand) []ofKey {
	shared := ofRand(r, 12, ofB64)
	dup := ofRand(r, 24, ofB64)
	return []ofKey{
		{"k12", ofRand(r, 12, ofB64)},
		{"k512", ofRand(r, 512, ofB64)},
		{"share-20a", shared + ofRand(r, 8, ofB64)},
		{"share-20b", shared + ofRand(r, 8, ofB64)},
		{"share-33", shared + ofRand(r, 21, ofB64)},
		{"slash", "Zq7+Lm2/Xv9=" + ofRand(r, 10, ofB64)},
		{"dotted", "tok.Zq7Lm2Xv." + ofRand(r, 8, ofB64)},
		{"tilde", "~" + ofRand(r, 15, ofB64) + "~"},
		{"periodic", strings.Repeat("ab", 8)},
		{"dup-a", dup},
		{"dup-b", dup},
	}
}

// ofStripPrefix rewrites keys.json as a kit before the prefix tag wrote it: no "prefix" for the labels named.
func ofStripPrefix(t *testing.T, s Store, labels ...string) {
	t.Helper()
	b, err := os.ReadFile(keysPath(s))
	if err != nil {
		t.Fatal(err)
	}
	var kf map[string]any
	if err := json.Unmarshal(b, &kf); err != nil {
		t.Fatal(err)
	}
	for _, k := range kf["keys"].([]any) {
		m := k.(map[string]any)
		for _, l := range labels {
			if m["label"] == l {
				delete(m, "prefix")
			}
		}
	}
	b, _ = json.Marshal(kf)
	if err := os.WriteFile(keysPath(s), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// The equivalence: on generated texts, own() returns exactly the matches the old search returns, with every key
// registered now, and with some registered before the prefix tag (the legacy check), through one guard (so the memo
// is crossed by every text), each text twice.
func TestOwnFindsExactlyWhatTheOldSearchFound(t *testing.T) {
	r := rand.New(rand.NewSource(3103))
	keys := ofKeys(r)
	// the keys whose stored tag is not the current one: none; some with no tag; and (#31's round-2 check, F2) some
	// with each other shape a keys.json can hold, by tsShapes' names (tagshape31r2_test.go)
	for _, legacy := range []map[string]string{nil,
		{"k12": "none", "share-20b": "none", "dup-a": "none", "periodic": "none"},
		{"k12": "8-hex-32-bit", "share-20b": "64-hex-f00ab78", "dup-a": "malformed", "periodic": "empty",
			"slash": "6-hex", "tilde": "current-upper-case", "k512": "non-hex-4", "dotted": "non-hex-8", "share-33": "odd-hex"},
	} {
		_, s := ofGuard(t, keys)
		prefixes := map[string]string{}
		for _, k := range keys {
			if name, ok := legacy[k.label]; ok {
				for _, sh := range tsShapes {
					if sh.name == name {
						prefixes[k.label] = sh.make(tsTag(t, s, k.key))
					}
				}
			}
		}
		if len(prefixes) != len(legacy) {
			t.Fatalf("legacy %v: a shape name is not one of tsShapes", legacy)
		}
		tsSetPrefix(t, s, prefixes)
		g := loadGuard(s)
		bad, found := 0, 0
		const n = 2000
		for i := 0; i < n; i++ {
			x := ofText(r, keys)
			if i%2 == 0 { // long enough for the memo (ownMemoMin), so texts that differ pass through it in turn
				x += " " + ofRand(r, 1100, ofB64) + ofSeps[r.Intn(len(ofSeps))] + ofPlant(r, keys[r.Intn(len(keys))].key)
			}
			want := ownBefore(g, x)
			// the slow search's budget is per guard, so per hook (#31's round-3 check, F1), and this guard reads far
			// more than a hook: it is given back before each text, so what is compared is the search under the budget
			// (the memo is kept, and still crossed by every text)
			g.slowWork.Store(0)
			g.slowOver.Store(false)
			for pass := 0; pass < 2; pass++ {
				if got := g.own(x); !reflect.DeepEqual(got, want) {
					if bad++; bad <= 3 {
						t.Errorf("legacy %v, pass %d, text %d (%d bytes): own() = %d matches %v, the old search %d %v",
							legacy, pass, i, len(x), len(got), ofSpans(got), len(want), ofSpans(want))
					}
				}
			}
			found += len(want)
		}
		if bad > 0 {
			t.Errorf("legacy %v: %d of %d calls differ from the old search", legacy, bad, 2*n)
		}
		if found < n/2 {
			t.Errorf("legacy %v: only %d matches in %d texts: the generator plants too few keys", legacy, found, n)
		}
		t.Logf("legacy %v: %d texts, %d matches, %d of %d calls unlike the old search", legacy, n, found, bad, 2*n)
	}
	// and the hand cases the old search was built for, every key in every context
	_, s := ofGuard(t, keys)
	ofStripPrefix(t, s, "k12")
	g := loadGuard(s)
	for _, k := range keys {
		for _, x := range []string{k.key, "a" + k.key, k.key + "a", "https://h.example/a/" + k.key + "/x", "KEY=" + k.key,
			`\n` + k.key, "AKIA" + k.key + "~", "mcp__" + k.key + "__tool", "/home/u/" + k.key + ".txt", "x " + k.key} {
			got, want := g.own(x), ownBefore(g, x)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s in %d bytes: own() = %v, old %v", k.label, len(x), ofSpans(got), ofSpans(want))
			}
			at := strings.Index(x, k.key)
			hit := false
			for _, m := range got {
				if m.Start <= at && at+len(k.key) <= m.End {
					hit = true
				}
			}
			if !hit {
				t.Errorf("%s (%s) not found in a %d-byte text", k.label, ofMask(k.key), len(x))
			}
		}
	}
}

func ofSpans(ms []redact.Match) []string {
	var out []string
	for _, m := range ms {
		out = append(out, fmt.Sprintf("%s[%d,%d)", m.RuleID, m.Start, m.End))
	}
	return out
}

// The stored tag: AddKey keeps the first 16 bits of HMAC(salt, "own-key-prefix\x00" + the first 12 characters) beside
// the full MAC, so a keys.json written by one version is read the same by another; never the value, nor a part of it.
// Only 16 bits (ownPrefixTagLen; #31's round-2 check, F1): what the tag bounds is what keys.json gives away.
func TestAddKeyStoresAPrefixTagNotTheValue(t *testing.T) {
	r := rand.New(rand.NewSource(3104))
	for _, k := range []string{ofRand(r, 12, ofB64), ofRand(r, 40, ofB64), ofRand(r, 512, ofB64)} {
		s := store(t)
		if err := AddKey(s, "k", k, time.Now()); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(keysPath(s))
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{k[:6], k[len(k)-6:]} {
			if strings.Contains(string(b), part) {
				t.Errorf("keys.json holds a part of the key %s", ofMask(k))
			}
		}
		var kf struct {
			Salt string `json:"salt"`
			Keys []struct {
				MAC    string `json:"mac"`
				Prefix string `json:"prefix"`
				Len    int    `json:"len"`
			} `json:"keys"`
		}
		if err := json.Unmarshal(b, &kf); err != nil || len(kf.Keys) != 1 {
			t.Fatalf("keys.json: %v, %d keys", err, len(kf.Keys))
		}
		salt, _ := hex.DecodeString(kf.Salt)
		wantMAC := hmac.New(sha256.New, salt)
		wantMAC.Write([]byte(k))
		wantTag := hmac.New(sha256.New, salt)
		wantTag.Write([]byte("own-key-prefix\x00" + k[:12]))
		if got := kf.Keys[0]; got.MAC != hex.EncodeToString(wantMAC.Sum(nil)) || got.Len != len(k) {
			t.Errorf("%d-character key: mac or len changed: len %d", len(k), got.Len)
		}
		if got := kf.Keys[0].Prefix; got != hex.EncodeToString(wantTag.Sum(nil)[:2]) {
			t.Errorf("%d-character key: prefix = %q, want the first 2 bytes of HMAC(salt, \"own-key-prefix\\x00\" + its first 12 characters)", len(k), got)
		}
	}
}

// A key registered before the prefix tag (a keys.json entry with no "prefix") is still found, whole and glued, by the
// old search for it alone, and is reported as one to add again; a key added now is not.
func TestOwnKeyWithoutPrefixIsFoundAndReported(t *testing.T) {
	r := rand.New(rand.NewSource(3105))
	old, now := ofRand(r, 28, ofB64), ofRand(r, 30, ofB64)
	s := store(t)
	salt := make([]byte, 32)
	r.Read(salt)
	m := hmac.New(sha256.New, salt)
	m.Write([]byte(old))
	// keys.json exactly as 3c1bec0's AddKey wrote it: label, mac, len, added_at
	legacy := fmt.Sprintf(`{"salt":%q,"keys":[{"label":"old-token","mac":%q,"len":%d,"added_at":"2026-11-01T10:00:00Z"}]}`,
		hex.EncodeToString(salt), hex.EncodeToString(m.Sum(nil)), len(old))
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keysPath(s), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AddKey(s, "new-token", now, time.Now()); err != nil {
		t.Fatal(err)
	}
	g := loadGuard(s)
	for _, x := range []string{old, "x " + old + " y", "abc" + old + "def", "https://h.example/" + old + "/x", "KEY=" + old, `\n` + old} {
		at := strings.Index(x, old)
		ms := g.own(x)
		if len(ms) != 1 || ms[0].Start != at || ms[0].End != at+len(old) || ms[0].RuleID != OwnKeyRule+":old-token" {
			t.Errorf("the key with no prefix tag in a %d-byte text: %v", len(x), ofSpans(ms))
		}
		if out := g.redacted(x); strings.Contains(out, old[4:20]) {
			t.Errorf("redacted kept the key with no prefix tag")
		}
	}
	if ms := g.own("z" + now + "z"); len(ms) != 1 || ms[0].RuleID != OwnKeyRule+":new-token" {
		t.Errorf("the key added now: %v", ofSpans(ms))
	}
	again, err := KeysToAddAgain(s)
	if err != nil || !reflect.DeepEqual(again, []string{"old-token"}) {
		t.Errorf("KeysToAddAgain = %q, %v; want [old-token]", again, err)
	}
	// adding it again gives it a tag, and it is no longer reported
	if err := AddKey(s, "old-token", old, time.Now()); err != nil {
		t.Fatal(err)
	}
	if again, err := KeysToAddAgain(s); err != nil || len(again) != 0 {
		t.Errorf("after adding it again: KeysToAddAgain = %q, %v", again, err)
	}
	if ms := loadGuard(s).own("z" + old + "z"); len(ms) != 1 || ms[0].RuleID != OwnKeyRule+":old-token" {
		t.Errorf("the key added again: %v", ofSpans(ms))
	}
}
