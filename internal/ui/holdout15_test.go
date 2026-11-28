// SPDX-License-Identifier: Apache-2.0

package ui

// Cases held back from PR #15's independent checks and run only by the author, now kept as
// regression tests: session text and query values reach the page escaped.

import (
	"net/http"
	"strings"
	"testing"
)

func TestHoldout15_HTMLInFolderIsEscaped(t *testing.T) {
	s := newStore(t)
	root, tp := projectsWith(t, sid, `/w/<script>alert(1)</script>"x`)
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": `<img src=x onerror=alert(2)> please`})
	fire(t, s, "Stop", map[string]any{"last_assistant_message": `</td><script>alert(3)</script>`, "transcript_path": tp})
	sv := server(t, s)
	sv.roots = func() []string { return []string{root} }
	for _, page := range []string{"/", "/session?id=" + sid} {
		body := get(t, sv, page)
		for _, bad := range []string{"<script>alert", "<img src=x", "</td><script>"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s: unescaped %q", page, bad)
			}
		}
	}
	if body := get(t, sv, "/"); !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("escaped folder not shown")
	}
}

func TestHoldout15_QueryJunk(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	for _, q := range []string{
		`/?sort=%3Cscript%3E&order=%22%3E%3Cb%3E`,
		`/?sort=last&order=asc&sort=started`,
		`/session?id=` + sid + `&seq=abc`,
		`/session?id=` + sid + `&seq=-5`,
		`/session?id=` + sid + `&seq=999999999999999999999`,
		`/session?id=` + sid + `&seq=424242`,
	} {
		rec := do(sv, http.MethodGet, q, nil, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: %d", q, rec.Code)
			continue
		}
		b := rec.Body.String()
		if strings.Contains(b, "<script>") || strings.Contains(b, `"><b>`) {
			t.Errorf("%s: query reflected unescaped", q)
		}
		if strings.Contains(q, "seq=") && strings.Contains(b, `class="hit"`) {
			t.Errorf("%s: a row marked for a seq that names none", q)
		}
	}
}
