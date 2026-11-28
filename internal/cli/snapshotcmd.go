// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The format's checker the self-check runs: check.py of the public repository OneDro1d/onedroid-claims at this commit,
// known by this sha256 (claims-snapshot 0.6, the K2 cut: OneDro1d/onedroid-claims PR #6, merged 13 Nov 2026. K2 reads
// `files` in both shapes and FAILs a structural file named in it, which the writers stopped doing in Indie #74). The
// developer hands the file in by its PATH (--check-py, or $ONEDROID_CHECK_PY), never by its hash. The kit
// carries no copy of its rules and fetches nothing (only internal/post and internal/plane reach the network): the
// developer hands the file in and the kit refuses any other.
const (
	snapshotCheckCommit = "b30d26ba8dc0651d7059d9086a7d82792944ad31" // main after PR #31 (0.7 reader, PR #30; it reads 0.6 and earlier as before)
	snapshotCheckSHA    = "9bf4ddbadef8c7b1b62fb3962293e38de84a33e598846b94ec31b37ff32eca9b"
	snapshotCheckURL    = "https://raw.githubusercontent.com/OneDro1d/onedroid-claims/" + snapshotCheckCommit + "/check.py"
)

var reCheckSummary = regexp.MustCompile(`(?m)^SUMMARY: (\d+) checks, (\d+) failed, (\d+) warnings`)

