// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"net/http/httptest"
	"testing"
)

// A keep or share answer that says it cost credits (price.credits, as claim_check's answer does) is read into Credits;
// one that says nothing costs none.
func TestKeepAndShareReadWhatTheyCost(t *testing.T) {
	keep := keepAnswer("private", false)
	keep["price"] = map[string]any{"credits": 2}
	share := shareAnswer()
	share["price"] = map[string]any{"credits": 3}
	keepCredits := func(c *Client) (int, error) {
		ks, err := c.Keep(context.Background(), privateResult(), false)
		return ks.Credits, err
	}
	shareCredits := func(c *Client) (int, error) {
		sh, err := c.Share(context.Background(), recID, 30)
		return sh.Credits, err
	}
	for _, tc := range []struct {
		name    string
		answer  map[string]any
		want    int
		fromRun func(c *Client) (int, error)
	}{
		{"keep", keep, 2, keepCredits},
		{"share", share, 3, shareCredits},
		{"keep free", keepAnswer("private", false), 0, keepCredits},
		{"share free", shareAnswer(), 0, shareCredits},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeWitness{t: t, anyTool: true, reply: func(map[string]any) map[string]any { return okResult(tc.answer) }}
			srv := httptest.NewServer(f)
			defer srv.Close()
			got, err := tc.fromRun(newClient(t, srv, t.TempDir()))
			if err != nil || got != tc.want {
				t.Fatalf("credits %d err %v, want %d", got, err, tc.want)
			}
		})
	}
}
