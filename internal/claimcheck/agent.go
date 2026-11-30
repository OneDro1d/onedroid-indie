// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Signer is the agent's own key (internal/agentkey): its public key as the witness stores it, and Ed25519 signing.
type Signer interface {
	PublicB64() string
	Sign(msg []byte) []byte
}

// Agent signs each claim_check: the account's registered key id for this key, the witness id the message names.
type Agent struct {
	KeyID     string
	WitnessID string
	Signer    Signer
}

// AgentKey is one row of the account's agent keys (claim_agent_keys; witness GET /v1/agent-keys).
type AgentKey struct {
	ID        string `json:"agent_key_id"`
	Agent     string `json:"agent"`
	PublicKey string `json:"public_key"`
	RevokedAt any    `json:"revoked_at"`
}

// AgentKeys lists the calling account's agent keys and the witness id (SPEC A6: {"witness_id", "keys": [...]}).
func (c *Client) AgentKeys(ctx context.Context) (string, []AgentKey, error) {
	sid, err := c.open(ctx)
	if err != nil {
		return "", nil, err
	}
	raw, err := c.rpc(ctx, sid, 3, "tools/call", map[string]any{"name": "claim_agent_keys", "arguments": map[string]any{}})
	if err != nil {
		return "", nil, err
	}
	payload, err := toolPayload(raw)
	if err != nil {
		return "", nil, err
	}
	var a struct {
		WitnessID string     `json:"witness_id"`
		Keys      []AgentKey `json:"keys"`
	}
	if err := json.Unmarshal(payload, &a); err != nil {
		return "", nil, fmt.Errorf("the claim witness's agent key list is not readable: %v", err)
	}
	if strings.TrimSpace(a.WitnessID) == "" {
		return "", nil, errors.New("the claim witness's agent key list names no witness_id")
	}
	return a.WitnessID, a.Keys, nil
}

// MatchAgentKey is the id of the key in keys whose public key is pub and that is not revoked.
func MatchAgentKey(keys []AgentKey, pub string) (string, bool) {
	for _, k := range keys {
		if k.PublicKey == pub && (k.RevokedAt == nil || k.RevokedAt == "") && k.ID != "" {
			return k.ID, true
		}
	}
	return "", false
}

// agentBlock is the agent object of one claim_check: a fresh nonce, the time now (UTC, seconds), and the signature over
// the v1 message of the claim as sent and its evidence refs (each object's sha256).
func (c *Client) agentBlock(cl Claim) (map[string]any, error) {
	a := c.o.Agent
	claim, err := wireClaim(cl)
	if err != nil {
		return nil, err
	}
	refs := make([]string, 0, len(cl.Evidence))
	for _, e := range cl.Evidence {
		switch e.Kind {
		case KindURL:
			refs = append(refs, e.URL) // the requested URL, as sent (README_CLAIM decision 43)
		case KindObservation:
			refs = append(refs, e.ObservationID)
		default:
			sum := sha256.Sum256(e.Bytes)
			refs = append(refs, hex.EncodeToString(sum[:]))
		}
	}
	var nb [16]byte
	if _, err := rand.Read(nb[:]); err != nil {
		return nil, err
	}
	nonce := "indie-" + hex.EncodeToString(nb[:])
	at := c.now().UTC().Format("2006-01-02T15:04:05Z")
	msg, err := AgentMessageV1(a.WitnessID, claim, refs, nonce, at)
	if err != nil {
		return nil, fmt.Errorf("the claim cannot be signed: %v", err)
	}
	return map[string]any{"agent_key_id": a.KeyID, "agent_sig": base64.StdEncoding.EncodeToString(a.Signer.Sign(msg)),
		"nonce": nonce, "agent_time": at}, nil
}

// The agent signature on a check (onedroid-witness 50c4fb8, claim_witness/service.py:1535 agent_message): the agent signs
// the RFC 8785 (JCS) bytes of {"witness_id", "claim_id", "evidence": the sorted evidence refs, "nonce", "agent_time"},
// where claim_id is the sha256 of the JCS bytes of the claim's five fields (claim_witness/ids.py claim_id). The witness
// checks it against the key the account registered (SPEC M-20261128-SIGNER-KEYS A4, message v1).

