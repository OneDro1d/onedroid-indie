// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/agentkey"
	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
)

// With an agent key the account has added, every claim the hook sends is signed (SPEC M-20261128-SIGNER-KEYS A2-A4,
// A6, 28 Nov 2026: "all interactions with the platform
// can be signed by the agent ... this is optional"). Without one, or when the account does not have it, the claim goes
// unsigned exactly as before.

func agentKeyList(entries ...map[string]any) func() rcReply {
	return func() rcReply {
		keys := make([]any, 0, len(entries))
		for _, e := range entries {
			keys = append(keys, e)
		}
		ans := map[string]any{"witness_id": "witness:onedroid-dev", "keys": keys}
		return rcReply{Result: map[string]any{"content": []any{map[string]any{"type": "text", "text": "{}"}}, "structuredContent": ans}}
	}
}

func makeAgentKey(t *testing.T) agentkey.Key {
	t.Helper()
	if code, out, errs := rcRun(t, "", "agent-key", "init"); code != 0 {
		t.Fatalf("agent-key init: %d %s %s", code, out, errs)
	}
	p, _ := agentkey.DefaultPath()
	k, err := agentkey.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// verifyAgent checks the call's agent block: the key id, and agent_sig over the v1 message of the claim as received.
func verifyAgent(t *testing.T, c rcCall, k agentkey.Key, keyID string) {
	t.Helper()
	a := c.Agent
	if a == nil || a["agent_key_id"] != keyID {
		t.Fatalf("agent block %v, want key %s", a, keyID)
	}
	var statement any
	if !c.StatementNull {
		statement = c.Statement
	}
	claim := map[string]any{"method": c.Method, "method_major": c.MethodMajor, "params": c.Params, "assertion": c.Assertion,
		"statement": statement}
	refs := []string{}
	for _, e := range c.Evidence {
		sum := sha256.Sum256(e.Bytes)
		refs = append(refs, hex.EncodeToString(sum[:]))
	}
	msg, err := claimcheck.AgentMessageV1("witness:onedroid-dev", claim, refs, rcStr(a["nonce"]), rcStr(a["agent_time"]))
	if err != nil {
		t.Fatal(err)
	}
	sig, err := base64.StdEncoding.DecodeString(rcStr(a["agent_sig"]))
	if err != nil || !ed25519.Verify(ed25519.PublicKey(k.Public()), msg, sig) {
		t.Fatalf("agent_sig does not verify over the v1 message of the claim as sent")
	}
}

func TestRemoteSignsWithTheKeyTheAccountHas(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "show")
	k := makeAgentKey(t)
	f.agentKeys = agentKeyList(
		map[string]any{"agent_key_id": "ak_other", "agent": "agt_2", "public_key": base64.StdEncoding.EncodeToString(make([]byte, 32)), "revoked_at": nil},
		map[string]any{"agent_key_id": "ak_mine", "agent": "agt_1", "public_key": k.PublicB64(), "revoked_at": nil})

	a := stopWith(t, dir, tp, block(rcRow1))
	if !strings.Contains(a["systemMessage"], "witness: SUPPORTED") {
		t.Fatalf("turn 1: %v", a)
	}
	calls := f.claimCalls()
	if len(calls) != 1 {
		t.Fatalf("%d claim calls", len(calls))
	}
	verifyAgent(t, calls[0], k, "ak_mine")

	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "next turn"})
	stopWith(t, dir, tp, block(strings.Replace(rcRow1, "Reverse is defined", "Reverse is defined here", 1)))
	calls = f.claimCalls()
	if len(calls) != 2 {
		t.Fatalf("%d claim calls", len(calls))
	}
	verifyAgent(t, calls[1], k, "ak_mine")
	if calls[0].Agent["nonce"] == calls[1].Agent["nonce"] {
		t.Fatal("a nonce was used twice")
	}
	if f.keyLists != 1 {
		t.Errorf("the key list was read %d times; the key id is kept per address", f.keyLists)
	}
	if _, out, _ := rcRun(t, "", "agent-key"); !strings.Contains(out, "ak_mine") {
		t.Errorf("agent-key should name the account's key id:\n%s", out)
	}
}

