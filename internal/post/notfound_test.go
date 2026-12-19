// SPDX-License-Identifier: Apache-2.0

package post

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// trilix (D73 #211 F1): NotFound must mean GitHub answered 404, nothing else. The request path holds a SHA and a
// repository name, and either can hold "404" (sha ab404cd…, repository web-404): a deadline, a 502 or any other
// failure on such a path is "GitHub not consulted", never "GitHub has no such commit".

const sha404 = "ab404cd1111111111111111111111111111111111"

// fakeGHScript puts a shell-script gh first on PATH: it prints errText to stderr and exits with code, or sleeps.
func fakeGHScript(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell-script gh stands in for the real one")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestNotFoundGHDeadlineOnAPathHolding404IsNotNotFound(t *testing.T) {
	fakeGHScript(t, "sleep 20")
	_, err := GH{Timeout: 300 * time.Millisecond}.Do("GET", "repos/o/r/compare/"+sha404+"...main", nil)
	if err == nil {
		t.Fatal("want the deadline error")
	}
	if NotFound(err) {
		t.Fatalf("a gh deadline is not a 404, whatever the path holds: %v", err)
	}
}

func TestNotFoundGHServerErrorOnARepo404IsNotNotFound(t *testing.T) {
	fakeGHScript(t, "echo 'gh: Server Error (HTTP 502)' >&2\nexit 1")
	_, err := GH{}.Do("GET", "repos/o/web-404/git/ref/heads/main", nil)
	if err == nil {
		t.Fatal("want the 502 error")
	}
	if NotFound(err) {
		t.Fatalf("a 502 is not a 404, whatever the path holds: %v", err)
	}
}

func TestNotFoundGHAnswer404IsNotFound(t *testing.T) {
	fakeGHScript(t, "echo '{\"message\":\"Not Found\"}'\necho 'gh: Not Found (HTTP 404)' >&2\nexit 1")
	_, err := GH{}.Do("GET", "repos/o/r/git/ref/heads/gone", nil)
	if !NotFound(err) {
		t.Fatalf("gh said HTTP 404: want NotFound, got %v", err)
	}
}

func TestNotFoundGHOtherFailureNamingNotFoundIsNotNotFound(t *testing.T) {
	// gh's own failure (no sign-in, no network) printed with words that look like a 404 but no (HTTP 404) marker.
	fakeGHScript(t, "echo 'error connecting to api.github.com: host Not Found 404' >&2\nexit 1")
	_, err := GH{}.Do("GET", "repos/o/r/git/ref/heads/main", nil)
	if err == nil || NotFound(err) {
		t.Fatalf("only gh's (HTTP 404) marker is a 404: got %v", err)
	}
}

func TestNotFoundHTTP502OnAPathHolding404IsNotNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	_, err := HTTP{Base: srv.URL}.Do("GET", "repos/o/r/compare/"+sha404+"...main", nil)
	if err == nil {
		t.Fatal("want the 502 error")
	}
	if NotFound(err) {
		t.Fatalf("a 502 is not a 404, whatever the path holds: %v", err)
	}
}

func TestNotFoundHTTP404IsNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	_, err := HTTP{Base: srv.URL}.Do("GET", "repos/o/r/git/ref/heads/gone", nil)
	if !NotFound(err) {
		t.Fatalf("GitHub answered 404: want NotFound, got %v", err)
	}
}

func TestNotFoundPlainErrorTextIsNotNotFound(t *testing.T) {
	// A wrapper's or a fake's error whose text says 404 is not GitHub's answer: only the typed error is.
	if NotFound(errors.New("GitHub GET repos/o/web-404/compare/" + sha404 + "...main: 404 Not Found")) {
		t.Fatal("NotFound read the error text")
	}
	if !NotFound(fmt.Errorf("wrapped: %w", &StatusError{Method: "GET", Path: "p", Code: 404})) {
		t.Fatal("a wrapped StatusError 404 is NotFound")
	}
	if NotFound(&StatusError{Method: "GET", Path: "repos/o/web-404/x", Code: 502}) {
		t.Fatal("a StatusError 502 is not NotFound")
	}
}
