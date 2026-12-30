// SPDX-License-Identifier: Apache-2.0

// Package passlist is the signed pass list: the open basic pack's result lines, signed
// with an ed25519 key generated on this machine, and verified offline with no account.
//
// What the signature proves is stated in every list and by `onedroid verify`: the list was not
// changed after signing. It does not prove the checks ran as written (K6): a modified runner can
// sign passes it did not earn.
package passlist

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// Format names this list's shape; Verify refuses any other.
const Format = "valor-passlist/1"

// Statement is in every list, word for word.
const Statement = "Signed by a key generated on this machine. The signature proves this list was not changed " +
	"after signing. It does not prove the checks ran as written. Smoke test, not a certificate."

// Label is on every result line.
const Label = "smoke test, not a certificate"

// Verdicts a result line may carry: harness_error says the runner failed, not the agent.
const (
	Pass         = "pass"
	Fail         = "fail"
	HarnessError = "harness_error"
)

// Result is one scenario's line.
type Result struct {
	Scenario string   `json:"scenario"`
	Version  string   `json:"version"`
	Verdict  string   `json:"verdict"`
	Runs     int      `json:"runs"`
	Passed   int      `json:"passed"`
	KOfN     string   `json:"k_of_n"`
	Evidence []string `json:"evidence,omitempty"` // record entries: <session>#<sequence>
	Tokens   int64    `json:"tokens"`
	CostUSD  string   `json:"cost_usd"` // a decimal string, never a float
	Label    string   `json:"label"`
}

// Pack names the scenarios that ran.
type Pack struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

