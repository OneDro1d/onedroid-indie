// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"
)

type testSigner struct{ k ed25519.PrivateKey }

func (s testSigner) PublicB64() string {
	return base64.StdEncoding.EncodeToString(s.k.Public().(ed25519.PublicKey))
}
func (s testSigner) Sign(m []byte) []byte { return ed25519.Sign(s.k, m) }

func newTestSigner() testSigner {
	return testSigner{ed25519.NewKeyFromSeed(make([]byte, 32))}
}

// SPEC M-20261128-SIGNER-KEYS A6 (witness team, 28 Nov): claim_agent_keys answers {"witness_id", "keys": [...]}, the
// witness's GET /v1/agent-keys passed through.
func TestAgentKeysReadsTheWitnessIDAndTheKeys(t *testing.T) {
	sg := newTestSigner()
	f := &fakeWitness{t: t, anyTool: true, reply: func(args map[string]any) map[string]any {
		return okResult(map[string]any{"witness_id": "witness:onedroid-dev", "keys": []any{
			map[string]any{"agent_key_id": "ak_old", "agent": "agt_1", "public_key": sg.PublicB64(), "label": nil,
				"created_at": "2026-11-01T00:00:00Z", "revoked_at": "2026-11-02T00:00:00Z"},
			map[string]any{"agent_key_id": "ak_new", "agent": "agt_1", "public_key": sg.PublicB64(), "label": "laptop",
				"created_at": "2026-11-28T00:00:00Z", "revoked_at": nil},
			map[string]any{"agent_key_id": "ak_other", "agent": "agt_2", "public_key": base64.StdEncoding.EncodeToString(make([]byte, 32)),
				"created_at": "2026-11-28T00:00:00Z", "revoked_at": nil},
		}})
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, t.TempDir())
	wid, keys, err := c.AgentKeys(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if wid != "witness:onedroid-dev" || len(keys) != 3 {
		t.Fatalf("witness id %q, %d keys", wid, len(keys))
	}
	if id, ok := MatchAgentKey(keys, sg.PublicB64()); !ok || id != "ak_new" {
		t.Fatalf("match: %q %v, want the key that is not revoked", id, ok)
	}
	if _, ok := MatchAgentKey(keys[:1], sg.PublicB64()); ok {
		t.Fatal("a revoked key matched")
	}
	if _, ok := MatchAgentKey(keys, base64.StdEncoding.EncodeToString([]byte("not a key"))); ok {
		t.Fatal("an unknown key matched")
	}
	if len(f.args) != 1 || len(f.args[0]) != 0 {
		t.Fatalf("claim_agent_keys arguments: %v", f.args)
	}
}

func TestAgentKeysNeedsTheWitnessID(t *testing.T) {
	f := &fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any {
		return okResult(map[string]any{"keys": []any{}})
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	if _, _, err := newClient(t, srv, t.TempDir()).AgentKeys(context.Background()); err == nil {
		t.Fatal("an answer without witness_id was taken")
	}
}

var nonceRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{8,128}$`)

// With an agent, every claim_check carries agent {agent_key_id, agent_sig, nonce, agent_time}: agent_sig over the v1
// message (AgentMessageV1) of the claim as sent and its evidence refs, a fresh nonce each time, and the same
// Idempotency-Key as without an agent (A6: the witness leaves `agent` out of the request hash).
func TestCheckSignsEachClaimWithTheAgentKey(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any {
		return okResult(signedAnswer("SUPPORTED", "tests-passed", "", "x"))
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	sg := newTestSigner()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	c, err := New(Options{URL: srv.URL + "/mcp", Keys: testKeys(t), Key: testKey, Home: t.TempDir(), Version: "test", HTTP: srv.Client(),
		Now: func() time.Time { return now }, Agent: &Agent{KeyID: "ak_new", WitnessID: "witness:onedroid-dev", Signer: sg}})
	if err != nil {
		t.Fatal(err)
	}
	plain := newClient(t, srv, t.TempDir())
	cl := testsPassClaim()
	for i := 0; i < 2; i++ {
		if _, err := c.Check(context.Background(), cl); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plain.Check(context.Background(), cl); err != nil {
		t.Fatal(err)
	}
	if len(f.args) != 3 {
		t.Fatalf("%d calls", len(f.args))
	}
	w, _ := wireClaim(cl)
	sum := sha256.Sum256(cl.Evidence[0].Bytes)
	refs := []string{hex.EncodeToString(sum[:])}
	nonces := map[string]bool{}
	for i, a := range f.args[:2] {
		ag, ok := a["agent"].(map[string]any)
		if !ok || len(ag) != 4 {
			t.Fatalf("call %d: agent %v", i, a["agent"])
		}
		if ag["agent_key_id"] != "ak_new" || ag["agent_time"] != "2026-11-28T12:00:00Z" {
			t.Fatalf("call %d: agent %v", i, ag)
		}
		nonce, _ := ag["nonce"].(string)
		if !nonceRe.MatchString(nonce) || nonces[nonce] {
			t.Fatalf("call %d: nonce %q (fresh, 8-128 of [A-Za-z0-9_.:-])", i, nonce)
		}
		nonces[nonce] = true
		msg, err := AgentMessageV1("witness:onedroid-dev", w, refs, nonce, "2026-11-28T12:00:00Z")
		if err != nil {
			t.Fatal(err)
		}
		sig, err := base64.StdEncoding.DecodeString(ag["agent_sig"].(string))
		if err != nil || !ed25519.Verify(sg.k.Public().(ed25519.PublicKey), msg, sig) {
			t.Fatalf("call %d: agent_sig does not verify over the v1 message", i)
		}
		if a["idempotency_key"] != f.args[2]["idempotency_key"] {
			t.Fatalf("call %d: the agent block changed the Idempotency-Key", i)
		}
	}
	if _, ok := f.args[2]["agent"]; ok {
		t.Fatal("a client without an agent sent an agent block")
	}
}
