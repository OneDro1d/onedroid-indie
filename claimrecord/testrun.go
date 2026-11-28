// SPDX-License-Identifier: Apache-2.0

package claimrecord

// The test-run profile (claims-standard SPEC.md 0.5, section 13): one scenario run as one claim record. The party that
// ran it (the runner, a CI job, deploy/helm/test.sh) writes the run part with BuildRun: three claims (C-001 the inputs,
// C-002 the outputs, C-003 one scope sentence naming the commit), the artefacts by hash, and its signature. A witness
// with another key decides the three claims (method read or re-run). BundleRun makes the published folder:
//
//	manifest.json        subject (scenario, system under test, environment, runner, times), evidence_locator, the score
//	audit.jsonl(.sig)    the three claims, as the runner wrote and signed them
//	witness/<name>.jsonl the witness files, with their .sig
//	claims.jsonl         the merge of audit.jsonl and the primary witness
//	page.txt             the three claims' text, one per line
//	sources/artefacts/   the artefacts, when the locator says the folder holds them (held_by folder)
//	sources/rerun/       a re-run witness's own result, when handed in
//	signatures.json, allowed_signers, anchors.json

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ProfileTestRun is the evidence rule for a test run (SPEC.md 0.5 section 13); RunPartFormat is the run part's run.json.
const (
	ProfileTestRun = "test-run"
	RunPartFormat  = "onedroid-run-part/1"
	ResultFormat   = "onedroid-test-result/1"
)

// HeldBy is the evidence locator's vocabulary: who holds the artefacts' bytes.
var HeldBy = []string{"folder", "fleet", "blob", "subject-org"}

// Witness methods of the test-run profile (SPEC 13): read the artefacts, or run the scenario again.
const (
	MethodRead  = "read"
	MethodRerun = "re-run"
)

// Artefact roles in the run part.
const (
	RoleScenario    = "scenario"
	RoleEnvironment = "environment"
	RoleSUT         = "sut"
	RoleResult      = "result"
	RoleLog         = "log"
)

// SUTArtefact is the name of the system-under-test descriptor the writer makes from the subject.
const SUTArtefact = "sut.json"

var reArtefactName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var reHex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Artefact is one file of the run: its name in the record, and its bytes.
type Artefact struct {
	Name string
	Data []byte
}

// NamedCheck is one check of a result and its verdict.
type NamedCheck struct {
	Name    string `json:"name"`
	Verdict string `json:"verdict"`
}

// TestResult is the result artefact: every named check and its verdict, the overall verdict, the duration.
type TestResult struct {
	Format     string       `json:"format"`
	Verdict    string       `json:"verdict"`
	DurationMS int64        `json:"duration_ms"`
	Checks     []NamedCheck `json:"checks"`
}

// ParseResult reads a result artefact; it refuses one without named checks, or with a check named twice or unnamed.
func ParseResult(b []byte) (TestResult, error) {
	var r TestResult
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("the result is not JSON: %v", err)
	}
	if r.Format != ResultFormat {
		return r, fmt.Errorf("the result's format is %q, not %s", r.Format, ResultFormat)
	}
	if strings.TrimSpace(r.Verdict) == "" || len(r.Checks) == 0 {
		return r, errors.New("the result needs an overall verdict and at least one named check")
	}
	seen := map[string]bool{}
	for _, c := range r.Checks {
		if strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Verdict) == "" {
			return r, errors.New("every named check has a name and a verdict")
		}
		if seen[c.Name] {
			return r, fmt.Errorf("check %q is named twice", c.Name)
		}
		seen[c.Name] = true
	}
	return r, nil
}

// CompareChecks is the re-run witness's comparison (SPEC 13): named checks and their verdicts, never output bytes. It
// returns one line per disagreement: a check whose verdict differs, or a check one result has and the other has not.
func CompareChecks(orig, rerun TestResult) []string {
	var out []string
	o, r := map[string]string{}, map[string]string{}
	for _, c := range orig.Checks {
		o[c.Name] = c.Verdict
	}
	for _, c := range rerun.Checks {
		r[c.Name] = c.Verdict
	}
	for _, c := range orig.Checks {
		switch v, ok := r[c.Name]; {
		case !ok:
			out = append(out, fmt.Sprintf("%s: in the run (%s), not in the re-run", c.Name, c.Verdict))
		case v != c.Verdict:
			out = append(out, fmt.Sprintf("%s: %s in the run, %s in the re-run", c.Name, c.Verdict, v))
		}
	}
	for _, c := range rerun.Checks {
		if _, ok := o[c.Name]; !ok {
			out = append(out, fmt.Sprintf("%s: in the re-run (%s), not in the run", c.Name, c.Verdict))
		}
	}
	if orig.Verdict != rerun.Verdict {
		out = append(out, fmt.Sprintf("overall: %s in the run, %s in the re-run", orig.Verdict, rerun.Verdict))
	}
	return out
}

