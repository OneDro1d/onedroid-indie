// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
)

var recID = strings.Repeat("c", 64)

func urlClaim() Claim {
	return Claim{Method: "match.text", MethodMajor: 1, Params: map[string]any{}, Assertion: true,
		Evidence: []Evidence{
			{Slot: "submitted", Name: "page.txt", MediaType: "text/plain", Bytes: []byte("hello")},
			{Slot: "page", Kind: KindURL, URL: "https://example.com/a", Capture: "page", MaxAge: 600},
		}}
}

// answerWith is signedAnswer with extra fields in the signed payload's predicate and in the disclosure body.
func answerWith(payloadExtra, bodyExtra map[string]any) map[string]any {
	a := signedAnswer("SUPPORTED", "match", "", "stmt")
	env := a["envelope"].(map[string]any)
	raw, _ := base64.StdEncoding.DecodeString(env["payload"].(string))
	var stmt map[string]any
	_ = json.Unmarshal(raw, &stmt)
	for k, v := range payloadExtra {
		stmt["predicate"].(map[string]any)[k] = v
	}
	nb, _ := json.Marshal(stmt)
	env["payload"] = base64.StdEncoding.EncodeToString(nb)
	for k, v := range bodyExtra {
		a["disclosure"].(map[string]any)["body"].(map[string]any)[k] = v
	}
	return a
}

func checkWith(t *testing.T, cl Claim, answer map[string]any) (Result, *fakeWitness) {
	t.Helper()
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any { return okResult(answer) }}
	srv := httptest.NewServer(f)
	defer srv.Close()
	res, err := newClient(t, srv, t.TempDir()).Check(context.Background(), cl)
	if err != nil {
		t.Fatal(err)
	}
	return res, f
}

func TestUrlAndObservationEvidenceWireShapes(t *testing.T) {
	cl := urlClaim()
	cl.Evidence = append(cl.Evidence,
		Evidence{Slot: "fresh", Kind: KindURL, URL: "https://example.com/b"}, // capture defaults to page, no max_age: fresh
		Evidence{Slot: "obs", Kind: KindObservation, ObservationID: "obs-123"})
	_, f := checkWith(t, cl, signedAnswer("SUPPORTED", "match", "", ""))
	ev := f.args[0]["evidence"].([]any)
	want := []map[string]any{
		{"slot": "submitted", "kind": "object", "content_b64": base64.StdEncoding.EncodeToString([]byte("hello")), "name": "page.txt", "media_type": "text/plain"},
		{"slot": "page", "kind": "url", "url": "https://example.com/a", "capture": "page", "max_age": float64(600)},
		{"slot": "fresh", "kind": "url", "url": "https://example.com/b", "capture": "page"},
		{"slot": "obs", "kind": "observation", "id": "obs-123"},
	}
	if len(ev) != len(want) {
		t.Fatalf("%d evidence items: %v", len(ev), ev)
	}
	for i := range want {
		if !reflect.DeepEqual(ev[i], any(want[i])) {
			t.Errorf("item %d: got %v, want %v", i, ev[i], want[i])
		}
	}
}

func TestBadEvidenceIsRefusedBeforeAnythingIsSent(t *testing.T) {
	bad := []Evidence{
		{Slot: "p", Kind: KindURL},
		{Slot: "p", Kind: KindURL, URL: "https://x.test/", Capture: "video"},
		{Slot: "p", Kind: KindURL, URL: "https://x.test/", MaxAge: -1},
		{Slot: "p", Kind: KindObservation},
		{Slot: "p", Kind: "record", ObservationID: "x"},
	}
	for _, e := range bad {
		f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any { return okResult(signedAnswer("SUPPORTED", "x", "", "")) }}
		srv := httptest.NewServer(f)
		cl := urlClaim()
		cl.Evidence = []Evidence{e}
		_, err := newClient(t, srv, t.TempDir()).Check(context.Background(), cl)
		srv.Close()
		if err == nil || len(f.calls) != 0 {
			t.Errorf("%+v: err %v, %d calls", e, err, len(f.calls))
		}
	}
}

