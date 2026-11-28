// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// testdata/agent-ref-50c4fb8.json was made by the witness's own claim_witness/jcs.py at onedroid-witness 50c4fb8 and the
// Python `cryptography` Ed25519 signer (28 Nov 2026), not by this package: canonical bytes for values that
// exercise RFC 8785's key order (UTF-16 code units) and string escapes, and one v1 agent message with its signature.
type agentRef struct {
	JCS []struct {
		Value        json.RawMessage `json:"value"`
		CanonicalB64 string          `json:"canonical_b64"`
	} `json:"jcs"`
	V1 struct {
		Claim        json.RawMessage `json:"claim"`
		Refs         []string        `json:"refs"`
		WitnessID    string          `json:"witness_id"`
		Nonce        string          `json:"nonce"`
		AgentTime    string          `json:"agent_time"`
		ClaimID      string          `json:"claim_id"`
		MessageB64   string          `json:"message_b64"`
		SeedHex      string          `json:"seed_hex"`
		PublicKeyB64 string          `json:"public_key_b64"`
		AgentSig     string          `json:"agent_sig"`
	} `json:"v1"`
}

func loadAgentRef(t *testing.T) agentRef {
	t.Helper()
	b, err := os.ReadFile("testdata/agent-ref-50c4fb8.json")
	if err != nil {
		t.Fatal(err)
	}
	var r agentRef
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func decodeWire(t *testing.T, raw []byte) any {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCanonicalMatchesTheWitnessJCS(t *testing.T) {
	r := loadAgentRef(t)
	if len(r.JCS) < 7 {
		t.Fatalf("only %d reference values", len(r.JCS))
	}
	for i, c := range r.JCS {
		got, err := Canonical(decodeWire(t, c.Value))
		if err != nil {
			t.Fatalf("value %d: %v", i, err)
		}
		want, _ := base64.StdEncoding.DecodeString(c.CanonicalB64)
		if !bytes.Equal(got, want) {
			t.Errorf("value %d:\n got %s\nwant %s", i, got, want)
		}
	}
}

func TestCanonicalRefusesWhatTheWitnessRefuses(t *testing.T) {
	for _, v := range []any{1.5, json.Number("1.5"), json.Number("9007199254740992"), json.Number("1e3"), "bad \xff utf-8",
		map[string]any{"k": []any{struct{}{}}}} {
		if b, err := Canonical(v); err == nil {
			t.Errorf("%#v: want an error, got %s", v, b)
		}
	}
	// a whole float64 (encoding/json without UseNumber) is the integer it holds
	if b, err := Canonical(map[string]any{"n": float64(3), "i": 7, "s": []string{"b", "a"}}); err != nil || string(b) != `{"i":7,"n":3,"s":["b","a"]}` {
		t.Errorf("Go values: %s %v", b, err)
	}
}

func TestAgentMessageV1AndSignatureMatchTheWitness(t *testing.T) {
	r := loadAgentRef(t).V1
	claim := decodeWire(t, r.Claim).(map[string]any)
	id, err := ClaimID(claim)
	if err != nil || id != r.ClaimID {
		t.Fatalf("claim id %s %v, want %s", id, err, r.ClaimID)
	}
	msg, err := AgentMessageV1(r.WitnessID, claim, r.Refs, r.Nonce, r.AgentTime)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := base64.StdEncoding.DecodeString(r.MessageB64)
	if !bytes.Equal(msg, want) {
		t.Fatalf("message:\n got %s\nwant %s", msg, want)
	}
	seed, _ := hex.DecodeString(r.SeedHex)
	key := ed25519.NewKeyFromSeed(seed)
	if got := base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)); got != r.PublicKeyB64 {
		t.Fatalf("public key %s, want %s", got, r.PublicKeyB64)
	}
	if got := base64.StdEncoding.EncodeToString(ed25519.Sign(key, msg)); got != r.AgentSig {
		t.Fatalf("signature %s, want %s", got, r.AgentSig)
	}
}

// The witness team's official vectors (onedroid-witness c9b8f26, claim_witness/vectors/vectors.json agent_messages,
// copied unchanged into testdata/agent-vectors-c9b8f26.json): the v1 message bytes and signature, byte for byte.
func TestOfficialV1VectorIsReproduced(t *testing.T) {
	b, err := os.ReadFile("testdata/agent-vectors-c9b8f26.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		AgentMessages struct {
			PublicB64 string `json:"public_b64"`
			SeedHex   string `json:"seed_hex"`
			V1        struct {
				AgentSig  string          `json:"agent_sig"`
				AgentTime string          `json:"agent_time"`
				Claim     json.RawMessage `json:"claim"`
				Evidence  []string        `json:"evidence"`
				Message   string          `json:"message"`
				Nonce     string          `json:"nonce"`
			} `json:"v1"`
		} `json:"agent_messages"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	am, v := f.AgentMessages, f.AgentMessages.V1
	if v.Message == "" || v.AgentSig == "" {
		t.Fatal("the vector file has no v1 vector")
	}
	// the witness id is the one the message names (the vectors use "witness:vectors")
	var m struct {
		WitnessID string `json:"witness_id"`
	}
	if err := json.Unmarshal([]byte(v.Message), &m); err != nil || m.WitnessID == "" {
		t.Fatalf("message without witness_id: %v", err)
	}
	msg, err := AgentMessageV1(m.WitnessID, decodeWire(t, v.Claim).(map[string]any), v.Evidence, v.Nonce, v.AgentTime)
	if err != nil {
		t.Fatal(err)
	}
	if string(msg) != v.Message {
		t.Fatalf("v1 message:\n got %s\nwant %s", msg, v.Message)
	}
	seed, _ := hex.DecodeString(am.SeedHex)
	key := ed25519.NewKeyFromSeed(seed)
	if got := base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)); got != am.PublicB64 {
		t.Fatalf("public key %s, want %s", got, am.PublicB64)
	}
	if got := base64.StdEncoding.EncodeToString(ed25519.Sign(key, msg)); got != v.AgentSig {
		t.Fatalf("v1 signature %s, want %s", got, v.AgentSig)
	}
}

// What Indie signs is the claim as it goes on the wire: a Claim's five fields through JSON, so a Go value that JSON
// changes (a string that is not UTF-8, a float) is signed as the witness will read it.
func TestTheSignedClaimIsTheClaimAsSent(t *testing.T) {
	r := loadAgentRef(t).V1
	cl := Claim{Method: "tests.pass", MethodMajor: 1, Params: map[string]any{"expect": "pass", "runner": "go test -json"}, Assertion: true}
	w, err := wireClaim(cl)
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := ClaimID(w); id != r.ClaimID {
		t.Fatalf("the Claim's id %s differs from the reference %s", id, r.ClaimID)
	}
	cl.Statement = "bad \xff byte"
	cl.Method = "judge.supports"
	w, err = wireClaim(cl)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := w["statement"].(string); !strings.Contains(s, "\ufffd") {
		t.Fatalf("statement as sent: %q", s)
	}
}
