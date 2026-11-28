// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/witness"
)

// recordCmd writes a test run as a claim record (claims-standard SPEC.md 0.5 section 13, profile test-run):
//
//	onedroid record run     --scenario FILE --scenario-id ID --sut-repo R --commit C [--image DIGEST] --env FILE --env-name NAME
//	                        --result FILE [--log FILE]... --scope TEXT --started T --finished T [--runner-id ID]
//	                        [--held-by folder|fleet|blob|subject-org --where URL [--expires T]] [--locator-note TEXT]
//	                        [--identity ID [--key PATH] | --allow-unsigned] --out PART
//	onedroid record witness --part PART --method read|re-run [--fetched DIR] [--rerun-result FILE]
//	                        [--name NAME --decisions FILE|- [--model M] [--note TEXT] [--key PATH --identity ID]]
//	onedroid record bundle  --part PART --out DIR [--primary NAME] [--allow-unsigned]
//
// run writes the run part (three claims, artefacts by hash, signed by this machine's enrolled key, by --key for a
// CI identity's enrolled key, or unsigned); witness shows the claims with each artefact's hash checked and, with
// --name, writes a witness file beside them; bundle makes the published folder that check.py reads.
func recordCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: onedroid record run|witness|bundle … (onedroid help)")
		return 2
	}
	switch args[0] {
	case "run":
		return recordRunCmd(args[1:], stdout, stderr)
	case "witness":
		return recordWitnessCmd(args[1:], stdout, stderr)
	case "bundle":
		return recordBundleCmd(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "onedroid record: unknown step %q (run, witness, bundle)\n", args[0])
	return 2
}

// recordNow is the clock run and bundle stamp; a test swaps it.
var recordNow = time.Now

func readArtefact(path, name string) (claimrecord.Artefact, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return claimrecord.Artefact{}, err
	}
	if name == "" {
		name = filepath.Base(path)
	}
	return claimrecord.Artefact{Name: name, Data: b}, nil
}

func parseTime(flagName, v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return t, fmt.Errorf("--%s %q is not an RFC 3339 time (2026-11-12T10:00:00Z)", flagName, v)
	}
	return t, nil
}

func recordRunCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("record run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	scenario := fs.String("scenario", "", "the scenario file that was run")
	scenarioID := fs.String("scenario-id", "", "the scenario's id (default: the file's name)")
	repo := fs.String("sut-repo", "", "the system under test's repository, e.g. github.com/example/service")
	commitF := fs.String("commit", "", "the system under test's commit (C-003 must name its first seven characters or more)")
	image := fs.String("image", "", "the image digest that ran, sha256:… (none: the commit is the system under test)")
	env := fs.String("env", "", "the environment descriptor file")
	envName := fs.String("env-name", "", "the environment's name, e.g. staging")
	result := fs.String("result", "", "the result: JSON, format "+claimrecord.ResultFormat+", every named check and its verdict")
	var logs multiFlag
	fs.Var(&logs, "log", "a log of the run, named by its correlation id (repeat)")
	scope := fs.String("scope", "", "C-003: one sentence the run supports and nothing more, naming the commit")
	started := fs.String("started", "", "when the run started (RFC 3339)")
	finished := fs.String("finished", "", "when the run finished (RFC 3339)")
	runnerID := fs.String("runner-id", "", "the runner (default onedroid-<machine id>)")
	heldBy := fs.String("held-by", "folder", "who holds the artefacts' bytes: folder, fleet, blob or subject-org")
	where := fs.String("where", "", "the holder's url or path (not with folder)")
	expires := fs.String("expires", "", "until when the holder keeps the bytes (RFC 3339)")
	locNote := fs.String("locator-note", "", "what a reader should know about where the bytes are")
	identity := fs.String("identity", "", "who stands behind the run: the allowed_signers principal (an email or a hyphenated name)")
	key := fs.String("key", "", "an SSH key to sign with instead of this machine's enrolled key (a CI identity's enrolled key)")
	allowUnsigned := fs.Bool("allow-unsigned", false, "write the run part unsigned: a claim nobody stands behind, which check.py fails by design")
	out := fs.String("out", "", "the run part's folder (must not exist)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(stderr, "onedroid record run:", err); return 1 }
	if fs.NArg() > 0 || *scenario == "" || *env == "" || *result == "" || *out == "" || *repo == "" || *commitF == "" || *envName == "" ||
		*started == "" || *finished == "" || (*key != "" && *identity == "") || (*allowUnsigned && (*key != "" || *identity != "")) {
		fmt.Fprintln(stderr, "usage: onedroid record run --scenario FILE [--scenario-id ID] --sut-repo R --commit C [--image D] --env FILE --env-name NAME --result FILE [--log FILE]... --scope TEXT --started T --finished T [--held-by H --where URL [--expires T]] (--identity ID [--key PATH] | --allow-unsigned) --out PART")
		return 2
	}
	if *identity == "" && !*allowUnsigned {
		return fail(errors.New("say who stands behind the run with --identity (signed with this machine's enrolled key, or --key), or pass --allow-unsigned"))
	}
	st := recorder.Store{Dir: recorder.Home()}
	k, _, err := passlist.LoadOrCreateKey(st.Dir)
	if err != nil {
		return fail(fmt.Errorf("this machine's enrolled key: %v", err))
	}
	var signer *claimrecord.Signer
	switch {
	case *key != "":
		s, err := witness.ReadSigner(*key, *identity)
		if err != nil {
			return fail(err)
		}
		keyPath := *key
		signer = &claimrecord.Signer{Identity: s.Identity, KeyID: s.KeyID, Kind: s.Kind, AuthorizedKey: s.AuthorizedKey(),
			Sign: func(line string) ([]byte, error) { return witness.Sign(keyPath, line) }}
	case *identity != "":
		signer = claimrecord.Ed25519Signer(*identity, k.Private())
	}
	in := claimrecord.RunInput{Scope: *scope, Auditor: signer, Now: recordNow().UTC()}
	if in.Scenario, err = readArtefact(*scenario, ""); err != nil {
		return fail(err)
	}
	if in.Environment, err = readArtefact(*env, ""); err != nil {
		return fail(err)
	}
	if in.Result, err = readArtefact(*result, ""); err != nil {
		return fail(err)
	}
	for _, l := range logs {
		a, err := readArtefact(l, "")
		if err != nil {
			return fail(err)
		}
		in.Logs = append(in.Logs, a)
	}
	s := claimrecord.RunSubject{ScenarioID: *scenarioID, Repository: *repo, Commit: *commitF, ImageDigest: *image, EnvironmentName: *envName,
		RunnerID: *runnerID, MachineID: k.MachineID}
	if s.ScenarioID == "" {
		s.ScenarioID = in.Scenario.Name
	}
	if s.RunnerID == "" {
		s.RunnerID = "onedroid-" + k.MachineID
	}
	if s.StartedAt, err = parseTime("started", *started); err != nil {
		return fail(err)
	}
	if s.FinishedAt, err = parseTime("finished", *finished); err != nil {
		return fail(err)
	}
	in.Subject = s
	in.Locator = claimrecord.Locator{HeldBy: *heldBy, Where: *where, Note: *locNote}
	if in.Locator.ExpiresAt, err = parseTime("expires", *expires); err != nil {
		return fail(err)
	}
	v, c, _ := buildInfo(version, commit, date, debug.ReadBuildInfo)
	in.Recorder = fmt.Sprintf("onedroid-indie %s (%s)", v, c)
	p, err := claimrecord.BuildRun(in)
	if err != nil {
		return fail(err)
	}
	files, err := p.Files()
	if err != nil {
		return fail(err)
	}
	if err := claimrecord.Write(*out, files); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "Run part: %s\n  scenario %s at %s %s, %d artefact(s), held by %s\n  audit.jsonl sha256 %s\n", *out, s.ScenarioID,
		s.Repository, s.Commit, len(p.Meta.Artefacts), *heldBy, p.Meta.AuditSHA)
	if signer == nil {
		fmt.Fprintln(stdout, "  UNSIGNED: a run record nobody stands behind; check.py's K13 fails it by design until an enrolled key signs.")
	} else {
		fmt.Fprintf(stdout, "  signed as %s (%s)\n", signer.Identity, signer.KeyID)
	}
	fmt.Fprintf(stdout, "Next: a witness with ANOTHER key decides it: onedroid record witness --part %s --method read|re-run\n", *out)
	return 0
}

