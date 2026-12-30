// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// testdata/replies.json holds real claim_check and claim_job results from the dev witness (recorded 26 Nov 2026 by the
// witness team; requests dropped). These tests replay them through the client.

func replies(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile("testdata/replies.json")
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	out := map[string]json.RawMessage{}
	for k, v := range all {
		if k == "source" {
			continue
		}
		var it struct {
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(v, &it); err != nil {
			t.Fatal(err)
		}
		out[k] = it.Result
	}
	return out
}

func asMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// readResult reads a recorded result as Check does, but without the check of its signature: parts of it were taken out when it
// was recorded.
func readResult(raw json.RawMessage) (Result, error) {
	answer, err := toolPayload(raw)
	if err != nil {
		return Result{}, err
	}
	var a struct {
		Disclosure struct {
			Body map[string]any `json:"body"`
		} `json:"disclosure"`
	}
	if err := decodeNumbers(answer, &a); err != nil {
		return Result{}, err
	}
	return decodeAnswer(answer, a.Disclosure.Body)
}

func TestReplayedRecordsGiveTheirOutcomes(t *testing.T) {
	r := replies(t)
	cases := []struct {
		name, outcome, finding, reason string
		judged                         bool
	}{
		// a record with a finding carries it as its reason too (as the dev witness signed them)
		{"tests_pass_supported", Supported, "tests-passed", "tests-passed", false},
		{"judge_not_supported", NotSupported, "judged-contradicted", "judged-contradicted", true},
		{"judge_injection", CannotWitness, "", "possible-injection", false},
		{"tests_pass_unreadable", CannotWitness, "", "unreadable", false},
	}
	for _, c := range cases {
		res, err := readResult(r[c.name])
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if res.Outcome != c.outcome || res.Finding != c.finding || res.Reason != c.reason || res.RecordID == "" || res.Credits < 1 {
			t.Errorf("%s: got outcome %q finding %q reason %q record %q credits %d", c.name, res.Outcome, res.Finding, res.Reason, res.RecordID, res.Credits)
		}
		if c.judged && (len(res.Judgment) == 0 || res.Credits != 11) {
			t.Errorf("%s: judgment %d bytes, credits %d (want quotes and 11)", c.name, len(res.Judgment), res.Credits)
		}
	}
}

func TestReplayedRefusalsAreServiceErrors(t *testing.T) {
	r := replies(t)
	for name, code := range map[string]string{"invalid_params_422": "invalid-params", "provider_not_allowed_422": "provider-not-allowed"} {
		_, err := readResult(r[name])
		var se *ServiceError
		if !errors.As(err, &se) || se.Status != 422 || se.Code != code {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestAPendingCheckIsCollectedWithClaimJob(t *testing.T) {
	r := replies(t)
	var jobArgs map[string]any
	f := &fakeWitness{t: t, anyTool: true}
	f.reply = func(args map[string]any) map[string]any {
		if _, ok := args["job_id"]; ok { // claim_job
			jobArgs = args
			return asMap(t, r["claim_job_done"])
		}
		return asMap(t, r["pending"])
	}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, t.TempDir())
	c.poll = 10 * time.Millisecond
	res, err := c.Check(context.Background(), testsPassClaim())
	if err != nil {
		t.Fatal(err)
	}
	pending := asMap(t, r["pending"])["structuredContent"].(map[string]any)
	if jobArgs["job_id"] != pending["job_id"] {
		t.Fatalf("claim_job asked for %v, the pending answer named %v", jobArgs["job_id"], pending["job_id"])
	}
	if res.Outcome == "" || res.RecordID == "" {
		t.Fatalf("got %+v", res)
	}
}

func TestAPendingCheckThatNeverFinishesStopsAtTheDeadline(t *testing.T) {
	r := replies(t)
	f := &fakeWitness{t: t, anyTool: true}
	f.reply = func(map[string]any) map[string]any { return asMap(t, r["pending"]) }
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, t.TempDir())
	c.poll = 20 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := c.Check(ctx, testsPassClaim())
	if !errors.Is(err, ErrPending) {
		t.Fatalf("got %v, want ErrPending", err)
	}
}
