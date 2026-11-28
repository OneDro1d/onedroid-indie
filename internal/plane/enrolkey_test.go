// SPDX-License-Identifier: Apache-2.0

package plane

import "testing"

const testKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBXbGmdDxEC6Csz5ZK+TsvVdx2C2qWc2sAMBBeEQXQ2H"

// The enrolment carries the home's public key, and the kit calls it bound only when the
// plane answers that same key.
func TestEnrolSendsThePublicKey(t *testing.T) {
	for _, c := range []struct {
		name            string
		echo, echoOther bool
		wantBound       string
	}{
		{"a plane that binds it", true, false, testKey},
		{"a plane before key binding", false, false, ""},
		{"a plane that answers another key", false, true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.echoKey, f.echoOther = c.echo, c.echoOther
			o := opts(f)
			o.PublicKey = testKey
			conn, err := Connect(t.TempDir(), f.srv.URL, goodCode, o)
			if err != nil {
				t.Fatal(err)
			}
			if len(f.enrols) != 1 || f.enrols[0]["public_key"] != testKey || f.enrols[0]["machine_id"] != "valor-test-machine" {
				t.Fatalf("enrol body = %v", f.enrols)
			}
			if conn.KeyBound != c.wantBound {
				t.Errorf("KeyBound = %q, want %q", conn.KeyBound, c.wantBound)
			}
		})
	}
	// No key given (a caller that has none): the field is not sent at all.
	f := newFake(t)
	if _, err := Connect(t.TempDir(), f.srv.URL, goodCode, opts(f)); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.enrols[0]["public_key"]; ok {
		t.Errorf("enrol body without a key sent public_key: %v", f.enrols[0])
	}
}