func TestRemoteIsUnsignedWhenTheAccountLacksTheKey(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "show")
	makeAgentKey(t)
	f.agentKeys = agentKeyList() // the person has not added it yet
	a := stopWith(t, dir, tp, block(rcRow1))
	if !strings.Contains(a["systemMessage"], "witness: SUPPORTED") {
		t.Fatalf("turn 1: %v", a)
	}
	if c := f.claimCalls(); len(c) != 1 || c[0].Agent != nil {
		t.Fatalf("an unregistered key signed: %+v", c)
	}
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "next turn"})
	stopWith(t, dir, tp, block(rcRow2))
	if f.keyLists != 1 {
		t.Errorf("a key not found is looked up again only after an hour, or by agent-key: %d lookups", f.keyLists)
	}
	if _, out, _ := rcRun(t, "", "agent-key"); !strings.Contains(out, "not added") {
		t.Errorf("agent-key should say the account does not have the key:\n%s", out)
	}
	if f.keyLists != 2 {
		t.Errorf("agent-key looks the key up again: %d lookups", f.keyLists)
	}
}

func TestRemoteIsUnsignedWhenTheWitnessHasNoKeyList(t *testing.T) {
	f := &rcFake{reply: rcSupported} // agentKeys nil: the tool is unknown, as on a witness without agent keys
	dir, tp, _ := rcStart(t, f, nil, "show")
	makeAgentKey(t)
	a := stopWith(t, dir, tp, block(rcRow1))
	if !strings.Contains(a["systemMessage"], "witness: SUPPORTED") {
		t.Fatalf("a witness without claim_agent_keys must still check, unsigned: %v", a)
	}
	if c := f.claimCalls(); len(c) != 1 || c[0].Agent != nil {
		t.Fatalf("calls %+v", c)
	}
}

func TestRemoteForgetsAKeyIDTheWitnessRefuses(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "show")
	k := makeAgentKey(t)
	f.agentKeys = agentKeyList(map[string]any{"agent_key_id": "ak_mine", "agent": "agt_1", "public_key": k.PublicB64(), "revoked_at": nil})
	stopWith(t, dir, tp, block(rcRow1))

	f.mu.Lock()
	f.reply = func(rcCall) rcReply { return rcRefusal(403, "agent-key-revoked") }
	f.agentKeys = agentKeyList(map[string]any{"agent_key_id": "ak_mine", "agent": "agt_1", "public_key": k.PublicB64(), "revoked_at": "2026-11-28T13:00:00Z"})
	f.mu.Unlock()
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "two"})
	stopWith(t, dir, tp, block(rcRow2))

	f.mu.Lock()
	f.reply = rcSupported
	f.mu.Unlock()
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "three"})
	a := stopWith(t, dir, tp, block(rcRow3))
	calls := f.claimCalls()
	if len(calls) != 3 || calls[1].Agent == nil || calls[2].Agent != nil {
		t.Fatalf("after a refused key the next claim goes unsigned: %d calls, agents %v / %v", len(calls), calls[1].Agent, calls[len(calls)-1].Agent)
	}
	if f.keyLists != 2 || !strings.Contains(a["systemMessage"], "witness: SUPPORTED") {
		t.Fatalf("lookups %d, turn 3: %v", f.keyLists, a)
	}
}

func TestPurgeLeavesTheAgentKeyAlone(t *testing.T) {
	// the agent key is the person's, outside the record store: `uninstall --purge` removes the kept key ids
	// (claims-remote/) but never the key
	vhome, _ := uninstallEnv(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	makeAgentKey(t)
	p, _ := agentkey.DefaultPath()
	before, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(vhome, "claims-remote"), 0o700)
	os.WriteFile(filepath.Join(vhome, "claims-remote", "agent-keys.json"), []byte("{}\n"), 0o600)
	if code, out, errs := initRun(t, "uninstall", "--purge", "--yes"); code != 0 {
		t.Fatalf("purge: %d %s %s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(vhome, "claims-remote", "agent-keys.json")); err == nil {
		t.Error("the kept key ids survived --purge")
	}
	if after, err := os.ReadFile(p); err != nil || string(after) != string(before) {
		t.Fatalf("--purge touched the agent key: %v", err)
	}
	if _, err := os.Stat(p + ".pub"); err != nil {
		t.Fatalf("--purge removed the .pub: %v", err)
	}
}
