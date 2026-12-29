// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// maxCopy is the largest evidence file the bundle copies; a larger one is published by hash only.
const maxCopy = 1 << 20

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// bundleNow is the bundle's clock; a test sets it.
var bundleNow = time.Now

// claimsOpts are the flags `claims bundle` and `claims snapshot` share: which turn end, where its evidence is read.
type claimsOpts struct {
	rest       []string // [session]
	seq        int64
	dir        string
	identity   string
	withRecord bool
	outputs    []string
	cmd        string // "claims bundle" or "claims snapshot", for the messages
}

// gatherClaims reads one turn end's kept block, the session record up to it, the machine's key, and the files and
// outputs its evidence points to: everything of a claims folder but the witnesses. A file holding a credential, a
// path outside --dir or a file too large is published by hash only.
func gatherClaims(s recorder.Store, o claimsOpts, stderr io.Writer) (recorder.ClaimsLine, claimrecord.Input, error) {
	var in claimrecord.Input
	session, line, err := findBlock(s, o.rest, o.seq, stderr)
	if err != nil {
		return line, in, err
	}
	ss, err := recorder.Find(s, session)
	if err != nil {
		return line, in, err
	}
	key, _, err := passlist.LoadOrCreateKey(s.Dir)
	if err != nil {
		return line, in, fmt.Errorf("this machine's enrolled key: %v", err)
	}
	id := o.identity
	if id == "" {
		id = "onedroid-" + key.MachineID
	}
	v, c, _ := buildInfo(version, commit, date, debug.ReadBuildInfo)
	in = claimrecord.Input{SessionID: session, Sequence: line.Sequence, TurnEnd: line.TS, Block: []byte(*line.Block), BlockSHA: line.SHA256,
		BlockProblems: line.Problems, Now: bundleNow().UTC(),
		Auditor: claimrecord.Auditor{Identity: id, Key: key.Private(), MachineID: key.MachineID}}
	in.Record.Recorder = fmt.Sprintf("onedroid-indie %s (%s)", v, c)
	in.Record.Include = o.withRecord
	if in.Record.Prefix, in.Record.Gaps, err = recorder.RecordUpTo(ss, line.Sequence); err != nil {
		return line, in, err
	}
	if _, unsigned, why := recorder.SplitEntries(s, session); why != "" {
		n := 0
		for _, e := range unsigned {
			if e.Sequence <= line.Sequence {
				n++
			}
		}
		if n > 0 { // what came after the turn end is not in the folder
			fmt.Fprintf(stderr, "onedroid %s: warning: %d entries of the record up to this turn end are not covered by a signature that verifies: %s\n", o.cmd, n, why)
		}
	}
	if es, err := recorder.SessionEntries(s, session); err == nil && len(es) > 0 {
		in.Auditor.Agent, in.Auditor.AgentVersion = es[0].Agent, es[0].AgentVersion
	}

	// the files the evidence points to; a credential, an unsafe path or a large file is published by hash only
	for _, p := range claimrecord.FilePaths(in.Block) {
		fc := claimrecord.FileCopy{Path: p}
		rel, ok := claimrecord.Resolve(o.dir, p)
		if !ok {
			fc.Missing, fc.Reason = true, "not a path inside --dir: never read"
			in.Files = append(in.Files, fc)
			fmt.Fprintf(stderr, "onedroid %s: %q is not a path inside --dir: not read\n", o.cmd, p)
			continue
		}
		fc.Rel = rel
		data, err := claimrecord.ReadInside(o.dir, rel)
		switch {
		case errors.Is(err, os.ErrNotExist):
			fc.Missing = true
		case err != nil:
			fc.Missing, fc.Reason = true, err.Error()
			fmt.Fprintf(stderr, "onedroid %s: %q: %v\n", o.cmd, p, err)
		default:
			fc.SHA256 = sha256Hex(data)
			rules, cut := recorder.Credentials(s, string(data))
			switch {
			case len(rules) > 0:
				fc.HashOnly = "holds a credential (" + rules[0] + "): only its hash is published"
			case cut || len(data) > maxCopy:
				fc.HashOnly = fmt.Sprintf("larger than %d bytes: only its hash is published", maxCopy)
			default:
				fc.Data = data
			}
		}
		in.Files = append(in.Files, fc)
	}
	ps, _ := claimrecord.Pointers(in.Block)
	wantOut := map[string]bool{}
	for _, p := range ps {
		if p.OutSHA != "" {
			wantOut[p.OutSHA] = true
		}
	}
	for _, f := range o.outputs {
		data, err := os.ReadFile(f)
		if err != nil {
			return line, in, err
		}
		if !wantOut[sha256Hex(data)] {
			return line, in, fmt.Errorf("--output %s: its sha256 %s is named by no command or test pointer of this block", f, sha256Hex(data))
		}
		if rules, cut := recorder.Credentials(s, string(data)); len(rules) > 0 || cut {
			return line, in, fmt.Errorf("--output %s holds a credential or is too long to check: not published", f)
		}
		in.Outputs = append(in.Outputs, claimrecord.Output{Data: data})
	}
	if b, err := exec.Command("git", "-C", o.dir, "rev-parse", "HEAD").Output(); err == nil {
		in.Commit = strings.TrimSpace(string(b))
	}
	return line, in, nil
}

