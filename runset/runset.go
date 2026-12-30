// SPDX-License-Identifier: Apache-2.0

// Package runset is the remote control of a runner: the signed scenario
// set a centre publishes, the signed run request it addresses to one runner, and the check of the
// pass list a runner sends back. The kit and the plane both use it, so the bytes one signs are the
// bytes the other verifies.
//
// A set and a request are signed by the centre's ed25519 key; a runner acts only on a request that
// verifies against the centre key it pinned, is unexpired and is addressed to its own runner id. It is valid for
// MaxLifetime at most, and a runner runs it once (the kit's internal/plane/taken.go).
// The signature covers the canonical JSON (the object with its top-level "signature"
// removed, keys sorted, no spaces), prefixed with the format name and a newline, as the pass list.
package runset

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/runner"
)

// Formats: Verify refuses any other.
const (
	SetFormat     = "onedroid-scenario-set/1"
	RequestFormat = "onedroid-run-request/1"
)

// Run kinds.
const (
	KindBaseline  = "baseline"
	KindCandidate = "candidate"
	KindCanary    = "canary"
	KindReplay    = "replay"
)

// Limits a set and a request are held to.
const (
	MaxItems     = 64
	MaxItemBytes = 64 << 10
	MaxSetBytes  = 512 << 10 // the whole set with its files, so a set fits the kit's 1 MiB read
	MaxRuns      = 20

	MaxLifetime = 7 * 24 * time.Hour // from requested_at to expires_at
	MaxAhead    = time.Hour          // how far requested_at may be ahead of the runner's clock
)

var (
	reID       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	reName     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}\.md$`)
	reHex64    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reHost     = regexp.MustCompile(`^[A-Za-z0-9*][A-Za-z0-9.*-]{0,252}(:[0-9]{1,5})?$`)
	reVersion  = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)
	reCommit   = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
	reDigest   = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	errNoSig   = errors.New("no valid signature")
	errBadSig  = errors.New("the signature does not match: changed after signing, or signed by another key")
	errBadKey  = errors.New("the public key is not a 32-byte hex ed25519 key")
	errNotJSON = errors.New("not a JSON object")
)

// Envelope bounds one scenario's run. Zero means no bound. Carried in step 1; enforced
// with the environment work.
type Envelope struct {
	WallSeconds int      `json:"wall_seconds"`
	Tokens      int64    `json:"tokens"`
	Hosts       []string `json:"hosts"`
}

// Item is one scenario in a set: its file name (<scenario_id>.md), the sha256 of its bytes, its size.
type Item struct {
	ScenarioID string   `json:"scenario_id"`
	Name       string   `json:"name"`
	SHA256     string   `json:"sha256"`
	Size       int      `json:"size"`
	Envelope   Envelope `json:"envelope"`
}

// SUT is the system under test: a repository and commit, or an image digest, or both.
type SUT struct {
	Repository  string `json:"repository"`
	Commit      string `json:"commit"`
	ImageDigest string `json:"image_digest"`
}

// Set is a signed scenario set. Version is a decimal string, 1, 2, …, per (organisation, set id).
type Set struct {
	Format     string    `json:"format"`
	OrgID      string    `json:"org_id"`
	SetID      string    `json:"set_id"`
	Version    string    `json:"version"`
	Items      []Item    `json:"items"`
	SUTDefault SUT       `json:"sut_default"`
	CreatedBy  string    `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
	Signer     string    `json:"signer"`
	Signature  string    `json:"signature,omitempty"`
}

