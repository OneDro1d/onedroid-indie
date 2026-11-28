// SPDX-License-Identifier: Apache-2.0

package claimrecord

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
)

// sigShape builds an SSHSIG made by priv over msg, honestly signed, with one shape changed: reserved, bytes after the
// signature inside its field, bytes after the raw key inside the key wire (in the blob AND the returned key line).
type sigShape struct {
	reserved, sigTrail, keyTrail []byte
}

func (sh sigShape) sign(t *testing.T, priv ed25519.PrivateKey, msg []byte) (armored []byte, keyLine string) {
	t.Helper()
	h := sha512.Sum512(msg)
	var signed bytes.Buffer
	signed.WriteString("SSHSIG")
	sshString(&signed, []byte(Namespace))
	sshString(&signed, sh.reserved)
	sshString(&signed, []byte("sha512"))
	sshString(&signed, h[:])
	sig := ed25519.Sign(priv, signed.Bytes())
	var sigWire bytes.Buffer
	sshString(&sigWire, []byte("ssh-ed25519"))
	sshString(&sigWire, sig)
	sigWire.Write(sh.sigTrail)
	var keyWire bytes.Buffer
	sshString(&keyWire, []byte("ssh-ed25519"))
	sshString(&keyWire, priv.Public().(ed25519.PublicKey))
	keyWire.Write(sh.keyTrail)
	var blob bytes.Buffer
	blob.WriteString("SSHSIG")
	binary.Write(&blob, binary.BigEndian, uint32(1)) //nolint:errcheck // a bytes.Buffer
	sshString(&blob, keyWire.Bytes())
	sshString(&blob, []byte(Namespace))
	sshString(&blob, sh.reserved)
	sshString(&blob, []byte("sha512"))
	sshString(&blob, sigWire.Bytes())
	armored = []byte("-----BEGIN SSH SIGNATURE-----\n" + base64.StdEncoding.EncodeToString(blob.Bytes()) + "\n-----END SSH SIGNATURE-----\n")
	return armored, "ssh-ed25519 " + base64.StdEncoding.EncodeToString(keyWire.Bytes())
}

// Review of #64: VerifySSH accepted four shapes `ssh-keygen -Y verify` refuses, so a plane could keep a
// record check.py K13 refuses. Each is refused now; the plain shape still verifies.
func TestVerifySSHRefusesWhatSSHKeygenRefuses(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	msg := []byte("{\"id\":\"C-001\"}\n")
	plain, key := sigShape{}.sign(t, priv, msg)
	if err := VerifySSH(key, Namespace, msg, plain); err != nil {
		t.Fatalf("the plain shape must verify: %v", err)
	}
	cases := []struct {
		name  string
		sig   []byte
		key   string
		wants string
	}{
		{"V1 bytes after the 64 signature bytes", nil, "", "bytes remain after the signature"},
		{"V2 bytes after the 32 raw key bytes", nil, "", "not an ssh-ed25519 key"},
		{"V3 text before BEGIN", append([]byte("note\n"), plain...), key, "must start with"},
		{"V4 a non-empty reserved field", nil, "", "reserved field is not empty"},
	}
	cases[0].sig, cases[0].key = sigShape{sigTrail: []byte{0}}.sign(t, priv, msg)
	cases[1].sig, cases[1].key = sigShape{keyTrail: []byte{0, 0, 0, 0}}.sign(t, priv, msg)
	cases[3].sig, cases[3].key = sigShape{reserved: []byte("x")}.sign(t, priv, msg)
	for _, c := range cases {
		err := VerifySSH(c.key, Namespace, msg, c.sig)
		if err == nil || !strings.Contains(err.Error(), c.wants) {
			t.Errorf("%s: want an error with %q, got %v", c.name, c.wants, err)
		}
	}
	// text after END stays tolerated, as ssh-keygen does
	if err := VerifySSH(key, Namespace, msg, append(append([]byte{}, plain...), []byte("trailing note\n")...)); err != nil {
		t.Errorf("text after END: %v", err)
	}
}