// readTree reads every file under dir, by slash-separated path.
func readTree(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file: a run part holds only files", p)
		}
		rel, _ := filepath.Rel(dir, p)
		b, err := os.ReadFile(p)
		files[filepath.ToSlash(rel)] = b
		return err
	})
	return files, err
}

func readPart(dir string) (claimrecord.RunPart, map[string][]byte, error) {
	files, err := readTree(dir)
	if err != nil {
		return claimrecord.RunPart{}, nil, err
	}
	p, err := claimrecord.ReadRunPart(files)
	return p, files, err
}

type auditRow struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Kind     string `json:"kind"`
	Evidence []struct {
		Artefact string `json:"artefact"`
		SHA256   string `json:"sha256"`
	} `json:"evidence"`
}

func auditRows(b []byte) ([]auditRow, error) {
	var rows []auditRow
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		var r auditRow
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			return nil, err
		}
		rows = append(rows, r)
	}
	return rows, nil
}

func recordWitnessCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("record witness", flag.ContinueOnError)
	fs.SetOutput(stderr)
	part := fs.String("part", "", "the run part's folder")
	method := fs.String("method", "", "read (fetch the artefacts, check each hash, read the named checks) or re-run (run the scenario again)")
	fetched := fs.String("fetched", "", "a folder holding the artefacts fetched from the locator, by name (default: the run part's own)")
	rerun := fs.String("rerun-result", "", "re-run: the re-run's own result ("+claimrecord.ResultFormat+")")
	name := fs.String("name", "", "the witness's name: lowercase letters, digits, hyphens")
	decisions := fs.String("decisions", "", "decisions as JSON lines ({id, verdict, confidence, on:{proofs,counter}, note}), or - for stdin")
	model := fs.String("model", "human", "\"human\", or the model a witnessing agent runs")
	note := fs.String("note", "", "what a reader should know about this witnessing")
	key := fs.String("key", "", "an SSH private key to sign with (never the runner's key)")
	identity := fs.String("identity", "", "the signer's identity in allowed_signers")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(stderr, "onedroid record witness:", err); return 1 }
	if fs.NArg() > 0 || *part == "" || (*method != claimrecord.MethodRead && *method != claimrecord.MethodRerun) || (*key == "") != (*identity == "") ||
		(*name != "" && *decisions == "") {
		fmt.Fprintln(stderr, "usage: onedroid record witness --part PART --method read|re-run [--fetched DIR] [--rerun-result FILE] [--name NAME --decisions FILE|- [--model M] [--note TEXT] [--key PATH --identity ID]]")
		return 2
	}
	p, _, err := readPart(*part)
	if err != nil {
		return fail(err)
	}
	rows, err := auditRows(p.Audit)
	if err != nil {
		return fail(fmt.Errorf("audit.jsonl: %v", err))
	}

	// the artefacts' bytes: fetched from the locator, or the run part's own; each checked against its recorded hash
	bytesOf := func(n string) ([]byte, bool) {
		if *fetched != "" {
			if !claimrecord.ValidArtefactName(n) {
				return nil, false
			}
			b, err := os.ReadFile(filepath.Join(*fetched, n))
			return b, err == nil
		}
		b, ok := p.Artefacts[n]
		return b, ok
	}
	state := map[string]string{} // name -> ok | differs | absent
	for _, a := range p.Meta.Artefacts {
		b, ok := bytesOf(a.Name)
		switch {
		case !ok:
			state[a.Name] = "absent"
		case witness.SHA256(b) != a.SHA256:
			state[a.Name] = "differs"
		default:
			state[a.Name] = "ok"
		}
	}
	subj := p.Meta.Subject
	fmt.Fprintf(stdout, "Test run of %s at %s %s, in %s, %s to %s; the runner's part is sha256 %s (%s).\n", subj.Scenario.ID, subj.SystemUnderTest.Repository,
		subj.SystemUnderTest.Commit, subj.Environment.Name, subj.StartedAt, subj.FinishedAt, p.Meta.AuditSHA, signedWord(p.Meta.Auditor))
	fmt.Fprintf(stdout, "The bytes are held by %s%s.\n", p.Meta.Locator.HeldBy, whereText(p.Meta.Locator.Where))
	for _, r := range rows {
		fmt.Fprintf(stdout, "\n%s [%s] %s\n", r.ID, r.Kind, r.Text)
		for i, e := range r.Evidence {
			msg := map[string]string{"ok": "bytes at hand, hash matches", "differs": "BYTES DO NOT HASH TO THE RECORDED VALUE: this contradicts the claim",
				"absent": "bytes not at hand (fetch them from the holder, --fetched DIR)"}[state[e.Artefact]]
			if msg == "" {
				msg = "NOT AN ARTEFACT OF THIS RUN"
			}
			fmt.Fprintf(stdout, "  evidence %d: %s sha256 %s: %s\n", i+1, e.Artefact, e.SHA256[:12], msg)
		}
	}
	var orig claimrecord.TestResult
	resName := p.ResultName()
	if b, ok := bytesOf(resName); ok && state[resName] == "ok" {
		if orig, err = claimrecord.ParseResult(b); err == nil {
			fmt.Fprintf(stdout, "\nNamed checks in %s (overall %s):\n", resName, orig.Verdict)
			for _, c := range orig.Checks {
				fmt.Fprintf(stdout, "  %s: %s\n", c.Name, c.Verdict)
			}
		}
	}
	var rerunRef *witness.ArtefactRef
	var rerunBytes []byte
	var disagree []string
	if *method == claimrecord.MethodRerun {
		if *rerun == "" {
			return fail(errors.New("re-run: hand in the re-run's own result with --rerun-result FILE; without it the comparison is a bare claim"))
		}
		if orig.Checks == nil {
			return fail(fmt.Errorf("re-run: the run's result %s is not at hand with its recorded hash, so there is nothing to compare with", resName))
		}
		if rerunBytes, err = os.ReadFile(*rerun); err != nil {
			return fail(err)
		}
		rr, err := claimrecord.ParseResult(rerunBytes)
		if err != nil {
			return fail(fmt.Errorf("the re-run result: %v", err))
		}
		rn := filepath.Base(*rerun)
		if !claimrecord.ValidArtefactName(rn) {
			return fail(fmt.Errorf("the re-run result's file name %q is not an artefact name", rn))
		}
		rerunRef = &witness.ArtefactRef{Artefact: rn, SHA256: witness.SHA256(rerunBytes)}
		disagree = claimrecord.CompareChecks(orig, rr)
		fmt.Fprintf(stdout, "\nRe-run %s (sha256 %s), compared by named check and verdict, never by bytes:\n", rn, rerunRef.SHA256[:12])
		if len(disagree) == 0 {
			fmt.Fprintln(stdout, "  every named check agrees")
		}
		for _, d := range disagree {
			fmt.Fprintln(stdout, "  DISAGREES: "+d)
		}
	}
	if *name == "" {
		fmt.Fprintf(stdout, "\nDecide with: onedroid record witness --part %s --method %s --name <you> --decisions FILE [--key … --identity …]\n", *part, *method)
		return 0
	}

	started := recordNow().UTC()
	wrows, err := readDecisions(*decisions)
	if err != nil {
		return fail(err)
	}
	want := make([]witness.Claim, len(rows))
	for i, r := range rows {
		want[i] = witness.Claim{ID: r.ID, Evidence: len(r.Evidence)}
	}
	n := *note
	if *method == claimrecord.MethodRerun && subj.SystemUnderTest.ImageDigest == nil {
		w := "warning: the system under test had no image digest; the witness rebuilt commit " + subj.SystemUnderTest.Commit + " to re-run it"
		n = strings.TrimSpace(strings.TrimSpace(n) + " " + w)
	}
	h := witness.Header{Witness: *name, Model: *model, Method: *method, Over: witness.Over{File: "audit.jsonl", SHA256: p.Meta.AuditSHA},
		StartedAt: started, FinishedAt: recordNow().UTC(), RerunResult: rerunRef, Note: n}
	probs := witness.Check(h, wrows, p.Meta.AuditSHA, want)
	probs = append(probs, runDecisionRules(rows, wrows, state, disagree)...)
	if len(probs) > 0 {
		return fail(errors.New("the decisions do not hold:\n  " + strings.Join(probs, "\n  ")))
	}
	raw, err := witness.Build(h, wrows)
	if err != nil {
		return fail(err)
	}
	wd := filepath.Join(*part, "witness")
	file := filepath.Join(wd, *name+".jsonl")
	if _, err := os.Stat(file); err == nil {
		return fail(fmt.Errorf("%s already decided this run; a witness file is never replaced (use another --name)", *name))
	}
	var sig []byte
	var signer witness.Signer
	line := witness.SignedLine(*name, witness.SHA256(raw), p.Meta.AuditSHA)
	if *key != "" {
		if passlist.IsKeyFile(recorder.Home(), *key) { // the key file itself: no .pub beside it (Argus I-2)
			return fail(errors.New("that key is this machine's enrolled key, the runner's: the witness is never the runner (VR-I11)"))
		}
		if signer, err = witness.ReadSigner(*key, *identity); err != nil {
			return fail(err)
		}
		if p.Meta.Auditor != nil && signer.AuthorizedKey() == p.Meta.Auditor.AuthorizedKey {
			return fail(errors.New("that key signed the run part: the witness is never the runner (VR-I11)"))
		}
		if k, _, kerr := passlist.LoadOrCreateKey(recorder.Home()); kerr == nil {
			if pub, herr := hex.DecodeString(k.Public()); herr == nil && signer.SameKey(ed25519.PublicKey(pub)) {
				return fail(errors.New("that key is this machine's enrolled key, the runner's: the witness is never the runner (VR-I11)"))
			}
		}
		if sig, err = witness.Sign(*key, line); err != nil {
			return fail(err)
		}
	}
	if err := os.MkdirAll(wd, 0o755); err != nil {
		return fail(err)
	}
	if err := writeNewFile(file, raw); err != nil {
		return fail(err)
	}
	if rerunRef != nil {
		rd := filepath.Join(*part, "rerun", *name)
		if err := os.MkdirAll(rd, 0o755); err != nil {
			return fail(err)
		}
		if err := writeNewFile(filepath.Join(rd, rerunRef.Artefact), rerunBytes); err != nil {
			return fail(err)
		}
	}
	fmt.Fprintf(stdout, "\nWitness file: %s (sha256 %s), method %s\n", file, witness.SHA256(raw), *method)
	if sig == nil {
		fmt.Fprintln(stdout, "  UNSIGNED: until signed this file is a claim, not a decision (sign with --key and --identity under a new --name).")
		return 0
	}
	if err := saveSignature(wd, *name, raw, line, signer, sig); err != nil {
		return fail(fmt.Errorf("the signature could not be saved: %v", err))
	}
	fmt.Fprintf(stdout, "  Signed as %s (%s) over: %s\n", signer.Identity, signer.KeyID, line)
	return 0
}

