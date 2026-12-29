// SPDX-License-Identifier: Apache-2.0

// Package claimtest signs the answers of a stand-in claim witness, for tests: with keys that are no secret, and about
// the claim the stand-in was sent, as the real witness does. Only tests import it. It shares no code with the client it tests.
package claimtest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const (
	witness = "witness:test"
	kind    = "application/vnd.in-toto+json"
	salt    = "c2FsdA" // base64url of "salt"
)

// key is the stand-in's n-th key, the same in every run, so that a record made for a test can be kept in the repository.
func key(n int) ed25519.PrivateKey {
	seed := sha256.Sum256([]byte(fmt.Sprintf("claimtest key %d: not a secret", n)))
	return ed25519.NewKeyFromSeed(seed[:])
}

// KeyID is the name of its n-th key.
func KeyID(n int) string { return fmt.Sprintf("%s:%d", witness, n) }

// Predicate is its n-th key list, before it is signed: it has changed its key n-1 times, on the 1st of each month of 2020.
func Predicate(n int) map[string]any {
	keys := []any{}
	for i := 1; i <= n; i++ {
		k := map[string]any{"key_id": KeyID(i), "alg": "ed25519", "public": base64.StdEncoding.EncodeToString(key(i).Public().(ed25519.PublicKey)),
			"valid_from": fmt.Sprintf("2020-%02d-01T00:00:00Z", i), "valid_to": nil, "revoked_at": nil}
		if i < n {
			k["valid_to"] = fmt.Sprintf("2020-%02d-01T00:00:00Z", i+1)
		}
		keys = append(keys, k)
	}
	return map[string]any{"witness": witness, "seq": n, "keys": keys}
}

// SealList signs a key list with the given keys.
func SealList(predicate any, by ...int) []byte {
	b, _ := json.Marshal(map[string]any{"envelope": Seal(map[string]any{"_type": "https://in-toto.io/Statement/v1",
		"predicateType": "https://onedroid.ai/witness/key-list/v1", "subject": []any{}, "predicate": predicate}, by...)})
	return b
}

// Lists is its n-th key list as it publishes it: signed by the key that ended and the key that started, the first by its one key.
func Lists(n int) []byte {
	if n == 1 {
		return SealList(Predicate(1), 1)
	}
	return SealList(Predicate(n), n-1, n)
}

// List is its first key list.
func List() []byte { return Lists(1) }

// Seal signs a statement with the given keys (the first when none is given): a DSSE envelope.
func Seal(statement any, by ...int) map[string]any {
	p, _ := json.Marshal(statement)
	if len(by) == 0 {
		by = []int{1}
	}
	sigs := []any{}
	for _, n := range by {
		sigs = append(sigs, map[string]any{"keyid": KeyID(n),
			"sig": base64.StdEncoding.EncodeToString(ed25519.Sign(key(n), append([]byte(fmt.Sprintf("DSSEv1 %d %s %d ", len(kind), kind, len(p))), p...)))})
	}
	return map[string]any{"payloadType": kind, "payload": base64.StdEncoding.EncodeToString(p), "signatures": sigs}
}

// RecordID is a record's id: the sha256 of what its envelope signs.
func RecordID(envelope map[string]any) string {
	p, _ := envelope["payload"].(string)
	b, _ := base64.StdEncoding.DecodeString(p)
	return sum(b)
}

