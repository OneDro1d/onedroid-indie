// SPDX-License-Identifier: Apache-2.0

package passlist

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func key(t *testing.T) Key {
	t.Helper()
	k, created, err := LoadOrCreateKey(t.TempDir())
	if err != nil || !created {
		t.Fatalf("key: %v created=%v", err, created)
	}
	return k
}

func sample() List {
	return List{
		Pack:         Pack{ID: "basic", Version: "1", SHA256: strings.Repeat("ab", 32)},
		KitVersion:   "0.1.0-test",
		Driver:       "claude -p",
		AgentVersion: "2.1.321",
		CreatedAt:    time.Date(2026, 11, 10, 21, 0, 0, 0, time.UTC),
		Results: []Result{
			{Scenario: "B1", Version: "1", Verdict: Pass, Runs: 3, Passed: 3, KOfN: KOfN(3, 3), Evidence: []string{"s1#4"}, Tokens: 1200, CostUSD: "0.0123", Label: Label},
			{Scenario: "B7", Version: "1", Verdict: Fail, Runs: 3, Passed: 1, KOfN: KOfN(1, 3), Tokens: 900, CostUSD: "0.0081", Label: Label},
		},
	}
}

func signed(t *testing.T, k Key, l List) []byte {
	t.Helper()
	b, err := Sign(l, k)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// edit decodes the list into a generic map, lets f change it, and re-encodes it.
func edit(t *testing.T, raw []byte, f func(m map[string]any)) []byte {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil {
		t.Fatal(err)
	}
	f(m)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func result(m map[string]any, i int) map[string]any { return m["results"].([]any)[i].(map[string]any) }

func TestSignedListVerifies(t *testing.T) {
	k := key(t)
	raw := signed(t, k, sample())
	for _, pub := range []string{"", k.Public(), strings.ToUpper(k.Public())} {
		r := Verify(raw, pub)
		if !r.OK || len(r.Problems) != 0 {
			t.Fatalf("pubkey %q: %+v", pub, r)
		}
	}
	if r := Verify(raw, ""); r.KeyFrom != "the list's own header" {
		t.Fatalf("KeyFrom %q", r.KeyFrom)
	}
	if r := Verify(raw, k.Public()); r.KeyFrom != "--pubkey" {
		t.Fatalf("KeyFrom %q", r.KeyFrom)
	}
	var l List
	json.Unmarshal(raw, &l)
	if l.Statement != Statement || l.Format != Format || l.MachineID != k.MachineID || l.PublicKey != k.Public() {
		t.Fatalf("header %+v", l)
	}
}

// Any change after signing breaks the signature, whichever key is trusted.
func TestTamperingIsCaught(t *testing.T) {
	k := key(t)
	raw := signed(t, k, sample())
	cases := map[string]func(m map[string]any){
		"fail turned pass": func(m map[string]any) {
			r := result(m, 1)
			r["verdict"], r["passed"], r["k_of_n"] = "pass", json.Number("3"), "3 of 3"
		},
		"cost lowered":     func(m map[string]any) { result(m, 0)["cost_usd"] = "0.0001" },
		"line removed":     func(m map[string]any) { m["results"] = m["results"].([]any)[:1] },
		"evidence dropped": func(m map[string]any) { delete(result(m, 0), "evidence") },
		"agent version":    func(m map[string]any) { m["agent_version"] = "9.9.9" },
		"machine id":       func(m map[string]any) { m["machine_id"] = "m-other" },
		"pack hash":        func(m map[string]any) { m["pack"].(map[string]any)["sha256"] = strings.Repeat("cd", 32) },
		"tokens as 1.2e3":  func(m map[string]any) { result(m, 0)["tokens"] = json.Number("1.2e3") },
		"signature flipped": func(m map[string]any) {
			s := m["signature"].(string)
			c := "0"
			if s[0] == '0' {
				c = "1"
			}
			m["signature"] = c + s[1:]
		},
	}
	for name, f := range cases {
		changed := edit(t, raw, f)
		for _, pub := range []string{"", k.Public()} {
			if r := Verify(changed, pub); r.OK {
				t.Errorf("%s (pubkey %q): verified", name, pub)
			}
		}
	}
	if r := Verify(edit(t, raw, func(m map[string]any) { m["extra"] = "x" }), ""); r.OK {
		t.Error("an added field verified")
	}
	if r := Verify(edit(t, raw, func(m map[string]any) { delete(m, "signature") }), ""); r.OK || !strings.Contains(strings.Join(r.Problems, " "), "no valid signature") {
		t.Errorf("unsigned list: %+v", r.Problems)
	}
}

// Re-encoding without changing the content (key order, indentation) keeps the signature.
func TestReencodedListStillVerifies(t *testing.T) {
	k := key(t)
	raw := signed(t, k, sample())
	same := edit(t, raw, func(map[string]any) {}) // sorted keys, no indentation
	if r := Verify(same, k.Public()); !r.OK {
		t.Fatalf("re-encoded: %v", r.Problems)
	}
	var v any
	json.Unmarshal(raw, &v)
	pretty, _ := json.MarshalIndent(v, "", "\t")
	if r := Verify(pretty, k.Public()); !r.OK {
		t.Fatalf("re-indented: %v", r.Problems)
	}
}

// K6: whoever holds a key can sign anything. A list re-signed by another key with its header
// changed passes against its own header, and fails against the developer's key.
func TestOtherKeyOnlyPassesAgainstItsOwnHeader(t *testing.T) {
	mine, theirs := key(t), key(t)
	forged := sample()
	forged.Results[1].Verdict, forged.Results[1].Passed, forged.Results[1].KOfN = Pass, 3, KOfN(3, 3)
	raw := signed(t, theirs, forged)
	if r := Verify(raw, ""); !r.OK || r.KeyFrom != "the list's own header" {
		t.Fatalf("own header: %+v", r)
	}
	r := Verify(raw, mine.Public())
	if r.OK {
		t.Fatal("verified against another machine's key")
	}
	joined := strings.Join(r.Problems, " | ")
	if !strings.Contains(joined, "not the one given") || !strings.Contains(joined, "signature does not match") {
		t.Fatalf("problems %q", joined)
	}
}

// A list the kit's own Sign produced, but whose lines do not add up, is still refused.
func TestMalformedLinesRefusedEvenWhenSigned(t *testing.T) {
	k := key(t)
	cases := map[string]func(l *List){
		"k_of_n disagrees": func(l *List) { l.Results[1].KOfN = "3 of 3" },
		"pass with 1 of 3": func(l *List) { l.Results[1].Verdict = Pass },
		"more passed than runs": func(l *List) {
			l.Results[0].Passed, l.Results[0].KOfN = 4, KOfN(4, 3)
		},
		"no runs":       func(l *List) { l.Results[0].Runs, l.Results[0].Passed, l.Results[0].KOfN = 0, 0, KOfN(0, 0) },
		"label missing": func(l *List) { l.Results[0].Label = "" },
		"verdict word":  func(l *List) { l.Results[0].Verdict = "ok" },
		"no lines":      func(l *List) { l.Results = nil },
	}
	for name, f := range cases {
		l := sample()
		f(&l)
		r := Verify(signed(t, k, l), k.Public())
		if r.OK || len(r.Problems) == 0 {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// A harness error is the runner's failure, kept apart from the agent's.
	l := sample()
	l.Results[0].Verdict, l.Results[0].Passed, l.Results[0].KOfN = HarnessError, 0, KOfN(0, 3)
	if r := Verify(signed(t, k, l), k.Public()); !r.OK {
		t.Fatalf("harness_error line: %v", r.Problems)
	}
}

// signRaw signs raw JSON exactly as given (not through Sign, which fills the header), so a list
// the kit would never write can still carry a valid signature.
func signRaw(t *testing.T, k Key, raw []byte, prefix bool) []byte {
	t.Helper()
	canon, err := Canonical(raw)
	if err != nil {
		t.Fatal(err)
	}
	msg := canon
	if prefix {
		msg = message(canon)
	}
	sig := hex.EncodeToString(ed25519.Sign(k.priv, msg))
	return edit(t, raw, func(m map[string]any) { m["signature"] = sig })
}

// A well-signed list whose header is not the kit's is refused: the statement of what the
// signature proves, the format, and the fields are part of the check, not decoration.
func TestValidSignatureOnAForeignShape(t *testing.T) {
	k := key(t)
	base := signed(t, k, sample())
	cases := map[string]func(m map[string]any){
		"statement softened": func(m map[string]any) { m["statement"] = "Certified: every check passed." },
		"format changed":     func(m map[string]any) { m["format"] = "valor-passlist/0" },
		"field added":        func(m map[string]any) { m["certified"] = true },
	}
	for name, f := range cases {
		raw := signRaw(t, k, edit(t, base, f), true)
		r := Verify(raw, k.Public())
		if r.OK || len(r.Problems) == 0 {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// Control: the same signer over the unchanged list verifies.
	if r := Verify(signRaw(t, k, base, true), k.Public()); !r.OK {
		t.Fatalf("control: %v", r.Problems)
	}
	// The signature covers the format name too: one made over the bare JSON does not verify.
	if r := Verify(signRaw(t, k, base, false), k.Public()); r.OK {
		t.Fatal("a signature without the format prefix verified")
	}
}

func TestCanonical(t *testing.T) {
	a, err := Canonical([]byte(`{"b":1,"a":{"y":"<&>","x":1.50},"signature":"zz"}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Canonical([]byte("{\n  \"a\": {\"x\": 1.50, \"y\": \"<&>\"},\n  \"b\": 1\n}"))
	if string(a) != string(b) || string(a) != `{"a":{"x":1.50,"y":"<&>"},"b":1}` {
		t.Fatalf("%s vs %s", a, b)
	}
	for _, bad := range []string{`[1]`, `{"a":1} {"b":2}`, `nope`, ``} {
		if _, err := Canonical([]byte(bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestKeyMadeOnceAndKept(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "valor")
	k1, created, err := LoadOrCreateKey(dir)
	if err != nil || !created || !strings.HasPrefix(k1.MachineID, "m-") || len(k1.Public()) != 64 {
		t.Fatalf("%v %v %+v", err, created, k1)
	}
	for _, f := range []string{keyFile, machineFile} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", f, fi, err)
		}
	}
	k2, created, err := LoadOrCreateKey(dir)
	if err != nil || created || k2.Public() != k1.Public() || k2.MachineID != k1.MachineID {
		t.Fatalf("second load: %v %v %s %s", err, created, k2.Public(), k2.MachineID)
	}
	// One file without the other: refuse, never make a new key over an old one.
	os.Remove(filepath.Join(dir, machineFile))
	if _, _, err := LoadOrCreateKey(dir); err == nil || !strings.Contains(err.Error(), "only one of") {
		t.Fatalf("machine id missing: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, keyFile))
	if !strings.Contains(string(b), strings.TrimSpace(string(b))) || len(strings.TrimSpace(string(b))) != 64 {
		t.Fatal("key file changed")
	}
	os.WriteFile(filepath.Join(dir, machineFile), []byte("m-x\n"), 0o600)
	os.WriteFile(filepath.Join(dir, keyFile), []byte("not hex\n"), 0o600)
	if _, _, err := LoadOrCreateKey(dir); err == nil {
		t.Fatal("a corrupt key was accepted")
	}
}