const maxJCSInt = 1<<53 - 1

// Canonical is the RFC 8785 (JCS) encoding of a JSON value, restricted as the witness's jcs.py is: integers only (no
// floats), strings of valid UTF-8, object keys in UTF-16 code unit order, ES6 string escapes. It takes what
// encoding/json decodes (with or without UseNumber) and a few plain Go types.
func Canonical(v any) ([]byte, error) {
	var b bytes.Buffer
	if err := jcsValue(&b, v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func jcsValue(b *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case string:
		return jcsString(b, x)
	case json.Number:
		n, err := strconv.ParseInt(string(x), 10, 64)
		if err != nil || n > maxJCSInt || n < -maxJCSInt {
			return fmt.Errorf("jcs: %q is not an integer in the I-JSON range", string(x))
		}
		b.WriteString(strconv.FormatInt(n, 10))
	case float64:
		if x != math.Trunc(x) || x > maxJCSInt || x < -maxJCSInt {
			return fmt.Errorf("jcs: %v is not an integer in the I-JSON range", x)
		}
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case int:
		return jcsValue(b, json.Number(strconv.Itoa(x)))
	case int64:
		return jcsValue(b, json.Number(strconv.FormatInt(x, 10)))
	case []string:
		b.WriteByte('[')
		for i, s := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := jcsString(b, s); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := jcsValue(b, e); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return utf16Less(keys[i], keys[j]) })
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := jcsString(b, k); err != nil {
				return err
			}
			b.WriteByte(':')
			if err := jcsValue(b, x[k]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		return fmt.Errorf("jcs: a %T is not JSON", v)
	}
	return nil
}

// jcsString writes s as ES6 JSON.stringify does: '"' and '\' escaped, the controls below 0x20 as \b \t \n \f \r or
// lowercase \u00xx, everything else as its UTF-8 bytes.
func jcsString(b *bytes.Buffer, s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("jcs: a string is not valid UTF-8")
	}
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return nil
}

func utf16Less(a, b string) bool {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}

// claimFields are the claim's five fields as Indie sends them (arguments): params {} when none, statement null when
// empty.
func claimFields(cl Claim) map[string]any {
	params := cl.Params
	if params == nil {
		params = map[string]any{}
	}
	var statement any
	if cl.Statement != "" {
		statement = cl.Statement
	}
	return map[string]any{"method": cl.Method, "method_major": cl.MethodMajor, "params": params, "assertion": cl.Assertion,
		"statement": statement}
}

// wireClaim is the claim as the witness will read it: the five fields through encoding/json and back, so whatever JSON
// changes (a string that is not UTF-8 becomes U+FFFD) is changed in what is signed too.
func wireClaim(cl Claim) (map[string]any, error) {
	raw, err := json.Marshal(claimFields(cl))
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

// ClaimID is the witness's id of a claim object: the lowercase hex sha256 of its JCS bytes.
func ClaimID(claim map[string]any) (string, error) {
	c, err := Canonical(claim)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(c)
	return hex.EncodeToString(sum[:]), nil
}

// AgentMessageV1 is the message an agent signs for a check (SPEC A4 v1): JCS of {"witness_id", "claim_id",
// "evidence": refs sorted, "nonce", "agent_time"}. refs are the evidence ids as sent: an object's sha256, a URL, an
// observation or record id.
func AgentMessageV1(witnessID string, claim map[string]any, refs []string, nonce, agentTime string) ([]byte, error) {
	id, err := ClaimID(claim)
	if err != nil {
		return nil, err
	}
	sorted := append([]string(nil), refs...)
	sort.Strings(sorted) // Python's sorted() on str: code point order, which is UTF-8 byte order
	return Canonical(map[string]any{"witness_id": witnessID, "claim_id": id, "evidence": sorted, "nonce": nonce,
		"agent_time": agentTime})
}