// claimsBundle writes one turn end's claims as one folder in the OneDroid Evidence format
// (claims-standard SPEC.md, draft 0.5 section 12):
//
//	onedroid claims bundle [session] [--seq N] [--out DIR] [--dir D] [--primary NAME] [--identity ID]
//	                       [--output FILE]... [--with-record] [--allow-unsigned] [--sbom T] [--sign-key K] [--scan DIR --scan-rules R]
//
// The folder is <out>/<session>-<seq>; it is never rewritten. The format's checker reads it:
// python3 -I check.py <folder>.
func claimsBundle(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("claims bundle", flag.ContinueOnError)
	fs.SetOutput(stderr)
	seq := fs.Int64("seq", -1, "the turn end (its Stop sequence, from `onedroid claims`; default the newest block)")
	out := fs.String("out", "onedroid-evidence", "the folder the bundle's folder is made in")
	dir := fs.String("dir", ".", "the folder file pointers are read from (the repository the agent worked in)")
	primary := fs.String("primary", "", "the witness whose decisions are claims.jsonl (default: the only signed one)")
	identity := fs.String("identity", "", "who stands behind the agent's part, as an allowed_signers principal (default onedroid-<machine id>)")
	withRecord := fs.Bool("with-record", false, "publish the session record up to the turn end in the folder (default: its hash only)")
	allowUnsigned := fs.Bool("allow-unsigned", false, "bundle an unsigned witness as the primary (shown as a claim, not a decision)")
	var outputs multiFlag
	fs.Var(&outputs, "output", "a command's or test's output a pointer names by sha256 (repeatable)")
	sbom := fs.String("sbom", "", "run Syft (on your PATH, network features off) over this folder or archive: sbom.spdx.json joins the bundle")
	signKey := fs.String("sign-key", "", "run Cosign (on your PATH, no transparency log) with this private key over manifest.json")
	scan := &bundleScan{}
	fs.StringVar(&scan.folder, "scan", "", "run Semgrep (on your PATH, network features off) over this folder with the rules of --scan-rules: scan.json joins the bundle")
	fs.StringVar(&scan.rules, "scan-rules", "", "your own Semgrep rules for --scan, a file or folder on this machine")
	var rest []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return 2
		}
		args = fs.Args()
		if len(args) > 0 {
			rest = append(rest, args[0])
			args = args[1:]
		}
	}
	if len(rest) > 1 {
		fmt.Fprintln(stderr, "usage: onedroid claims bundle [session] [--seq N] [--out DIR] [--dir D] [--primary NAME] [--identity ID] [--output FILE]... [--with-record] [--allow-unsigned] [--sbom T] [--sign-key K] [--scan DIR --scan-rules R]")
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(stderr, "onedroid claims bundle:", err); return 1 }

	s := recorder.Store{Dir: recorder.Home()}
	extras := &bundleExtras{sbom: *sbom, signKey: *signKey, home: s.Dir}
	if err := extras.preflight(); err != nil {
		return fail(err)
	}
	fs.Visit(func(f *flag.Flag) { scan.asked = scan.asked || f.Name == "scan" || f.Name == "scan-rules" })
	scan.x = extras
	if err := scan.preflight(); err != nil {
		return fail(err)
	}
	line, in, err := gatherClaims(s, claimsOpts{rest: rest, seq: *seq, dir: *dir, identity: *identity, withRecord: *withRecord,
		outputs: outputs, cmd: "claims bundle"}, stderr)
	if err != nil {
		return fail(err)
	}
	in.Primary, in.AllowUnsigned = *primary, *allowUnsigned
	session, id := in.SessionID, in.Auditor.Identity

	// the witness files of this block, with their signatures, as the witness step wrote them
	wd := recorder.WitnessDir(s, session, line.Sequence)
	wfiles, _ := filepath.Glob(filepath.Join(wd, "*.jsonl"))
	sort.Strings(wfiles)
	for _, f := range wfiles {
		raw, err := os.ReadFile(f)
		if err != nil {
			return fail(err)
		}
		w := claimrecord.WitnessPart{Name: strings.TrimSuffix(filepath.Base(f), ".jsonl"), Raw: raw}
		if sig, err := os.ReadFile(f + ".sig"); err == nil {
			w.Sig = sig
		}
		in.Witnesses = append(in.Witnesses, w)
	}
	if b, err := os.ReadFile(filepath.Join(wd, "signatures.json")); err == nil {
		if err := json.Unmarshal(b, &in.Signatures); err != nil {
			return fail(fmt.Errorf("%s: %v", filepath.Join(wd, "signatures.json"), err))
		}
	}
	if b, err := os.ReadFile(filepath.Join(wd, "allowed_signers")); err == nil {
		in.AllowedSigners = string(b)
	}

	folder := filepath.Join(*out, fmt.Sprintf("%s-%d", sessionDirName(session), line.Sequence))
	var sbomLine, scanLine, signedLine string
	in.Extra = map[string][]byte{}
	if extras.sbom != "" || scan.asked {
		if _, err := os.Stat(folder); err == nil {
			return fail(fmt.Errorf("%s already exists: a bundle is never rewritten (remove it, or choose another --out)", folder))
		}
	}
	if extras.sbom != "" {
		data, l, err := extras.runSyft(folder)
		if err != nil {
			return fail(err)
		}
		in.Extra["sbom.spdx.json"], sbomLine = data, l
	}
	if scan.asked {
		data, l, err := scan.run()
		if err != nil {
			return fail(err)
		}
		in.Extra[scanFile], scanLine = data, l
	}
	res, err := claimrecord.Build(in)
	if err != nil {
		return fail(err)
	}
	if err := claimrecord.Write(folder, res.Files); err != nil {
		return fail(err)
	}
	if extras.signKey != "" {
		l, err := extras.sign(folder)
		if err != nil {
			os.RemoveAll(folder) // asked for and not possible: nothing is left behind
			return fail(err)
		}
		signedLine = l
	}
	if extras.wanted() || scan.asked {
		r := bundleExtrasRecord{Session: session, Seq: line.Sequence, Name: filepath.Base(folder), SBOM: sbomLine, Scan: scanLine}
		if signedLine != "" {
			r.Signed = strings.ReplaceAll(signedLine, folder+".sigstore.json", r.Name+".sigstore.json")
		}
		if err := writeBundleExtras(s.Dir, r); err != nil {
			fmt.Fprintln(stderr, "onedroid claims bundle: the footer will lack the SBOM, scan and signature lines:", err)
		}
	}
	m := res.Manifest
	fmt.Fprintf(stdout, "Bundle: %s (%d files)\n", folder, len(res.Files))
	fmt.Fprintf(stdout, "  audit.jsonl = the block, sha256 %s, signed by %s (this machine's enrolled key)\n", line.SHA256, id)
	fmt.Fprintf(stdout, "  primary witness %s; %v evidenced, %v contradicted, %v no evidence of %v checkable: %v%% backed, %v%% contradicted, band %v\n",
		m.Grading["grader"], m.Counts["evidenced"], m.Counts["contradicted"], m.Counts["no_evidence"], m.Counts["checkable"],
		deref(m.Score["coverage_pct"]), deref(m.Score["contradiction_pct"]), deref(m.Score["band"]))
	for _, n := range res.Notes {
		fmt.Fprintln(stdout, "  note: "+n)
	}
	if sbomLine != "" {
		fmt.Fprintln(stdout, "  "+sbomLine)
	}
	if scanLine != "" {
		fmt.Fprintln(stdout, "  "+scanLine)
	}
	if signedLine != "" {
		fmt.Fprintln(stdout, "  "+signedLine)
		fmt.Fprintln(stdout, "  verify it: "+verifyCommand(folder))
	}
	fmt.Fprintf(stdout, "  manifest.json sha256 %s\n  check it: python3 -I check.py %s\n", sha256Hex(res.Files["manifest.json"]), folder)
	return 0
}

func deref(v any) any {
	switch p := v.(type) {
	case *int:
		if p != nil {
			return *p
		}
	case *string:
		if p != nil {
			return *p
		}
	}
	return v
}

func sessionDirName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "session"
	}
	return b.String()
}

func sha256Hex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
