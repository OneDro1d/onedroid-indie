// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// A panic text whose own key sits on the PanicTextMax cut, after multi-byte padding, bare or inside "Bearer <own
// key>.<tail>": the text is redacted whole before cutRunes cuts it, so no part of the key or its tail is on the page,
// on either side of the cut. A bare key cut first is no longer the key, so nothing would hide its first part.
func TestPanicTextOwnKeyAtTheCut(t *testing.T) {
	tail := strings.Join([]string{"Hx7Lq2Wv", "9Rt4Mz6K"}, "")
	for _, shape := range []struct{ name, text, marker string }{
		{"bare", " key " + ownKey + " end", "key [REDACTED:own-key]"},
		{"in a bearer token", " Authorization: Bearer " + ownKey + "." + tail + " end", "Bearer [REDACTED:own-key]"},
	} {
		lead := len([]rune(shape.text[:strings.Index(shape.text, ownKey)]))
		for _, pad := range []int{PanicTextMax - lead - 30, PanicTextMax - lead - 12, PanicTextMax - lead - 5, PanicTextMax - lead, PanicTextMax} {
			s := newStore(t)
			session(t, s)
			if err := recorder.AddKey(s, "work-token", ownKey, time.Now()); err != nil {
				t.Fatal(err)
			}
			sv := server(t, s)
			sv.roots = func() []string { return nil }
			text := strings.Repeat("é", pad) + shape.text
			sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report { panic(text) }
			get(t, sv, "/")
			waitCheck(t, sv)
			body := get(t, sv, "/")
			for _, part := range []string{ownTail, tail, ownKey[:8]} {
				if strings.Contains(body, part) {
					t.Fatalf("%s, pad %d: part %q of the credential is on the page", shape.name, pad, part)
				}
			}
			mark := shape.marker[:strings.Index(shape.marker, " ")]
			fits := pad+lead-len([]rune(mark))+len([]rune(shape.marker)) <= PanicTextMax
			if fits != strings.Contains(body, shape.marker) {
				t.Fatalf("%s, pad %d: the own key's marker shown %v, want %v", shape.name, pad, !fits, fits)
			}
		}
	}
}