// Signer signs a part over the format's line: the machine's enrolled key, a CI identity's enrolled key, or an
// ssh-keygen key. AuthorizedKey is "<type> <base64>", how allowed_signers names the key.
type Signer struct {
	Identity      string
	KeyID         string // SHA256:… fingerprint
	Kind          string // e.g. ssh-ed25519
	AuthorizedKey string
	Sign          func(line string) ([]byte, error)
}

// Ed25519Signer signs with an ed25519 key held in memory (the machine's enrolled pass-list key), as an SSH signature.
func Ed25519Signer(identity string, priv ed25519.PrivateKey) *Signer {
	pub := priv.Public().(ed25519.PublicKey)
	return &Signer{Identity: identity, KeyID: Fingerprint(pub), Kind: "ssh-ed25519", AuthorizedKey: AuthorizedKey(pub),
		Sign: func(line string) ([]byte, error) { return SignSSH(priv, Namespace, []byte(line)), nil }}
}

// ValidArtefactName reports whether s can name an artefact: letters, digits, dots, hyphens, underscores, no folders.
func ValidArtefactName(s string) bool { return reArtefactName.MatchString(s) }

// AllowedSigners is the signer's allowed_signers line.
func (s Signer) AllowedSigners() string {
	return s.Identity + ` namespaces="` + Namespace + `" ` + s.AuthorizedKey + "\n"
}

// RunSubject is what was run, against what, where, by whom and when.
type RunSubject struct {
	Title           string // "" = made from the scenario and the commit
	ScenarioID      string
	Repository      string
	Commit          string
	ImageDigest     string // "" = the system under test is the commit, not a binary: a re-run witness builds it again
	EnvironmentName string
	RunnerID        string
	MachineID       string // the enrolment's public id, never a hardware serial or a hostname (the record is public)
	StartedAt       time.Time
	FinishedAt      time.Time
}

// Locator says who holds the artefacts' bytes and until when (SPEC 13).
type Locator struct {
	HeldBy    string
	Where     string    // url or path; "" = none (folder)
	ExpiresAt time.Time // zero = no expiry
	Note      string
}

// RunInput is everything the run part is made of.
type RunInput struct {
	Subject     RunSubject
	Scenario    Artefact
	Environment Artefact
	Result      Artefact // a TestResult (ResultFormat)
	Logs        []Artefact
	Scope       string // C-003: one sentence the run supports and nothing more; it names the commit
	Locator     Locator
	Auditor     *Signer // nil = unsigned: a claim nobody stands behind, K13 fails by design (SPEC 13, Signing)
	Recorder    string  // the writer, e.g. "onedroid-indie dev (0cdd9a69)"
	Now         time.Time
}

// Wire shapes of the subject and the locator, as manifest.json and run.json write them.
type (
	ScenarioJSON struct {
		ID     string `json:"id"`
		SHA256 string `json:"sha256"`
	}
	SUTJSON struct {
		Repository  string  `json:"repository"`
		Commit      string  `json:"commit"`
		ImageDigest *string `json:"image_digest"`
	}
	EnvironmentJSON struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
	}
	RunnerJSON struct {
		ID        string `json:"id"`
		MachineID string `json:"machine_id"`
	}
	SubjectJSON struct {
		Kind            string          `json:"kind"`
		Title           string          `json:"title"`
		URL             *string         `json:"url"`
		Publisher       string          `json:"publisher"`
		Scenario        ScenarioJSON    `json:"scenario"`
		SystemUnderTest SUTJSON         `json:"system_under_test"`
		Environment     EnvironmentJSON `json:"environment"`
		Runner          RunnerJSON      `json:"runner"`
		StartedAt       string          `json:"started_at"`
		FinishedAt      string          `json:"finished_at"`
	}
	LocatorJSON struct {
		HeldBy    string  `json:"held_by"`
		Where     *string `json:"where"`
		ExpiresAt *string `json:"expires_at"`
		Note      string  `json:"note"`
	}
	ArtefactRef struct {
		Name   string `json:"name"`
		Role   string `json:"role"`
		SHA256 string `json:"sha256"`
	}
	SignerRef struct {
		Name           string `json:"name"`
		KeyID          string `json:"key_id"`
		Kind           string `json:"kind"`
		AuthorizedKey  string `json:"authorized_key"`
		AllowedSigners string `json:"allowed_signers"`
	}
	// RunMeta is the run part's run.json.
	RunMeta struct {
		Format    string        `json:"format"`
		Subject   SubjectJSON   `json:"subject"`
		Locator   LocatorJSON   `json:"evidence_locator"`
		Artefacts []ArtefactRef `json:"artefacts"`
		AuditSHA  string        `json:"audit_sha256"`
		Auditor   *SignerRef    `json:"auditor"` // null: unsigned
		Recorder  string        `json:"recorder"`
		WrittenAt string        `json:"written_at"`
	}
)

