// SPDX-License-Identifier: Apache-2.0

package claimrecord

// The decision profile (claims-standard SPEC.md 0.8, section 16; OneDro1d/onedroid-claims 823f4102): one decision a
// person or a pipeline made on one item, on one judgement of it, under one rule set, as one claim record. The system
// that recorded the decision (a docket application, a processing pipeline) writes the decision part with
// BuildDecision: three claims (C-001 the item was judged under the rule set, C-002 the decision and whether it
// overrides the recommendation, C-003 the reason), the artefacts by hash, and its signature. A witness with another key
// decides the three claims (method read or classify; a decision is never re-run). BundleDecision makes the folder,
// with or without the witness:
//
//	manifest.json        subject (item, decision, basis, ledger), evidence_locator, the score once witnessed
//	audit.jsonl(.sig)    the three claims, as the deciding system wrote and signed them
//	witness/<name>.jsonl the witness files, with their .sig (none in a pre-witness folder)
//	claims.jsonl         the merge of audit.jsonl and the primary witness (none in a pre-witness folder)
//	page.txt             the three claims' text, one per line
//	sources/artefacts/   the artefacts, when the locator says the folder holds them (held_by folder)
//	signatures.json, allowed_signers, anchors.json
//
// A decision record is private by construction (SPEC 16): the item is named only by an opaque reference and by
// hashes, the title is fixed, and the decider is a principal, never a display name or an e-mail address. The builder
// holds the rules it can check; the reason (C-003) is the decider's own words, and keeping names out of it is the
// writer's duty, which no code can check.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// ProfileDecision is the evidence rule for a decision (SPEC.md 0.8 section 16); FormatDecision is the folder's format;
// DecisionPartFormat is the decision part's decision.json.
const (
	ProfileDecision    = "decision"
	FormatDecision     = "claims-snapshot/0.8"
	DecisionPartFormat = "onedroid-decision-part/1"
)

// MethodClassify is the model witness over the rendered record (SPEC 14); with MethodRead, the decision profile's two
// witness methods.
const MethodClassify = "classify"

// Who decided: a person (by the principal of the key the deciding system enrolled for them) or a pipeline (by its
// runner id).
var DecisionByKinds = []string{"person", "pipeline"}

// Artefact roles in the decision part.
const (
	RoleItem        = "item"
	RoleJudgement   = "judgement"
	RoleLedgerEvent = "ledger-event"
)

