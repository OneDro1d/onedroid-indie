// SPDX-License-Identifier: Apache-2.0

package claimrecord

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// VerifySSH checks an armored SSH signature (the SSHSIG format, as SignSSH and `ssh-keygen -Y sign` write it) over
// message under namespace, made by the ed25519 key authorizedKey ("ssh-ed25519 <base64>"). It is what a plane needs to
// check a runner's record without ssh-keygen: only ed25519 and sha512/sha256, the format's choices.
func VerifySSH(authorizedKey, namespace string, message, armored []byte) error {
	f := strings.Fields(authorizedKey)
	if len(f) < 2 || f[0] != "ssh-ed25519" {
		return errors.New("the key is not an ssh-ed25519 key")
	}
	keyWire, err := base64.StdEncoding.DecodeString(f[1])
	if err != nil {
		return fmt.Errorf("the key: %v", err)
	}
	// Held to what `ssh-keygen -Y verify` accepts, so the plane never keeps a record check.py (K13) refuses: the armour
	// starts at the first byte (ssh-keygen: "missing header"); text after END is tolerated, as the tool does.
	s := string(armored)
	const begin, end = "-----BEGIN SSH SIGNATURE-----", "-----END SSH SIGNATURE-----"
	j := strings.Index(s, end)
	if !strings.HasPrefix(s, begin) || j < len(begin) {
		return errors.New("not an armored SSH signature (it must start with " + begin + ")")
	}
	blob, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(s[len(begin):j]), ""))
	if err != nil {
		return fmt.Errorf("the signature: %v", err)
	}
	if !bytes.HasPrefix(blob, []byte("SSHSIG")) || len(blob) < 10 || binary.BigEndian.Uint32(blob[6:10]) != 1 {
		return errors.New("not an SSHSIG version 1 signature")
	}
	r := &wireReader{b: blob[10:]}
	pub, ns, reserved, hashAlg, sigWire := r.next(), r.next(), r.next(), r.next(), r.next()
	if r.bad || len(r.b) != 0 {
		return errors.New("the signature blob is malformed")
	}
	if !bytes.Equal(pub, keyWire) {
		return errors.New("signed by another key")
	}
	if string(ns) != namespace {
		return fmt.Errorf("namespace %q, not %q", ns, namespace)
	}
	if len(reserved) != 0 {
		return errors.New("the signature's reserved field is not empty") // ssh-keygen signs over an empty one
	}
	var h []byte
	switch string(hashAlg) {
	case "sha512":
		s := sha512.Sum512(message)
		h = s[:]
	case "sha256":
		s := sha256.Sum256(message)
		h = s[:]
	default:
		return fmt.Errorf("hash %q is not sha512 or sha256", hashAlg)
	}
	kr := &wireReader{b: keyWire}
	kt, raw := kr.next(), kr.next()
	if kr.bad || len(kr.b) != 0 || string(kt) != "ssh-ed25519" || len(raw) != ed25519.PublicKeySize {
		return errors.New("the key is not an ssh-ed25519 key")
	}
	sr := &wireReader{b: sigWire}
	st, sig := sr.next(), sr.next()
	if sr.bad || string(st) != "ssh-ed25519" {
		return errors.New("the signature is not ssh-ed25519")
	}
	if len(sr.b) != 0 {
		return errors.New("bytes remain after the signature") // ssh-keygen: "unexpected bytes remain after decoding"
	}
	var signed bytes.Buffer
	signed.WriteString("SSHSIG")
	sshString(&signed, ns)
	sshString(&signed, reserved)
	sshString(&signed, hashAlg)
	sshString(&signed, h)
	if !ed25519.Verify(ed25519.PublicKey(raw), signed.Bytes(), sig) {
		return errors.New("the signature does not verify")
	}
	return nil
}

type wireReader struct {
	b   []byte
	bad bool
}

func (r *wireReader) next() []byte {
	if r.bad || len(r.b) < 4 {
		r.bad = true
		return nil
	}
	n := binary.BigEndian.Uint32(r.b[:4])
	if uint32(len(r.b)-4) < n {
		r.bad = true
		return nil
	}
	v := r.b[4 : 4+n]
	r.b = r.b[4+n:]
	return v
}
