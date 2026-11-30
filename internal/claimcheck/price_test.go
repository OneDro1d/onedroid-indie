// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func priceServer(t *testing.T, status int, body string, seen *http.Header) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/witness/price" || r.Method != http.MethodGet {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if seen != nil {
			*seen = r.Header.Clone()
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestJudgePriceReadsTheListWithoutAKeyAndLogsIt(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       int
		ok         bool
	}{
		{"nested credits", `{"methods":{"judge.supports":{"credits":11},"quote.in-source":{"credits":1}}}`, 11, true},
		{"claim_price", `{"judge":{"claim_price":14,"models":[{"id":"m","price":3}]}}`, 14, true},
		{"a bare number", `{"judge_supports":12}`, 12, true},
		{"in a list", `{"prices":[{"x":1},{"judge":{"total":9}}]}`, 9, true},
		{"no judge price", `{"quote.in-source":1}`, 0, false},
		{"not JSON", `<html>`, 0, false},
		{"a fraction", `{"judge":2.5}`, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seen http.Header
			srv := priceServer(t, 200, tc.body, &seen)
			home := t.TempDir()
			got, ok := newClient(t, srv, home).JudgePrice(context.Background())
			if got != tc.want || ok != tc.ok {
				t.Fatalf("got %d %v, want %d %v", got, ok, tc.want, tc.ok)
			}
			if seen.Get("Authorization") != "" || strings.Contains(seen.Get("User-Agent"), testKey) {
				t.Fatalf("the price list was asked for with a key: %v", seen)
			}
			b, _ := os.ReadFile(filepath.Join(home, "egress.jsonl"))
			if !strings.Contains(string(b), "/api/witness/price") || strings.Contains(string(b), testKey) {
				t.Fatalf("egress log: %s", b)
			}
		})
	}
}

func TestJudgePriceIsNotOKWhenTheListCannotBeRead(t *testing.T) {
	srv := priceServer(t, 503, `{"judge":11}`, nil)
	if got, ok := newClient(t, srv, t.TempDir()).JudgePrice(context.Background()); ok || got != 0 {
		t.Fatalf("got %d %v for a 503", got, ok)
	}
	srv.Close()
	if _, ok := newClient(t, srv, t.TempDir()).JudgePrice(context.Background()); ok {
		t.Fatal("a closed server gave a price")
	}
}
