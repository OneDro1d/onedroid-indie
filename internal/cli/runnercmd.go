// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/plane"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/runner"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/runset"
)

// runPack is the scenario runner; a test swaps it for one that spends no tokens.
var runPack = func(ctx context.Context, a runner.Agent, files map[string][]byte, order []string, opt runner.PackOptions) ([]passlist.Result, error) {
	return a.RunPack(ctx, files, order, opt)
}

// runnerCmd is the kit's side of remote control: pull the run requests the
// connected plane addresses to this machine, run each signed scenario set against Claude Code, and
// return the signed pass list. It acts only on a request signed by the pinned centre key, unexpired,
// of this machine's organisation and addressed to this machine, and once on each; anything else is
// refused, logged here and reported.
func runnerCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("runner", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, `usage: onedroid runner [--once] [--every 1m] [--model M] [--claude PATH] [--keep]

The runner takes the scenarios the connected plane sends and runs them on this machine, as you:
it starts Claude Code with your login and runs the scenario's commands. It acts only on requests
signed by the plane's pinned key and addressed to this machine, and once on each, but whoever runs
that plane decides what runs here. Connect, and run this, only for a plane you trust (SECURITY.md).

`)
		fs.PrintDefaults()
	}
	once := fs.Bool("once", false, "take at most one request, then exit (exit 0 also when there is none)")
	every := fs.Duration("every", time.Minute, "how often to ask the plane for a request")
	model := fs.String("model", "", "the model Claude Code runs (default: its own default)")
	claude := fs.String("claude", "", "the claude binary (default: claude from PATH)")
	keep := fs.Bool("keep", false, "keep each run's repository and record (under the system's temp directory)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 || *every < 10*time.Second {
		fmt.Fprintln(stderr, "usage: onedroid runner [--once] [--every 1m (at least 10s)] [--model M] [--claude PATH] [--keep]")
		return 2
	}
	home := recorder.Home()
	conn, ok, err := plane.Load(home)
	if err == nil && !ok {
		err = plane.ErrNotConnected
	}
	if err != nil {
		fmt.Fprintln(stderr, "onedroid runner:", err)
		return 1
	}
	k, _, err := passlist.LoadOrCreateKey(home)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid runner: the pass-list signing key:", err)
		return 1
	}
	o := planeOptions("runner")
	o.MachineID = k.MachineID
	centre, err := plane.CentreKey(home, o)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid runner:", err)
		return 1
	}
	if err := plane.Hello(home, o, k.Public(), kitVersion()); err != nil {
		fmt.Fprintln(stderr, "onedroid runner: the plane did not take this runner's key:", err)
		return 1
	}
	bin, err := selfBinary("")
	if err != nil {
		fmt.Fprintln(stderr, "onedroid runner: cannot find this binary for the recording hooks:", err)
		return 1
	}
	claudeBin := *claude
	if claudeBin == "" {
		claudeBin = "claude"
	}
	agentVersion := "unknown"
	if b, err := exec.Command(claudeBin, "--version").Output(); err == nil {
		agentVersion = strings.TrimSpace(string(b))
	}
	fmt.Fprintf(stdout, "Runner %s, centre key %s, pass-list key %s.\n", k.MachineID, centre, k.Public())
	fmt.Fprintln(stdout, "Each run is a real Claude Code session in a throwaway git repository and spends model tokens. Smoke test, not a certificate.")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	r := remoteRunner{home: home, org: conn.OrgID, o: o, centre: centre, key: k, stdout: stdout,
		agent: runner.Agent{Claude: *claude, Valor: bin, Model: *model}, agentVersion: agentVersion, keep: *keep}
	for {
		took, err := r.once(ctx)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid runner:", err)
			if *once || errors.Is(err, plane.ErrCredentialRefused) || errors.Is(err, plane.ErrNotConnected) {
				return 1
			}
		}
		if *once {
			if !took && err == nil {
				fmt.Fprintln(stdout, "No run request for this runner.")
			}
			return 0
		}
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(*every):
		}
	}
}

type remoteRunner struct {
	home         string
	org          string // the organisation this machine is connected to
	o            plane.Options
	centre       string
	key          passlist.Key
	agent        runner.Agent
	agentVersion string
	keep         bool
	stdout       io.Writer
	now          func() time.Time
}

func (r remoteRunner) clock() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// plainLine is s on one line without control and formatting characters: a refused request's text is not to be trusted,
// and a terminal would act on them.
func plainLine(s string) string {
	return strings.Map(func(c rune) rune {
		if !unicode.IsPrint(c) {
			return ' '
		}
		return c
	}, s)
}

// refuse logs a refusal on this machine and reports it to the plane. An id that is none is not repeated anywhere.
func (r remoteRunner) refuse(requestID, reason string) error {
	if !runset.ValidID(requestID) {
		requestID = "unknown"
	}
	reason = plainLine(reason)
	err := plane.PostRefusal(r.home, r.o, requestID, reason)
	plane.NoteRefusal(r.home, plane.RunnerRefusal{TS: r.clock().UTC(), RequestID: requestID, Reason: reason, Reported: err == nil}) //nolint:errcheck
	fmt.Fprintf(r.stdout, "Refused request %s: %s\n", requestID, reason)
	if err != nil {
		return fmt.Errorf("refused request %s, and could not tell the plane: %v", requestID, err)
	}
	return nil
}

