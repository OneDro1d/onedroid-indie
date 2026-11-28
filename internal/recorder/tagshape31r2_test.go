// SPDX-License-Identifier: Apache-2.0

package recorder

// #31's round-2 check. F1: the prefix tag keys.json keeps beside each key's full MAC lets whoever holds keys.json
// guess a key's first 12 characters apart from the rest, so the tag's size is what bounds what keys.json gives away:
// it is kept at 16 bits. F2: a keys.json whose tags are not the current shape (written by an older kit, or edited)
// must still have every key found, refused and named, never silently skipped; the mutants that took the size check
// or the hex check out of hasPrefix found no registered key at all and no test noticed. Every key here is made up,
// and no message prints one whole.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/rand"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// tsMaxTagBits is the most of the prefix HMAC keys.json may keep (F1's decision): it bounds what a holder of keys.json
// learns about a key to at most tsMaxTagBits + 1 bits.
const tsMaxTagBits = 16

// The tag's size, from what AddKey stored: at most 16 bits, and some (a key always has a tag).
func TestOwnPrefixTagIsAtMost16Bits(t *testing.T) {
	r := rand.New(rand.NewSource(3121))
	for _, n := range []int{12, 20, 40, 512} {
		s := store(t)
		k := ofRand(r, n, ofB64)
		if err := AddKey(s, "k", k, time.Now()); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(keysPath(s))
		if err != nil {
			t.Fatal(err)
		}
		var kf struct {
			Keys []struct {
				Prefix string `json:"prefix"`
			} `json:"keys"`
		}
		if err := json.Unmarshal(b, &kf); err != nil || len(kf.Keys) != 1 {
			t.Fatalf("keys.json: %v, %d keys", err, len(kf.Keys))
		}
		tag, err := hex.DecodeString(kf.Keys[0].Prefix)
		if err != nil {
			t.Fatalf("%d-character key: the stored prefix is not hex: %v", n, err)
		}
		bits := 8 * len(tag)
		if bits > tsMaxTagBits || bits == 0 {
			t.Errorf("%d-character key: AddKey stored a %d-bit prefix tag, want 1 to %d bits (a holder of keys.json learns up to bits + 1 about the key)",
				n, bits, tsMaxTagBits)
		}
		t.Logf("%d-character key: stored tag %d bits", n, bits)
	}
}

// tsTag is the whole prefix HMAC of key under the salt in s's keys.json: what every stored tag is a part of.
func tsTag(t *testing.T, s Store, key string) []byte {
	t.Helper()
	kf, err := loadKeys(s)
	if err != nil {
		t.Fatal(err)
	}
	salt, err := hex.DecodeString(kf.Salt)
	if err != nil {
		t.Fatal(err)
	}
	m := hmac.New(sha256.New, salt)
	m.Write([]byte("own-key-prefix\x00" + key[:12]))
	return m.Sum(nil)
}

// tsSetPrefix rewrites keys.json's "prefix" for the labels given; tsNoPrefix deletes it.
const tsNoPrefix = "\x00delete"