func TestPublicClaimSendsVisibilityPublicAndConsent(t *testing.T) {
	cl := testsPassClaim()
	cl.Public = true
	_, f := checkWith(t, cl, signedAnswer("SUPPORTED", "tests-passed", "", ""))
	a := f.args[0]
	opt := a["options"].(map[string]any)
	if opt["visibility"] != "public" || a["consent"] != true {
		t.Fatalf("public: options %v, consent %v", opt, a["consent"])
	}
	if opt["wait"] != float64(defaultWait) {
		t.Fatalf("options: %v", opt)
	}
	// the idempotency key of a public claim differs from the private one (a different request)
	_, f2 := checkWith(t, testsPassClaim(), signedAnswer("SUPPORTED", "tests-passed", "", ""))
	if a["idempotency_key"] == f2.args[0]["idempotency_key"] {
		t.Fatal("a public and a private claim share an idempotency key")
	}
}

func TestPrivateClaimSendsNoConsentAndPrivateVisibility(t *testing.T) {
	_, f := checkWith(t, testsPassClaim(), signedAnswer("SUPPORTED", "tests-passed", "", ""))
	if _, ok := f.args[0]["consent"]; ok {
		t.Fatalf("a private claim sent consent: %v", f.args[0])
	}
	if f.args[0]["options"].(map[string]any)["visibility"] != "private" {
		t.Fatalf("options: %v", f.args[0]["options"])
	}
}

func TestPublicJudgeClaimKeepsAllowProviderAndModels(t *testing.T) {
	cl := Claim{Method: "judge.supports", MethodMajor: 1, Params: map[string]any{}, Assertion: true, Statement: "s", Public: true,
		Evidence: []Evidence{{Slot: "evidence", Kind: KindObservation, ObservationID: "o1"}}}
	_, f := checkWith(t, cl, signedAnswer("SUPPORTED", "judged-supports", "", "s"))
	opt := f.args[0]["options"].(map[string]any)
	m, _ := opt["models"].(map[string]any)
	if opt["visibility"] != "public" || opt["allow_provider"] != true || m["count"] != float64(1) || f.args[0]["consent"] != true {
		t.Fatalf("public judge: %v", f.args[0])
	}
}

// A public record carries its evidence list and relied_on in the signed payload (record.build: subject = claim id,
// predicate as given); the url item's observations are the ids.
func TestObservationIDsAreReadFromAPublicPayload(t *testing.T) {
	a := answerWith(map[string]any{
		"evidence": []any{
			map[string]any{"slot": "submitted", "kind": "object", "sha256": strings.Repeat("a", 64)},
			map[string]any{"slot": "page", "kind": "url", "url": "https://example.com/a", "capture": "page", "observations": []any{"obs-1", "obs-2"}},
			map[string]any{"slot": "o", "kind": "observation", "id": "obs-3"},
		},
		"relied_on": []any{
			map[string]any{"id": "obs-1", "kind": "observation", "signer": "k1", "trusted": true},
			map[string]any{"id": "obs-4", "kind": "observation", "signer": "k1", "trusted": true},
		},
	}, nil)
	res, _ := checkWith(t, urlClaim(), a)
	if want := []string{"obs-1", "obs-2", "obs-3", "obs-4"}; !reflect.DeepEqual(res.Observations, want) {
		t.Fatalf("observations %v, want %v", res.Observations, want)
	}
}

// A private record's payload holds commitments only (record.build, PRIVATE_KEYS): its observations are in the disclosure body.
func TestObservationIDsAreReadFromAPrivateDisclosureBody(t *testing.T) {
	a := answerWith(nil, map[string]any{
		"evidence": []any{
			map[string]any{"slot": "page", "kind": "url", "url": "https://example.com/a", "capture": "page", "observations": []any{"obs-9"}},
		},
		"relied_on": []any{map[string]any{"id": "obs-9", "kind": "observation"}, map[string]any{"id": "obs-8", "kind": "observation"}},
	})
	res, _ := checkWith(t, urlClaim(), a)
	if want := []string{"obs-9", "obs-8"}; !reflect.DeepEqual(res.Observations, want) {
		t.Fatalf("observations %v, want %v", res.Observations, want)
	}
}

