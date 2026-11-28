// SPDX-License-Identifier: Apache-2.0

package claimrecord

import (
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The decision profile (SPEC.md 0.8 section 16, OneDro1d/onedroid-claims 823f4102): one decision on one item as one claim
// record. These tests hold the writer's rules of that section.

var decisionAt = time.Date(2026, 11, 16, 14, 0, 0, 0, time.UTC)

func decisionKey(seed byte) ed25519.PrivateKey {
	s := make([]byte, ed25519.SeedSize)
	for i := range s {
		s[i] = seed
	}
	return ed25519.NewKeyFromSeed(s)
}

// decisionInput is a person's override of a judgement on a docket claim, recorded with a ledger event.
func decisionInput() DecisionInput {
	return DecisionInput{
		Subject: DecisionSubject{
			ItemRef:        "clm_0042",
			Value:          "approve",
			Recommendation: "reject",
			Override:       true,
			ByKind:         "person",
			ByPrincipal:    "reviewer-7f3a",
			At:             decisionAt,
			Ruleset:        Ruleset{ID: "ortho-plan", Version: "v16", Digest: "sha256:" + strings.Repeat("ab", 32)},
			Ledger:         &Ledger{Stream: "docket-claims", N: 17},
		},
		Item:      Artefact{Name: "item.json", Data: []byte(`{"admitted":"form","fingerprints":["f1","f2"]}` + "\n")},
		Judgement: Artefact{Name: "adjudication.json", Data: []byte(`{"recommendation":"reject","rules":"ortho-plan@v16"}` + "\n")},
		Event:     &Artefact{Name: "event-17.json", Data: []byte(`{"n":17,"value":"approve"}` + "\n")},
		Reason:    "Under ortho-plan@v16 the frequency limit applies, but the coordinator confirmed a second image was taken months later.",
		Locator:   Locator{HeldBy: "subject-org", Where: "docket ledger docket-claims"},
		Auditor:   Ed25519Signer("docket-app", decisionKey(1)),
		Recorder:  "onedroid-indie test",
		Now:       decisionAt,
	}
}

func decRows(t *testing.T, b []byte) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var r map[string]any
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("not a JSON line: %q", l)
		}
		out = append(out, r)
	}
	return out
}

func TestBuildDecisionWritesTheThreeClaims(t *testing.T) {
	p, err := BuildDecision(decisionInput())
	if err != nil {
		t.Fatal(err)
	}
	s := p.Meta.Subject
	if s.Kind != ProfileDecision || s.Title != "decision on clm_0042" || s.Item.Ref != "clm_0042" || s.Item.SHA256 != hexSHA(decisionInput().Item.Data) {
		t.Errorf("subject: %+v", s)
	}
	if !s.Decision.Override || s.Decision.Value != "approve" || s.Basis.Recommendation != "reject" || s.Decision.At != "2026-11-16T14:00:00Z" {
		t.Errorf("decision: %+v basis %+v", s.Decision, s.Basis)
	}
	if s.Ledger == nil || s.Ledger.N != 17 || s.Ledger.Event.Artefact != "event-17.json" || s.Basis.On.Artefact != "adjudication.json" {
		t.Errorf("ledger %+v, basis.on %+v", s.Ledger, s.Basis.On)
	}
	rows := decRows(t, p.Audit)
	if len(rows) != 3 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, want := range [][2]string{{"C-001", "process"}, {"C-002", "figure"}, {"C-003", "other"}} {
		if rows[i]["id"] != want[0] || rows[i]["kind"] != want[1] {
			t.Errorf("row %d: %v %v, want %v", i, rows[i]["id"], rows[i]["kind"], want)
		}
	}
	ev := func(i int) string { b, _ := json.Marshal(rows[i]["evidence"]); return string(b) }
	if !strings.Contains(ev(0), `"artefact":"item.json"`) || !strings.Contains(ev(0), `"artefact":"adjudication.json"`) {
		t.Errorf("C-001 evidence: %s", ev(0))
	}
	if !strings.Contains(ev(1), `"artefact":"event-17.json"`) {
		t.Errorf("C-002 evidence must name the ledger event: %s", ev(1))
	}
	if rows[2]["text"] != decisionInput().Reason {
		t.Errorf("C-003 is the reason as given: %v", rows[2]["text"])
	}
	// C-003's evidence is the ledger event when there is a ledger: the reason is recorded in the event itself (the
	// format's rule)
	if ev(2) != `[{"artefact":"event-17.json","sha256":"`+hexSHA(decisionInput().Event.Data)+`"}]` {
		t.Errorf("C-003 evidence with a ledger must be the ledger event alone: %s", ev(2))
	}
	if p.AuditSig == nil || p.Meta.Auditor == nil || p.Meta.AuditSHA != hexSHA(p.Audit) {
		t.Error("the part is not signed over its claims")
	}
	if err := p.Meta.Check(); err != nil {
		t.Errorf("a part BuildDecision wrote must pass its own check: %v", err)
	}
	// no ledger: C-002 names the judgement instead
	in := decisionInput()
	in.Subject.Ledger, in.Event = nil, nil
	p, err = BuildDecision(in)
	if err != nil {
		t.Fatal(err)
	}
	if p.Meta.Subject.Ledger != nil {
		t.Error("ledger set without one")
	}
	if b, _ := json.Marshal(decRows(t, p.Audit)[1]["evidence"]); !strings.Contains(string(b), `"artefact":"adjudication.json"`) {
		t.Errorf("C-002 without a ledger names the judgement: %s", b)
	}
	if b, _ := json.Marshal(decRows(t, p.Audit)[2]["evidence"]); string(b) != `[{"artefact":"adjudication.json","sha256":"`+hexSHA(in.Judgement.Data)+`"}]` {
		t.Errorf("C-003 without a ledger names the judgement (basis.on) alone: %s", b)
	}
	if mj, _ := json.Marshal(p.Meta.Subject); !strings.Contains(string(mj), `"ledger":null`) {
		t.Errorf("ledger must be written as null: %s", mj)
	}
}

