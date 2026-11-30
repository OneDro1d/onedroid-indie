// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"encoding/json"
	"testing"
)

// The wire form of an object-only private claim is frozen: the idempotency key and the claim id are derived from it, and
// the agent signature covers the claim id. wantObjectOnlyArgs and wantObjectOnlyKey were taken from the code before url,
// observation and public claims were added (public main f80f297).
const (
	wantObjectOnlyArgs = `{"assertion":true,"evidence":[{"content_b64":"eyJBY3Rpb24iOiJwYXNzIn0K","kind":"object","media_type":"application/x-ndjson","name":"go-test.json","slot":"log"}],"label":"row 1","method":"tests.pass","method_major":1,"options":{"visibility":"private","wait":30},"params":{},"statement":null}`
	wantObjectOnlyKey  = "37d9e06725e63d91b4c40b41de838887f6129b5de2896e3b42b9fd1a92bcde6b"
	wantObjectOnlyID   = "6a25312ef6616edbd0d7f2673c862f64b83c154643b3f2a2468f598e5764f0fe"
)

func TestObjectOnlyClaimIsSentByteForByteAsBefore(t *testing.T) {
	c, err := New(Options{URL: "http://127.0.0.1:1/mcp", Key: testKey})
	if err != nil {
		t.Fatal(err)
	}
	cl := testsPassClaim()
	args, err := c.arguments(cl)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := args["idempotency_key"].(string)
	delete(args, "idempotency_key")
	got, _ := json.Marshal(args)
	w, err := wireClaim(cl)
	if err != nil {
		t.Fatal(err)
	}
	id, err := ClaimID(w)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != wantObjectOnlyArgs {
		t.Errorf("arguments changed:\n got %s\nwant %s", got, wantObjectOnlyArgs)
	}
	if key != wantObjectOnlyKey {
		t.Errorf("idempotency_key %s, want %s", key, wantObjectOnlyKey)
	}
	if id != wantObjectOnlyID {
		t.Errorf("claim id %s, want %s", id, wantObjectOnlyID)
	}
}