func TestObservationIDsFromReliedOnAloneAndNoneForAnObjectRecord(t *testing.T) {
	a := answerWith(map[string]any{"relied_on": []any{map[string]any{"id": "obs-7", "kind": "observation"}}}, nil)
	res, _ := checkWith(t, urlClaim(), a)
	if want := []string{"obs-7"}; !reflect.DeepEqual(res.Observations, want) {
		t.Fatalf("relied_on alone: %v, want %v", res.Observations, want)
	}
	a = answerWith(map[string]any{"evidence": []any{map[string]any{"slot": "s", "kind": "object", "sha256": strings.Repeat("a", 64)}},
		"relied_on": []any{}}, nil)
	res, _ = checkWith(t, testsPassClaim(), a)
	if len(res.Observations) != 0 {
		t.Fatalf("an object-only record relied on %v", res.Observations)
	}
}

func TestAgentSignatureCoversUrlAndObservationRefs(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any { return okResult(signedAnswer("SUPPORTED", "m", "", "")) }}
	srv := httptest.NewServer(f)
	defer srv.Close()
	sg := newTestSigner()
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	c, err := New(Options{URL: srv.URL + "/mcp", Keys: testKeys(t), Key: testKey, Home: t.TempDir(), HTTP: srv.Client(), Now: func() time.Time { return now },
		Agent: &Agent{KeyID: "ak", WitnessID: "witness:x", Signer: sg}})
	if err != nil {
		t.Fatal(err)
	}
	cl := urlClaim()
	cl.Evidence = append(cl.Evidence, Evidence{Slot: "o", Kind: KindObservation, ObservationID: "obs-1"})
	if _, err := c.Check(context.Background(), cl); err != nil {
		t.Fatal(err)
	}
	ag := f.args[0]["agent"].(map[string]any)
	w, _ := wireClaim(cl)
	// the refs: an object's sha256, a url item's requested URL, an observation's id (README_CLAIM decision 43)
	refs := []string{"2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", "https://example.com/a", "obs-1"}
	msg, err := AgentMessageV1("witness:x", w, refs, ag["nonce"].(string), "2026-11-29T12:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	sig, _ := base64.StdEncoding.DecodeString(ag["agent_sig"].(string))
	if !ed25519.Verify(sg.k.Public().(ed25519.PublicKey), msg, sig) {
		t.Fatal("agent_sig does not verify over the object sha256, the url and the observation id")
	}
}

// --- Keep and Share ---

func keepAnswer(visibility string, already bool) map[string]any {
	return map[string]any{"record_id": recID, "visibility": visibility, "link": "https://evidence.example/r/" + recID,
		"kept_at": "2026-11-29T10:00:00Z", "already_kept": already, "seal": map[string]any{"state": "pending"}, "ndim": nil}
}

func privateResult() Result {
	a := signedAnswer("SUPPORTED", "m", "", "stmt")
	env, _ := json.Marshal(a["envelope"])
	dis, _ := json.Marshal(a["disclosure"])
	return Result{RecordID: recID, Envelope: env, Disclosure: dis}
}

