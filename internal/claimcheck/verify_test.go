// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	a["envelope"] = claimtest.Seal(st)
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

// list is a key list with a second key, signed by the stand-in's key.
func list(t *testing.T, f func(p map[string]any)) []byte {
	t.Helper()
	var w struct {
		Envelope struct{ Payload string } `json:"envelope"`
	}
	json.Unmarshal(claimtest.List(), &w)
	b, _ := base64.StdEncoding.DecodeString(w.Envelope.Payload)
	var st map[string]any
	json.Unmarshal(b, &st)
	f(st["predicate"].(map[string]any))
	out, _ := json.Marshal(map[string]any{"envelope": claimtest.Seal(st)})
	return out
}

func addKey(p map[string]any) {
	p["seq"] = 2
	p["keys"] = append(p["keys"].([]any), map[string]any{"key_id": "witness:test:2", "alg": "ed25519", "public": "cHFH1q+LqsBxBJGqptAFvncmuEdAcgl8K6XIw5sWAaQ=",
		"valid_from": "2026-12-01T00:00:00Z", "valid_to": nil, "revoked_at": nil})
}

func TestANewKeyListCountsOnlyFromAKeyAlreadyTrusted(t *testing.T) {
	trusted := testKeys(t)
	if l, err := ReadKeyList(list(t, addKey), trusted); err != nil || len(l.Keys) != 2 {
		t.Fatalf("a newer list signed by a trusted key: %v", err)
	}
	newer, _ := ReadKeyList(list(t, addKey), trusted)
	for _, c := range []struct {
		name, why string
		raw       []byte
		trusted   *KeyList
	}{
		{"signed by nobody trusted here", "not signed by a key that is trusted", list(t, addKey), BuiltinKeys(DefaultURL)},
		{"another witness's", "is of the witness", list(t, func(p map[string]any) { p["witness"] = "witness:else" }), trusted},
		{"older than the one known", "older", claimtest.List(), newer},
		{"without a key known here", "leaves out", list(t, func(p map[string]any) { addKey(p); p["keys"] = p["keys"].([]any)[:1] }), newer},
		{"with a known key changed", "changes or leaves out", list(t, func(p map[string]any) {
			addKey(p)
			p["keys"].([]any)[0].(map[string]any)["public"] = "cHFH1q+LqsBxBJGqptAFvncmuEdAcgl8K6XIw5sWAaQ="
		}), trusted},
	} {
		if l, err := ReadKeyList(c.raw, c.trusted); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v %v", c.name, l, err)
		}
	}
}

// The witness changed its key: its new list is asked for, once, without the user's key, and kept.
func TestAnUnknownKeyIsLookedUpInTheWitnessesOwnList(t *testing.T) {
	old := &KeyList{Witness: "witness:test", Seq: 1, Keys: append([]TrustedKey(nil), testKeys(t).Keys...)}
	old.Keys[0].ID = "witness:test:0" // the key that signed the published list, under the id this kit knows
	published := func() []byte {
		var w map[string]any
		json.Unmarshal(list(t, func(p map[string]any) {
			k := p["keys"].([]any)[0].(map[string]any)
			was := map[string]any{}
			for a, b := range k {
				was[a] = b
			}
			was["key_id"] = "witness:test:0"
			p["keys"], p["seq"] = []any{was, k}, 2
		}), &w)
		w["envelope"].(map[string]any)["signatures"].([]any)[0].(map[string]any)["keyid"] = "witness:test:0"
		b, _ := json.Marshal(w)
		return b
	}
	asked := 0
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any {
		return okResult(signedAnswer(Supported, "tests-passed", "", "stmt"))
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/witness/keys" {
			asked++
			if r.Header.Get("Authorization") != "" {
				t.Error("the user's key went with the request for the key list")
			}
			w.Write(published())
			return
		}
		f.ServeHTTP(w, r)
	}))
	defer srv.Close()
	var kept []byte
	c, err := New(Options{URL: srv.URL + "/mcp", Key: testKey, Home: t.TempDir(), HTTP: srv.Client(), Keys: old, NewKeys: func(b []byte) { kept = b }})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if r, err := c.Check(context.Background(), testsPassClaim()); err != nil || r.Outcome != Supported {
			t.Fatalf("check %d: %+v %v", i, r, err)
		}
	}
	if asked != 1 || len(kept) == 0 {
		t.Errorf("the list was asked for %d times, kept %d bytes", asked, len(kept))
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