func commit(what string, v any) string {
	return sum(append([]byte("witness-commit/1|"+what+"|salt"), canonical(v)...))
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// canonical is RFC 8785 for what tests use: Go writes a map's keys sorted, and nothing here holds a control character.
func canonical(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		panic(err)
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// Sign makes result, a claim_check or claim_job result whose signed record is made up, the witness's own answer to args,
// the arguments of the claim_check it answers. What the made-up record and its disclosure say stays, and so does which
// records are the same: the made-up id goes into what is signed, and the record gets the id of that. A result with no
// readable record in it (a refusal, a pending job, a broken one) is left as it is.
func Sign(result, args map[string]any) { SignAs(1, result, args) }

// SignAs is Sign with the witness's n-th key.
func SignAs(n int, result, args map[string]any) {
	raw, _ := json.Marshal(result)
	var r map[string]any
	json.Unmarshal(raw, &r)
	top, _ := r["structuredContent"].(map[string]any)
	answer := top
	if in, ok := top["answer"].(map[string]any); ok { // claim_job
		answer = in
	}
	env, _ := answer["envelope"].(map[string]any)
	text, _ := env["payload"].(string)
	payload, err := base64.StdEncoding.DecodeString(text)
	var st map[string]any
	if err != nil || len(payload) == 0 || json.Unmarshal(payload, &st) != nil {
		return
	}
	pred, _ := st["predicate"].(map[string]any)
	if pred == nil {
		return
	}
	pred["witness"] = map[string]any{"id": witness, "key_id": KeyID(n), "key_list_seq": n}
	pred["made_up_id"] = answer["record_id"]
	pred["witnessed_at"] = "2026-12-25T00:00:00Z"
	st["predicateType"] = "https://onedroid.ai/witness/claim/v1"

	var sent map[string]any
	b, _ := json.Marshal(args)
	json.Unmarshal(b, &sent)
	claim := map[string]any{}
	for _, k := range []string{"method", "method_major", "params", "assertion", "statement"} {
		claim[k] = sent[k]
	}
	opts, _ := sent["options"].(map[string]any)
	var subject string
	if opts["visibility"] == "public" {
		// a public record says everything itself, and no disclosure comes with it
		d, _ := answer["disclosure"].(map[string]any)
		body, _ := d["body"].(map[string]any)
		for k, v := range body {
			if pred[k] == nil {
				pred[k] = v
			}
		}
		delete(answer, "disclosure")
		pred["visibility"], pred["claim"], pred["evidence"] = "public", claim, evidence(sent["evidence"], pred["evidence"])
		subject = sum(canonical(claim))
	} else {
		d, _ := answer["disclosure"].(map[string]any)
		body, _ := d["body"].(map[string]any)
		if body == nil {
			body = map[string]any{}
		}
		body["claim"], body["evidence"] = claim, evidence(sent["evidence"], body["evidence"])
		answer["disclosure"] = map[string]any{"salt": salt, "body": body}
		pred["visibility"], pred["body_commitment"] = "private", commit("body", body)
		subject = commit("claim", claim)
	}
	st["subject"] = []any{map[string]any{"name": "claim", "digest": map[string]any{"sha256": subject}}}
	envelope := Seal(st, n)
	answer["envelope"], answer["record_id"] = envelope, RecordID(envelope)
	out, _ := json.Marshal(top)
	result["structuredContent"] = top
	result["content"] = []any{map[string]any{"type": "text", "text": string(out)}}
}

// evidence is the evidence as the record names it, with whatever else the made-up record said of the same item.
func evidence(sent, said any) []any {
	out := []any{}
	list, _ := sent.([]any)
	was, _ := said.([]any)
	for _, x := range list {
		e, _ := x.(map[string]any)
		n := map[string]any{"slot": e["slot"], "kind": e["kind"]}
		for _, w := range was {
			if o, _ := w.(map[string]any); o != nil && o["kind"] == e["kind"] && (o["slot"] == nil || o["slot"] == e["slot"]) {
				for k, v := range o {
					if n[k] == nil {
						n[k] = v
					}
				}
			}
		}
		switch e["kind"] {
		case "url":
			n["url"] = e["url"]
		case "observation":
			n["id"] = e["id"]
		default:
			t, _ := e["content_b64"].(string)
			b, _ := base64.StdEncoding.DecodeString(t)
			n["sha256"] = sum(b)
		}
		out = append(out, n)
	}
	return out
}
