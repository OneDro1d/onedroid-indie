// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// A credential read again in the same text is one row on every page that lists alerts: its count, a
// link to its latest event, and the open count counts it once.
func TestRepeatedAlertIsOneRow(t *testing.T) {
	s := newStore(t)
	session(t, s) // a prompt with an AWS key
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": "use " + awsKey + " to list the bucket"})
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": "use " + awsKey + " to list the bucket"})
	as, err := recorder.Alerts(s)
	if err != nil || len(as) != 3 {
		t.Fatalf("alerts %d %v", len(as), err)
	}
	last := as[2].Sequence
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	for _, page := range []string{"/", "/alerts", "/session?id=" + sid} {
		body := get(t, sv, page)
		if n := strings.Count(body, `<td class="mono">`+as[0].AlertID+`</td>`); n != 1 {
			t.Errorf("%s: the group's row %d times, want 1", page, n)
		}
		for _, a := range as[1:] {
			if strings.Contains(body, a.AlertID) {
				t.Errorf("%s: a repeat has its own row (%s)", page, a.AlertID)
			}
		}
		if !strings.Contains(body, "3 times, last ") {
			t.Errorf("%s: no count", page)
		}
		link := fmt.Sprintf(`href="/session?id=%s&amp;seq=%d#e%d">latest event #%d</a>`, sid, last, last, last)
		if !strings.Contains(body, link) {
			t.Errorf("%s: no link to the latest occurrence %s", page, link)
		}
		if page != "/session?id="+sid && !strings.Contains(body, "(1 open)") {
			t.Errorf("%s: the open count is not 1", page)
		}
	}
	// fp on a repeat's id closes the row.
	if _, err := recorder.SetAlertStatus(s, as[1].AlertID, "false_positive", sv.now()); err != nil {
		t.Fatal(err)
	}
	if body := get(t, sv, "/"); strings.Contains(body, as[0].AlertID) || strings.Contains(body, "open)") {
		t.Errorf("the group still shows as open on the sessions page")
	}
}