// The writer's refusals of section 16, each before any file is written.
func TestBuildDecisionRefuses(t *testing.T) {
	cases := []struct {
		name string
		edit func(in *DecisionInput)
		want string
	}{
		{"override with an empty reason", func(in *DecisionInput) { in.Reason = "ortho-plan@v16." }, "override"},
		{"override with no reason at all", func(in *DecisionInput) { in.Reason = "" }, "C-003"},
		{"reason without the rule set", func(in *DecisionInput) { in.Reason = "Confirmed a second image months later." }, "ortho-plan@v16"},
		{"reason on two lines", func(in *DecisionInput) { in.Reason = "ortho-plan@v16 applies.\nSecond line." }, "one line"},
		{"title other than decision on ref", func(in *DecisionInput) { in.Subject.Title = "decision on Jane Doe's claim" }, "decision on clm_0042"},
		{"item.ref with a space", func(in *DecisionInput) { in.Subject.ItemRef = "clm 0042" }, "item.ref"},
		{"item.ref with a slash", func(in *DecisionInput) { in.Subject.ItemRef = "../clm" }, "item.ref"},
		{"item.ref of 65 characters", func(in *DecisionInput) { in.Subject.ItemRef = strings.Repeat("a", 65) }, "item.ref"},
		{"item.ref empty", func(in *DecisionInput) { in.Subject.ItemRef = "" }, "item.ref"},
		{"override true, value equals recommendation", func(in *DecisionInput) { in.Subject.Value = "reject" }, "override"},
		{"override false, value differs", func(in *DecisionInput) { in.Subject.Override = false }, "override"},
		{"taken_at other than decision.at", func(in *DecisionInput) { in.TakenAt = decisionAt.Add(time.Second) }, "taken_at"},
		{"decision.at missing", func(in *DecisionInput) { in.Subject.At = time.Time{} }, "decision.at"},
		{"by.kind outside the vocabulary", func(in *DecisionInput) { in.Subject.ByKind = "team" }, "by.kind"},
		{"principal is an e-mail address", func(in *DecisionInput) { in.Subject.ByPrincipal = "jane@example.com" }, "principal"},
		{"principal is a display name", func(in *DecisionInput) { in.Subject.ByPrincipal = "Jane Doe" }, "principal"},
		{"value not a token", func(in *DecisionInput) { in.Subject.Value = "approve it" }, "decision.value"},
		{"recommendation not a token", func(in *DecisionInput) { in.Subject.Recommendation = "no!" }, "recommendation"},
		{"rule set without a version", func(in *DecisionInput) { in.Subject.Ruleset.Version = "" }, "ruleset"},
		{"ledger position 0", func(in *DecisionInput) { in.Subject.Ledger.N = 0 }, "ledger"},
		{"ledger without a stream", func(in *DecisionInput) { in.Subject.Ledger.Stream = "" }, "ledger"},
		{"ledger without its event", func(in *DecisionInput) { in.Event = nil }, "ledger"},
		{"an event without a ledger", func(in *DecisionInput) { in.Subject.Ledger = nil }, "ledger"},
		{"held_by outside the vocabulary", func(in *DecisionInput) { in.Locator.HeldBy = "cloud" }, "held_by"},
		{"held_by subject-org without where", func(in *DecisionInput) { in.Locator.Where = "" }, "needs where"},
		{"two artefacts with one name", func(in *DecisionInput) { in.Judgement.Name = "item.json" }, "two artefacts"},
		{"an artefact name with a folder", func(in *DecisionInput) { in.Item.Name = "x/item.json" }, "artefact name"},
		{"an artefact without bytes", func(in *DecisionInput) { in.Judgement.Data = nil }, "no bytes"},
	}
	for _, c := range cases {
		in := decisionInput()
		c.edit(&in)
		if _, err := BuildDecision(in); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want an error with %q, got %v", c.name, c.want, err)
		}
	}
	// not an override: a reason that is only the rule set's name is enough
	in := decisionInput()
	in.Subject.Value, in.Reason = "reject", "The judgement under ortho-plan@v16 stands."
	in.Subject.Override = false
	if _, err := BuildDecision(in); err != nil {
		t.Errorf("a decision that follows its recommendation: %v", err)
	}
	// a pipeline's round, recommending nothing
	in = decisionInput()
	in.Subject.ByKind, in.Subject.ByPrincipal, in.Subject.Value, in.Subject.Recommendation = "pipeline", "rnr_8f2c", "NEEDS_HUMAN", ""
	in.Reason = "Round 3 under example-rules@2026.11 found no rule for the item's form."
	in.Subject.Ruleset = Ruleset{ID: "example-rules", Version: "2026.11", Digest: ""}
	if _, err := BuildDecision(in); err != nil {
		t.Errorf("a pipeline round with no recommendation: %v", err)
	}
}