// again answers a request this machine took before. It never runs anything: a result the plane has not taken is sent
// once more, and any other request is refused.
func (r remoteRunner) again(requestID string, t plane.Taken) error {
	if body, ok := plane.Unsent(r.home, requestID); ok {
		if err := plane.PostResult(r.home, r.o, requestID, body); err != nil {
			return fmt.Errorf("request %s: its result is kept here, and the plane did not take it: %w", requestID, err)
		}
		plane.DropUnsent(r.home, requestID)
		fmt.Fprintf(r.stdout, "Request %s: it ran here before; its result was sent again, nothing was run.\n", requestID)
		return nil
	}
	when := ""
	if !t.TakenAt.IsZero() {
		when = " at " + t.TakenAt.UTC().Format(time.RFC3339)
	}
	return r.refuse(requestID, "this machine took it before"+when+", and a request runs once: send a new one to run it again")
}

// once takes one request, if any. took says one was taken (acted on or refused).
func (r remoteRunner) once(ctx context.Context) (took bool, err error) {
	raw, ok, err := plane.NextRun(r.home, r.o)
	if err != nil || !ok {
		return false, err
	}
	req, err := runset.Admit(raw, r.centre, r.key.MachineID, r.clock())
	if err != nil {
		return true, r.refuse(req.RequestID, err.Error())
	}
	if r.org == "" || req.OrgID != r.org {
		return true, r.refuse(req.RequestID, fmt.Sprintf("it is of organisation %s, this machine is connected to %q", req.OrgID, r.org))
	}
	if t, taken, err := plane.WasTaken(r.home, req.RequestID); err != nil {
		return true, fmt.Errorf("request %s: not run, because this machine cannot tell whether it ran before: %w", req.RequestID, err)
	} else if taken {
		return true, r.again(req.RequestID, t)
	}
	setRaw, files, err := plane.FetchSet(r.home, r.o, req.SetID, req.SetVersion)
	if err != nil {
		return true, fmt.Errorf("request %s: fetching set %s v%s: %w", req.RequestID, req.SetID, req.SetVersion, err)
	}
	set, err := runset.VerifySet(setRaw, r.centre)
	if err != nil {
		return true, r.refuse(req.RequestID, "the scenario set does not verify against the centre key: "+err.Error())
	}
	if err := req.MatchesSet(setRaw, set); err != nil {
		return true, r.refuse(req.RequestID, err.Error())
	}
	inOrder, err := set.CheckFiles(files)
	if err != nil {
		return true, r.refuse(req.RequestID, "the scenario files do not match the signed set: "+err.Error())
	}
	byName := map[string][]byte{}
	var order []string
	for _, f := range inOrder {
		byName[f.Name] = f.Body
		order = append(order, f.Name)
	}
	// From here on the request is used up, whatever becomes of the run.
	if first, err := plane.Take(r.home, req.RequestID, req.ExpiresAt, r.clock()); err != nil {
		return true, fmt.Errorf("request %s: not run, because it could not be marked as taken: %w", req.RequestID, err)
	} else if !first {
		fmt.Fprintf(r.stdout, "Request %s: another runner on this machine took it.\n", req.RequestID)
		return true, nil
	}
	// When the organisation keeps bytes, the run's bundle goes to the centre with the result.
	var bnd *bundler
	if keep, err := plane.KeepBytes(r.home, r.o); err != nil {
		fmt.Fprintf(r.stdout, "Request %s: the plane's settings could not be read (%v); no bundle will be sent.\n", req.RequestID, err)
	} else if keep {
		bnd = newBundler()
	}
	fmt.Fprintf(r.stdout, "Request %s: set %s v%s (%d scenario(s)) × %d run(s), %s against %s %s%s.\n", req.RequestID, set.SetID,
		set.Version, len(order), req.Runs, req.Kind, plainLine(req.SUT.Repository), req.SUT.Commit, req.SUT.ImageDigest)
	var collect func(string, int, runner.RunResult)
	if bnd != nil {
		collect = bnd.collectRun
	}
	logs := newRunLogs(r.clock().UTC())
	results, err := runPack(ctx, r.agent, byName, order, runner.PackOptions{Runs: req.Runs, Keep: r.keep, Collect: collect,
		Progress: func(id string, n int, rr runner.RunResult) {
			logs.note(id, rr, r.clock().UTC())
			word := map[runner.Status]string{runner.Held: "pass", runner.Broken: "FAIL", runner.NotCheckable: "harness error"}[rr.Status]
			fmt.Fprintf(r.stdout, "  %-4s run %d/%d  %-13s %5ds  %8d tokens  session %s\n", id, n, req.Runs, word, int(rr.Wall.Seconds()), rr.Tokens, rr.Session)
		}})
	if err != nil {
		if ctx.Err() != nil {
			return true, fmt.Errorf("request %s: stopped before the runs finished; nothing was returned, and it will not run again", req.RequestID)
		}
		return true, r.refuse(req.RequestID, "the set could not be run: "+err.Error())
	}
	l := passlist.List{Pack: passlist.Pack{ID: set.SetID, Version: set.Version, SHA256: req.SetDigest}, KitVersion: kitVersion(),
		Driver: "claude -p", AgentVersion: r.agentVersion, RequestID: req.RequestID, CreatedAt: r.clock().UTC(), Results: results}
	signed, err := passlist.Sign(l, r.key)
	if err != nil {
		return true, fmt.Errorf("request %s: signing: %v", req.RequestID, err)
	}
	// The plane hashes the bytes it receives (pass_list_sha256), and encoding/json compacts (and HTML-escapes) a
	// RawMessage when PostResult marshals the body. So every copy (this machine's, the bundle's, the run records')
	// is those wire bytes, and the plane's hash is the file's. The signature covers the canonical form, so it holds.
	if signed, err = json.Marshal(json.RawMessage(signed)); err != nil {
		return true, fmt.Errorf("request %s: the signed pass list is not JSON: %v", req.RequestID, err)
	}
	dir := filepath.Join(plane.Dir(r.home), "runs")
	// The copies on this machine; the plane gets the result either way.
	notKept := safefile.PrivateDir(dir)
	keep := func(name string, b []byte) {
		if notKept == nil {
			safefile.WriteAtomic(filepath.Join(dir, req.RequestID+name), b, 0o600) //nolint:errcheck // a local copy only
		}
	}
	keep(".passlist.json", signed)
	// one run record per scenario (SPEC 13): kept here, its artefacts in the bundle when the organisation keeps bytes
	parts, notes := runRecords(runRecordsIn{req: req, order: order, files: byName, results: results, logs: logs, key: r.key, passList: signed,
		keep: bnd != nil, agentVersion: r.agentVersion, now: r.clock().UTC()})
	recordsDir := filepath.Join(dir, req.RequestID+".records")
	noRecords := notKept
	if noRecords == nil && len(parts) > 0 {
		noRecords = safefile.PrivateDir(recordsDir) // claimrecord.Write makes the folders below it, and would follow a link here
	}
	var records []plane.RunRecord
	for _, rp := range parts {
		id, p := rp.ID, rp.Part
		pf, err := p.Files()
		if err == nil {
			err = noRecords
		}
		if err == nil {
			err = claimrecord.Write(filepath.Join(recordsDir, safeFolder(id)), pf)
		}
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: the run record could not be kept on this machine: %v", id, err))
		}
		if bnd != nil {
			for f, b := range pf {
				bnd.add("records/"+safeFolder(id)+"/"+f, b)
			}
		}
		w, err := wireRecord(id, p)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		records = append(records, w)
	}
	fmt.Fprintf(r.stdout, "Request %s: %d run record(s) (test-run, signed by this machine's enrolled key) in %s.\n", req.RequestID, len(records), recordsDir)
	for _, n := range notes {
		fmt.Fprintln(r.stdout, "  note: "+n)
	}
	var bundle *plane.Bundle
	if bnd != nil {
		bnd.add("request.json", raw)
		bnd.add("set.json", setRaw)
		for _, name := range order {
			bnd.add("scenarios/"+name, byName[name])
		}
		bnd.add("passlist.json", signed)
		data, err := bnd.tar()
		if err == nil {
			keep(".bundle.tar", data)
			bundle, err = uploadBundle(r.home, r.o, data)
		}
		if err != nil {
			bundle = nil
			fmt.Fprintf(r.stdout, "Request %s: the bundle was not uploaded (%v); the pass list goes without it.\n", req.RequestID, err)
		} else {
			fmt.Fprintf(r.stdout, "Request %s: bundle %s (%d bytes, %d chunk(s)) kept at the centre.\n", req.RequestID, bundle.SHA256, bundle.Size, len(bundle.Chunks))
		}
	}
	body, err := plane.ResultBody(signed, bundle, records)
	if err != nil {
		return true, fmt.Errorf("request %s: %v", req.RequestID, err)
	}
	// kept until the plane has it: the request does not run a second time to make it again
	if err := plane.KeepUnsent(r.home, req.RequestID, body); err != nil {
		fmt.Fprintf(r.stdout, "Request %s: its result could not be kept to be sent again (%v).\n", req.RequestID, err)
	}
	if err := plane.PostResult(r.home, r.o, req.RequestID, body); err != nil {
		return true, fmt.Errorf("request %s: the run finished but the plane did not take its pass list (kept in %s, sent again when the plane asks for the request again): %w",
			req.RequestID, dir, err)
	}
	plane.DropUnsent(r.home, req.RequestID)
	for _, res := range results {
		fmt.Fprintf(r.stdout, "  %-4s %-13s %s  %d tokens  $%s\n", res.Scenario, res.Verdict, res.KOfN, res.Tokens, res.CostUSD)
	}
	fmt.Fprintf(r.stdout, "Request %s: pass list returned to the plane.\n", req.RequestID)
	return true, nil
}
