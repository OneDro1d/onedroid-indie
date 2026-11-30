package claimcheck

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// rateLimitResult is the witness's rate-limit refusal as a tool result, the shape the 30 Nov audit run met.
func rateLimitResult() map[string]any {
	sc := map[string]any{"status": 429, "code": "rate_limited", "error": "rate_limited: rate limited (HTTP 429), retry after 1 s"}
	text, _ := json.Marshal(sc)
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(text)}}, "structuredContent": sc, "isError": true}
}

// recordWaits makes c's waits instant and returns where they are written down.
func recordWaits(c *Client) *[]time.Duration {
	var waits []time.Duration
	c.wait = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	return &waits
}

func TestARateLimitIsWaitedOutAndTheSameRequestSentAgain(t *testing.T) {
	n := 0
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any {
		n++
		if n <= 2 {
			return rateLimitResult()
		}
		return okResult(signedAnswer("SUPPORTED", "tests-passed", "", ""))
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, t.TempDir())
	waits := recordWaits(c)
	res, err := c.Check(context.Background(), testsPassClaim())
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != Supported || len(f.args) != 3 {
		t.Fatalf("outcome %q after %d claim_check calls, want SUPPORTED after 3", res.Outcome, len(f.args))
	}
	if f.args[0]["idempotency_key"] != f.args[2]["idempotency_key"] {
		t.Fatalf("the resend has another idempotency key: %v vs %v", f.args[0]["idempotency_key"], f.args[2]["idempotency_key"])
	}
	if len(*waits) != 2 || (*waits)[0] != time.Second || (*waits)[1] != 2*time.Second {
		t.Fatalf("waits %v, want [1s 2s]", *waits)
	}
}

func TestAnHTTP429IsWaitedOutToo(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any {
		return okResult(signedAnswer("SUPPORTED", "tests-passed", "", ""))
	}}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":"rate limited, retry after 3 s","code":"rate_limited"}`))
			return
		}
		f.ServeHTTP(w, r)
	}))
	defer srv.Close()
	c := newClient(t, srv, t.TempDir())
	waits := recordWaits(c)
	if _, err := c.Check(context.Background(), testsPassClaim()); err != nil {
		t.Fatal(err)
	}
	if len(*waits) != 1 || (*waits)[0] != 3*time.Second {
		t.Fatalf("waits %v, want [3s]", *waits)
	}
}

func TestAShareIsSentAgainAfterARateLimit(t *testing.T) {
	n := 0
	f := &fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any {
		n++
		if n == 1 {
			return rateLimitResult()
		}
		a := map[string]any{"token_id": "t1", "token": "secret-token", "link": "https://evidence.example/s/secret-token", "expires_at": "2026-12-30T00:00:00Z"}
		return okResult(a)
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, t.TempDir())
	recordWaits(c)
	sh, err := c.Share(context.Background(), "c0ffee"+"0000000000000000000000000000000000000000000000000000000000", 30)
	if err != nil {
		t.Fatal(err)
	}
	if sh.TokenID != "t1" || len(f.tools) != 2 {
		t.Fatalf("share %+v after %d calls", sh, len(f.tools))
	}
}

func TestTheRateLimitRetriesStop(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any { return rateLimitResult() }}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, t.TempDir())
	waits := recordWaits(c)
	_, err := c.Check(context.Background(), testsPassClaim())
	var se *ServiceError
	if !errors.As(err, &se) || se.Status != 429 {
		t.Fatalf("got %v, want the 429", err)
	}
	if len(f.args) != maxRateRetries+1 || len(*waits) != maxRateRetries {
		t.Fatalf("%d calls and %d waits, want %d and %d", len(f.args), len(*waits), maxRateRetries+1, maxRateRetries)
	}
}

func TestAnEndedContextStopsTheWait(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any { return rateLimitResult() }}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newClient(t, srv, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	c.wait = func(context.Context, time.Duration) error { cancel(); return context.Canceled }
	_, err := c.Check(ctx, testsPassClaim())
	if _, limited := rateLimited(err); !limited || len(f.args) != 1 {
		t.Fatalf("got %v after %d calls, want the 429 after 1", err, len(f.args))
	}
}

func TestOtherRefusalsAreNotRetried(t *testing.T) {
	for _, err := range []error{&ServiceError{Status: 402, Code: "key_spend_limit"}, &ServiceError{Status: 401}, errors.New("x")} {
		if _, limited := rateLimited(err); limited {
			t.Fatalf("%v counted as a rate limit", err)
		}
	}
}