// Fields outside the signature can be edited after signing: a reader holds run.json's twin to the writer's rules.
func TestDecisionMetaCheckRefusesWhatBuildDecisionWouldNotWrite(t *testing.T) {
	cases := []struct {
		name string
		edit func(m *DecisionMeta)
		want string
	}{
		{"title edited", func(m *DecisionMeta) { m.Subject.Title = "decision on clm_0043" }, "title"},
		{"override flipped", func(m *DecisionMeta) { m.Subject.Decision.Override = false }, "override"},
		{"item.ref edited", func(m *DecisionMeta) { m.Subject.Item.Ref = "a b" }, "item.ref"},
		{"by.kind edited", func(m *DecisionMeta) { m.Subject.Decision.By.Kind = "robot" }, "by.kind"},
		{"ledger n 0", func(m *DecisionMeta) { m.Subject.Ledger.N = 0 }, "ledger"},
		{"at not RFC 3339", func(m *DecisionMeta) { m.Subject.Decision.At = "today" }, "RFC 3339"},
		{"another kind", func(m *DecisionMeta) { m.Subject.Kind = ProfileTestRun }, "subject kind"},
		{"another format", func(m *DecisionMeta) { m.Format = RunPartFormat }, "not a decision part"},
	}
	for _, c := range cases {
		p, err := BuildDecision(decisionInput())
		if err != nil {
			t.Fatal(err)
		}
		c.edit(&p.Meta)
		if err := p.Meta.Check(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want an error with %q, got %v", c.name, c.want, err)
		}
		files, _ := p.Files()
		if _, err := ReadDecisionPart(files); err == nil {
			t.Errorf("%s: ReadDecisionPart kept it", c.name)
		}
	}
	// a part read back from its files is the part written
	p, _ := BuildDecision(decisionInput())
	files, _ := p.Files()
	q, err := ReadDecisionPart(files)
	if err != nil || string(q.Audit) != string(p.Audit) || q.Meta.AuditSHA != p.Meta.AuditSHA {
		t.Fatalf("round trip: %v", err)
	}
}