func TestKeepPrivateSendsTheEnvelopeAndTheDisclosureNoConsent(t *testing.T) {
	f := &fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any { return okResult(keepAnswer("private", false)) }}
	srv := httptest.NewServer(f)
	defer srv.Close()
	rec := privateResult()
	home := t.TempDir()
	ks, err := newClient(t, srv, home).Keep(context.Background(), rec, false)
	if err != nil {
		t.Fatal(err)
	}
	if ks.RecordID != recID || ks.Visibility != "private" || ks.Link != "https://evidence.example/r/"+recID || ks.AlreadyKept || ks.KeptAt == "" {
		t.Fatalf("state %+v", ks)
	}
	if f.tools[0] != "claim_keep" {
		t.Fatalf("tool %v", f.tools)
	}
	a := f.args[0]
	if a["record_id"] != recID {
		t.Fatalf("args %v", a)
	}
	if _, ok := a["consent"]; ok {
		t.Fatalf("a private keep sent consent: %v", a)
	}
	env, _ := json.Marshal(a["envelope"])
	dis, _ := json.Marshal(a["disclosure"])
	if !jsonEqual(env, rec.Envelope) || !jsonEqual(dis, rec.Disclosure) {
		t.Fatalf("the envelope or disclosure was not sent as it came:\n%s\n%s", env, dis)
	}
	conns, _ := egress.Read(home)
	if len(conns) != 3 {
		t.Fatalf("%d egress lines, want 3: %+v", len(conns), conns)
	}
}

func TestKeepPublicSendsConsentAndNoDisclosure(t *testing.T) {
	f := &fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any { return okResult(keepAnswer("public", true)) }}
	srv := httptest.NewServer(f)
	defer srv.Close()
	rec := privateResult()
	rec.Disclosure = nil // a public record has none
	ks, err := newClient(t, srv, t.TempDir()).Keep(context.Background(), rec, true)
	if err != nil {
		t.Fatal(err)
	}
	if ks.Visibility != "public" || !ks.AlreadyKept {
		t.Fatalf("state %+v", ks)
	}
	a := f.args[0]
	if a["consent"] != true {
		t.Fatalf("a public keep needs consent true: %v", a)
	}
	if _, ok := a["disclosure"]; ok {
		t.Fatalf("a public keep sent a disclosure: %v", a)
	}
}

func TestKeepRefusesWhatCannotBeKeptWithoutCalling(t *testing.T) {
	f := &fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any { return okResult(keepAnswer("private", false)) }}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, t.TempDir())
	noDis := privateResult()
	noDis.Disclosure = nil
	noEnv := privateResult()
	noEnv.Envelope = nil
	badID := privateResult()
	badID.RecordID = "nope"
	for name, r := range map[string]Result{"no disclosure": noDis, "no envelope": noEnv, "bad id": badID} {
		if _, err := c.Keep(context.Background(), r, false); err == nil {
			t.Errorf("%s: kept", name)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("calls were made: %v", f.calls)
	}
}

func TestKeepRefusalIsAServiceErrorAndAnotherRecordIsRefused(t *testing.T) {
	f := &fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any {
		sc := map[string]any{"status": 422, "code": "disclosure-mismatch", "error": "the disclosure does not match"}
		text, _ := json.Marshal(sc)
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": sc, "isError": true}
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	_, err := newClient(t, srv, t.TempDir()).Keep(context.Background(), privateResult(), false)
	se, ok := err.(*ServiceError)
	if !ok || se.Status != 422 || se.Code != "disclosure-mismatch" {
		t.Fatalf("got %v", err)
	}
	other := keepAnswer("private", false)
	other["record_id"] = strings.Repeat("d", 64)
	f2 := &fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any { return okResult(other) }}
	srv2 := httptest.NewServer(f2)
	defer srv2.Close()
	if _, err := newClient(t, srv2, t.TempDir()).Keep(context.Background(), privateResult(), false); err == nil {
		t.Fatal("an answer for another record was taken")
	}
}

const shareToken = "wst_SECRET_capability_token_0123456789"

func shareAnswer() map[string]any {
	return map[string]any{"token_id": "tok_1", "token": shareToken, "link": "https://evidence.example/r/" + recID + "?token=" + shareToken,
		"expires_at": "2026-12-29T10:00:00Z", "evidence": false}
}