var (
	reItemRef   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	reToken     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	rePrincipal = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`) // a key's principal: no spaces (a display name), no @ (an e-mail address)
)

// Ruleset names the rules the judgement ran under. Digest is "" when the rules were unavailable, as the judgement said.
type Ruleset struct {
	ID      string
	Version string
	Digest  string
}

// Name is the rule set as C-003 names it: <id>@<version>.
func (r Ruleset) Name() string { return r.ID + "@" + r.Version }

// Ledger is the deciding system's own append-only ledger of decisions, when it keeps one: the stream and the event's
// position. The ledger stays the system of record; the record is a checkable copy of one of its events.
type Ledger struct {
	Stream string
	N      int64
}

// DecisionSubject is what was decided, on what, by whom, under which rules and when.
type DecisionSubject struct {
	Title          string // "" = "decision on <ItemRef>"; any other text is refused (a free title is how a name leaks)
	ItemRef        string // the writer's own opaque id of the item: letters, digits, '.', '_', '-', at most 64
	Value          string // the outcome in the writer's vocabulary, a token
	Recommendation string // what the judgement recommended, a token, or "" when it recommended nothing
	Override       bool   // must equal Value != Recommendation
	ByKind         string // person | pipeline
	ByPrincipal    string
	At             time.Time
	Ruleset        Ruleset
	Ledger         *Ledger // nil: the deciding system keeps no ledger
}

// DecisionInput is everything the decision part is made of.
type DecisionInput struct {
	Subject   DecisionSubject
	Item      Artefact  // the item as it stood when judged: its admitted form and the fingerprints of its records, never their text
	Judgement Artefact  // the judgement the decision was made on (an adjudication, a witnessed round)
	Event     *Artefact // the ledger's decision event; set exactly when Subject.Ledger is
	Reason    string    // C-003: one sentence, on one line, naming the rule set as <id>@<version>
	TakenAt   time.Time // zero = Subject.At; any other time is refused (taken_at equals decision.at)
	Locator   Locator
	Auditor   *Signer // the deciding system's enrolled key; nil = unsigned, and K13 fails it by design (SPEC 16, Signing)
	Recorder  string
	Now       time.Time
}

// Wire shapes of the decision subject, as manifest.json and decision.json write them.
type (
	ItemJSON struct {
		Ref    string `json:"ref"`
		SHA256 string `json:"sha256"`
	}
	ByJSON struct {
		Kind      string `json:"kind"`
		Principal string `json:"principal"`
	}
	DecisionJSON struct {
		Value    string `json:"value"`
		Override bool   `json:"override"`
		By       ByJSON `json:"by"`
		At       string `json:"at"`
	}
	ArtefactPointerJSON struct {
		Artefact string `json:"artefact"`
		SHA256   string `json:"sha256"`
	}
	RulesetJSON struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Digest  string `json:"digest"`
	}
	BasisJSON struct {
		Recommendation string              `json:"recommendation"`
		On             ArtefactPointerJSON `json:"on"`
		Ruleset        RulesetJSON         `json:"ruleset"`
	}
	LedgerJSON struct {
		Stream string              `json:"stream"`
		N      int64               `json:"n"`
		Event  ArtefactPointerJSON `json:"event"`
	}
	DecisionSubjectJSON struct {
		Kind      string       `json:"kind"`
		Title     string       `json:"title"`
		URL       *string      `json:"url"`
		Publisher string       `json:"publisher"`
		Item      ItemJSON     `json:"item"`
		Decision  DecisionJSON `json:"decision"`
		Basis     BasisJSON    `json:"basis"`
		Ledger    *LedgerJSON  `json:"ledger"`
	}
	// DecisionMeta is the decision part's decision.json.
	DecisionMeta struct {
		Format    string              `json:"format"`
		Subject   DecisionSubjectJSON `json:"subject"`
		Locator   LocatorJSON         `json:"evidence_locator"`
		Artefacts []ArtefactRef       `json:"artefacts"`
		AuditSHA  string              `json:"audit_sha256"`
		Auditor   *SignerRef          `json:"auditor"` // null: unsigned
		Recorder  string              `json:"recorder"`
		WrittenAt string              `json:"written_at"`
	}
)

// DecisionPart is what the deciding system wrote: decision.json, the three claims, the signature, the artefacts' bytes.
type DecisionPart struct {
	Meta      DecisionMeta
	Audit     []byte
	AuditSig  []byte            // nil: unsigned
	Artefacts map[string][]byte // by name; an artefact held elsewhere may be absent
}

// Files is the decision part as files: decision.json, audit.jsonl, audit.jsonl.sig, artefacts/<name>.
func (p DecisionPart) Files() (map[string][]byte, error) {
	mj, err := json.MarshalIndent(p.Meta, "", "  ")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{"decision.json": append(mj, '\n'), "audit.jsonl": p.Audit}
	if p.AuditSig != nil {
		files["audit.jsonl.sig"] = p.AuditSig
	}
	for n, b := range p.Artefacts {
		files["artefacts/"+n] = b
	}
	return files, nil
}

// decisionTitle is the only title a decision record carries.
func decisionTitle(ref string) string { return "decision on " + ref }

// checkReason holds C-003's rules (SPEC 16, K11): one line, the rule set's name in it, and for an override words
// beyond that name.
func checkReason(reason, ruleset string, override bool) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("C-003 (the reason) is empty: one sentence the record supports, naming the rule set as " + ruleset)
	}
	if strings.ContainsAny(reason, "\r\n") {
		return errors.New("C-003 is one sentence on one line")
	}
	if !strings.Contains(reason, ruleset) {
		return fmt.Errorf("C-003 must name the rule set as %s, exactly: %q", ruleset, reason)
	}
	if override && !strings.ContainsFunc(strings.ReplaceAll(reason, ruleset, ""), unicode.IsLetter) {
		return fmt.Errorf("an override's reason is empty beyond the rule set's name: say why the decider departed from the recommendation (%q)", reason)
	}
	return nil
}

// checkSubjectRules holds the subject rules BuildDecision and DecisionMeta.Check share.
func checkSubjectRules(ref, value, rec string, override bool, byKind, principal string, rs Ruleset) error {
	switch {
	case !reItemRef.MatchString(ref):
		return fmt.Errorf("item.ref %q: letters, digits, '.', '_' and '-', 1 to 64 characters (an opaque id, never a name)", ref)
	case !reToken.MatchString(value):
		return fmt.Errorf("decision.value %q is not a token (letters, digits, '_', '-')", value)
	case rec != "" && !reToken.MatchString(rec):
		return fmt.Errorf("basis.recommendation %q is not a token (letters, digits, '_', '-'), nor \"\" for none", rec)
	case override != (value != rec):
		return fmt.Errorf("decision.override is %v, but value %q and recommendation %q say %v: override is true exactly when they differ", override, value, rec, value != rec)
	case !contains(DecisionByKinds, byKind):
		return fmt.Errorf("decision.by.kind %q is not one of %s", byKind, strings.Join(DecisionByKinds, ", "))
	case !rePrincipal.MatchString(principal):
		return fmt.Errorf("decision.by.principal %q: the principal of the decider's key or the pipeline's runner id, never a display name or an e-mail address", principal)
	case rs.ID == "" || rs.Version == "" || strings.ContainsAny(rs.ID+rs.Version, "@ \t\r\n"):
		return fmt.Errorf("basis.ruleset needs an id and a version without spaces or '@' (C-003 names it as <id>@<version>): %q@%q", rs.ID, rs.Version)
	}
	return nil
}

// BuildDecision writes the decision part. It refuses, before anything is written, what the format's checker would
// fail and what the profile's privacy rules forbid that code can see (SPEC 16).
func BuildDecision(in DecisionInput) (DecisionPart, error) {
	var p DecisionPart
	s := in.Subject
	if s.Title != "" && s.Title != decisionTitle(s.ItemRef) {
		return p, fmt.Errorf("the title is exactly %q: a free title is how a name leaks", decisionTitle(s.ItemRef))
	}
	if err := checkSubjectRules(s.ItemRef, s.Value, s.Recommendation, s.Override, s.ByKind, s.ByPrincipal, s.Ruleset); err != nil {
		return p, err
	}
	if s.At.IsZero() {
		return p, errors.New("decision.at, when the decision was recorded, is missing")
	}
	at := ts(s.At)
	if !in.TakenAt.IsZero() && ts(in.TakenAt) != at {
		return p, fmt.Errorf("taken_at %s must equal decision.at %s", ts(in.TakenAt), at)
	}
	if (s.Ledger == nil) != (in.Event == nil) {
		return p, errors.New("a ledger and its decision event go together: set both (the stream, the position and the event) or neither")
	}
	if s.Ledger != nil && (strings.TrimSpace(s.Ledger.Stream) == "" || s.Ledger.N < 1) {
		return p, fmt.Errorf("the ledger needs its stream and the event's position n, 1 or more (stream %q, n %d)", s.Ledger.Stream, s.Ledger.N)
	}
	reason := strings.TrimSpace(in.Reason)
	if err := checkReason(reason, s.Ruleset.Name(), s.Override); err != nil {
		return p, err
	}
	loc := in.Locator
	if !contains(HeldBy, loc.HeldBy) {
		return p, fmt.Errorf("held_by %q is not one of %s", loc.HeldBy, strings.Join(HeldBy, ", "))
	}
	if loc.HeldBy != "folder" && loc.Where == "" {
		return p, fmt.Errorf("held_by %s needs where: the url or path of the holder", loc.HeldBy)
	}
	if in.Auditor != nil && !witnessIdentityOK(in.Auditor.Identity) {
		return p, errors.New("the deciding system's identity is the allowed_signers principal: no spaces or commas")
	}

	// the artefacts, named and checked
	type named struct {
		a    Artefact
		role string
	}
	all := []named{{in.Item, RoleItem}, {in.Judgement, RoleJudgement}}
	if in.Event != nil {
		all = append(all, named{*in.Event, RoleLedgerEvent})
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
			return p, fmt.Errorf("artefact %s has no bytes: the deciding system hashes what it decided on", n.a.Name)
		}
		p.Artefacts[n.a.Name] = n.a.Data
		sha[n.a.Name] = hexSHA(n.a.Data)
		p.Meta.Artefacts = append(p.Meta.Artefacts, ArtefactRef{Name: n.a.Name, Role: n.role, SHA256: sha[n.a.Name]})
	}

	// the three claims (SPEC 16): C-001 and C-002 say what the data says, and name nothing but the opaque ref, the
	// rule set and the decision's tokens; C-003 is the decider's reason
	rs := s.Ruleset.Name()
	c1 := fmt.Sprintf("Item %s, in the form with sha256 %s, was judged under rule set %s (judgement %s).", s.ItemRef, sha[in.Item.Name][:12], rs, in.Judgement.Name)
	rec := s.Recommendation
	if rec == "" {
		rec = "nothing"
	}
	over := "not an override"
	if s.Override {
		over = "an override"
	}
	c2 := fmt.Sprintf("The decision was %s, by %s %s; the judgement recommended %s, so the decision is %s.", s.Value, s.ByKind, s.ByPrincipal, rec, over)
	ev1 := []map[string]any{artefactPtr(in.Item.Name, sha[in.Item.Name]), artefactPtr(in.Judgement.Name, sha[in.Judgement.Name])}
	ev2 := []map[string]any{artefactPtr(in.Judgement.Name, sha[in.Judgement.Name])}
	if in.Event != nil {
		ev2 = []map[string]any{artefactPtr(in.Event.Name, sha[in.Event.Name])}
	}
	ev3 := ev2 // the reason is recorded in the decision event itself when there is a ledger, else it rests on the judgement
	var audit []byte
	for _, r := range []runRow{{"C-001", c1, "process", ev1}, {"C-002", c2, "figure", ev2}, {"C-003", reason, "other", ev3}} {
		b, err := json.Marshal(r)
		if err != nil {
			return p, err
		}
		audit = append(append(audit, b...), '\n')
	}
	p.Audit = audit

	publisher := s.ByPrincipal
	if in.Auditor != nil {
		publisher = in.Auditor.Identity
	}
	p.Meta.Format = DecisionPartFormat
	p.Meta.Subject = DecisionSubjectJSON{Kind: ProfileDecision, Title: decisionTitle(s.ItemRef), Publisher: publisher,
		Item:     ItemJSON{Ref: s.ItemRef, SHA256: sha[in.Item.Name]},
		Decision: DecisionJSON{Value: s.Value, Override: s.Override, By: ByJSON{Kind: s.ByKind, Principal: s.ByPrincipal}, At: at},
		Basis: BasisJSON{Recommendation: s.Recommendation, On: ArtefactPointerJSON{Artefact: in.Judgement.Name, SHA256: sha[in.Judgement.Name]},
			Ruleset: RulesetJSON{ID: s.Ruleset.ID, Version: s.Ruleset.Version, Digest: s.Ruleset.Digest}}}
	if s.Ledger != nil {
		p.Meta.Subject.Ledger = &LedgerJSON{Stream: s.Ledger.Stream, N: s.Ledger.N, Event: ArtefactPointerJSON{Artefact: in.Event.Name, SHA256: sha[in.Event.Name]}}
	}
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
			p.Meta.Locator.Note = "every artefact is in this folder, under sources/artefacts/: publish it only inside the deciding organisation's own store (SPEC 16)"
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
			return p, fmt.Errorf("the decision part could not be signed: %v", err)
		}
		p.AuditSig = sig
		p.Meta.Auditor = &SignerRef{Name: in.Auditor.Identity, KeyID: in.Auditor.KeyID, Kind: in.Auditor.Kind, AuthorizedKey: in.Auditor.AuthorizedKey,
			AllowedSigners: in.Auditor.AllowedSigners()}
	}
	return p, nil
}

// Check refuses a decision.json that BuildDecision would not have written: the subject sits outside the signature and
// can be edited after signing, so a reader holds it to the writer's rules before keeping the part. The artefact list
// is ReadDecisionPart's to check.
func (m DecisionMeta) Check() error {
	if m.Format != DecisionPartFormat {
		return fmt.Errorf("decision.json is %q, not a decision part (%s)", m.Format, DecisionPartFormat)
	}
	s := m.Subject
	if s.Kind != ProfileDecision {
		return fmt.Errorf("decision.json: subject kind %q, not %s", s.Kind, ProfileDecision)
	}
	rs := Ruleset{ID: s.Basis.Ruleset.ID, Version: s.Basis.Ruleset.Version}
	if err := checkSubjectRules(s.Item.Ref, s.Decision.Value, s.Basis.Recommendation, s.Decision.Override, s.Decision.By.Kind, s.Decision.By.Principal, rs); err != nil {
		return fmt.Errorf("decision.json: %v", err)
	}
	if s.Title != decisionTitle(s.Item.Ref) {
		return fmt.Errorf("decision.json: the title %q is not %q", s.Title, decisionTitle(s.Item.Ref))
	}
	if _, err := time.Parse(time.RFC3339, s.Decision.At); err != nil {
		return fmt.Errorf("decision.json: decision.at %q must be an RFC 3339 time", s.Decision.At)
	}
	if !reHex64.MatchString(s.Item.SHA256) || !reHex64.MatchString(s.Basis.On.SHA256) || s.Basis.On.Artefact == "" {
		return errors.New("decision.json: item.sha256 and basis.on need a 64-hex sha256 (and basis.on an artefact name)")
	}
	if l := s.Ledger; l != nil && (strings.TrimSpace(l.Stream) == "" || l.N < 1 || l.Event.Artefact == "" || !reHex64.MatchString(l.Event.SHA256)) {
		return errors.New("decision.json: the ledger needs its stream, n of 1 or more, and the event as an artefact name with a 64-hex sha256")
	}
	loc := m.Locator
	if !contains(HeldBy, loc.HeldBy) {
		return fmt.Errorf("decision.json: held_by %q is not one of %s", loc.HeldBy, strings.Join(HeldBy, ", "))
	}
	if loc.HeldBy != "folder" && (loc.Where == nil || *loc.Where == "") {
		return fmt.Errorf("decision.json: held_by %s needs where: the url or path of the holder", loc.HeldBy)
	}
	if !reHex64.MatchString(m.AuditSHA) {
		return errors.New("decision.json: audit_sha256 is not 64 hex")
	}
	return nil
}

// ReadDecisionPart reads a decision part from its files (decision.json, audit.jsonl, audit.jsonl.sig,
// artefacts/<name>) and checks that the claims are the ones decision.json names and that every artefact at hand has its
// recorded hash.
func ReadDecisionPart(files map[string][]byte) (DecisionPart, error) {
	var p DecisionPart
	if err := json.Unmarshal(files["decision.json"], &p.Meta); err != nil {
		return p, fmt.Errorf("decision.json: %v", err)
	}
	if err := p.Meta.Check(); err != nil {
		return p, err
	}
	p.Audit = files["audit.jsonl"]
	if hexSHA(p.Audit) != p.Meta.AuditSHA {
		return p, errors.New("audit.jsonl no longer has the sha256 decision.json recorded: the decision part changed after it was written")
	}
	p.AuditSig = files["audit.jsonl.sig"]
	if (p.AuditSig == nil) != (p.Meta.Auditor == nil) {
		return p, errors.New("decision.json and audit.jsonl.sig disagree on whether the decision part is signed")
	}
	p.Artefacts = map[string][]byte{}
	seen := map[string]bool{}
	for _, a := range p.Meta.Artefacts {
		if !reArtefactName.MatchString(a.Name) {
			return p, fmt.Errorf("decision.json names an artefact %q: letters, digits, dots, hyphens and underscores, no folders", a.Name)
		}
		if seen[a.Name] {
			return p, fmt.Errorf("decision.json names artefact %q twice", a.Name)
		}
		seen[a.Name] = true
		if !reHex64.MatchString(a.SHA256) {
			return p, fmt.Errorf("decision.json: artefact %s has no 64-hex sha256", a.Name)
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

// checkDecisionRows holds the auditor's part to K11 of SPEC 16 before a folder is made of it: exactly C-001 process,
// C-002 figure, C-003 other; C-003's reason rules; and C-002's and C-003's evidence is the ledger event alone when the
// subject has a ledger, else the judgement (basis.on) alone (the format's rule for C-003).
func checkDecisionRows(audit []row, s DecisionSubjectJSON) error {
	want := [][2]string{{"C-001", "process"}, {"C-002", "figure"}, {"C-003", "other"}}
	for i, w := range want {
		if audit[i].str("id") != w[0] || audit[i].str("kind") != w[1] {
			return fmt.Errorf("claim %d is %s (%s); a decision record has exactly C-001 process, C-002 figure, C-003 other", i+1, audit[i].str("id"), audit[i].str("kind"))
		}
	}
	rs := Ruleset{ID: s.Basis.Ruleset.ID, Version: s.Basis.Ruleset.Version}.Name()
	if err := checkReason(audit[2].str("text"), rs, s.Decision.Override); err != nil {
		return err
	}
	ptr := s.Basis.On
	what := "the judgement (basis.on)"
	if s.Ledger != nil {
		ptr, what = s.Ledger.Event, "the ledger event"
	}
	for _, i := range []int{1, 2} {
		var ev []map[string]any
		json.Unmarshal(get(audit[i], "evidence"), &ev)
		if len(ev) != 1 || ev[0]["artefact"] != ptr.Artefact || ev[0]["sha256"] != ptr.SHA256 {
			return fmt.Errorf("%s's evidence must be %s alone, %s sha256 %s", audit[i].str("id"), what, ptr.Artefact, ptr.SHA256)
		}
	}
	return nil
}

// DecisionBundleInput is a decision part, its witness files (none for a pre-witness folder), and what the bundle needs
// to choose the primary.
type DecisionBundleInput struct {
	Part           DecisionPart
	Witnesses      []WitnessPart
	Signatures     []json.RawMessage // the witness folder's signatures.json entries
	AllowedSigners string            // the witness folder's allowed_signers
	Primary        string
	AllowUnsigned  bool // an unsigned primary witness
	Now            time.Time
}

// BundleDecision makes the folder of one decision: with no witness, the deciding system's part alone (grading kind
// pre-witness, no claims.jsonl and no score: those come with a primary witness); with witnesses, the merged record. It
// refuses what the checker would fail, except an unsigned decision part: that it writes, says, and leaves to K13 to
// fail by design (SPEC 16, Signing).
func BundleDecision(in DecisionBundleInput) (Result, error) {
	var res Result
	p := in.Part
	if err := p.Meta.Check(); err != nil {
		return res, err
	}
	if hexSHA(p.Audit) != p.Meta.AuditSHA {
		return res, errors.New("audit.jsonl no longer has the sha256 decision.json recorded: refused")
	}
	audit, err := parseRows(p.Audit)
	if err != nil || len(audit) != 3 {
		return res, fmt.Errorf("the decision part's claims are not three JSON lines: %v", err)
	}
	if err := checkDecisionRows(audit, p.Meta.Subject); err != nil {
		return res, err
	}
	files := map[string][]byte{"audit.jsonl": p.Audit}
	preWitness := len(in.Witnesses) == 0

	var ws witnessSet
	if !preWitness {
		auditorKey := ""
		if p.Meta.Auditor != nil {
			auditorKey = p.Meta.Auditor.AuthorizedKey
		}
		ws, err = gatherWitnesses(in.Witnesses, in.Signatures, in.AllowedSigners, p.Meta.AuditSHA, auditorKey, "the deciding system's key",
			"this decision", "a witness", in.Primary, in.AllowUnsigned)
		if err != nil {
			return res, err
		}
		res.Notes = append(res.Notes, ws.notes...)
		// the witness method is a vocabulary in this profile (SPEC 16, K11): read or classify, never re-run
		for name, h := range ws.headers {
			switch m := h.str("method"); m {
			case MethodRead, MethodClassify:
			default:
				return res, fmt.Errorf("witness %s: method %q; in a decision record it is %s or %s (a decision is never re-run: a second run is a new decision)",
					name, m, MethodRead, MethodClassify)
			}
		}
		for k, v := range ws.files {
			files[k] = v
		}
	}

	var page strings.Builder
	for _, r := range audit {
		page.WriteString(strings.ReplaceAll(r.str("text"), "\n", " ") + "\n")
	}
	files["page.txt"] = []byte(page.String())

	// sources: the artefacts, in the folder or by hash as the locator says
	var sources []map[string]any
	for i, a := range p.Meta.Artefacts {
		s := map[string]any{"n": i + 1, "url": nil, "name": a.Name, "role": "artefact", "artefact_role": a.Role, "file": nil, "sha256": a.SHA256}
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
	if sources == nil {
		sources = []map[string]any{}
	}

	// signatures: the deciding system's (when signed), then the witnesses'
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
		res.Notes = append(res.Notes, "the decision part is UNSIGNED: a decision record nobody stands behind; the checker's K13 fails it by design until the deciding system's enrolled key signs (SPEC 16, Signing)")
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

	subj, _ := json.Marshal(p.Meta.Subject)
	var subject map[string]any
	json.Unmarshal(subj, &subject)
	loc := p.Meta.Locator
	auditorEntry := map[string]any{"name": "deciding-system", "model": p.Meta.Recorder, "signer": signerDesc, "file": "audit.jsonl", "sha256": p.Meta.AuditSHA,
		"note": "the system that recorded the decision wrote these three claims: the item was judged under the rule set, the decision and whether it overrides the recommendation, the reason"}
	m := Manifest{
		Format:  FormatDecision,
		Subject: subject,
		TakenAt: p.Meta.Subject.Decision.At,
		Locator: &loc,
		Pages: []map[string]any{{"file": "page.txt", "sha256": hexSHA(files["page.txt"]), "lines": len(audit),
			"note": "the three claims' text as the deciding system wrote them (audit.jsonl), one per line"}},
		Sources:     sources,
		BundledWith: p.Meta.Recorder,
	}
	if preWitness {
		m.Grading = map[string]any{"kind": "pre-witness", "profile": ProfileDecision, "auditor": auditorEntry,
			"witnesses": []any{}, "sessions": []map[string]any{}, "gates": []any{}, "rounds": []any{}}
		m.Counts = map[string]any{"claims": len(audit), "checkable": len(audit)}
	} else {
		merged := merge(audit, ws.rows[ws.primary], ws.primary)
		for _, r := range merged {
			if string(get(r, "verdict")) == "null" {
				return res, fmt.Errorf("the primary witness %s left %s undecided", ws.primary, r.str("id"))
			}
		}
		claimsJSONL := dumpRows(merged)
		files["claims.jsonl"] = claimsJSONL
		sc := score(merged)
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
		}
		ph := ws.headers[ws.primary]
		m.Grading = map[string]any{
			"kind": "split", "profile": ProfileDecision, "grader": ws.primary, "model": ph.str("model"), "method": ph.str("method"),
			"graded_at": ph.str("finished_at"), "auditor": auditorEntry, "witnesses": witnessEntries,
			"sessions": []map[string]any{}, "gates": []any{}, "rounds": []any{},
		}
		m.Counts = map[string]any{"claims": sc.Claims, "checkable": sc.Checkable, "evidenced": sc.Evidenced, "on_request": sc.OnRequest,
			"no_evidence": sc.NoEvidence, "contradicted": sc.Contradicted, "contradicted_high": sc.ContradictedHigh,
			"withdrawn": sc.Withdrawn, "author_read": sc.AuthorRead}
		m.Score = map[string]any{"coverage_pct": sc.CoveragePct, "contradiction_pct": sc.ContradictionPct, "band": sc.Band, "formula": "evidence-score/1"}
		m.ClaimsSHA = hexSHA(claimsJSONL)
	}
	m.Files = contentHashes(files)
	mj, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return res, err
	}
	files["manifest.json"] = append(mj, '\n')
	res.Files, res.Manifest = files, m
	if loc.HeldBy != "folder" {
		res.Notes = append(res.Notes, fmt.Sprintf("the artefacts are held by %s (%s): the checker can test their hashes only where the bytes are", loc.HeldBy, deref(loc.Where)))
	} else {
		res.Notes = append(res.Notes, "held_by folder: the item's admitted form is in this folder; publish it only inside the deciding organisation's own store (SPEC 16)")
	}
	return res, nil
}