func tsSetPrefix(t *testing.T, s Store, prefixes map[string]string) {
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
		if p, ok := prefixes[m["label"].(string)]; ok {
			if p == tsNoPrefix {
				delete(m, "prefix")
			} else {
				m["prefix"] = p
			}
		}
	}
	b, _ = json.Marshal(kf)
	if err := os.WriteFile(keysPath(s), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// tsShape is one kind of stored tag: what keys.json holds as "prefix", made from the key's whole prefix HMAC.
type tsShape struct {
	name string
	make func(tag []byte) string
}

// tsShapes: the current tag (AddKey's) and every other shape a keys.json can hold. Only the current one, in either
// case, is used as a tag; every other is checked the slow way and is one to add again.
var tsShapes = []tsShape{
	{"current", func(tag []byte) string { return hex.EncodeToString(tag[:ownPrefixTagLen]) }},
	{"current-upper-case", func(tag []byte) string { return strings.ToUpper(hex.EncodeToString(tag[:ownPrefixTagLen])) }},
	{"none", func([]byte) string { return tsNoPrefix }},
	{"empty", func([]byte) string { return "" }},
	{"6-hex", func(tag []byte) string { return hex.EncodeToString(tag[:3]) }},
	{"8-hex-32-bit", func(tag []byte) string { return hex.EncodeToString(tag[:4]) }},
	{"64-hex-f00ab78", func(tag []byte) string { return hex.EncodeToString(tag) }},
	{"non-hex-4", func([]byte) string { return "zzzz" }},
	{"non-hex-8", func([]byte) string { return "zzzzzzzz" }},
	{"non-hex-even", func([]byte) string { return "malformedx" }},
	{"malformed", func([]byte) string { return "malformed" }},
	{"odd-hex", func(tag []byte) string { return hex.EncodeToString(tag[:3])[:5] }},
}

// tsCurrent: the stored prefix is the shape AddKey writes now (hex, either case, of ownPrefixTagLen bytes).
func tsCurrent(p string) bool {
	if len(p) != 2*ownPrefixTagLen {
		return false
	}
	_, err := hex.DecodeString(p)
	return err == nil
}

// F2: whatever tag keys.json holds for a key, the key is found glued inside a token, a prompt that carries it is
// refused naming it, the answer and the store never hold it, and KeysToAddAgain names it exactly when its tag is not
// the current shape.
func TestOwnKeyFoundWhateverItsStoredTag(t *testing.T) {
	r := rand.New(rand.NewSource(3122))
	for _, sh := range tsShapes {
		t.Run(sh.name, func(t *testing.T) {
			key := ofRand(r, 28, ofB64[:62])
			s := store(t)
			if err := AddKey(s, "work-token", key, time.Now()); err != nil {
				t.Fatal(err)
			}
			p := sh.make(tsTag(t, s, key))
			tsSetPrefix(t, s, map[string]string{"work-token": p})
			g := loadGuard(s)
			for _, x := range []string{key, "tok_" + key + "~zz", "AKIA" + key + "x", "x https://h.example/a/" + key + "/b y"} {
				at := strings.Index(x, key)
				hit := false
				for _, m := range g.own(x) {
					if m.Start <= at && at+len(key) <= m.End && m.RuleID == OwnKeyRule+":work-token" {
						hit = true
					}
				}
				if !hit {
					t.Errorf("stored prefix %q: own() does not find the key (%s) in a %d-byte text", p, ofMask(key), len(x))
				}
			}
			out := answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "deploy with tok_" + key + "~zz please"})
			var a struct{ Decision, Reason string }
			if err := json.Unmarshal(out, &a); err != nil || a.Decision != "block" {
				t.Errorf("stored prefix %q: a prompt carrying the key glued in a token is not refused: %d-byte answer, decision %q",
					p, len(out), a.Decision)
			}
			if !strings.Contains(a.Reason, `"work-token"`) {
				t.Errorf("stored prefix %q: the refusal does not name the key's label", p)
			}
			for _, part := range []string{key, key[4:20], key[len(key)-12:]} {
				if strings.Contains(string(out), part) {
					t.Errorf("stored prefix %q: the answer holds a part of the key", p)
				}
			}
			nowhere(t, s, key[4:20], key[len(key)-12:])
			again, err := KeysToAddAgain(s)
			if err != nil {
				t.Fatal(err)
			}
			named := reflect.DeepEqual(again, []string{"work-token"})
			if want := !tsCurrent(p) || sh.name == "none"; named != want || (!named && len(again) != 0) {
				t.Errorf("stored prefix %q: KeysToAddAgain = %q, want the key named: %v", p, again, want)
			}
		})
	}
}

// F2, all at once: one keys.json holding a key of every tag shape; each is found in one text, and KeysToAddAgain names
// exactly the ones whose tag is not the current shape.
func TestOwnKeysOfEveryTagShapeInOneKeysFile(t *testing.T) {
	r := rand.New(rand.NewSource(3123))
	s := store(t)
	keys := map[string]string{}
	for _, sh := range tsShapes {
		keys[sh.name] = ofRand(r, 20+len(keys), ofB64[:62])
		if err := AddKey(s, sh.name, keys[sh.name], time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	prefixes := map[string]string{}
	var wantAgain []string
	for _, sh := range tsShapes {
		p := sh.make(tsTag(t, s, keys[sh.name]))
		prefixes[sh.name] = p
		if p == tsNoPrefix || !tsCurrent(p) {
			wantAgain = append(wantAgain, sh.name)
		}
	}
	tsSetPrefix(t, s, prefixes)
	sort.Strings(wantAgain)
	g := loadGuard(s)
	var b strings.Builder
	for _, sh := range tsShapes {
		b.WriteString(" pre_" + keys[sh.name] + "~post")
	}
	text := b.String()
	got := map[string]bool{}
	for _, m := range g.own(text) {
		got[strings.TrimPrefix(m.RuleID, OwnKeyRule+":")] = true
	}
	for _, sh := range tsShapes {
		if !got[sh.name] {
			t.Errorf("the key with a %s tag (%q) is not found among the others", sh.name, prefixes[sh.name])
		}
	}
	if out := g.redacted(text); func() bool {
		for _, k := range keys {
			if strings.Contains(out, k[4:16]) {
				return true
			}
		}
		return false
	}() {
		t.Errorf("redacted keeps a part of a key")
	}
	again, err := KeysToAddAgain(s)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(again)
	if !reflect.DeepEqual(again, wantAgain) {
		t.Errorf("KeysToAddAgain = %q, want %q", again, wantAgain)
	}
}