// runDecisionRules are SPEC 13's witness rules the format check of a witness file does not know: an artefact whose
// fetched bytes do not hash to the recorded value contradicts every claim that names it (that pointer in on.counter),
// and a re-run that disagrees on a named check contradicts C-002 (the result's pointer in on.counter).
func runDecisionRules(rows []auditRow, wrows []witness.Row, state map[string]string, disagree []string) []string {
	var p []string
	dec := map[string]witness.Row{}
	for _, r := range wrows {
		dec[r.ID] = r
	}
	in := func(xs []int, i int) bool {
		for _, x := range xs {
			if x == i {
				return true
			}
		}
		return false
	}
	for _, r := range rows {
		d, ok := dec[r.ID]
		if !ok {
			continue
		}
		for i, e := range r.Evidence {
			if state[e.Artefact] == "differs" && (d.Verdict != witness.Contradicted || d.On == nil || !in(d.On.Counter, i)) {
				p = append(p, fmt.Sprintf("%s: %s does not hash to the recorded value: the claim is CONTRADICTED, with evidence %d in on.counter (index %d)", r.ID, e.Artefact, i+1, i))
			}
		}
		if r.ID == "C-002" && len(disagree) > 0 && (d.Verdict != witness.Contradicted || d.On == nil || !in(d.On.Counter, 0)) {
			p = append(p, "C-002: the re-run disagrees on a named check ("+disagree[0]+"): C-002 is CONTRADICTED, with the result (index 0) in on.counter")
		}
	}
	return p
}