// RunPart is what the runner wrote: run.json, the three claims, the signature, every artefact's bytes it still has.
type RunPart struct {
	Meta      RunMeta
	Audit     []byte
	AuditSig  []byte            // nil: unsigned
	Artefacts map[string][]byte // by name; an artefact held elsewhere may be absent
}

// Files is the run part as files: run.json, audit.jsonl, audit.jsonl.sig, artefacts/<name>.
func (p RunPart) Files() (map[string][]byte, error) {
	mj, err := json.MarshalIndent(p.Meta, "", "  ")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{"run.json": append(mj, '\n'), "audit.jsonl": p.Audit}
	if p.AuditSig != nil {
		files["audit.jsonl.sig"] = p.AuditSig
	}
	for n, b := range p.Artefacts {
		files["artefacts/"+n] = b
	}
	return files, nil
}

// NamesCommit reports whether text names the commit as SPEC 13 asks: a prefix of it at least seven characters long,
// case-insensitive. A bare seven-hex string that is not that prefix does not count.
func NamesCommit(text, commit string) bool {
	if len(commit) < 7 {
		return false
	}
	return strings.Contains(strings.ToLower(text), strings.ToLower(commit[:7]))
}

type runRow struct {
	ID       string           `json:"id"`
	Text     string           `json:"text"`
	Kind     string           `json:"kind"`
	Evidence []map[string]any `json:"evidence"`
}

func artefactPtr(name, sha string) map[string]any {
	return map[string]any{"artefact": name, "sha256": sha}
}

