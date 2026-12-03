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
		// the old shape (check, model_run, models; no unlisted_models): the top model's credits_per_run plus the default run fee 2
		{"old shape", `{"currency":"credits","check":1,"observation":5,"model_run":10,"models":[{"rank":1,"id":"a/b","credits_per_run":10},{"rank":2,"id":"c/d","credits_per_run":10}]}`, 12, true},
		{"old shape, the top rank, not the first listed", `{"check":1,"model_run":10,"models":[{"rank":2,"credits_per_run":30},{"rank":1,"credits_per_run":12}]}`, 14, true},
		{"old shape, no models: model_run", `{"check":2,"model_run":10,"models":[]}`, 12, true},
		{"old shape, no check is no longer needed", `{"model_run":10,"models":[{"rank":1,"credits_per_run":10}]}`, 12, true},
		// the current shape: min_per_run and run_fee, and no check line for a judged claim
		{"min_per_run and run_fee", `{"check":1,"model_run":10,"models":[{"rank":1,"credits_per_run":10}],"unlisted_models":{"min_per_run":15,"run_fee":3}}`, 18, true},
		{"run_fee missing: 2", `{"check":1,"model_run":10,"models":[{"rank":1,"credits_per_run":10}],"unlisted_models":{"min_per_run":10}}`, 12, true},
		{"run_fee missing, listed_models has one", `{"model_run":10,"unlisted_models":{"min_per_run":10},"listed_models":{"run_fee":4}}`, 14, true},
		{"unlisted run_fee wins over listed", `{"model_run":10,"unlisted_models":{"min_per_run":10,"run_fee":2},"listed_models":{"run_fee":4}}`, 12, true},
		{"min_per_run missing: model_run", `{"model_run":11,"unlisted_models":{"run_fee":2}}`, 13, true},
		{"min_per_run wins over the models' credits_per_run", `{"models":[{"rank":1,"credits_per_run":99}],"unlisted_models":{"min_per_run":10,"run_fee":2}}`, 12, true},
		// a run fee with no minimum: not a judge price, so the caller assumes one and says so
		{"run_fee alone, no minimum", `{"unlisted_models":{"run_fee":2}}`, 0, false},
		{"listed run_fee alone, no minimum", `{"listed_models":{"run_fee":2}}`, 0, false},
		{"nothing priced", `{"currency":"credits"}`, 0, false},
		{"not JSON", `<html>`, 0, false},
		{"a fraction", `{"model_run":10.5,"unlisted_models":{"run_fee":2.5}}`, 0, false},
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

// the price list as the witness served it on 3 Dec 2026, whole: a judged claim is max(10, ...) + run fee 2, so at least 12
func TestJudgePriceOfTheLiveListIsTwelve(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "price-list-2026-12-03.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv := priceServer(t, 200, string(body), nil)
	if got, ok := newClient(t, srv, t.TempDir()).JudgePrice(context.Background()); !ok || got != 12 {
		t.Fatalf("got %d %v, want 12 true (min_per_run 10 + run_fee 2, no check line)", got, ok)
	}
	got, ok := ReadPrices(context.Background(), Options{URL: srv.URL + "/mcp", Home: t.TempDir()})
	if !ok || got != (Prices{Judge: 12, JudgeKnown: true, Observation: 5, ObservationKnown: true}) {
		t.Fatalf("got %+v %v", got, ok)
	}
}

func TestReadPricesNeedsNoKeyAndGivesTheJudgeAndObservationPrices(t *testing.T) {
	var seen http.Header
	srv := priceServer(t, 200, `{"currency":"credits","check":1,"observation":5,"model_run":10,"models":[{"rank":1,"id":"a/b","credits_per_run":10}]}`, &seen)
	home := t.TempDir()
	got, ok := ReadPrices(context.Background(), Options{URL: srv.URL + "/mcp", Home: home, Cmd: "audit", Version: "test"})
	if !ok || got != (Prices{Judge: 12, JudgeKnown: true, Observation: 5, ObservationKnown: true}) {
		t.Fatalf("got %+v %v", got, ok)
	}
	if seen.Get("Authorization") != "" {
		t.Fatalf("a key was sent: %v", seen)
	}
	b, _ := os.ReadFile(filepath.Join(home, "egress.jsonl"))
	if !strings.Contains(string(b), "/api/witness/price") {
		t.Fatalf("not in the egress log: %s", b)
	}
	// a list with no observation price: the judge price is known, the observation price is not
	srv2 := priceServer(t, 200, `{"check":1,"model_run":10}`, nil)
	got, ok = ReadPrices(context.Background(), Options{URL: srv2.URL + "/mcp", Home: t.TempDir()})
	if !ok || !got.JudgeKnown || got.ObservationKnown || got.Judge != 12 {
		t.Fatalf("got %+v %v", got, ok)
	}
	if _, ok := ReadPrices(context.Background(), Options{URL: "not a url"}); ok {
		t.Fatal("a bad address gave prices")
	}
}
