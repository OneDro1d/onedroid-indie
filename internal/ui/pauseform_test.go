// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"strings"
	"testing"
)

// The session page reloads itself every few seconds, and a reload wipes a half-typed reason: the Pause form with its
// reason box is on a view of the page that does not reload, and the self-reloading page links to it.
func TestPauseFormIsNotWipedByTheRefresh(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	live := get(t, sv, "/session?id="+sid)
	if !strings.Contains(live, `http-equiv="refresh"`) {
		t.Fatal("the session page no longer refreshes itself")
	}
	if strings.Contains(live, `name="reason"`) {
		t.Error("the self-reloading page holds the reason box: a reload wipes what is typed")
	}
	if !strings.Contains(live, `href="/session?id=`+sid+`&amp;pause=1"`) {
		t.Errorf("the session page does not link to the Pause form:\n%s", live)
	}
	form := get(t, sv, "/session?id="+sid+"&pause=1")
	if strings.Contains(form, `http-equiv="refresh"`) {
		t.Error("the Pause form's page reloads itself")
	}
	for _, want := range []string{`name="reason"`, `value="pause"`, `name="token" value="` + sv.token + `"`} {
		if !strings.Contains(form, want) {
			t.Errorf("the Pause form's page lacks %q", want)
		}
	}
}
