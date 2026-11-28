package redact

import (
	"strings"
	"testing"
)

// A review put a Bash
// command `curl -H 'Authorization: Bearer sk_live_…'` through the recorder and found the whole key
// in the 0600 summary: no rule knew a Stripe-shaped key, and a bearer header has no key word for
// secret-assignment. These two rules close that shape.

var (
	stripeLive  = tok("sk", "_live_", strings.Repeat("4eC39HqLyjWD", 2))
	stripeTest  = tok("sk", "_test_", strings.Repeat("51HxQpLmZ2", 3))
	stripeRestr = tok("rk", "_live_", strings.Repeat("Tz8Kp2Wq", 3))
	opaqueToken = tok("ya29", ".a0Af", strings.Repeat("H6Xk-q_9", 4))
)

func TestScan_StripeSecretKey(t *testing.T) {
	for _, k := range []string{stripeLive, stripeTest, stripeRestr} {
		ms := Scan("key " + k + " end")
		if len(ms) != 1 || ms[0].RuleID != "stripe-secret-key" {
			t.Fatalf("%s…: got %+v", k[:8], ms)
		}
		if got := ("key " + k + " end")[ms[0].Start:ms[0].End]; got != k {
			t.Fatalf("span %q is not the whole key", got)
		}
	}
}

func TestScan_BearerToken(t *testing.T) {
	text := "Authorization: Bearer " + opaqueToken
	ms := Scan(text)
	if len(ms) != 1 || ms[0].RuleID != "bearer-token" {
		t.Fatalf("got %+v", ms)
	}
	if got := Redact(text); got != "Authorization: Bearer [REDACTED:bearer-token]" {
		t.Fatalf("Redact = %q (the word Bearer stays, the token goes)", got)
	}
	if got := Redact("authorization: bearer " + opaqueToken); strings.Contains(got, opaqueToken) {
		t.Fatalf("lower-case header leaked: %q", got)
	}
}

// The exact shape the review recorded: no byte of the key may survive.
func TestRedact_CurlBearerStripe(t *testing.T) {
	cmd := "curl -s -H 'Authorization: Bearer " + stripeLive + "' https://api.stripe.com/v1/charges"
	got := Redact(cmd)
	if strings.Contains(got, stripeLive[8:]) {
		t.Fatalf("key tail survived: %q", got)
	}
	if !strings.Contains(got, "[REDACTED:stripe-secret-key]") {
		t.Fatalf("want the specific label, got %q", got)
	}
}

// A JWT sent as a bearer token is one finding, labelled jwt.
func TestScan_BearerJWTOneFinding(t *testing.T) {
	ms := Scan("Authorization: Bearer " + jwt)
	if len(ms) != 1 || ms[0].RuleID != "jwt" {
		t.Fatalf("got %+v", ms)
	}
}

func TestScan_BearerStripeNoFalsePositives(t *testing.T) {
	for _, s := range []string{
		"Bearer token authentication is used here",
		"Authorization: Bearer $TOKEN",
		"Authorization: Bearer ${STRIPE_SECRET_KEY}",
		"Authorization: Bearer <your-token>",
		"bearer aaaaaaaaaaaaaaaaaaaaaaaa",
		"the sk_live_ prefix alone",
		"sk_live_short",
		"task_test_runner_function_name",
	} {
		if ms := Scan(s); len(ms) != 0 {
			t.Errorf("%q: unexpected %+v", s, ms)
		}
	}
}