func TestShareAsksForTheDaysAndReturnsIDLinkAndExpiry(t *testing.T) {
	f := &fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any { return okResult(shareAnswer()) }}
	srv := httptest.NewServer(f)
	defer srv.Close()
	home := t.TempDir()
	sh, err := newClient(t, srv, home).Share(context.Background(), recID, 30)
	if err != nil {
		t.Fatal(err)
	}
	if sh.TokenID != "tok_1" || sh.ExpiresAt != "2026-12-29T10:00:00Z" || !strings.HasPrefix(sh.Link, "https://evidence.example/r/"+recID) {
		t.Fatalf("share %+v", sh)
	}
	if f.tools[0] != "claim_share_create" || f.args[0]["record_id"] != recID || f.args[0]["days"] != float64(30) {
		t.Fatalf("call %v %v", f.tools, f.args)
	}
	if strings.Contains(sh.String(), shareToken) || strings.Contains(fmt.Sprintf("%v %+v %#v", sh, sh, sh), shareToken) {
		t.Fatal("a printed Share gives the token away")
	}
	b, _ := os.ReadFile(filepath.Join(home, "egress.jsonl"))
	if strings.Contains(string(b), shareToken) || strings.Contains(string(b), testKey) {
		t.Fatalf("the egress log holds the token or the key: %s", b)
	}
	conns, _ := egress.Read(home)
	if len(conns) != 3 || conns[2].Path != "/mcp" || conns[2].Cmd != "hook stop" {
		t.Fatalf("egress: %+v", conns)
	}
}

func TestShareDaysAndIDAreCheckedBeforeCalling(t *testing.T) {
	f := &fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any { return okResult(shareAnswer()) }}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, t.TempDir())
	for _, d := range []int{0, -1, 366} {
		if _, err := c.Share(context.Background(), recID, d); err == nil {
			t.Errorf("%d days accepted", d)
		}
	}
	if _, err := c.Share(context.Background(), "short", 30); err == nil {
		t.Error("a bad id accepted")
	}
	if len(f.calls) != 0 {
		t.Fatalf("calls: %v", f.calls)
	}
}

// Whatever goes wrong with a share, the token (and the link that holds it) is in no error text.
func TestAShareTokenNeverReachesAnError(t *testing.T) {
	answers := map[string]map[string]any{
		"no id":      {"token": shareToken, "link": "https://e.example/r/x?token=" + shareToken},
		"no link":    {"token_id": "t", "token": shareToken},
		"bad shape":  {"token_id": 5, "token": shareToken, "link": "https://e.example/?token=" + shareToken},
		"no expires": {"token_id": "t", "token": shareToken, "link": "https://e.example/?token=" + shareToken, "expires_at": 7},
	}
	for name, ans := range answers {
		f := &fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any { return okResult(ans) }}
		srv := httptest.NewServer(f)
		home := t.TempDir()
		sh, err := newClient(t, srv, home).Share(context.Background(), recID, 30)
		srv.Close()
		if err == nil {
			t.Errorf("%s: accepted: %+v", name, sh)
			continue
		}
		if strings.Contains(err.Error(), shareToken) || strings.Contains(err.Error(), "token="+shareToken) {
			t.Errorf("%s: the token is in the error: %v", name, err)
		}
		if b, _ := os.ReadFile(filepath.Join(home, "egress.jsonl")); strings.Contains(string(b), shareToken) {
			t.Errorf("%s: the token is in the egress log", name)
		}
	}
	// a witness refusal that echoes the token in its text: the service error is the witness's own text, and the
	// token this client received earlier is not in it. A transport failure carries no token either.
	srv := httptest.NewServer(&fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any {
		sc := map[string]any{"status": 403, "code": "forbidden", "error": "not your record"}
		text, _ := json.Marshal(sc)
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": sc, "isError": true}
	}})
	defer srv.Close()
	_, err := newClient(t, srv, t.TempDir()).Share(context.Background(), recID, 30)
	if se, ok := err.(*ServiceError); !ok || se.Status != 403 || strings.Contains(err.Error(), shareToken) {
		t.Fatalf("got %v", err)
	}
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}
