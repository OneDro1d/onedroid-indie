// SPDX-License-Identifier: Apache-2.0

// Package agentkey keeps the agent's own Ed25519 signing key: the key a person registers in their claim witness account
// (https://evidence.onedroid.ai/account/agent-keys) so the witness can tie a submission to this agent, not only to the
// account's API key. It is optional: with no key, nothing is signed and nothing changes.
//
// The key is an unencrypted OpenSSH private key ("openssh-key-v1", the format ssh-keygen writes) at
// ~/.config/onedroid/agent_ed25519, mode 0600, beside agent_ed25519.pub with the public line. The private key never
// leaves the file: it is never printed, logged, sent, or quoted in an error. Standard library only.
package agentkey

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// Comment is the comment Init writes on the key: it names the kit, never the person or the machine.
const Comment = "onedroid-agent"

// ErrExists: Init found a key file and was not told to replace it.
var ErrExists = errors.New("an agent key already exists")

// ErrNoKey: there is no agent key file.
var ErrNoKey = errors.New("no agent key")

// Key is a loaded agent key.
type Key struct {
	priv    ed25519.PrivateKey
	comment string
}

// DefaultPath is ~/.config/onedroid/agent_ed25519 (the same place on every system).
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("no home folder for the agent key: %v", err)
	}
	return filepath.Join(home, ".config", "onedroid", "agent_ed25519"), nil
}

// Public is the raw 32-byte public key.
func (k Key) Public() []byte { return []byte(k.priv.Public().(ed25519.PublicKey)) }

// PublicB64 is the public key as the witness stores it: standard base64 of the raw 32 bytes.
func (k Key) PublicB64() string { return base64.StdEncoding.EncodeToString(k.Public()) }

// PublicLine is the OpenSSH public line, "ssh-ed25519 <blob> <comment>", as in the .pub file.
func (k Key) PublicLine() string {
	line := "ssh-ed25519 " + base64.StdEncoding.EncodeToString(pubBlob(k.Public()))
	if k.comment != "" {
		line += " " + k.comment
	}
	return line
}

// Sign signs msg with the key (Ed25519, 64 bytes).
func (k Key) Sign(msg []byte) []byte { return ed25519.Sign(k.priv, msg) }

// Init makes a new key at path and its .pub beside it. An existing key is replaced only with force. The folder is
// made 0700; the private key is written 0600, exclusively when it is new.
func Init(path string, force bool) (Key, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Key{}, err
	}
	if _, err := os.Lstat(path); err == nil && !force {
		return Key{}, fmt.Errorf("%w at %s (replace it with --force; anything that used the old key stops matching)", ErrExists, path)
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Key{}, err
	}
	k := Key{priv: priv, comment: Comment}
	body, err := marshal(k)
	if err != nil {
		return Key{}, err
	}
	if force {
		err = safefile.WriteAtomic(path, body, 0o600)
	} else {
		err = writeNew(path, body)
	}
	if err != nil {
		return Key{}, err
	}
	if err := safefile.WriteAtomic(path+".pub", []byte(k.PublicLine()+"\n"), 0o644); err != nil {
		return Key{}, err
	}
	return k, nil
}

func writeNew(path string, body []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w at %s", ErrExists, path)
	}
	if err != nil {
		return err
	}
	_, werr := f.Write(body)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

// Load reads the key at path: an unencrypted OpenSSH Ed25519 private key that only its owner can read (as ssh asks).
func Load(path string) (Key, error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Key{}, ErrNoKey
	}
	if err != nil {
		return Key{}, err
	}
	if !fi.Mode().IsRegular() {
		return Key{}, fmt.Errorf("the agent key %s is not a regular file", path)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		return Key{}, fmt.Errorf("the agent key %s can be read by others (mode %04o): run chmod 600 %s", path, fi.Mode().Perm(), path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Key{}, err
	}
	k, err := parse(b)
	if err != nil {
		return Key{}, fmt.Errorf("the agent key %s: %v", path, err) // parse's errors never quote the key
	}
	return k, nil
}

const magic = "openssh-key-v1\x00"

func pubBlob(pub []byte) []byte {
	var b bytes.Buffer
	putString(&b, []byte("ssh-ed25519"))
	putString(&b, pub)
	return b.Bytes()
}