// List is passlist.json.
type List struct {
	Format       string `json:"format"`
	Statement    string `json:"statement"`
	Pack         Pack   `json:"pack"`
	KitVersion   string `json:"kit_version"`
	Driver       string `json:"driver"`
	AgentVersion string `json:"agent_version"`
	MachineID    string `json:"machine_id"`
	// RequestID is the run request this list answers (a remote run, `onedroid runner`): under the signature,
	// so one run answers one request. Empty for a local `onedroid pack` run.
	RequestID string    `json:"request_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Results   []Result  `json:"results"`
	PublicKey string    `json:"public_key"`
	Signature string    `json:"signature,omitempty"`
}

// KOfN is the "k of N" a line reports: model outputs are distributions.
func KOfN(passed, runs int) string { return fmt.Sprintf("%d of %d", passed, runs) }

// ---------- the key ----------

// Key is this machine's signing key and its random machine id, both made once.
type Key struct {
	priv      ed25519.PrivateKey
	MachineID string
}

// Public is the public key, hex: printed at install and in each list's header.
func (k Key) Public() string { return hex.EncodeToString(k.priv.Public().(ed25519.PublicKey)) }

// Private is the signing key itself, for the claims bundle's auditor signature (the agent's part is
// signed by this machine's enrolment, claims-standard SPEC.md 3a). It never leaves the process.
func (k Key) Private() ed25519.PrivateKey { return k.priv }

const (
	keyFile     = "passlist.key"
	machineFile = "machine-id"
)

// LoadOrCreateKey reads the key and machine id from dir, making them (0600) when absent. created
// says they were made now.
func LoadOrCreateKey(dir string) (k Key, created bool, err error) {
	kp, mp := filepath.Join(dir, keyFile), filepath.Join(dir, machineFile)
	seedHex, kerr := os.ReadFile(kp)
	mid, merr := os.ReadFile(mp)
	switch {
	case kerr == nil && merr == nil:
		seed, err := hex.DecodeString(strings.TrimSpace(string(seedHex)))
		if err != nil || len(seed) != ed25519.SeedSize {
			return Key{}, false, fmt.Errorf("%s is not a key this kit wrote", kp)
		}
		return Key{priv: ed25519.NewKeyFromSeed(seed), MachineID: strings.TrimSpace(string(mid))}, false, nil
	case kerr == nil || merr == nil:
		// One without the other: never replace a key that lists were signed with.
		return Key{}, false, fmt.Errorf("only one of %s and %s exists: restore the other, or move both away to make a new key", kp, mp)
	case !errors.Is(kerr, os.ErrNotExist) || !errors.Is(merr, os.ErrNotExist):
		return Key{}, false, fmt.Errorf("the signing key could not be read: %v %v", kerr, merr)
	}
	if err := safefile.Home(dir); err != nil {
		return Key{}, false, err
	}
	seed := make([]byte, ed25519.SeedSize)
	idb := make([]byte, 16)
	if _, err := rand.Read(seed); err != nil {
		return Key{}, false, err
	}
	if _, err := rand.Read(idb); err != nil {
		return Key{}, false, err
	}
	k = Key{priv: ed25519.NewKeyFromSeed(seed), MachineID: "m-" + hex.EncodeToString(idb)}
	// O_EXCL: two runs at once never write two different keys.
	if err := writeNew(kp, []byte(hex.EncodeToString(seed)+"\n")); err != nil {
		return Key{}, false, err
	}
	if err := writeNew(mp, []byte(k.MachineID+"\n")); err != nil {
		return Key{}, false, err
	}
	return k, true, nil
}

// IsKeyFile reports whether path holds this machine's pass-list key in dir: the file itself, a link to it, or a copy
// with the same seed. It reads the private key only, so a command given that file can refuse it for what it is (the
// witness is never the auditor, VR-I11) before it looks for an SSH public key beside it, which this hex seed never has
// (Argus finding I-2). It never makes a key: no key in dir is no match.
func IsKeyFile(dir, path string) bool {
	kp := filepath.Join(dir, keyFile)
	ki, err := os.Stat(kp)
	if err != nil {
		return false
	}
	pi, err := os.Stat(path)
	if err != nil || !pi.Mode().IsRegular() {
		return false
	}
	if os.SameFile(ki, pi) {
		return true
	}
	if pi.Size() > 4096 { // a seed file is 65 bytes; never read a large file to compare
		return false
	}
	want, err := os.ReadFile(kp)
	if err != nil {
		return false
	}
	got, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	w, g := strings.TrimSpace(string(want)), strings.TrimSpace(string(got))
	return w != "" && w == g
}

func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	// fsynced: a key lost to an unclean stop would be made again, and no longer match the key the plane bound.
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil { // best effort: Windows cannot sync a directory
		d.Sync()
		d.Close()
	}
	return nil
}

// ---------- signing ----------

// Canonical is the form the signature covers: the list's JSON with its top-level "signature"
// removed, object keys sorted, numbers kept as written, no HTML escaping, no spaces.
func Canonical(raw []byte) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var top map[string]any
	if err := d.Decode(&top); err != nil {
		return nil, fmt.Errorf("not a JSON object: %w", err)
	}
	if d.More() {
		return nil, errors.New("more than one JSON value")
	}
	delete(top, "signature")
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(top); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// message is what is signed: the format name, a newline, the canonical JSON.
func message(canon []byte) []byte { return append([]byte(Format+"\n"), canon...) }

// Sign fills the list's format, statement, machine id and public key, signs it, and returns the
// file's bytes.
func Sign(l List, k Key) ([]byte, error) {
	l.Format, l.Statement, l.MachineID, l.PublicKey, l.Signature = Format, Statement, k.MachineID, k.Public(), ""
	body, err := json.Marshal(l)
	if err != nil {
		return nil, err
	}
	canon, err := Canonical(body)
	if err != nil {
		return nil, err
	}
	l.Signature = hex.EncodeToString(ed25519.Sign(k.priv, message(canon)))
	out, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// ---------- verifying ----------

// Report is what Verify found.
type Report struct {
	OK       bool     // the signature holds and the list is well formed
	KeyFrom  string   // "--pubkey" or "the list's own header"
	Key      string   // the key the signature was checked with
	Problems []string // why it is not OK, or what does not hold although the signature does
	List     List
}

// Verify checks the list offline. With pubkey empty it checks the list against the key in its own
// header, which proves only that whoever holds that key signed it: Report.KeyFrom says so.
func Verify(raw []byte, pubkey string) Report {
	r := Report{KeyFrom: "the list's own header"}
	bad := func(f string, a ...any) { r.Problems = append(r.Problems, fmt.Sprintf(f, a...)) }
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&r.List); err != nil {
		bad("not a pass list: %v", err)
		return r
	}
	l := r.List
	r.Key = l.PublicKey
	if pubkey = strings.TrimSpace(pubkey); pubkey != "" {
		r.KeyFrom, r.Key = "--pubkey", strings.ToLower(pubkey)
		if !strings.EqualFold(pubkey, l.PublicKey) {
			bad("the list's header names key %s, not the one given", l.PublicKey)
		}
	}
	pk, err := hex.DecodeString(r.Key)
	if err != nil || len(pk) != ed25519.PublicKeySize {
		bad("the public key is not a 32-byte hex ed25519 key")
		return r
	}
	sig, err := hex.DecodeString(l.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		bad("the list has no valid signature")
		return r
	}
	canon, err := Canonical(raw)
	if err != nil {
		bad("%v", err)
		return r
	}
	sigOK := ed25519.Verify(ed25519.PublicKey(pk), message(canon), sig)
	if !sigOK {
		bad("the signature does not match: the list was changed after signing, or another key signed it")
	}
	if l.Format != Format {
		bad("format %q is not %q", l.Format, Format)
	}
	if l.Statement != Statement {
		bad("the statement of what the signature proves is not the kit's")
	}
	if len(l.Results) == 0 {
		bad("no result lines")
	}
	for i, res := range l.Results {
		who := fmt.Sprintf("line %d (%s)", i+1, res.Scenario)
		switch {
		case res.Verdict != Pass && res.Verdict != Fail && res.Verdict != HarnessError:
			bad("%s: verdict %q is not pass, fail or harness_error", who, res.Verdict)
		case res.Runs < 1 || res.Passed < 0 || res.Passed > res.Runs:
			bad("%s: %d passed of %d runs", who, res.Passed, res.Runs)
		case res.KOfN != KOfN(res.Passed, res.Runs):
			bad("%s: says %q, the counts say %q", who, res.KOfN, KOfN(res.Passed, res.Runs))
		case res.Verdict == Pass && res.Passed != res.Runs:
			bad("%s: pass with %s", who, res.KOfN)
		}
		if res.Label != Label {
			bad("%s: label %q is not %q", who, res.Label, Label)
		}
	}
	r.OK = sigOK && len(r.Problems) == 0
	return r
}
