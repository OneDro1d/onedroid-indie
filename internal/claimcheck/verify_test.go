// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck/claimtest"
)

// answerTo is the stand-in witness's signed answer to cl, as Check reads it.
func answerTo(t *testing.T, cl Claim) json.RawMessage {
	t.Helper()
	c, err := New(Options{URL: DefaultURL, Key: testKey})
	if err != nil {
		t.Fatal(err)
	}
	args, err := c.arguments(cl)
	if err != nil {
		t.Fatal(err)
	}
	r := okResult(signedAnswer(Supported, "tests-passed", "", "stmt"))
	claimtest.Sign(r, args)
	b, _ := json.Marshal(r["structuredContent"])
	return b
}

// change edits an answer, or the statement signed in it (path "payload.…"), without signing it again.
func change(t *testing.T, answer json.RawMessage, path string, v any) json.RawMessage {
	t.Helper()
	var a map[string]any
	json.Unmarshal(answer, &a)
	keys := strings.Split(path, ".")
	at := a
	var st map[string]any
	if keys[0] == "payload" {
		b, _ := base64.StdEncoding.DecodeString(a["envelope"].(map[string]any)["payload"].(string))
		json.Unmarshal(b, &st)
		at, keys = st, keys[1:]
	}
	for _, k := range keys[:len(keys)-1] {
		at = at[k].(map[string]any)
	}
	at[keys[len(keys)-1]] = v
	if st != nil {
		b, _ := json.Marshal(st)
		a["envelope"].(map[string]any)["payload"] = base64.StdEncoding.EncodeToString(b)
	}
	b, _ := json.Marshal(a)
	return b
}

// resealed is an answer whose signed statement was changed and signed again with the witness's own key.
func resealed(t *testing.T, answer json.RawMessage, path string, v any) json.RawMessage {
	t.Helper()
	var a map[string]any
	json.Unmarshal(change(t, answer, path, v), &a)
	b, _ := base64.StdEncoding.DecodeString(a["envelope"].(map[string]any)["payload"].(string))
	var st any
	json.Unmarshal(b, &st)
	env := claimtest.Seal(st)
	a["envelope"], a["record_id"] = env, claimtest.RecordID(env)
	b, _ = json.Marshal(a)
	return b
}

