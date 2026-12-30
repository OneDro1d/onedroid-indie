// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// the method list as the witness serves it (GET /api/witness/methods, read 9 Dec 2026), cut down to its methods
const methodListBody = `{"library":{"version":"x"},"methods":[{"id":"match.exact","major":1,"version":"1.0.0"},{"id":"judge.supports","major":1,"version":"1.13.0"},{"id":"page.live","major":1,"version":"1.0.0"}]}`

func methodServer(t *testing.T, status int, body string, seen *http.Header) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/witness/methods" || r.Method != http.MethodGet {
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

func TestMethodVersionReadsTheListWithoutAKeyAndLogsIt(t *testing.T) {
	var seen http.Header
	srv := methodServer(t, 200, methodListBody, &seen)
	home := t.TempDir()
	c := newClient(t, srv, home)
	if v, ok := c.MethodVersion(context.Background(), "judge.supports"); !ok || v != "1.13.0" {
		t.Fatalf("got %q %v, want 1.13.0 true", v, ok)
	}
	if v, ok := c.MethodVersion(context.Background(), "no.such"); ok || v != "" {
		t.Fatalf("a method the list does not have: got %q %v", v, ok)
	}
	if seen.Get("Authorization") != "" {
		t.Fatalf("the method list was asked for with a key: %v", seen)
	}
	b, _ := os.ReadFile(filepath.Join(home, "egress.jsonl"))
	if !strings.Contains(string(b), "/api/witness/methods") || strings.Contains(string(b), testKey) {
		t.Fatalf("egress log: %s", b)
	}
}

func TestMethodVersionIsNotOKWhenTheListCannotBeRead(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"not JSON", `<html>`},
		{"no methods", `{"library":{}}`},
		{"a version that is not a string", `{"methods":[{"id":"judge.supports","version":1}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := methodServer(t, 200, tc.body, nil)
			if v, ok := newClient(t, srv, t.TempDir()).MethodVersion(context.Background(), "judge.supports"); ok || v != "" {
				t.Fatalf("got %q %v", v, ok)
			}
		})
	}
	srv := methodServer(t, 503, methodListBody, nil)
	if _, ok := newClient(t, srv, t.TempDir()).MethodVersion(context.Background(), "judge.supports"); ok {
		t.Fatal("a 503 gave a version")
	}
}

// the signed record names the method and its version (predicate.method {id, version}): the answer carries it
func TestDecodeAnswerReadsTheAnsweringMethodVersion(t *testing.T) {
	a := answerWith(map[string]any{"method": map[string]any{"id": "judge.supports", "version": "1.14.0"}}, nil)
	raw, _ := json.Marshal(a)
	r, err := decodeAnswer(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.MethodVersion != "1.14.0" {
		t.Fatalf("method version %q, want 1.14.0", r.MethodVersion)
	}
	a = answerWith(map[string]any{"method": "judge.supports"}, nil) // no {id, version} object: no version
	raw, _ = json.Marshal(a)
	if r, err = decodeAnswer(raw, nil); err != nil || r.MethodVersion != "" {
		t.Fatalf("got %q %v", r.MethodVersion, err)
	}
}