// claimsSnapshot writes one turn end's claims as the auditor's part alone (step 1a): a claims-snapshot 0.6 folder
// with no witness, the hand-over point to a witness or to the witness service, which adds its files.
//
//	onedroid claims snapshot [session] [--seq N] [--out DIR] [--dir D] [--identity ID] [--output FILE]...
//	                         [--with-record] [--check-py FILE | --skip-check]
//
// The folder is <out>/<session>-<seq>; it is never rewritten. It is written only when the pinned check.py finds no
// failure in it (--skip-check writes it unchecked and says so).
func claimsSnapshot(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("claims snapshot", flag.ContinueOnError)
	fs.SetOutput(stderr)
	seq := fs.Int64("seq", -1, "the turn end (its Stop sequence, from `onedroid claims`; default the newest block)")
	out := fs.String("out", "onedroid-evidence", "the folder the snapshot's folder is made in")
	dir := fs.String("dir", ".", "the folder file pointers are read from (the repository the agent worked in)")
	identity := fs.String("identity", "", "who stands behind the agent's part, as an allowed_signers principal (default onedroid-<machine id>)")
	withRecord := fs.Bool("with-record", false, "publish the session record up to the turn end in the folder (default: its hash only)")
	checkPy := fs.String("check-py", "", "the PATH of the format's check.py, the pinned one, never its hash (default $ONEDROID_CHECK_PY, also a path)")
	skipCheck := fs.Bool("skip-check", false, "write the folder without running the format's checker (it says NOT CHECKED)")
	var outputs multiFlag
	fs.Var(&outputs, "output", "a command's or test's output a pointer names by sha256 (repeatable)")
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
		fmt.Fprintln(stderr, "usage: onedroid claims snapshot [session] [--seq N] [--out DIR] [--dir D] [--identity ID] [--output FILE]... [--with-record] [--check-py FILE | --skip-check]")
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(stderr, "onedroid claims snapshot:", err); return 1 }

	// the checker first: nothing is read or written for a run that could not be checked
	py := *checkPy
	if py == "" {
		py = os.Getenv("ONEDROID_CHECK_PY")
	}
	if !*skipCheck {
		if py == "" {
			return fail(fmt.Errorf("no check.py to check the folder with: fetch the pinned one\n  curl -fsSLo check.py %s\n  (sha256 %s), then pass --check-py check.py; or --skip-check to write it unchecked",
				snapshotCheckURL, snapshotCheckSHA))
		}
		b, err := os.ReadFile(py)
		if err != nil {
			return fail(fmt.Errorf("--check-py: %v", err))
		}
		if h := sha256Hex(b); h != snapshotCheckSHA {
			return fail(fmt.Errorf("%s is not the pinned check.py: sha256 %s, want %s (%s)", py, h, snapshotCheckSHA, snapshotCheckURL))
		}
	}

	s := recorder.Store{Dir: recorder.Home()}
	line, in, err := gatherClaims(s, claimsOpts{rest: rest, seq: *seq, dir: *dir, identity: *identity, withRecord: *withRecord,
		outputs: outputs, cmd: "claims snapshot"}, stderr)
	if err != nil {
		return fail(err)
	}
	// Stop kept the block because the guard of that moment found nothing; the guard may know more now (an own key
	// added since): a block that holds a credential is never published, and its value is never printed
	if rules, cut := recorder.Credentials(s, string(in.Block)); len(rules) > 0 || cut {
		why := "too long to check whole"
		if len(rules) > 0 {
			why = "holds a credential (" + rules[0] + ")"
		}
		return fail(fmt.Errorf("turn end #%d's claims block %s: refused, nothing written", line.Sequence, why))
	}
	folder := filepath.Join(*out, fmt.Sprintf("%s-%d", sessionDirName(in.SessionID), line.Sequence))
	if _, err := os.Stat(folder); err == nil {
		return fail(fmt.Errorf("%s already exists: a snapshot is never rewritten (remove it, or choose another --out)", folder))
	}
	res, err := claimrecord.BuildAuditorPart(in)
	if err != nil {
		return fail(err)
	}

	// written beside its place, checked there, and moved in only when the checker finds no failure
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return fail(err)
	}
	tmp, err := os.MkdirTemp(*out, ".snapshot-")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(tmp)
	staged := filepath.Join(tmp, filepath.Base(folder))
	if err := claimrecord.Write(staged, res.Files); err != nil {
		return fail(err)
	}
	summary := "NOT CHECKED (--skip-check): run python3 -I check.py on it before handing it on"
	if !*skipCheck {
		report, failed, err := runCheckPy(py, staged)
		if err != nil {
			return fail(err)
		}
		if failed {
			fmt.Fprintln(stderr, report)
			return fail(errors.New("the format's checker failed the folder (above): nothing written"))
		}
		summary = "checked: " + reCheckSummary.FindString(report) + " (check.py " + snapshotCheckSHA[:8] + ")"
	}
	if err := os.Rename(staged, folder); err != nil {
		return fail(err)
	}

	fmt.Fprintf(stdout, "Snapshot (auditor part, no witness yet): %s (%d files)\n", folder, len(res.Files))
	fmt.Fprintf(stdout, "  audit.jsonl = the block, sha256 %s, signed by %s (this machine's enrolled key)\n", line.SHA256, in.Auditor.Identity)
	fmt.Fprintf(stdout, "  %v claims, %v checkable; the session record by sha256 %s (%s)\n", res.Manifest.Counts["claims"], res.Manifest.Counts["checkable"],
		res.Manifest.Grading["sessions"].([]map[string]any)[0]["record_sha256"], res.Manifest.Grading["sessions"].([]map[string]any)[0]["available"])
	for _, n := range res.Notes {
		fmt.Fprintln(stdout, "  note: "+n)
	}
	fmt.Fprintf(stdout, "  manifest.json sha256 %s\n  %s\n", sha256Hex(res.Files["manifest.json"]), summary)
	return 0
}

// runCheckPy runs the format's checker on a folder: its report, and whether it failed (a non-zero exit, a failed check,
// or no summary line at all).
func runCheckPy(py, folder string) (string, bool, error) {
	o, err := exec.Command("python3", "-I", py, folder).CombinedOutput()
	report := strings.TrimRight(string(o), "\n")
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		return report, true, fmt.Errorf("python3 -I %s: %v", py, err)
	}
	m := reCheckSummary.FindStringSubmatch(report)
	return report, err != nil || m == nil || m[2] != "0", nil
}