func TestAnAnswerIsTakenOnlyWhenTheWitnessSignedItForThisClaim(t *testing.T) {
	cl := testsPassClaim()
	good := answerTo(t, cl)
	other := func(f func(*Claim)) Claim { c := testsPassClaim(); f(&c); return c }
	past, revoked := "2026-01-01T00:00:00Z", "2026-12-24T00:00:00Z"
	keys := func(f func(*KeyList)) *KeyList { l := testKeys(t); f(l); return l }
	_, stranger, _ := ed25519.GenerateKey(nil)
	forged := func(id string) json.RawMessage {
		var a struct {
			Envelope struct{ Payload string } `json:"envelope"`
		}
		json.Unmarshal(good, &a)
		p, _ := base64.StdEncoding.DecodeString(a.Envelope.Payload)
		msg := append([]byte(fmt.Sprintf("DSSEv1 %d %s %d ", len(statementType), statementType, len(p))), p...)
		return change(t, good, "envelope.signatures", []any{map[string]any{"keyid": id, "sig": base64.StdEncoding.EncodeToString(ed25519.Sign(stranger, msg))}})
	}
	for _, c := range []struct {
		name   string
		answer json.RawMessage
		claim  Claim
		keys   *KeyList
		why    string // "" when it is taken
	}{
		{name: "as signed", answer: good, claim: cl},
		{name: "no signature", answer: change(t, good, "envelope.signatures", []any{}), claim: cl, why: "not signed"},
		{name: "a signature that is no signature", answer: change(t, good, "envelope.signatures", []any{map[string]any{"keyid": "witness:test:1", "sig": "c2ln"}}), claim: cl, why: "does not verify"},
		{name: "a stranger's signature under the witness's key id", answer: forged("witness:test:1"), claim: cl, why: "does not verify"},
		{name: "a stranger's own key", answer: forged("witness:else:1"), claim: cl, why: "not in its key list"},
		{name: "the outcome changed", answer: change(t, good, "payload.predicate.outcome", NotSupported), claim: cl, why: "does not verify"},
		{name: "another payload type", answer: change(t, good, "envelope.payloadType", "text/plain"), claim: cl, why: "not a signed in-toto statement"},
		{name: "another predicate, signed", answer: resealed(t, good, "payload.predicateType", listPredicate), claim: cl, why: "not about a claim"},
		{name: "another witness, signed", answer: resealed(t, good, "payload.predicate.witness.id", "witness:else"), claim: cl, why: "of the witness"},
		{name: "another key named, signed", answer: resealed(t, good, "payload.predicate.witness.key_id", "witness:test:2"), claim: cl, why: "names the key"},
		{name: "a body that was not signed", answer: change(t, good, "disclosure.body.statement", "something else"), claim: cl, why: "not the ones that were signed"},
		{name: "no disclosure", answer: change(t, good, "disclosure", nil), claim: cl, why: "does not disclose"},
		{name: "another record's id", answer: change(t, good, "record_id", strings.Repeat("c", 64)), claim: cl, why: "not the id of what was signed"},
		{name: "no id", answer: change(t, good, "record_id", ""), claim: cl, why: "not the id of what was signed"},
		{name: "the opposite claim", answer: good, claim: other(func(c *Claim) { c.Assertion = false }), why: "another claim"},
		{name: "another method", answer: good, claim: other(func(c *Claim) { c.Method = "quote.in-source" }), why: "another claim"},
		{name: "other bytes", answer: good, claim: other(func(c *Claim) { c.Evidence[0].Bytes = []byte("FAIL") }), why: "other evidence"},
		{name: "one item more", answer: good, claim: other(func(c *Claim) { c.Evidence = append(c.Evidence, c.Evidence[0]) }), why: "other evidence"},
		{name: "before the key was in use", answer: good, claim: cl, keys: keys(func(l *KeyList) { l.Keys[0].ValidFrom = "2027-01-01T00:00:00Z" }), why: "not in use"},
		{name: "after the key was in use", answer: good, claim: cl, keys: keys(func(l *KeyList) { l.Keys[0].ValidTo = &past }), why: "not in use"},
		{name: "a revoked key", answer: good, claim: cl, keys: keys(func(l *KeyList) { l.Keys[0].RevokedAt = &revoked }), why: "revoked"},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := c.keys
			if l == nil {
				l = testKeys(t)
			}
			err := l.VerifyAnswer(c.answer, c.claim)
			if c.why == "" && err != nil || c.why != "" && (err == nil || !strings.Contains(err.Error(), c.why)) {
				t.Errorf("got %v, want %q", err, c.why)
			}
		})
	}
}

func TestAPublicRecordAndPageEvidenceAreHeldToTheClaimToo(t *testing.T) {
	cl := urlClaim()
	cl.Evidence = append(cl.Evidence, Evidence{Slot: "seen", Kind: KindObservation, ObservationID: "obs-1"})
	for _, public := range []bool{false, true} {
		cl.Public = public
		a := answerTo(t, cl)
		if err := testKeys(t).VerifyAnswer(a, cl); err != nil {
			t.Errorf("public %v: %v", public, err)
		}
		for i, f := range []func(*Evidence){func(e *Evidence) { e.Slot = "x" }, func(e *Evidence) { e.URL = "https://example.com/b" }, func(e *Evidence) { e.ObservationID = "obs-2" }} {
			c := cl
			c.Evidence = append([]Evidence(nil), cl.Evidence...)
			f(&c.Evidence[i])
			if err := testKeys(t).VerifyAnswer(a, c); err == nil || !strings.Contains(err.Error(), "other evidence") {
				t.Errorf("public %v, item %d changed: %v", public, i, err)
			}
		}
	}
	cl.Public = true
	a := resealed(t, answerTo(t, cl), "payload.predicate.claim.assertion", false)
	if err := testKeys(t).VerifyAnswer(a, cl); err == nil || !strings.Contains(err.Error(), "not its claim's") {
		t.Errorf("a public record under another claim's id: %v", err)
	}
}

