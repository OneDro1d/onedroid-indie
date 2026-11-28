// SPDX-License-Identifier: Apache-2.0

package claimrecord

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
)

// The auditor's signature is an SSH signature (the SSHSIG format of OpenSSH's PROTOCOL.sshsig), made
// here with the kit's own ed25519 key, so that `ssh-keygen -Y verify -n claims-snapshot` and check.py
// verify it with no OneDroid code. The pass-list key is a raw ed25519 seed, not an OpenSSH key file,
// so the kit cannot hand it to `ssh-keygen -Y sign`; the format is small enough to write directly.

// Namespace is the SSH signature namespace of the format (check.py SIGN_NAMESPACE).
const Namespace = "claims-snapshot"

func sshString(b *bytes.Buffer, s []byte) {
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(s)))
	b.Write(n[:])
	b.Write(s)
}

// PublicKeyWire is an ed25519 public key in the SSH wire format (string "ssh-ed25519", string key).
func PublicKeyWire(pub ed25519.PublicKey) []byte {
	var b bytes.Buffer
	sshString(&b, []byte("ssh-ed25519"))
	sshString(&b, pub)
	return b.Bytes()
}

// AuthorizedKey is the public key as an authorized_keys / allowed_signers key: "ssh-ed25519 <base64>".
func AuthorizedKey(pub ed25519.PublicKey) string {
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(PublicKeyWire(pub))
}

// Fingerprint is the key's SHA256 fingerprint as ssh-keygen -l prints it ("SHA256:<base64, no padding>").
func Fingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(PublicKeyWire(pub))
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// SignSSH signs message under namespace with an ed25519 key and returns the armored SSH signature
// (-----BEGIN SSH SIGNATURE-----), the bytes ssh-keygen -Y sign writes to <file>.sig.
func SignSSH(priv ed25519.PrivateKey, namespace string, message []byte) []byte {
	h := sha512.Sum512(message)
	var signed bytes.Buffer
	signed.WriteString("SSHSIG")
	sshString(&signed, []byte(namespace))
	sshString(&signed, nil) // reserved
	sshString(&signed, []byte("sha512"))
	sshString(&signed, h[:])
	sig := ed25519.Sign(priv, signed.Bytes())

	var sigWire bytes.Buffer
	sshString(&sigWire, []byte("ssh-ed25519"))
	sshString(&sigWire, sig)

	var blob bytes.Buffer
	blob.WriteString("SSHSIG")
	blob.Write([]byte{0, 0, 0, 1}) // version 1
	sshString(&blob, PublicKeyWire(priv.Public().(ed25519.PublicKey)))
	sshString(&blob, []byte(namespace))
	sshString(&blob, nil)
	sshString(&blob, []byte("sha512"))
	sshString(&blob, sigWire.Bytes())

	b64 := base64.StdEncoding.EncodeToString(blob.Bytes())
	var out strings.Builder
	out.WriteString("-----BEGIN SSH SIGNATURE-----\n")
	for len(b64) > 70 {
		out.WriteString(b64[:70] + "\n")
		b64 = b64[70:]
	}
	out.WriteString(b64 + "\n-----END SSH SIGNATURE-----\n")
	return []byte(out.String())
}

// AllowedSignersLine is the allowed_signers line for an ed25519 key under the format's namespace.
func AllowedSignersLine(identity string, pub ed25519.PublicKey) string {
	return fmt.Sprintf("%s namespaces=\"%s\" %s\n", identity, Namespace, AuthorizedKey(pub))
}
