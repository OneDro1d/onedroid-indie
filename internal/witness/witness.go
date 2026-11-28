// SPDX-License-Identifier: Apache-2.0

// Package witness is the witness's part of the OneDroid claims process (claims-standard SPEC.md 4b and
// 3a, draft 0.4; VR-I11, VR-I13): a person, or a second agent with a
// different key, decides claim by claim whether the evidence the agent pointed to shows its claim.
//
// The file is the format's: a header line {"witness", "model", "method", "over": {"file":
// "audit.jsonl", "sha256"}, "started_at", "finished_at"}, then one row per claim {"id", "verdict",
// "confidence", "on": {"proofs": [...], "counter": [...]}, "note", "graded_at"}, and MISSING CLAIM
// rows. "over" is the sha256 of the auditor's part: in the kit, the claims block's exact bytes, which
// the bundle writes as audit.jsonl unchanged. Indie's block has one evidence list, so "on.proofs" AND
// "on.counter" both index the claim's evidence pointers (SPEC 4b, Indie shape): EVIDENCED names the
// pointers that show the claim in proofs, CONTRADICTED names the pointers that show the opposite in
// counter, never empty. The witness adds no evidence of its own.
//
// A signature is an SSH signature over the format's one line (ssh-keygen -Y sign -n claims-snapshot),
// so check.py and `ssh-keygen -Y verify` check it with no OneDroid code. An unsigned file is a claim,
// never a decision (VR-I13).
package witness

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Namespace is the SSH signature namespace of the format (check.py SIGN_NAMESPACE).
const Namespace = "claims-snapshot"

// Verdicts (SPEC.md section 4) and the witness-only MISSING CLAIM.
const (
	Evidenced    = "EVIDENCED"
	NoEvidence   = "NO EVIDENCE PUBLISHED"
	Contradicted = "CONTRADICTED"
	OnRequest    = "EVIDENCE AVAILABLE ON REQUEST"
	Withdrawn    = "WITHDRAWN"
	Missing      = "MISSING CLAIM"
)