// Check gives no answer it could not verify, and sends nothing to a witness whose keys are not known.
func TestCheckTakesNoUnsignedAnswerAndAsksNoStranger(t *testing.T) {
	f := &fakeWitness{t: t, unsigned: true, reply: func(map[string]any) map[string]any {
		return okResult(signedAnswer(Supported, "tests-passed", "", "stmt"))
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	if r, err := newClient(t, srv, t.TempDir()).Check(context.Background(), testsPassClaim()); err == nil || r.Outcome != "" {
		t.Errorf("an unsigned SUPPORTED was taken: %+v %v", r, err)
	}
	f.calls = nil
	c, err := New(Options{URL: srv.URL + "/mcp", Key: testKey, Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Check(context.Background(), testsPassClaim()); !errors.Is(err, ErrNoKeys) || len(f.calls) != 0 {
		t.Errorf("a witness with no known key: %v, asked %v", err, f.calls)
	}
}

// A public record says everything itself. What stands beside it as a disclosure is nobody's word: nothing is read from it.
func TestNothingIsTakenFromADisclosureBesideAPublicRecord(t *testing.T) {
	cl := urlClaim()
	cl.Public = true
	a := answerTo(t, cl)
	r, err := testKeys(t).ReadAnswer(a, cl)
	if err != nil || r.Statement != "stmt" {
		t.Fatalf("the statement a public record signs: %q %v", r.Statement, err)
	}
	painted := change(t, a, "disclosure", map[string]any{"salt": "c2FsdA", "body": map[string]any{"statement": "painted", "judgment": map[string]any{"quotes": []any{"painted"}},
		"evidence": []any{map[string]any{"kind": "observation", "id": "obs-painted"}}, "relied_on": []any{map[string]any{"kind": "observation", "id": "obs-painted-2"}}}})
	p, err := testKeys(t).ReadAnswer(painted, cl)
	if err != nil {
		t.Fatal(err)
	}
	if p.Statement != r.Statement || string(p.Judgment) != string(r.Judgment) || len(p.Observations) != len(r.Observations) || len(p.Disclosure) != 0 {
		t.Errorf("read from the disclosure: %q %s %v %s", p.Statement, p.Judgment, p.Observations, p.Disclosure)
	}
}

// A name that stands twice in a kept file is read once, as it was when the signature was checked: what the second does not
// say again is not filled in from the first.
func TestANameThatStandsTwiceIsReadAsItWasChecked(t *testing.T) {
	cl := urlClaim()
	cl.Evidence = append(cl.Evidence, Evidence{Slot: "seen", Kind: KindObservation, ObservationID: "obs-1"})
	good := answerTo(t, cl)
	want, err := testKeys(t).ReadAnswer(good, cl)
	if err != nil {
		t.Fatal(err)
	}
	// every entry holds a field that the signed ones do not have, or do not have in that place
	painted := `[{"kind":"observation","id":"obs-painted-1","observations":["obs-painted-2"]},{"kind":"observation","id":"obs-painted-3","observations":["obs-painted-4"]},{"kind":"observation","id":"obs-painted-5"}]`
	for name, c := range map[string][2]string{
		"evidence":  {`"body":{`, `"body":{"evidence":` + painted + `,`},
		"relied_on": {`"body":{`, `"body":{"relied_on":` + painted + `,"relied_on":[{}],`},
		"judgment":  {`"body":{`, `"body":{"judgment":{"runs":[{"note":"painted"}]},"judgment":null,`},
	} {
		if n := strings.Count(string(good), c[0]); n != 1 {
			t.Fatalf("%d bodies", n)
		}
		twice := json.RawMessage(strings.Replace(string(good), c[0], c[1], 1))
		got, err := testKeys(t).ReadAnswer(twice, cl)
		if name != "evidence" { // these two were never signed, not even empty: nothing is read at all
			if err == nil {
				t.Errorf("%s: taken", name)
			}
			continue
		}
		if err != nil || !slices.Equal(got.Observations, want.Observations) || strings.Contains(fmt.Sprintf("%+v", got.Observations), "painted") {
			t.Errorf("%s: %v %v, want %v", name, got.Observations, err, want.Observations)
		}
		if r, _, err := testKeys(t).ReadRecord(twice); err != nil || !slices.Equal(r.Observations, want.Observations) {
			t.Errorf("%s, read as a record: %v %v", name, r.Observations, err)
		}
	}
}

// keyList is the stand-in's n-th list as this kit knows it, with changes.
func keyList(t *testing.T, n int, f ...func(*KeyList)) *KeyList {
	t.Helper()
	l, err := ReadKeyList(claimtest.Lists(n), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range f {
		g(l)
	}
	return l
}

// changed is the stand-in's n-th list with its predicate changed, signed by the given keys.
func changed(n int, f func(p map[string]any, key func(int) map[string]any), by ...int) []byte {
	p := claimtest.Predicate(n)
	if f != nil {
		f(p, func(i int) map[string]any { return p["keys"].([]any)[i-1].(map[string]any) })
	}
	return claimtest.SealList(p, by...)
}

func TestANewKeyListCountsOnlyFromTheKeyInUse(t *testing.T) {
	revoked := "2020-02-01T00:00:00Z"
	revoke := func(l *KeyList) { l.Keys[0].RevokedAt = &revoked }
	none := func(map[string]any, func(int) map[string]any) {}
	for _, c := range []struct {
		name    string
		raw     []byte
		trusted *KeyList
		why     string // "" when it counts
	}{
		{"the next list", claimtest.Lists(2), keyList(t, 1), ""},
		{"the one after", claimtest.Lists(3), keyList(t, 2), ""},
		{"the same list again", claimtest.Lists(2), keyList(t, 2), ""},
		{"the next list, the old key revoked in it", changed(2, func(_ map[string]any, k func(int) map[string]any) { k(1)["revoked_at"] = revoked }, 1, 2), keyList(t, 1), ""},

		// a key that ended or was revoked here names nobody
		{"by a key that ended here", changed(3, none, 1, 3), keyList(t, 2), "not signed by the key that is in use here"},
		{"by a key revoked here", changed(3, func(_ map[string]any, k func(int) map[string]any) { k(1)["revoked_at"] = revoked }, 1, 3), keyList(t, 2, revoke), "not signed by the key that is in use here"},
		{"by a revoked key that makes itself good again", changed(3, func(_ map[string]any, k func(int) map[string]any) { k(1)["valid_to"] = nil }, 1, 3), keyList(t, 2, revoke), "takes back"},
		{"two changes later", claimtest.Lists(3), keyList(t, 1), "not signed by the key that is in use here"},
		// nothing said of a key is taken back, whoever signs
		{"an end taken back", changed(3, func(_ map[string]any, k func(int) map[string]any) { k(1)["valid_to"] = nil }, 2, 3), keyList(t, 2), "takes back"},
		{"an end moved later", changed(3, func(_ map[string]any, k func(int) map[string]any) { k(1)["valid_to"] = "2030-01-01T00:00:00Z" }, 2, 3), keyList(t, 2), "takes back"},
		{"a revocation taken back", claimtest.Lists(3), keyList(t, 2, revoke), "takes back"},
		{"a known key's bytes changed", changed(2, func(_ map[string]any, k func(int) map[string]any) { k(1)["public"] = k(2)["public"] }, 2), keyList(t, 1), "both"},
		{"an ended key's bytes changed", changed(3, func(_ map[string]any, k func(int) map[string]any) { k(1)["public"] = k(3)["public"] }, 2, 3), keyList(t, 2), "changes or leaves out"},
		{"a known key's start changed", changed(2, func(_ map[string]any, k func(int) map[string]any) { k(1)["valid_from"] = "2019-01-01T00:00:00Z" }, 1, 2), keyList(t, 1), "changes or leaves out"},
		{"a known key left out", changed(3, func(p map[string]any, _ func(int) map[string]any) { p["keys"] = p["keys"].([]any)[1:] }, 2, 3), keyList(t, 2), "changes or leaves out"},
		// both keys sign, and every signature is one
		{"signed by the old key alone", changed(2, none, 1), keyList(t, 1), "both"},
		{"signed by the new key alone", changed(2, none, 2), keyList(t, 1), "both"},
		{"signed twice by one key", changed(2, none, 1, 1), keyList(t, 1), "both"},
		{"signed twice by the new key", changed(2, none, 2, 2), keyList(t, 1), "both"},
		{"one key under two names", changed(2, func(_ map[string]any, k func(int) map[string]any) { k(2)["public"] = k(1)["public"] }, 1), keyList(t, 1), "both"},
		{"a new key that ended at once", changed(2, func(_ map[string]any, k func(int) map[string]any) { k(2)["valid_to"] = revoked }, 1, 2), keyList(t, 1), "both"},
		{"a signature by a key the list does not hold", changed(2, none, 1, 2, 3), keyList(t, 1), "does not verify"},
		// whose, which, and what it is called
		{"another witness's", changed(2, func(p map[string]any, _ func(int) map[string]any) { p["witness"] = "witness:else" }, 1, 2), keyList(t, 1), "is of the witness"},
		{"for a witness with other keys", claimtest.Lists(5), BuiltinKeys(DefaultURL), "is of the witness"},
		{"older than the one known", claimtest.Lists(1), keyList(t, 2), "older"},
		{"the known number with another key", changed(3, func(p map[string]any, _ func(int) map[string]any) { p["seq"] = 2 }, 2, 3), keyList(t, 2), "and other keys"},
		{"two keys of one name", changed(2, func(_ map[string]any, k func(int) map[string]any) { k(2)["key_id"] = k(1)["key_id"] }, 1), keyList(t, 1), "two of one name"},
	} {
		l, err := ReadKeyList(c.raw, c.trusted)
		if c.why == "" && err != nil || c.why != "" && (err == nil || !strings.Contains(err.Error(), c.why)) {
			t.Errorf("%s: %+v %v, want %q", c.name, l, err, c.why)
		}
	}
}

// named is the stand-in's first list with its key called name, and signed under that name.
func named(name string) []byte {
	var l map[string]any
	json.Unmarshal(changed(1, func(_ map[string]any, k func(int) map[string]any) { k(1)["key_id"] = name }, 1), &l)
	l["envelope"].(map[string]any)["signatures"].([]any)[0].(map[string]any)["keyid"] = name
	b, _ := json.Marshal(l)
	return b
}

// What a person compares is read beside names the witness gave itself: they hold nothing that could move or hide text.
func TestAWitnessCannotPaintItsName(t *testing.T) {
	fingerprint := "sha256:" + strings.Repeat("a", 64)
	for name, ok := range map[string]bool{
		"witness:acme": true, "witness:acme-2_x.eu": true, strings.Repeat("w", 60): true,
		"": false, strings.Repeat("w", 61): false, "witness acme": false, "witness:acme\n  " + fingerprint + "\x1b[8m": false, "witness:acme\r": false, "witness:\u202eemca": false,
		"witness:\u0430cme": false, "witness:acme(" + fingerprint + ")": false, "witness:" + fingerprint: false,
	} {
		for what, raw := range map[string][]byte{
			"witness": changed(1, func(p map[string]any, _ func(int) map[string]any) { p["witness"] = name }, 1),
			"key":     named(name), // in order but for its name
		} {
			_, err := ReadKeyList(raw, nil)
			if (err == nil) != ok {
				t.Errorf("the %s %q: %v", what, name, err)
			}
			if err != nil && strings.ContainsAny(err.Error(), "\n\r\x1b\u202e") {
				t.Errorf("the %s %q is painted into the error: %v", what, name, err)
			}
		}
	}
	if f := keyList(t, 1).Fingerprint(); len(f) != len(fingerprint) || !strings.HasPrefix(f, "sha256:") {
		t.Errorf("fingerprint %q", f)
	}
}

// The witness changed its key: its new list is asked for, once, without the user's key, and kept.
func TestAnUnknownKeyIsLookedUpInTheWitnessesOwnList(t *testing.T) {
	for _, r := range []struct {
		name            string
		list            []byte // nil: it does not publish one
		signs           int
		taken           bool
		behind, refused bool // what is said of an answer that is not taken
		other           bool // it answers another claim than the one sent
	}{
		{name: "the next list", list: claimtest.Lists(2), signs: 2, taken: true},
		{name: "a list of a key that ended", list: changed(3, nil, 1, 3), signs: 3, behind: true, refused: true},
		{name: "no list", signs: 2, behind: true, refused: true},
		{name: "a list without the key", list: claimtest.Lists(1), signs: 2, behind: true},
		// the key is known now, so other answers can count: this one alone is refused
		{name: "the next list, for another claim", list: claimtest.Lists(2), signs: 2, other: true},
	} {
		known := keyList(t, r.signs-1)
		asked := 0
		f := &fakeWitness{t: t, unsigned: true, reply: func(args map[string]any) map[string]any {
			a := okResult(signedAnswer(Supported, "tests-passed", "", "stmt"))
			if r.other {
				args = maps.Clone(args)
				args["assertion"] = args["assertion"] != true
			}
			claimtest.SignAs(r.signs, a, args)
			return a
		}}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			if q.URL.Path == "/api/witness/keys" {
				asked++
				if q.Header.Get("Authorization") != "" {
					t.Error("the user's key went with the request for the key list")
				}
				if r.list == nil {
					w.WriteHeader(http.StatusNotFound)
				}
				w.Write(r.list)
				return
			}
			f.ServeHTTP(w, q)
		}))
		var kept []byte
		c, err := New(Options{URL: srv.URL + "/mcp", Key: testKey, Home: t.TempDir(), HTTP: srv.Client(), Keys: known, NewKeys: func(b []byte) { kept = b }})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			res, err := c.Check(context.Background(), testsPassClaim())
			if (err == nil && res.Outcome == Supported) != r.taken {
				t.Fatalf("%s, check %d: %+v %v", r.name, i, res, err)
			}
			var no *NotTakenError
			if !r.taken && (!errors.As(err, &no) || no.Behind != r.behind || no.Refused != r.refused || no.Credits != 1 || !strings.HasSuffix(err.Error(), "(the call was paid for)")) {
				t.Errorf("%s, check %d: %+v", r.name, i, err)
			}
		}
		if r.taken && (asked != 1 || len(kept) == 0) || !r.taken && len(kept) != 0 {
			t.Errorf("%s: the list was asked for %d times, kept %d bytes", r.name, asked, len(kept))
		}
		srv.Close()
	}
}

// No call takes the user's key to a witness whose signing key is not known here.
func TestNoCallGoesToAWitnessWithoutKnownKeys(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { asked++; w.WriteHeader(500) }))
	defer srv.Close()
	c, err := New(Options{URL: srv.URL + "/mcp", Key: testKey, Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, _, agentErr := c.AgentKeys(ctx)
	_, keepErr := c.Keep(ctx, Result{RecordID: strings.Repeat("c", 64), Envelope: json.RawMessage("{}"), Disclosure: json.RawMessage("{}")}, false)
	_, shareErr := c.Share(ctx, strings.Repeat("c", 64), 30)
	_, checkErr := c.Check(ctx, testsPassClaim())
	for name, err := range map[string]error{"AgentKeys": agentErr, "Keep": keepErr, "Share": shareErr, "Check": checkErr} {
		if !errors.Is(err, ErrNoKeys) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if asked != 0 {
		t.Errorf("it was asked %d times", asked)
	}
}

func TestTheKitKnowsOneDroidsWitnessesOnly(t *testing.T) {
	for u, want := range map[string]string{DefaultURL: "witness:onedroid", "https://EVIDENCE-dev.onedroid.ai:443/mcp": "witness:onedroid-dev"} {
		if l := BuiltinKeys(u); l == nil || l.Witness != want {
			t.Errorf("%s: %v", u, l)
		}
	}
	for _, u := range []string{"http://127.0.0.1:8765/mcp", "https://evidence.onedroid.ai.example.com/mcp", "https://evidence.onedroid.ai:8443/mcp", "http://localhost/mcp"} {
		if l := BuiltinKeys(u); l != nil {
			t.Errorf("%s: %v", u, l)
		}
	}
}