// decisionWitness is a read witness over the part, signed with its own key.
func decisionWitness(t *testing.T, p DecisionPart, name, method string, key ed25519.PrivateKey) (WitnessPart, json.RawMessage, string) {
	t.Helper()
	w := []byte(`{"witness":"` + name + `","model":"human","method":"` + method + `","over":{"file":"audit.jsonl","sha256":"` + p.Meta.AuditSHA +
		`"},"started_at":"2026-11-16T14:05:00Z","finished_at":"2026-11-16T14:06:00Z"}` + "\n")
	for _, id := range []string{"C-001", "C-002", "C-003"} {
		w = append(w, []byte(`{"id":"`+id+`","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0],"counter":[]},"note":"checked against the ledger","graded_at":"2026-11-16T14:06:00Z"}`+"\n")...)
	}
	wsha := hexSHA(w)
	line := SignedLine("witness", "witness/"+name+".jsonl", wsha, p.Meta.AuditSHA)
	sig, _ := json.Marshal(map[string]any{"role": "witness", "file": "witness/" + name + ".jsonl", "sha256": wsha, "line": line,
		"signer":    map[string]any{"name": name, "key_id": Fingerprint(key.Public().(ed25519.PublicKey)), "kind": "ssh-ed25519"},
		"signed_at": "2026-11-16T14:06:00Z", "signature": "witness/" + name + ".jsonl.sig", "commit": nil})
	return WitnessPart{Name: name, Raw: w, Sig: SignSSH(key, Namespace, []byte(line))}, sig, AllowedSignersLine(name, key.Public().(ed25519.PublicKey))
}

func TestBundleDecision(t *testing.T) {
	in := decisionInput()
	in.Locator = Locator{HeldBy: "folder"}
	p, err := BuildDecision(in)
	if err != nil {
		t.Fatal(err)
	}
	// with no witness: the auditor's part alone, a pre-witness folder
	pre, err := BundleDecision(DecisionBundleInput{Part: p, Now: decisionAt})
	if err != nil {
		t.Fatal(err)
	}
	if pre.Manifest.Format != FormatDecision || pre.Manifest.Grading["kind"] != "pre-witness" || pre.Files["claims.jsonl"] != nil {
		t.Errorf("pre-witness: format %s, grading %v, claims.jsonl %v", pre.Manifest.Format, pre.Manifest.Grading["kind"], pre.Files["claims.jsonl"] != nil)
	}
	if pre.Manifest.TakenAt != "2026-11-16T14:00:00Z" || pre.Files["sources/artefacts/item.json"] == nil {
		t.Errorf("taken_at %s; held_by folder must carry the artefacts", pre.Manifest.TakenAt)
	}
	// with a signed read witness: the merged record
	w, sig, allowed := decisionWitness(t, p, "ledger-reader", MethodRead, decisionKey(2))
	res, err := BundleDecision(DecisionBundleInput{Part: p, Witnesses: []WitnessPart{w}, Signatures: []json.RawMessage{sig}, AllowedSigners: allowed, Now: decisionAt})
	if err != nil {
		t.Fatal(err)
	}
	if res.Manifest.Grading["kind"] != "split" || res.Manifest.Grading["profile"] != ProfileDecision || !strings.Contains(string(res.Files["claims.jsonl"]), `"verdict": "EVIDENCED"`) {
		t.Errorf("bundle: grading %v, claims.jsonl:\n%s", res.Manifest.Grading, res.Files["claims.jsonl"])
	}
	if res.Manifest.Subject["kind"] != ProfileDecision || res.Manifest.Subject["title"] != "decision on clm_0042" {
		t.Errorf("subject: %v", res.Manifest.Subject)
	}
	// classify is the other method; re-run is not one (a decision cannot be run again)
	w2, sig2, allowed2 := decisionWitness(t, p, "model-witness", MethodClassify, decisionKey(3))
	if _, err := BundleDecision(DecisionBundleInput{Part: p, Witnesses: []WitnessPart{w2}, Signatures: []json.RawMessage{sig2}, AllowedSigners: allowed2, Now: decisionAt}); err != nil {
		t.Errorf("classify: %v", err)
	}
	w3, sig3, allowed3 := decisionWitness(t, p, "rerunner", MethodRerun, decisionKey(4))
	if _, err := BundleDecision(DecisionBundleInput{Part: p, Witnesses: []WitnessPart{w3}, Signatures: []json.RawMessage{sig3}, AllowedSigners: allowed3, Now: decisionAt}); err == nil || !strings.Contains(err.Error(), "re-run") {
		t.Errorf("re-run must be refused: %v", err)
	}
	// the witness is never the auditor
	w4, sig4, allowed4 := decisionWitness(t, p, "same-key", MethodRead, decisionKey(1))
	if _, err := BundleDecision(DecisionBundleInput{Part: p, Witnesses: []WitnessPart{w4}, Signatures: []json.RawMessage{sig4}, AllowedSigners: allowed4, Now: decisionAt}); err == nil || !strings.Contains(err.Error(), "VR-I11") {
		t.Errorf("a witness with the auditor's key: %v", err)
	}
	// a part another writer made, whose C-003 names the judgement although there is a ledger, is refused (K11 of SPEC 16)
	other := p
	other.Audit = []byte(strings.Replace(string(p.Audit), `"kind":"other","evidence":[{"artefact":"event-17.json","sha256":"`+hexSHA(decisionInput().Event.Data)+`"}]`,
		`"kind":"other","evidence":[{"artefact":"adjudication.json","sha256":"`+hexSHA(decisionInput().Judgement.Data)+`"}]`, 1))
	if string(other.Audit) == string(p.Audit) {
		t.Fatal("the test did not edit C-003's evidence")
	}
	other.Meta.AuditSHA, other.Meta.Auditor, other.AuditSig = hexSHA(other.Audit), nil, nil
	if _, err := BundleDecision(DecisionBundleInput{Part: other, Now: decisionAt}); err == nil || !strings.Contains(err.Error(), "C-003's evidence must be the ledger event") {
		t.Errorf("C-003 naming the judgement with a ledger: %v", err)
	}
	// an edited part is refused
	bad := p
	bad.Audit = append([]byte{}, p.Audit...)
	bad.Audit[0] = ' '
	if _, err := BundleDecision(DecisionBundleInput{Part: bad, Now: decisionAt}); err == nil {
		t.Error("an edited audit.jsonl was bundled")
	}
}