// Request is a signed run request, addressed to one runner. SetDigest pins the exact set bytes.
type Request struct {
	Format      string    `json:"format"`
	RequestID   string    `json:"request_id"`
	OrgID       string    `json:"org_id"`
	SetID       string    `json:"set_id"`
	SetVersion  string    `json:"set_version"`
	SetDigest   string    `json:"set_digest"`
	SUT         SUT       `json:"sut"`
	Kind        string    `json:"kind"`
	Runs        int       `json:"runs"`
	RequestedBy string    `json:"requested_by"` // a user id, or schedule:<id>
	RunnerID    string    `json:"runner_id"`    // the kit's machine id
	RequestedAt time.Time `json:"requested_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	Signer      string    `json:"signer"`
	Signature   string    `json:"signature,omitempty"`
}

// ---------- the key ----------

// Signer is the centre's signing key.
type Signer struct{ priv ed25519.PrivateKey }

// ParseSeed reads an ed25519 seed: 32 raw bytes, or 64 hex characters (surrounding space ignored).
func ParseSeed(b []byte) (Signer, error) {
	if len(b) == ed25519.SeedSize {
		return Signer{priv: ed25519.NewKeyFromSeed(b)}, nil
	}
	s, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(s) != ed25519.SeedSize {
		return Signer{}, errors.New("not an ed25519 seed: 32 raw bytes or 64 hex characters")
	}
	return Signer{priv: ed25519.NewKeyFromSeed(s)}, nil
}

// Public is the key's public half, hex.
func (k Signer) Public() string { return hex.EncodeToString(k.priv.Public().(ed25519.PublicKey)) }

// ---------- canonical form, signing, digest ----------

// Canonical is the form a signature covers (the pass list's rule): the object's JSON with its
// top-level "signature" removed, keys sorted, numbers as written, no HTML escaping, no spaces.
func Canonical(raw []byte) ([]byte, error) { return passlist.Canonical(raw) }

func message(format string, canon []byte) []byte { return append([]byte(format+"\n"), canon...) }

func sign(format string, v any, k Signer) ([]byte, string, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, "", err
	}
	canon, err := Canonical(body)
	if err != nil {
		return nil, "", err
	}
	return canon, hex.EncodeToString(ed25519.Sign(k.priv, message(format, canon))), nil
}

// Digest names a signed object by its content: the sha256 of the format line and the canonical
// JSON, hex. Whitespace and the signature do not change it.
func Digest(format string, raw []byte) (string, error) {
	canon, err := Canonical(raw)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(message(format, canon))
	return hex.EncodeToString(h[:]), nil
}

// SHA256 is the hex sha256 of b.
func SHA256(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func verifySig(format string, raw []byte, signer, signature, pubkey string) error {
	if !strings.EqualFold(strings.TrimSpace(pubkey), signer) {
		return fmt.Errorf("signed by key %s, not the centre key %s", signer, strings.TrimSpace(pubkey))
	}
	pk, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(pubkey)))
	if err != nil || len(pk) != ed25519.PublicKeySize {
		return errBadKey
	}
	sig, err := hex.DecodeString(signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errNoSig
	}
	canon, err := Canonical(raw)
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(pk), message(format, canon), sig) {
		return errBadSig
	}
	return nil
}

func decodeStrict(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("%w: %v", errNotJSON, err)
	}
	if d.More() {
		return errors.New("more than one JSON value")
	}
	return nil
}

// ---------- the set ----------

// CheckScenario parses a set file as the kit's runner will (internal/runner.ParseScenario) and returns what keeps it
// from being run: parse problems, and a metadata ID other than the file-name stem (an item's scenario_id is the stem; a
// pass-list line is named by the ID, so the two must agree). A centre checks every file before it signs a set, so a
// broken scenario is refused at publish instead of after a runner spent a session on it.
func CheckScenario(f File) []string {
	sc, problems := runner.ParseScenario(f.Body)
	if stem := strings.TrimSuffix(f.Name, ".md"); len(problems) == 0 && sc.ID != stem {
		problems = append(problems, fmt.Sprintf("its metadata ID is %q, its file name says %q", sc.ID, stem))
	}
	return problems
}

// File is one scenario file's name and bytes.
type File struct {
	Name string
	Body []byte
}

// NewSet builds a set's items from files (sorted by name; each must be <scenario_id>.md), with one
// envelope for all. It does not sign.
func NewSet(orgID, setID, version string, files []File, env Envelope, sut SUT, createdBy string, at time.Time) (Set, error) {
	s := Set{Format: SetFormat, OrgID: orgID, SetID: setID, Version: version, SUTDefault: sut, CreatedBy: createdBy,
		CreatedAt: at.UTC().Truncate(time.Second)}
	if env.Hosts == nil {
		env.Hosts = []string{}
	}
	sorted := append([]File(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	for _, f := range sorted {
		s.Items = append(s.Items, Item{ScenarioID: strings.TrimSuffix(f.Name, ".md"), Name: f.Name, SHA256: SHA256(f.Body),
			Size: len(f.Body), Envelope: env})
	}
	return s, s.check()
}

func (s Set) check() error {
	var p []string
	bad := func(f string, a ...any) { p = append(p, fmt.Sprintf(f, a...)) }
	if s.Format != SetFormat {
		bad("format %q is not %q", s.Format, SetFormat)
	}
	if !reID.MatchString(s.OrgID) || !reID.MatchString(s.SetID) {
		bad("org_id and set_id are 1-64 of [A-Za-z0-9._-], starting with a letter or digit")
	}
	if !reVersion.MatchString(s.Version) {
		bad("version %q is not 1, 2, …", s.Version)
	}
	if len(s.Items) == 0 || len(s.Items) > MaxItems {
		bad("a set holds 1 to %d scenarios, not %d", MaxItems, len(s.Items))
	}
	seen := map[string]bool{}
	for i, it := range s.Items {
		switch {
		case !reName.MatchString(it.Name) || it.ScenarioID+".md" != it.Name:
			bad("item %d: name %q is not <scenario_id>.md", i+1, it.Name)
		case seen[it.Name]:
			bad("item %d: %s twice", i+1, it.Name)
		case i > 0 && s.Items[i-1].Name > it.Name:
			bad("item %d: items are not sorted by name", i+1)
		}
		seen[it.Name] = true
		if !reHex64.MatchString(it.SHA256) {
			bad("item %d: sha256 is not 64 lowercase hex", i+1)
		}
		if it.Size < 1 || it.Size > MaxItemBytes {
			bad("item %d: size %d is not 1 to %d bytes", i+1, it.Size, MaxItemBytes)
		}
		if it.Envelope.WallSeconds < 0 || it.Envelope.Tokens < 0 || it.Envelope.Hosts == nil {
			bad("item %d: the envelope's bounds are 0 (none) or positive, hosts a list", i+1)
		}
		for _, h := range it.Envelope.Hosts {
			if !reHost.MatchString(h) {
				bad("item %d: host %q is not a host[:port]", i+1, h)
			}
		}
	}
	if e := s.SUTDefault.check(true); e != "" {
		bad("sut_default: %s", e)
	}
	if strings.TrimSpace(s.CreatedBy) == "" || s.CreatedAt.IsZero() {
		bad("created_by and created_at are required")
	}
	if len(p) > 0 {
		return errors.New(strings.Join(p, "; "))
	}
	return nil
}

func (u SUT) check(optional bool) string {
	if u.Repository == "" && u.Commit == "" && u.ImageDigest == "" {
		if optional {
			return ""
		}
		return "a system under test needs a repository and commit, or an image digest"
	}
	if (u.Repository == "") != (u.Commit == "") {
		return "a repository needs its commit, and a commit its repository"
	}
	if u.Commit != "" && !reCommit.MatchString(u.Commit) {
		return fmt.Sprintf("commit %q is not 7 to 64 lowercase hex", u.Commit)
	}
	if u.ImageDigest != "" && !reDigest.MatchString(u.ImageDigest) {
		return fmt.Sprintf("image_digest %q is not sha256:<64 hex>", u.ImageDigest)
	}
	if len(u.Repository) > 256 || strings.ContainsAny(u.Repository, " \t\r\n") {
		return "repository is at most 256 characters, no spaces"
	}
	return ""
}

// SignSet checks and signs a set, and returns its bytes.
func SignSet(s Set, k Signer) ([]byte, error) {
	s.Format, s.Signer, s.Signature = SetFormat, k.Public(), ""
	if err := s.check(); err != nil {
		return nil, err
	}
	_, sig, err := sign(SetFormat, s, k)
	if err != nil {
		return nil, err
	}
	s.Signature = sig
	return json.Marshal(s)
}

// VerifySet checks a set's bytes against the centre key: the signature, the format and every rule.
func VerifySet(raw []byte, pubkey string) (Set, error) {
	var s Set
	if err := decodeStrict(raw, &s); err != nil {
		return Set{}, err
	}
	if err := verifySig(SetFormat, raw, s.Signer, s.Signature, pubkey); err != nil {
		return Set{}, err
	}
	return s, s.check()
}

// CheckFiles holds files to the set's items: exactly the named files, each with its sha256 and
// size. It returns them in item order.
func (s Set) CheckFiles(files map[string][]byte) ([]File, error) {
	if len(files) != len(s.Items) {
		return nil, fmt.Errorf("the set names %d scenario(s), %d file(s) came", len(s.Items), len(files))
	}
	var out []File
	for _, it := range s.Items {
		b, ok := files[it.Name]
		switch {
		case !ok:
			return nil, fmt.Errorf("%s: missing", it.Name)
		case len(b) != it.Size || SHA256(b) != it.SHA256:
			return nil, fmt.Errorf("%s: its bytes do not match the set's sha256 (%s)", it.Name, it.SHA256)
		}
		out = append(out, File{Name: it.Name, Body: b})
	}
	return out, nil
}

// ---------- the request ----------

// ValidID says whether s has the form of a request, organisation or set id: 1-64 of [A-Za-z0-9._-].
func ValidID(s string) bool { return reID.MatchString(s) }

func (r Request) check() error {
	var p []string
	bad := func(f string, a ...any) { p = append(p, fmt.Sprintf(f, a...)) }
	if r.Format != RequestFormat {
		bad("format %q is not %q", r.Format, RequestFormat)
	}
	if !reID.MatchString(r.RequestID) || !reID.MatchString(r.OrgID) || !reID.MatchString(r.SetID) {
		bad("request_id, org_id and set_id are 1-64 of [A-Za-z0-9._-]")
	}
	if !reVersion.MatchString(r.SetVersion) {
		bad("set_version %q is not 1, 2, …", r.SetVersion)
	}
	if !reHex64.MatchString(r.SetDigest) {
		bad("set_digest is not 64 lowercase hex")
	}
	if e := r.SUT.check(false); e != "" {
		bad("sut: %s", e)
	}
	switch r.Kind {
	case KindBaseline, KindCandidate, KindCanary, KindReplay:
	default:
		bad("kind %q is not baseline, candidate, canary or replay", r.Kind)
	}
	if r.Runs < 1 || r.Runs > MaxRuns {
		bad("runs %d is not 1 to %d", r.Runs, MaxRuns)
	}
	if strings.TrimSpace(r.RequestedBy) == "" || strings.TrimSpace(r.RunnerID) == "" {
		bad("requested_by and runner_id are required")
	}
	if r.RequestedAt.IsZero() || !r.ExpiresAt.After(r.RequestedAt) {
		bad("expires_at must come after requested_at")
	}
	if r.ExpiresAt.Sub(r.RequestedAt) > MaxLifetime {
		bad("valid for more than %d days", int(MaxLifetime.Hours()/24))
	}
	if len(p) > 0 {
		return errors.New(strings.Join(p, "; "))
	}
	return nil
}

// SignRequest checks and signs a request, and returns its bytes.
func SignRequest(r Request, k Signer) ([]byte, error) {
	r.Format, r.Signer, r.Signature = RequestFormat, k.Public(), ""
	r.RequestedAt, r.ExpiresAt = r.RequestedAt.UTC().Truncate(time.Second), r.ExpiresAt.UTC().Truncate(time.Second)
	if err := r.check(); err != nil {
		return nil, err
	}
	_, sig, err := sign(RequestFormat, r, k)
	if err != nil {
		return nil, err
	}
	r.Signature = sig
	return json.Marshal(r)
}

// Refusal says why a runner would not act on a request.
type Refusal struct{ Reason string }

func (e *Refusal) Error() string { return e.Reason }

// Admit enforces that a runner acts only on a request signed by the centre it is enrolled with,
// unexpired, addressed to its runner id. Anything else is a *Refusal naming the reason.
func Admit(raw []byte, centreKey, runnerID string, now time.Time) (Request, error) {
	var r Request
	if err := decodeStrict(raw, &r); err != nil {
		return Request{}, &Refusal{"not a run request: " + err.Error()}
	}
	if err := verifySig(RequestFormat, raw, r.Signer, r.Signature, centreKey); err != nil {
		return r, &Refusal{"not signed by this runner's centre: " + err.Error()}
	}
	if err := r.check(); err != nil {
		return r, &Refusal{"malformed: " + err.Error()}
	}
	if r.RunnerID != runnerID {
		return r, &Refusal{fmt.Sprintf("addressed to runner %s, this runner is %s", r.RunnerID, runnerID)}
	}
	if !now.Before(r.ExpiresAt) {
		return r, &Refusal{fmt.Sprintf("expired at %s", r.ExpiresAt.Format(time.RFC3339))}
	}
	if r.RequestedAt.After(now.Add(MaxAhead)) {
		return r, &Refusal{fmt.Sprintf("requested at %s, which is ahead of this machine's clock (%s)",
			r.RequestedAt.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339))}
	}
	return r, nil
}

// MatchesSet says whether set (verified bytes) is the one the request pins.
func (r Request) MatchesSet(setRaw []byte, s Set) error {
	d, err := Digest(SetFormat, setRaw)
	if err != nil {
		return err
	}
	if s.OrgID != r.OrgID || s.SetID != r.SetID || s.Version != r.SetVersion || d != r.SetDigest {
		return fmt.Errorf("the set %s v%s (digest %s) is not the one the request pins (%s v%s, digest %s)",
			s.SetID, s.Version, d, r.SetID, r.SetVersion, r.SetDigest)
	}
	return nil
}

// ---------- the pass list a runner returns ----------

// PassList is what CheckPassList found in a runner's signed pass list.
type PassList struct {
	OK          bool
	Problems    []string
	PublicKey   string
	MachineID   string
	PackID      string
	PackVersion string
	PackSHA256  string
	Results     int
	Passed      int // scenarios whose verdict is pass
	Tokens      int64
	CostUSD     string
	RequestID   string    // the run request the list answers (empty: a local run, or a kit older than step 2)
	CreatedAt   time.Time // when the runner signed it, by the runner's clock
	Lines       []Line    // one per result line, in the list's order
}

// Line is a result line's scenario name (the scenario file's ID metadata) and version (the first 12 hex characters of
// the file's sha256): the version binds the line to a set item by content.
type Line struct {
	Scenario string
	Version  string
}

// CheckPassList verifies a pass list against the runner's pinned key (empty: its own header).
func CheckPassList(raw []byte, pubkey string) PassList {
	r := passlist.Verify(raw, pubkey)
	out := PassList{OK: r.OK, Problems: r.Problems, PublicKey: r.List.PublicKey, MachineID: r.List.MachineID,
		PackID: r.List.Pack.ID, PackVersion: r.List.Pack.Version, PackSHA256: r.List.Pack.SHA256, Results: len(r.List.Results),
		RequestID: r.List.RequestID, CreatedAt: r.List.CreatedAt}
	cost := new(bigDecimal)
	for _, res := range r.List.Results {
		out.Lines = append(out.Lines, Line{Scenario: res.Scenario, Version: res.Version})
		if res.Verdict == passlist.Pass {
			out.Passed++
		}
		out.Tokens += res.Tokens
		cost.add(res.CostUSD)
	}
	out.CostUSD = cost.String()
	return out
}
