// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// A panic's text is redacted in one pass, own keys and generic credentials together (#19): a bearer
// token around an own key is hidden whole, and a generic credential beside an own key keeps the rule
// that names it (redacting the generic rules again over the result renamed it secret-assignment).
func TestDoctorCheckPanicTextRedactedInOnePass(t *testing.T) {
	s := newStore(t)
	session(t, s)
	if err := recorder.AddKey(s, "work-token", ownKey, time.Now()); err != nil {
		t.Fatal(err)
	}
	tail := strings.Join([]string{"Hx7Lq2Wv", "9Rt4Mz6K"}, "")
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report {
		panic("Authorization: Bearer " + ownKey + "." + tail + " and AWS_ACCESS_KEY_ID=" + awsKey)
	}
	get(t, sv, "/")
	waitCheck(t, sv)
	body := get(t, sv, "/")
	for _, part := range []string{ownTail, tail, awsTail} {
		if strings.Contains(body, part) {
			t.Fatalf("part %q of a credential is on the page", part)
		}
	}
	if !strings.Contains(body, "AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]") {
		t.Fatal("the AWS key id is not named by its own rule beside an own key")
	}
}