// The example folders in testdata/decision/ are what the builder writes for decisionInput (fixed keys and times), so a
// reader with the format's checker can check them at this commit. ONEDROID_WRITE_GOLDEN=1 rewrites them.
func TestDecisionGoldenFolders(t *testing.T) {
	in := decisionInput()
	in.Locator = Locator{HeldBy: "folder"}
	p, err := BuildDecision(in)
	if err != nil {
		t.Fatal(err)
	}
	w, sig, allowed := decisionWitness(t, p, "ledger-reader", MethodRead, decisionKey(2))
	pre, err := BundleDecision(DecisionBundleInput{Part: p, Now: decisionAt})
	if err != nil {
		t.Fatal(err)
	}
	full, err := BundleDecision(DecisionBundleInput{Part: p, Witnesses: []WitnessPart{w}, Signatures: []json.RawMessage{sig}, AllowedSigners: allowed, Now: decisionAt})
	if err != nil {
		t.Fatal(err)
	}
	for name, files := range map[string]map[string][]byte{"pre-witness": pre.Files, "witnessed": full.Files} {
		dir := filepath.Join("testdata", "decision", name)
		if os.Getenv("ONEDROID_WRITE_GOLDEN") == "1" {
			os.RemoveAll(dir)
			if err := Write(dir, files); err != nil {
				t.Fatal(err)
			}
			continue
		}
		for f, b := range files {
			got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
			if err != nil || string(got) != string(b) {
				t.Errorf("%s/%s differs from what the builder writes now (ONEDROID_WRITE_GOLDEN=1 rewrites it): %v", name, f, err)
			}
		}
		n := 0
		filepath.Walk(dir, func(_ string, fi os.FileInfo, _ error) error {
			if fi != nil && !fi.IsDir() {
				n++
			}
			return nil
		})
		if n != len(files) {
			t.Errorf("%s: %d files on disk, the builder writes %d", name, n, len(files))
		}
	}
}