func signedWord(a *claimrecord.SignerRef) string {
	if a == nil {
		return "UNSIGNED"
	}
	return "signed by " + a.Name
}

func whereText(w *string) string {
	if w == nil {
		return ""
	}
	return " (" + *w + ")"
}

func recordBundleCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("record bundle", flag.ContinueOnError)
	fs.SetOutput(stderr)
	part := fs.String("part", "", "the run part's folder")
	out := fs.String("out", ".", "where the published folder is made (<out>/<scenario>-<commit>-<finished>/)")
	primary := fs.String("primary", "", "the primary witness (default: the only signed one)")
	allowUnsigned := fs.Bool("allow-unsigned", false, "an unsigned witness may be the primary decision")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(stderr, "onedroid record bundle:", err); return 1 }
	if fs.NArg() > 0 || *part == "" {
		fmt.Fprintln(stderr, "usage: onedroid record bundle --part PART [--out DIR] [--primary NAME] [--allow-unsigned]")
		return 2
	}
	p, files, err := readPart(*part)
	if err != nil {
		return fail(err)
	}
	in := claimrecord.RunBundleInput{Part: p, Primary: *primary, AllowUnsigned: *allowUnsigned, Now: recordNow().UTC(), RerunResults: map[string][]byte{}}
	var names []string
	for f := range files {
		if strings.HasPrefix(f, "witness/") && strings.HasSuffix(f, ".jsonl") && !strings.Contains(strings.TrimPrefix(f, "witness/"), "/") {
			names = append(names, f)
		}
	}
	sort.Strings(names)
	for _, f := range names {
		w := claimrecord.WitnessPart{Name: strings.TrimSuffix(strings.TrimPrefix(f, "witness/"), ".jsonl"), Raw: files[f]}
		w.Sig = files[f+".sig"]
		in.Witnesses = append(in.Witnesses, w)
		for g, b := range files {
			if strings.HasPrefix(g, "rerun/"+w.Name+"/") {
				in.RerunResults[w.Name] = b
			}
		}
	}
	if b, ok := files["witness/signatures.json"]; ok {
		if err := json.Unmarshal(b, &in.Signatures); err != nil {
			return fail(fmt.Errorf("witness/signatures.json: %v", err))
		}
	}
	in.AllowedSigners = string(files["witness/allowed_signers"])
	res, err := claimrecord.BundleRun(in)
	if err != nil {
		return fail(err)
	}
	s := p.Meta.Subject
	folder := filepath.Join(*out, safeFolder(s.Scenario.ID)+"-"+s.SystemUnderTest.Commit[:7]+"-"+strings.NewReplacer("-", "", ":", "").Replace(s.FinishedAt))
	if err := claimrecord.Write(folder, res.Files); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "Test-run record: %s\n  format %s, profile %s, primary witness %v, band %v (%v%% evidenced, %v%% contradicted)\n", folder,
		claimrecord.Format, claimrecord.ProfileTestRun, res.Manifest.Grading["grader"], scoreVal(res.Manifest.Score["band"]),
		scoreVal(res.Manifest.Score["coverage_pct"]), scoreVal(res.Manifest.Score["contradiction_pct"]))
	for _, n := range res.Notes {
		fmt.Fprintln(stdout, "  note: "+n)
	}
	fmt.Fprintln(stdout, "Check it with the format's own checker: python3 check.py "+folder)
	return 0
}

func scoreVal(v any) any {
	switch x := v.(type) {
	case *int:
		if x == nil {
			return "-"
		}
		return *x
	case *string:
		if x == nil {
			return "-"
		}
		return *x
	}
	return v
}

func safeFolder(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}
