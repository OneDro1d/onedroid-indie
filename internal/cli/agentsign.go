// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/agentkey"
	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// Signing the remote check's claims with the agent's own key (SPEC M-20261128-SIGNER-KEYS A2-A4, A6). Optional: with no
// key file, or a key the account has not added, every claim goes unsigned exactly as before.
//
// The account's id for the key (agent_key_id) and the witness id come from claim_agent_keys and are kept per witness
// address in claims-remote/agent-keys.json, so dev and production stay apart. A key the account does not have is looked
// up again after agentKeyRecheck, or at once by `onedroid claims remote agent-key`. A refusal that names the key
// (agentKeyRefusals) drops what is kept: the next turn looks it up again.

const (
	agentKeyRecheck = time.Hour
	agentKeyLookup  = 10 * time.Second
)

// agentKeyRefusals are the witness's refusals of an agent block that say the kept key id is no longer good.
var agentKeyRefusals = map[string]bool{"agent-key-not-yours": true, "agent-key-revoked": true, "bad-agent-signature": true}

type agentKeyEntry struct {
	Public    string    `json:"public_key"`   // the key file's public key when this was looked up
	KeyID     string    `json:"agent_key_id"` // "" = the account does not have it
	WitnessID string    `json:"witness_id"`
	Checked   time.Time `json:"checked"`
	Err       string    `json:"error,omitempty"` // the lookup failed: kept as "not found" until the recheck
}

func agentCachePath(s recorder.Store) string { return filepath.Join(remoteDir(s), "agent-keys.json") }

func loadAgentCache(s recorder.Store) map[string]agentKeyEntry {
	m := map[string]agentKeyEntry{}
	if b, err := os.ReadFile(agentCachePath(s)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func saveAgentCache(s recorder.Store, m map[string]agentKeyEntry) {
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return
	}
	if os.MkdirAll(remoteDir(s), 0o700) == nil {
		_ = safefile.WriteAtomic(agentCachePath(s), append(b, '\n'), 0o600)
	}
}

func forgetAgentKeys(s recorder.Store) { os.Remove(agentCachePath(s)) }

// remoteAgent is the agent that signs claims to the witness at url, or nil (unsigned). force looks the key up even when
// what is kept is recent. The entry says what is known; it is zero when there is no usable key file.
func remoteAgent(s recorder.Store, url, witnessKey string, force bool, cmd string) (*claimcheck.Agent, agentKeyEntry) {
	path, err := agentkey.DefaultPath()
	if err != nil {
		return nil, agentKeyEntry{}
	}
	k, err := agentkey.Load(path)
	if err != nil {
		return nil, agentKeyEntry{}
	}
	keys := witnessKeys(s, url)
	if keys == nil { // nothing is sent to it, and that is not kept: it ends as soon as a person takes the witness's key
		return nil, agentKeyEntry{Err: noWitnessKeys(url)}
	}
	pub := k.PublicB64()
	cache := loadAgentCache(s)
	e, ok := cache[url]
	fresh := ok && e.Public == pub && (e.KeyID != "" || time.Since(e.Checked) < agentKeyRecheck)
	if !fresh || force {
		e = agentKeyEntry{Public: pub, Checked: time.Now().UTC()}
		client, err := claimcheck.New(claimcheck.Options{URL: url, Key: witnessKey, Home: s.Dir, Cmd: cmd, Version: kitVersion(), Keys: keys})
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), agentKeyLookup)
			var keys []claimcheck.AgentKey
			e.WitnessID, keys, err = client.AgentKeys(ctx)
			cancel()
			if err == nil {
				e.KeyID, _ = claimcheck.MatchAgentKey(keys, pub)
			}
		}
		if err != nil {
			e.WitnessID, e.Err = "", err.Error()
		}
		cache[url] = e
		saveAgentCache(s, cache)
	}
	if e.KeyID == "" || e.WitnessID == "" {
		return nil, e
	}
	return &claimcheck.Agent{KeyID: e.KeyID, WitnessID: e.WitnessID, Signer: k}, e
}

// noteAgentRefusal drops the kept key ids when the witness refused the agent block itself.
func noteAgentRefusal(s recorder.Store, err error) {
	var se *claimcheck.ServiceError
	if errors.As(err, &se) && agentKeyRefusals[se.Code] {
		forgetAgentKeys(s)
	}
}