// marshal writes the openssh-key-v1 format (PROTOCOL.key in OpenSSH): cipher and KDF "none", one key.
func marshal(k Key) ([]byte, error) {
	var check [4]byte
	if _, err := rand.Read(check[:]); err != nil {
		return nil, err
	}
	var priv bytes.Buffer
	priv.Write(check[:])
	priv.Write(check[:])
	putString(&priv, []byte("ssh-ed25519"))
	putString(&priv, k.Public())
	putString(&priv, k.priv) // seed || public key, 64 bytes
	putString(&priv, []byte(k.comment))
	for i := byte(1); priv.Len()%8 != 0; i++ {
		priv.WriteByte(i)
	}
	var b bytes.Buffer
	b.WriteString(magic)
	putString(&b, []byte("none"))
	putString(&b, []byte("none"))
	putString(&b, nil)
	binary.Write(&b, binary.BigEndian, uint32(1))
	putString(&b, pubBlob(k.Public()))
	putString(&b, priv.Bytes())
	body := base64.StdEncoding.EncodeToString(b.Bytes())
	var out bytes.Buffer
	out.WriteString("-----BEGIN OPENSSH PRIVATE KEY-----\n")
	for len(body) > 70 {
		out.WriteString(body[:70] + "\n")
		body = body[70:]
	}
	out.WriteString(body + "\n")
	out.WriteString("-----END OPENSSH PRIVATE KEY-----\n")
	return out.Bytes(), nil
}

var errFormat = errors.New("not an unencrypted OpenSSH Ed25519 private key")

func parse(b []byte) (Key, error) {
	blk, _ := pem.Decode(b)
	if blk == nil || blk.Type != "OPENSSH PRIVATE KEY" {
		return Key{}, errFormat
	}
	r := &reader{b: blk.Bytes}
	if string(r.take(len(magic))) != magic {
		return Key{}, errFormat
	}
	cipher, kdf, _ := r.str(), r.str(), r.str()
	if r.err != nil {
		return Key{}, errFormat
	}
	if string(cipher) != "none" || string(kdf) != "none" {
		return Key{}, errors.New("it is protected by a passphrase; make an unprotected one with `onedroid claims remote agent-key init --force`")
	}
	if n := r.u32(); n != 1 || r.err != nil {
		return Key{}, errors.New("it must hold exactly one key")
	}
	pubOuter := r.str()
	pr := &reader{b: r.str()}
	if r.err != nil {
		return Key{}, errFormat
	}
	c1, c2 := pr.u32(), pr.u32()
	typ, pub, sk, comment := pr.str(), pr.str(), pr.str(), pr.str()
	if pr.err != nil || c1 != c2 {
		return Key{}, errFormat
	}
	if string(typ) != "ssh-ed25519" {
		return Key{}, errors.New("it is not an Ed25519 key (make one with `onedroid claims remote agent-key init`)")
	}
	if len(pub) != ed25519.PublicKeySize || len(sk) != ed25519.PrivateKeySize || !bytes.Equal(sk[32:], pub) ||
		!bytes.Equal(pubOuter, pubBlob(pub)) {
		return Key{}, errFormat
	}
	priv := ed25519.NewKeyFromSeed(sk[:32])
	if !bytes.Equal(priv.Public().(ed25519.PublicKey), pub) {
		return Key{}, errFormat
	}
	return Key{priv: priv, comment: string(comment)}, nil
}

func putString(b *bytes.Buffer, s []byte) {
	binary.Write(b, binary.BigEndian, uint32(len(s)))
	b.Write(s)
}

type reader struct {
	b   []byte
	err error
}

func (r *reader) take(n int) []byte {
	if r.err != nil || n < 0 || n > len(r.b) {
		r.err = errFormat
		return nil
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}

func (r *reader) u32() uint32 {
	v := r.take(4)
	if v == nil {
		return 0
	}
	return binary.BigEndian.Uint32(v)
}

func (r *reader) str() []byte {
	n := r.u32()
	if r.err != nil || n > uint32(len(r.b)) {
		r.err = errFormat
		return nil
	}
	return r.take(int(n))
}
