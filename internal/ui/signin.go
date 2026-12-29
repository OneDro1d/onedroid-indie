// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"net/url"
)

// Who may see the page. A loopback address keeps other machines out, not the other people and programs of this one: any
// of them can open the port. So each run has a key of its own, which is in the link `onedroid ui` prints and in ui.json,
// a file only its owner can read. Opening the link gives the browser a cookie and takes the key out of the address;
// every route needs the cookie.

// pages are the page's own addresses.
var pages = map[string]bool{"/": true, "/session": true, "/alerts": true, "/costs": true, "/tests": true}

// Key opens the page: it belongs in the link a person is given, and nowhere another user can read.
func (sv *Server) Key() string { return sv.key }

// Link is the address that opens the page at base ("http://127.0.0.1:<port>/") with its key.
func Link(base, key string) string { return base + "?key=" + url.QueryEscape(key) }

// cookieName is this run's own: a browser sends a cookie to every port of a host, so two dashboards must not share one.
func (sv *Server) cookieName() string {
	sum := sha256.Sum256([]byte(sv.key))
	return "onedroid_ui_" + hex.EncodeToString(sum[:4])
}

func (sv *Server) isKey(s string) bool {
	return subtle.ConstantTimeCompare([]byte(s), []byte(sv.key)) == 1
}

// signedIn says whether the request carries the cookie. If not it has been answered: with the cookie, when it opens a
// page with the key, else with a refusal that says how to get in.
func (sv *Server) signedIn(w http.ResponseWriter, r *http.Request) bool {
	if q := r.URL.Query(); q.Has("key") && pages[r.URL.Path] && (r.Method == http.MethodGet || r.Method == http.MethodHead) && sv.isKey(q.Get("key")) {
		// Lax, not Strict: a link opened from a terminal in a web page must work, and a GET here changes nothing.
		http.SetCookie(w, &http.Cookie{Name: sv.cookieName(), Value: sv.key, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
		q.Del("key")
		to := url.URL{Path: r.URL.Path, RawQuery: q.Encode()}
		http.Redirect(w, r, to.String(), http.StatusSeeOther)
		return false
	}
	for _, c := range r.Cookies() {
		if c.Name == sv.cookieName() && sv.isKey(c.Value) {
			return true
		}
	}
	http.Error(w, "This page opens only with its own link. Run `onedroid ui` in a terminal and open the link it prints; "+
		"after that, this address works in the same browser.", http.StatusForbidden)
	return false
}