func short(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// BuildRun writes the run part. It refuses, before anything is written, what the format's checker would fail: a
// C-003 that does not name the commit, times out of order, a locator outside the vocabulary, a result without named
// checks, artefact names that clash or would leave the folder.
func BuildRun(in RunInput) (RunPart, error) {
	var p RunPart
	s := in.Subject
	switch {
	case s.ScenarioID == "" || s.Repository == "" || s.EnvironmentName == "" || s.RunnerID == "" || s.MachineID == "":
		return p, errors.New("the subject needs the scenario id, the repository, the environment name, the runner id and the machine id")
	case len(s.Commit) < 7:
		return p, fmt.Errorf("the commit %q is shorter than seven characters: C-003 could not name it", s.Commit)
	case s.StartedAt.IsZero() || s.FinishedAt.IsZero():
		return p, errors.New("the run needs its start and finish times")
	}
	started, finished := ts(s.StartedAt), ts(s.FinishedAt)
	if started > finished {
		return p, fmt.Errorf("the run started at %s, after it finished at %s", started, finished)
	}
	scope := strings.TrimSpace(in.Scope)
	if scope == "" || strings.ContainsAny(scope, "\r\n") {
		return p, errors.New("C-003 is one sentence on one line: what this run tells you, its scope and caveats inside it")
	}
	if !NamesCommit(scope, s.Commit) {
		return p, fmt.Errorf("C-003 must name the commit of the system under test (at least its first seven characters, %s): %q", s.Commit[:7], scope)
	}
	loc := in.Locator
	if !contains(HeldBy, loc.HeldBy) {
		return p, fmt.Errorf("held_by %q is not one of %s", loc.HeldBy, strings.Join(HeldBy, ", "))
	}
	if loc.HeldBy != "folder" && loc.Where == "" {
		return p, fmt.Errorf("held_by %s needs where: the url or path of the holder", loc.HeldBy)
	}
	res, err := ParseResult(in.Result.Data)
	if err != nil {
		return p, err
	}
	if in.Auditor != nil && !witnessIdentityOK(in.Auditor.Identity) {
		return p, errors.New("the runner's identity is the allowed_signers principal: no spaces or commas (an email address or a hyphenated name)")
	}

	var digest *string
	if s.ImageDigest != "" {
		d := s.ImageDigest
		digest = &d
	}
	sutJSON, _ := json.Marshal(SUTJSON{Repository: s.Repository, Commit: s.Commit, ImageDigest: digest})
	sutJSON = append(sutJSON, '\n')

	// the artefacts, named and checked
	type named struct {
		a    Artefact
		role string
	}
	all := []named{{in.Scenario, RoleScenario}, {Artefact{SUTArtefact, sutJSON}, RoleSUT}, {in.Environment, RoleEnvironment}, {in.Result, RoleResult}}
	for _, l := range in.Logs {
		all = append(all, named{l, RoleLog})
	}
	p.Artefacts = map[string][]byte{}
	sha := map[string]string{}
	for _, n := range all {
		if !reArtefactName.MatchString(n.a.Name) {
			return p, fmt.Errorf("artefact name %q: letters, digits, dots, hyphens and underscores, 128 at most, no folders", n.a.Name)
		}
		if _, dup := p.Artefacts[n.a.Name]; dup {
			return p, fmt.Errorf("two artefacts are named %q", n.a.Name)
		}
		if n.a.Data == nil {
			return p, fmt.Errorf("artefact %s has no bytes: the runner hashes what it ran and got", n.a.Name)
		}
		p.Artefacts[n.a.Name] = n.a.Data
		sha[n.a.Name] = hexSHA(n.a.Data)
		p.Meta.Artefacts = append(p.Meta.Artefacts, ArtefactRef{Name: n.a.Name, Role: n.role, SHA256: sha[n.a.Name]})
	}

	// the three claims (SPEC 13): C-001 and C-002 say what the data says; C-003 is the runner's sentence
	image := "no image: the system under test is the commit itself"
	if digest != nil {
		image = "image " + *digest
	}
	c1 := fmt.Sprintf("We ran scenario %s against %s at commit %s (%s) in environment %s.", s.ScenarioID, s.Repository, s.Commit, image, s.EnvironmentName)
	counts := map[string]int{}
	var verdicts []string
	for _, c := range res.Checks {
		if counts[c.Verdict] == 0 {
			verdicts = append(verdicts, c.Verdict)
		}
		counts[c.Verdict]++
	}
	sort.Strings(verdicts)
	var parts []string
	for _, v := range verdicts {
		parts = append(parts, fmt.Sprintf("%d %s", counts[v], v))
	}
	dur := s.FinishedAt.Truncate(time.Second).Sub(s.StartedAt.Truncate(time.Second))
	c2 := fmt.Sprintf("We got %d named check(s), %s, overall %s, in %s, with logs for %d correlation id(s).",
		len(res.Checks), strings.Join(parts, ", "), res.Verdict, dur, len(in.Logs))
	ev1 := []map[string]any{artefactPtr(in.Scenario.Name, sha[in.Scenario.Name]), artefactPtr(SUTArtefact, sha[SUTArtefact]),
		artefactPtr(in.Environment.Name, sha[in.Environment.Name])}
	ev2 := []map[string]any{artefactPtr(in.Result.Name, sha[in.Result.Name])}
	for _, l := range in.Logs {
		ev2 = append(ev2, artefactPtr(l.Name, sha[l.Name]))
	}
	ev3 := []map[string]any{artefactPtr(in.Result.Name, sha[in.Result.Name])}
	var audit []byte
	for _, r := range []runRow{{"C-001", c1, "process", ev1}, {"C-002", c2, "figure", ev2}, {"C-003", scope, "other", ev3}} {
		b, err := json.Marshal(r)
		if err != nil {
			return p, err
		}
		audit = append(append(audit, b...), '\n')
	}
	p.Audit = audit

	title := s.Title
	if title == "" {
		title = fmt.Sprintf("Test run of scenario %s at commit %s", s.ScenarioID, short(s.Commit, 12))
	}
	publisher := s.RunnerID
	if in.Auditor != nil {
		publisher = in.Auditor.Identity
	}
	p.Meta.Format = RunPartFormat
	p.Meta.Subject = SubjectJSON{Kind: ProfileTestRun, Title: title, Publisher: publisher,
		Scenario: ScenarioJSON{ID: s.ScenarioID, SHA256: sha[in.Scenario.Name]}, SystemUnderTest: SUTJSON{Repository: s.Repository, Commit: s.Commit, ImageDigest: digest},
		Environment: EnvironmentJSON{Name: s.EnvironmentName, SHA256: sha[in.Environment.Name]}, Runner: RunnerJSON{ID: s.RunnerID, MachineID: s.MachineID},
		StartedAt: started, FinishedAt: finished}
	p.Meta.Locator = LocatorJSON{HeldBy: loc.HeldBy, Note: loc.Note}
	if loc.Where != "" {
		w := loc.Where
		p.Meta.Locator.Where = &w
	}
	if !loc.ExpiresAt.IsZero() {
		e := ts(loc.ExpiresAt)
		p.Meta.Locator.ExpiresAt = &e
	}
	if p.Meta.Locator.Note == "" {
		if loc.HeldBy == "folder" {
			p.Meta.Locator.Note = "every artefact is in this folder, under sources/artefacts/"
		} else {
			p.Meta.Locator.Note = "the artefacts are listed by hash; " + loc.HeldBy + " holds the bytes"
		}
	}
	p.Meta.AuditSHA = hexSHA(audit)
	p.Meta.Recorder = in.Recorder
	p.Meta.WrittenAt = ts(in.Now)
	if in.Auditor != nil {
		sig, err := in.Auditor.Sign(SignedLine("auditor", "audit.jsonl", p.Meta.AuditSHA, ""))
		if err != nil {
			return p, fmt.Errorf("the run part could not be signed: %v", err)
		}
		p.AuditSig = sig
		p.Meta.Auditor = &SignerRef{Name: in.Auditor.Identity, KeyID: in.Auditor.KeyID, Kind: in.Auditor.Kind, AuthorizedKey: in.Auditor.AuthorizedKey,
			AllowedSigners: in.Auditor.AllowedSigners()}
	}
	return p, nil
}

// Check refuses a run.json that BuildRun would not have written: the subject's fields outside the signature can be
// edited after signing, so a reader (the kit, the plane) holds them to the writer's rules before keeping the part.
// The artefact list is ReadRunPart's to check.
func (m RunMeta) Check() error {
	if m.Format != RunPartFormat {
		return fmt.Errorf("run.json is %q, not a run part (%s)", m.Format, RunPartFormat)
	}
	s := m.Subject
	switch {
	case s.Kind != ProfileTestRun:
		return fmt.Errorf("run.json: subject kind %q, not %s", s.Kind, ProfileTestRun)
	case s.Scenario.ID == "" || s.SystemUnderTest.Repository == "" || s.Environment.Name == "" || s.Runner.ID == "" || s.Runner.MachineID == "":
		return errors.New("run.json: the subject needs the scenario id, the repository, the environment name, the runner id and the machine id")
	case len(s.SystemUnderTest.Commit) < 7:
		return fmt.Errorf("run.json: the commit %q is shorter than seven characters", s.SystemUnderTest.Commit)
	case !reHex64.MatchString(s.Scenario.SHA256) || !reHex64.MatchString(s.Environment.SHA256):
		return errors.New("run.json: the scenario and the environment need a 64-hex sha256")
	}
	started, err1 := time.Parse(time.RFC3339, s.StartedAt)
	finished, err2 := time.Parse(time.RFC3339, s.FinishedAt)
	if err1 != nil || err2 != nil {
		return fmt.Errorf("run.json: started_at %q and finished_at %q must be RFC 3339 times", s.StartedAt, s.FinishedAt)
	}
	if started.After(finished) {
		return fmt.Errorf("run.json: the run started at %s, after it finished at %s", s.StartedAt, s.FinishedAt)
	}
	loc := m.Locator
	if !contains(HeldBy, loc.HeldBy) {
		return fmt.Errorf("run.json: held_by %q is not one of %s", loc.HeldBy, strings.Join(HeldBy, ", "))
	}
	if loc.HeldBy != "folder" && (loc.Where == nil || *loc.Where == "") {
		return fmt.Errorf("run.json: held_by %s needs where: the url or path of the holder", loc.HeldBy)
	}
	if !reHex64.MatchString(m.AuditSHA) {
		return errors.New("run.json: audit_sha256 is not 64 hex")
	}
	return nil
}

// ReadRunPart reads a run part from its files (run.json, audit.jsonl, audit.jsonl.sig, artefacts/<name>) and checks
// that the claims are the ones run.json names and that every artefact at hand has its recorded hash.
func ReadRunPart(files map[string][]byte) (RunPart, error) {
	var p RunPart
	if err := json.Unmarshal(files["run.json"], &p.Meta); err != nil {
		return p, fmt.Errorf("run.json: %v", err)
	}
	if err := p.Meta.Check(); err != nil {
		return p, err
	}
	p.Audit = files["audit.jsonl"]
	if hexSHA(p.Audit) != p.Meta.AuditSHA {
		return p, errors.New("audit.jsonl no longer has the sha256 run.json recorded: the run part changed after it was written")
	}
	p.AuditSig = files["audit.jsonl.sig"]
	if (p.AuditSig == nil) != (p.Meta.Auditor == nil) {
		return p, errors.New("run.json and audit.jsonl.sig disagree on whether the run part is signed")
	}
	p.Artefacts = map[string][]byte{}
	seen := map[string]bool{}
	for _, a := range p.Meta.Artefacts {
		// what BuildRun refuses at write time, ReadRunPart refuses at read time: a run.json edited afterwards must not
		// carry a name like ../../x into a published folder, even for an artefact held elsewhere
		if !reArtefactName.MatchString(a.Name) {
			return p, fmt.Errorf("run.json names an artefact %q: letters, digits, dots, hyphens and underscores, no folders", a.Name)
		}
		if seen[a.Name] {
			return p, fmt.Errorf("run.json names artefact %q twice", a.Name)
		}
		seen[a.Name] = true
		if !reHex64.MatchString(a.SHA256) {
			return p, fmt.Errorf("run.json: artefact %s has no 64-hex sha256", a.Name)
		}
		b, ok := files["artefacts/"+a.Name]
		if !ok {
			if p.Meta.Locator.HeldBy == "folder" {
				return p, fmt.Errorf("artefact %s is missing, and held_by folder says the folder holds every artefact", a.Name)
			}
			continue
		}
		if hexSHA(b) != a.SHA256 {
			return p, fmt.Errorf("artefact %s does not hash to the recorded %s", a.Name, a.SHA256)
		}
		p.Artefacts[a.Name] = b
	}
	return p, nil
}

// Artefact returns the named artefact's reference.
func (p RunPart) Artefact(name string) (ArtefactRef, bool) {
	for _, a := range p.Meta.Artefacts {
		if a.Name == name {
			return a, true
		}
	}
	return ArtefactRef{}, false
}

// ResultName is the name of the run's result artefact.
func (p RunPart) ResultName() string {
	for _, a := range p.Meta.Artefacts {
		if a.Role == RoleResult {
			return a.Name
		}
	}
	return ""
}

// RunBundleInput is a run part, its witness files, and what the bundle needs to choose the primary.
type RunBundleInput struct {
	Part           RunPart
	Witnesses      []WitnessPart
	Signatures     []json.RawMessage // the witness folder's signatures.json entries
	AllowedSigners string            // the witness folder's allowed_signers
	RerunResults   map[string][]byte // a re-run witness's own result, by witness name (optional: published under sources/rerun/)
	Primary        string
	AllowUnsigned  bool // an unsigned primary witness
	Now            time.Time
}

// rerunRef is the re-run part of a witness header.
type rerunRef struct {
	Method      string `json:"method"`
	RerunResult *struct {
		Artefact string `json:"artefact"`
		SHA256   string `json:"sha256"`
	} `json:"rerun_result"`
}

// BundleRun makes the published folder of one test run. It refuses what the checker would fail, except an unsigned
// run part: that it writes, says, and leaves to K13 to fail by design (SPEC 13, Signing).
func BundleRun(in RunBundleInput) (Result, error) {
	var res Result
	p := in.Part
	if hexSHA(p.Audit) != p.Meta.AuditSHA {
		return res, errors.New("audit.jsonl no longer has the sha256 run.json recorded: refused")
	}
	audit, err := parseRows(p.Audit)
	if err != nil || len(audit) != 3 {
		return res, fmt.Errorf("the run part's claims are not three JSON lines: %v", err)
	}
	if len(in.Witnesses) == 0 {
		return res, errors.New("no witness file for this run: decide it first (onedroid record witness --part DIR --name NAME --method read|re-run …)")
	}
	auditorKey := ""
	if p.Meta.Auditor != nil {
		auditorKey = p.Meta.Auditor.AuthorizedKey
	}
	ws, err := gatherWitnesses(in.Witnesses, in.Signatures, in.AllowedSigners, p.Meta.AuditSHA, auditorKey, "the runner's key", "this run",
		"onedroid record witness", in.Primary, in.AllowUnsigned)
	if err != nil {
		return res, err
	}
	res.Notes = append(res.Notes, ws.notes...)

	// the witness method is a vocabulary in this profile; a re-run names its own result (SPEC 13, K11)
	rerunFiles := map[string]string{}
	for name, h := range ws.headers {
		var rr rerunRef
		hj, _ := json.Marshal(h)
		json.Unmarshal(hj, &rr)
		switch rr.Method {
		case MethodRead:
		case MethodRerun:
			if rr.RerunResult == nil || rr.RerunResult.Artefact == "" || !reHex64.MatchString(rr.RerunResult.SHA256) {
				return res, fmt.Errorf("witness %s re-ran the scenario but its header names no rerun_result {artefact, sha256}: the comparison would be a bare claim", name)
			}
			if b, ok := in.RerunResults[name]; ok {
				if hexSHA(b) != rr.RerunResult.SHA256 {
					return res, fmt.Errorf("the re-run result handed in for %s does not hash to the %s its header names", name, rr.RerunResult.SHA256)
				}
				if !reArtefactName.MatchString(rr.RerunResult.Artefact) {
					return res, fmt.Errorf("witness %s: rerun_result name %q is not an artefact name", name, rr.RerunResult.Artefact)
				}
				rerunFiles[name] = rr.RerunResult.Artefact
			}
		default:
			return res, fmt.Errorf("witness %s: method %q; in a test-run record it is %s or %s", name, rr.Method, MethodRead, MethodRerun)
		}
	}

	files := map[string][]byte{"audit.jsonl": p.Audit}
	for k, v := range ws.files {
		files[k] = v
	}
	merged := merge(audit, ws.rows[ws.primary], ws.primary)
	for _, r := range merged {
		if string(get(r, "verdict")) == "null" {
			return res, fmt.Errorf("the primary witness %s left %s undecided", ws.primary, r.str("id"))
		}
	}
	claimsJSONL := dumpRows(merged)
	files["claims.jsonl"] = claimsJSONL
	sc := score(merged)

	var page strings.Builder
	for _, r := range audit {
		page.WriteString(strings.ReplaceAll(r.str("text"), "\n", " ") + "\n")
	}
	files["page.txt"] = []byte(page.String())

	// sources: the artefacts, in the folder or by hash as the locator says; then re-run results
	var sources []map[string]any
	n := 0
	for _, a := range p.Meta.Artefacts {
		n++
		s := map[string]any{"n": n, "url": nil, "name": a.Name, "role": "artefact", "artefact_role": a.Role, "file": nil, "sha256": a.SHA256}
		if p.Meta.Locator.HeldBy == "folder" {
			b, ok := p.Artefacts[a.Name]
			if !ok {
				return res, fmt.Errorf("artefact %s is not at hand, and held_by folder says the folder holds every artefact", a.Name)
			}
			rel := "sources/artefacts/" + a.Name
			files[rel] = b
			s["file"], s["copy"] = rel, "text"
		} else {
			s["copy"], s["note"] = "hash-only", "held by "+p.Meta.Locator.HeldBy+" (evidence_locator)"
		}
		sources = append(sources, s)
	}
	rnames := make([]string, 0, len(rerunFiles))
	for w := range rerunFiles {
		rnames = append(rnames, w)
	}
	sort.Strings(rnames)
	for _, w := range rnames {
		n++
		rel := "sources/rerun/" + w + "/" + rerunFiles[w]
		files[rel] = in.RerunResults[w]
		sources = append(sources, map[string]any{"n": n, "url": nil, "name": rerunFiles[w], "role": "rerun-result", "file": rel,
			"sha256": hexSHA(in.RerunResults[w]), "copy": "text", "note": "witness " + w + "'s own re-run result: fresh bytes, compared by named check, never by hash with the run's"})
	}
	if sources == nil {
		sources = []map[string]any{}
	}

	// signatures: the runner's (when signed), then the witnesses'
	var sigOut []json.RawMessage
	allowed := ""
	signerDesc := "unsigned"
	if p.Meta.Auditor != nil {
		aLine := SignedLine("auditor", "audit.jsonl", p.Meta.AuditSHA, "")
		files["audit.jsonl.sig"] = p.AuditSig
		a := p.Meta.Auditor
		e, _ := json.Marshal(map[string]any{"role": "auditor", "file": "audit.jsonl", "sha256": p.Meta.AuditSHA, "line": aLine,
			"signer":    map[string]any{"name": a.Name, "key_id": a.KeyID, "kind": a.Kind},
			"signed_at": p.Meta.WrittenAt, "signature": "audit.jsonl.sig", "commit": nil})
		sigOut = append(sigOut, e)
		allowed = a.AllowedSigners
		signerDesc = a.Name + " <" + a.KeyID + ">"
	} else {
		res.Notes = append(res.Notes, "the run part is UNSIGNED: a run record nobody stands behind; the checker's K13 fails it by design until an enrolled key signs (SPEC 13, Signing)")
	}
	sigOut = append(sigOut, ws.sigOut...)
	sj, _ := json.MarshalIndent(sigOut, "", " ")
	if sigOut == nil {
		sj = []byte("[]")
	}
	files["signatures.json"] = append(sj, '\n')
	for _, l := range strings.Split(in.AllowedSigners, "\n") {
		if strings.TrimSpace(l) != "" && !strings.Contains(allowed, l+"\n") {
			allowed += l + "\n"
		}
	}
	files["allowed_signers"] = []byte(allowed)
	files["anchors.json"] = []byte("[]\n")

	// witness entries, each with its own recomputed score
	names := make([]string, 0, len(ws.rows))
	for name := range ws.rows {
		names = append(names, name)
	}
	sort.Strings(names)
	var witnessEntries []map[string]any
	for _, name := range names {
		rel := "witness/" + name + ".jsonl"
		wsc := score(merge(audit, ws.rows[name], name))
		missing := 0
		for _, r := range ws.rows[name] {
			if r.str("verdict") == "MISSING CLAIM" {
				missing++
			}
		}
		e := map[string]any{"name": name, "model": ws.headers[name].str("model"), "method": ws.headers[name].str("method"), "file": rel,
			"sha256": hexSHA(files[rel]), "primary": name == ws.primary, "missing_claims": missing,
			"score": map[string]any{"coverage_pct": wsc.CoveragePct, "contradiction_pct": wsc.ContradictionPct, "band": wsc.Band}}
		if s, ok := ws.sigs[rel]; ok && files[rel+".sig"] != nil {
			e["signer"] = s.Signer.Name
		} else {
			e["signer"], e["status"] = nil, "unsigned: a claim, not a decision"
		}
		witnessEntries = append(witnessEntries, e)
		if ws.headers[name].str("method") == MethodRerun && p.Meta.Subject.SystemUnderTest.ImageDigest == nil &&
			!strings.Contains(strings.ToLower(ws.headers[name].str("note")), "rebuil") {
			res.Notes = append(res.Notes, "witness "+name+" re-ran a commit with no image digest: it rebuilt the system under test, and its header's note should say so (SPEC 13)")
		}
	}

	subj, _ := json.Marshal(p.Meta.Subject)
	var subject map[string]any
	json.Unmarshal(subj, &subject)
	loc := p.Meta.Locator
	ph := ws.headers[ws.primary]
	m := Manifest{
		Format:  Format,
		Subject: subject,
		TakenAt: p.Meta.Subject.FinishedAt,
		Locator: &loc,
		Pages: []map[string]any{{"file": "page.txt", "sha256": hexSHA(files["page.txt"]), "lines": len(audit),
			"note": "the three claims' text as the runner wrote them (audit.jsonl), one per line"}},
		Sources: sources,
		Grading: map[string]any{
			"kind": "split", "profile": ProfileTestRun, "grader": ws.primary, "model": ph.str("model"), "method": ph.str("method"),
			"graded_at": ph.str("finished_at"),
			"auditor": map[string]any{"name": "runner", "model": p.Meta.Recorder, "signer": signerDesc, "file": "audit.jsonl", "sha256": p.Meta.AuditSHA,
				"note": "the party that ran the scenario wrote these three claims when the run finished: the inputs, the outputs, what the run tells you"},
			"witnesses": witnessEntries,
			"sessions":  []map[string]any{},
			"gates":     []any{},
			"rounds":    []any{},
		},
		Counts: map[string]any{"claims": sc.Claims, "checkable": sc.Checkable, "evidenced": sc.Evidenced, "on_request": sc.OnRequest,
			"no_evidence": sc.NoEvidence, "contradicted": sc.Contradicted, "contradicted_high": sc.ContradictedHigh,
			"withdrawn": sc.Withdrawn, "author_read": sc.AuthorRead},
		Score:       map[string]any{"coverage_pct": sc.CoveragePct, "contradiction_pct": sc.ContradictionPct, "band": sc.Band, "formula": "evidence-score/1"},
		ClaimsSHA:   hexSHA(claimsJSONL),
		BundledWith: p.Meta.Recorder,
	}
	m.Files = contentHashes(files)
	mj, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return res, err
	}
	files["manifest.json"] = append(mj, '\n')
	res.Files, res.Manifest = files, m
	if p.Meta.Locator.HeldBy != "folder" {
		res.Notes = append(res.Notes, fmt.Sprintf("the artefacts are held by %s (%s): the checker can test their hashes only where the bytes are", loc.HeldBy, deref(loc.Where)))
	}
	return res, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