var (
	reName    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	reMissing = regexp.MustCompile(`^M-[0-9]{3,}$`)
	reHex64   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Over names the auditor's part a witness decided on.
type Over struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

// Header is the witness file's first line.
type Header struct {
	Witness    string    `json:"witness"`
	Model      string    `json:"model"` // "human", or the model's name
	Method     string    `json:"method"`
	Over       Over      `json:"over"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	// test-run profile (claims-standard SPEC 13): a re-run witness names its own result by hash, and says in the note
	// what a reader should know (it rebuilt a commit that had no image digest)
	RerunResult *ArtefactRef `json:"rerun_result,omitempty"`
	Note        string       `json:"note,omitempty"`
}

// ArtefactRef is an artefact by name and hash.
type ArtefactRef struct {
	Artefact string `json:"artefact"`
	SHA256   string `json:"sha256"`
}

// On names the auditor's candidates a decision rests on, by index.
type On struct {
	Proofs  []int `json:"proofs"`
	Counter []int `json:"counter"`
}

// Row is one decision, or a MISSING CLAIM row.
type Row struct {
	ID         string    `json:"id"`
	Verdict    string    `json:"verdict"`
	Confidence string    `json:"confidence,omitempty"`
	On         *On       `json:"on,omitempty"`
	Note       string    `json:"note"`
	Text       string    `json:"text,omitempty"` // MISSING CLAIM: the claim the auditor did not list
	GradedAt   time.Time `json:"graded_at"`
}

// Claim is what a witness needs of an auditor's claim: its id and how many evidence pointers it has.
type Claim struct {
	ID       string
	Evidence int
}

// Build writes a witness file: the header, then the rows, one JSON object per line.
func Build(h Header, rows []Row) ([]byte, error) {
	var b bytes.Buffer
	for _, v := range append([]any{h}, toAny(rows)...) {
		line, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	return b.Bytes(), nil
}

func toAny(rows []Row) []any {
	out := make([]any, len(rows))
	for i := range rows {
		out[i] = rows[i]
	}
	return out
}

// Parse reads a witness file.
func Parse(raw []byte) (Header, []Row, error) {
	lines := bytes.Split(bytes.TrimRight(raw, "\n"), []byte("\n"))
	var h Header
	if len(lines) == 0 || json.Unmarshal(lines[0], &h) != nil || h.Witness == "" {
		return h, nil, errors.New("the first line is not a witness header")
	}
	var rows []Row
	for i, l := range lines[1:] {
		var r Row
		d := json.NewDecoder(bytes.NewReader(l))
		d.DisallowUnknownFields()
		if err := d.Decode(&r); err != nil {
			return h, rows, fmt.Errorf("line %d: %v", i+2, err)
		}
		rows = append(rows, r)
	}
	return h, rows, nil
}

// Check holds a witness file to the auditor's claims (over: the auditor part's sha256): every claim
// decided exactly once, the vocabulary, the evidence indices, and SPEC.md 4b's rule that an EVIDENCED
// decision names at least one proof. It returns the problems; none means the file is well formed.
func Check(h Header, rows []Row, auditSHA string, claims []Claim) []string {
	var p []string
	bad := func(f string, a ...any) { p = append(p, fmt.Sprintf(f, a...)) }
	if !reName.MatchString(h.Witness) {
		bad("witness name %q is not lowercase letters, digits and hyphens", h.Witness)
	}
	if strings.TrimSpace(h.Model) == "" || strings.TrimSpace(h.Method) == "" {
		bad("the header needs model (\"human\" or the model) and method")
	}
	if h.Over.File != "audit.jsonl" || h.Over.SHA256 != auditSHA {
		bad("the header is over %s sha256:%s, not the auditor part audit.jsonl sha256:%s", h.Over.File, h.Over.SHA256, auditSHA)
	}
	if h.StartedAt.IsZero() || h.FinishedAt.Before(h.StartedAt) {
		bad("started_at and finished_at are required, in that order")
	}
	want := map[string]int{}
	for _, c := range claims {
		want[c.ID] = c.Evidence
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if r.Verdict == Missing {
			if !reMissing.MatchString(r.ID) || strings.TrimSpace(r.Text) == "" {
				bad("%s: a MISSING CLAIM row has id M-NNN and the claim's text", r.ID)
			}
			continue
		}
		n, known := want[r.ID]
		switch {
		case !known:
			bad("%s: the auditor has no such claim", r.ID)
			continue
		case seen[r.ID]:
			bad("%s: decided twice", r.ID)
		}
		seen[r.ID] = true
		switch r.Verdict {
		case Evidenced, NoEvidence, Contradicted, OnRequest, Withdrawn:
		default:
			bad("%s: verdict %q is not one of the format's", r.ID, r.Verdict)
		}
		if r.Confidence != "high" && r.Confidence != "low" {
			bad("%s: confidence is high or low", r.ID)
		}
		if r.On == nil {
			bad("%s: no \"on\" (the evidence indices the decision rests on)", r.ID)
			continue
		}
		for _, i := range r.On.Proofs {
			if i < 0 || i >= n {
				bad("%s: on.proofs index %d, the claim has %d evidence pointer(s)", r.ID, i, n)
			}
		}
		for _, i := range r.On.Counter {
			if i < 0 || i >= n {
				bad("%s: on.counter index %d, the claim has %d evidence pointer(s)", r.ID, i, n)
			}
		}
		if r.Verdict == Evidenced && len(r.On.Proofs) == 0 {
			bad("%s: EVIDENCED names in on.proofs at least one evidence pointer that shows the claim", r.ID)
		}
		if r.Verdict == Contradicted && len(r.On.Counter) == 0 {
			bad("%s: CONTRADICTED names in on.counter at least one evidence pointer that shows the opposite (SPEC 4b)", r.ID)
		}
	}
	for _, c := range claims {
		if !seen[c.ID] {
			bad("%s: not decided", c.ID)
		}
	}
	return p
}

// SHA256 is the hex sha256 of b.
func SHA256(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// SignedLine is the one line a witness signature covers (SPEC.md 3a; check.py signed_line).
func SignedLine(name, witnessSHA, auditSHA string) string {
	return fmt.Sprintf("claims-snapshot/0.4 witness witness/%s.jsonl sha256:%s over audit.jsonl sha256:%s", name, witnessSHA, auditSHA)
}

// Signer is who signed: the identity (allowed_signers principal), the key's fingerprint and type, and
// the public key's base64 body.
type Signer struct {
	Identity string `json:"name"`
	KeyID    string `json:"key_id"`
	Kind     string `json:"kind"`
	pubB64   string
}

// AllowedSigners is the allowed_signers line for this signer.
func (s Signer) AllowedSigners() string {
	return fmt.Sprintf("%s namespaces=\"%s\" %s %s\n", s.Identity, Namespace, s.Kind, s.pubB64)
}

// AuthorizedKey is the key as allowed_signers names it: "<type> <base64>".
func (s Signer) AuthorizedKey() string { return s.Kind + " " + s.pubB64 }

var reIdentity = regexp.MustCompile(`^[^\s,]{1,128}$`)

// ReadSigner reads <key>.pub and its fingerprint (ssh-keygen -lf).
func ReadSigner(key, identity string) (Signer, error) {
	if !reIdentity.MatchString(identity) {
		return Signer{}, errors.New("the identity is the allowed_signers principal: no spaces or commas (an email address or a hyphenated name)")
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		return Signer{}, fmt.Errorf("the public key %s.pub: %v", key, err)
	}
	f := strings.Fields(string(pub))
	if len(f) < 2 {
		return Signer{}, fmt.Errorf("%s.pub is not an SSH public key", key)
	}
	out, err := exec.Command("ssh-keygen", "-lf", key+".pub").Output()
	if err != nil {
		return Signer{}, fmt.Errorf("ssh-keygen -lf: %v", err)
	}
	fp := strings.Fields(string(out))
	if len(fp) < 2 {
		return Signer{}, errors.New("ssh-keygen -lf answered no fingerprint")
	}
	return Signer{Identity: identity, KeyID: fp[1], Kind: f[0], pubB64: f[1]}, nil
}

// SameKey reports whether an ssh-ed25519 public key is the given raw ed25519 key (VR-I11: the witness
// is never the auditor, and the auditor's key on this machine is the kit's pass-list key).
func (s Signer) SameKey(raw ed25519.PublicKey) bool {
	if s.Kind != "ssh-ed25519" {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(s.pubB64)
	if err != nil {
		return false
	}
	// wire format: string "ssh-ed25519", string key
	read := func() []byte {
		if len(b) < 4 {
			return nil
		}
		n := binary.BigEndian.Uint32(b[:4])
		if uint32(len(b)-4) < n {
			return nil
		}
		v := b[4 : 4+n]
		b = b[4+n:]
		return v
	}
	if string(read()) != "ssh-ed25519" {
		return false
	}
	return bytes.Equal(read(), raw)
}

// Sign signs line with the private key (ssh-keygen -Y sign -n claims-snapshot) and returns the
// signature file's bytes.
func Sign(key, line string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "onedroid-witness-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	msg := filepath.Join(dir, "line")
	if err := os.WriteFile(msg, []byte(line), 0o600); err != nil {
		return nil, err
	}
	if out, err := exec.Command("ssh-keygen", "-Y", "sign", "-f", key, "-n", Namespace, msg).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("ssh-keygen -Y sign: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return os.ReadFile(msg + ".sig")
}

// Verify checks sig over line for identity against an allowed_signers text (ssh-keygen -Y verify).
func Verify(allowedSigners, identity, line string, sig []byte) error {
	dir, err := os.MkdirTemp("", "onedroid-witness-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	as, sp := filepath.Join(dir, "allowed_signers"), filepath.Join(dir, "sig")
	if err := os.WriteFile(as, []byte(allowedSigners), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(sp, sig, 0o600); err != nil {
		return err
	}
	cmd := exec.Command("ssh-keygen", "-Y", "verify", "-f", as, "-I", identity, "-n", Namespace, "-s", sp)
	cmd.Stdin = strings.NewReader(line)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("the signature does not verify: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// Signature is one entry of signatures.json (SPEC.md 3a).
type Signature struct {
	Role      string    `json:"role"`
	File      string    `json:"file"`
	SHA256    string    `json:"sha256"`
	Line      string    `json:"line"`
	Signer    Signer    `json:"signer"`
	SignedAt  time.Time `json:"signed_at"`
	Signature string    `json:"signature"`
	Commit    *string   `json:"commit"`
}

// CheckHash reports whether s is a 64-hex sha256.
func CheckHash(s string) bool { return reHex64.MatchString(s) }
