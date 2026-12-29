// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"net/http"
	"strings"
	"testing"
)

// Any user and program of the machine can open the port: without the run's key none of them gets a page, the pause
// token, or a hint of what is there.
func TestNothingWithoutTheKey(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv, other := server(t, s), server(t, s)
	if len(sv.key) != 64 || sv.key == other.key || sv.key == sv.token || sv.cookieName() == other.cookieName() {
		t.Fatalf("each run needs a key of its own: %q %q", sv.key, other.key)
	}
	targets := []string{"/", "/session?id=" + sid, "/alerts", "/costs", "/tests", "/pause", "/nothing-here"}
	for name, c := range map[string]struct {
		query  string
		cookie string
	}{
		"nothing":              {},
		"an empty key":         {query: "key="},
		"another run's key":    {query: "key=" + other.key},
		"the start of the key": {query: "key=" + sv.key[:63]},
		"the pause token":      {query: "key=" + sv.token},
		"an empty cookie":      {cookie: sv.cookieName() + "="},
		"another run's cookie": {cookie: other.cookieName() + "=" + other.key},
		"its name, their key":  {cookie: sv.cookieName() + "=" + other.key},
		"its key, their name":  {cookie: other.cookieName() + "=" + sv.key},
	} {
		for _, target := range targets {
			for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost} {
				at := target
				if c.query != "" {
					at += map[bool]string{true: "&", false: "?"}[strings.Contains(at, "?")] + c.query
				}
				rec := stranger(sv, method, at, nil, map[string]string{"Cookie": c.cookie})
				body := rec.Body.String()
				if rec.Code != http.StatusForbidden || rec.Header().Get("Set-Cookie") != "" || !strings.Contains(body, "onedroid ui") {
					t.Errorf("%s, %s %s: %d %q", name, method, at, rec.Code, body)
				}
				if strings.Contains(body, sid) || strings.Contains(body, sv.token) || strings.Contains(body, sv.key) {
					t.Errorf("%s, %s %s: the refusal gives something away: %q", name, method, at, body)
				}
			}
		}
	}
}

// The link gives the browser its cookie and leads to the same page without the key.
func TestTheLinkSignsTheBrowserIn(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	for target, to := range map[string]string{
		"/?key=" + sv.key: "/",
		"/session?id=" + sid + "&key=" + sv.key + "&x=a%26b": "/session?id=" + sid + "&x=a%26b",
	} {
		rec := stranger(sv, http.MethodGet, target, nil, nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != to {
			t.Fatalf("%s: %d to %q", target, rec.Code, rec.Header().Get("Location"))
		}
		cs := rec.Result().Cookies()
		if len(cs) != 1 || !cs[0].HttpOnly || cs[0].SameSite != http.SameSiteLaxMode || cs[0].Path != "/" || cs[0].Domain != "" {
			t.Fatalf("cookie %v", cs)
		}
		// other cookies of this machine's address come along, one of them with the same name
		h := map[string]string{"Cookie": "a=b; " + cs[0].Name + "=stale; " + cs[0].Name + "=" + cs[0].Value}
		if rec := stranger(sv, http.MethodGet, to, nil, h); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), sid) {
			t.Errorf("%s with the cookie: %d", to, rec.Code)
		}
	}
	// the key leads only to the page's own addresses, and only by opening one
	for _, c := range [][2]string{{http.MethodGet, "//evil.example/?key="}, {http.MethodGet, "/nothing-here?key="}, {http.MethodPost, "/pause?key="}, {http.MethodPost, "/?key="}} {
		if rec := stranger(sv, c[0], c[1]+sv.key, nil, nil); rec.Code != http.StatusForbidden || rec.Header().Get("Location") != "" {
			t.Errorf("%s %s: %d to %q", c[0], c[1], rec.Code, rec.Header().Get("Location"))
		}
	}
	// a name another site points at this machine gets nothing, with the key too
	if rec := stranger(sv, http.MethodGet, "/?key="+sv.key, nil, map[string]string{"Host": "evil.example"}); rec.Code != http.StatusMisdirectedRequest || rec.Header().Get("Set-Cookie") != "" {
		t.Errorf("another host: %d", rec.Code)
	}
}
