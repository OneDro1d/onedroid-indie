// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/plane"
	"github.com/OneDro1d/onedroid-indie/internal/runner"
	"github.com/OneDro1d/onedroid-indie/record"
	"github.com/OneDro1d/onedroid-indie/runset"
)

// runnerPlane is a minimal plane centre for the runner: enrol, settings with the centre key, hello,
// one queued request, the set, and the result and refusal doors.
type runnerPlane struct {
	mu        sync.Mutex
	centreKey string // what settings answers
	request   []byte // what runs/next answers once
	setRaw    []byte
	files     map[string][]byte
	runnerKey string
	results   map[string][]byte
	refusals  map[string]string
	setGets   int
	noResults bool                       // a result is answered 503 and not kept
	keepBytes bool                       // what settings answers for keep_bytes
	chunks    map[string][]byte          // chunks PUT, by sha256
	bundles   map[string]json.RawMessage // the bundle named on each result
	records   map[string]json.RawMessage // the run records sent with each result (SPEC 13)
	srv       *httptest.Server
}

func newRunnerPlane(t *testing.T, centre runset.Signer) *runnerPlane {
	p := &runnerPlane{centreKey: centre.Public(), results: map[string][]byte{}, refusals: map[string]string{},
		chunks: map[string][]byte{}, bundles: map[string]json.RawMessage{}}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		p.mu.Lock()
		defer p.mu.Unlock()
		path := strings.TrimPrefix(r.URL.Path, "/agent-record/v1/")
		if path != "enrol" && r.Header.Get("Authorization") != "Bearer "+testCred {
			w.WriteHeader(401)
			return
		}
		switch {
		case path == "enrol":
			var req map[string]string
			json.Unmarshal(body, &req)
			json.NewEncoder(w).Encode(map[string]any{"credential": testCred, "org_id": "org_a", "team_id": "team-7",
				"environment_id": "env-7", "user_id": "user-7", "machine_id": req["machine_id"]})
		case path == "settings":
			json.NewEncoder(w).Encode(map[string]any{"recording_enabled": true, "centre_public_key": p.centreKey, "keep_bytes": p.keepBytes})
		case strings.HasPrefix(path, "chunks/") && r.Method == http.MethodPut:
			sum := sha256.Sum256(body)
			if hex.EncodeToString(sum[:]) != strings.TrimPrefix(path, "chunks/") || len(body) > record.MaxChunkBytes {
				w.WriteHeader(400)
				return
			}
			p.chunks[strings.TrimPrefix(path, "chunks/")] = body
			w.WriteHeader(204)
		case path == "runner/hello":
			var v map[string]string
			json.Unmarshal(body, &v)
			p.runnerKey = v["public_key"]
			w.Write([]byte(`{"status":"ok"}`))
		case path == "runs/next":
			if p.request == nil {
				w.WriteHeader(204)
				return
			}
			json.NewEncoder(w).Encode(map[string]json.RawMessage{"request": p.request})
			p.request = nil
		case strings.HasPrefix(path, "sets/"):
			p.setGets++
			var fs []map[string]string
			for n, b := range p.files {
				fs = append(fs, map[string]string{"name": n, "body_base64": base64.StdEncoding.EncodeToString(b)})
			}
			json.NewEncoder(w).Encode(map[string]any{"set": json.RawMessage(p.setRaw), "files": fs})
		case strings.HasSuffix(path, "/result") && p.noResults:
			w.WriteHeader(503)
		case strings.HasSuffix(path, "/result"):
			var v struct {
				PassList   json.RawMessage `json:"pass_list"`
				Bundle     json.RawMessage `json:"bundle"`
				RunRecords json.RawMessage `json:"run_records"`
			}
			json.Unmarshal(body, &v)
			id := strings.TrimSuffix(strings.TrimPrefix(path, "runs/"), "/result")
			p.results[id] = v.PassList
			if p.records == nil {
				p.records = map[string]json.RawMessage{}
			}
			p.records[id] = v.RunRecords
			if len(v.Bundle) > 0 {
				p.bundles[id] = v.Bundle
			}
			w.Write([]byte(`{"status":"ok"}`))
		case strings.HasSuffix(path, "/refusal"):
			var v map[string]string
			json.Unmarshal(body, &v)
			p.refusals[strings.TrimSuffix(strings.TrimPrefix(path, "runs/"), "/refusal")] = v["reason"]
			w.Write([]byte(`{"status":"ok"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func seed(b byte) runset.Signer {
	k, _ := runset.ParseSeed(bytes.Repeat([]byte{b}, 32))
	return k
}

// fakePack spends no tokens: every scenario passes every run.
func fakePack(t *testing.T) *[]string {
	var ran []string
	old := runPack
	runPack = func(_ context.Context, _ runner.Agent, files map[string][]byte, order []string, opt runner.PackOptions) ([]passlist.Result, error) {
		var out []passlist.Result
		for _, n := range order {
			ran = append(ran, n)
			if opt.Collect != nil {
				// each run hands over its kit store, as runner.RunPack does before removing the run's directory
				for i := 1; i <= opt.Runs; i++ {
					h := t.TempDir()
					os.MkdirAll(filepath.Join(h, "sessions"), 0o700)
					os.WriteFile(filepath.Join(h, "sessions", "s-"+strings.TrimSuffix(n, ".md")+".jsonl"), []byte(`{"kind":"session_start"}`+"\n"), 0o600)
					opt.Collect(strings.TrimSuffix(n, ".md"), i, runner.RunResult{Home: h})
				}
			}
			out = append(out, passlist.Result{Scenario: strings.TrimSuffix(n, ".md"), Version: "v", Verdict: passlist.Pass,
				Runs: opt.Runs, Passed: opt.Runs, KOfN: passlist.KOfN(opt.Runs, opt.Runs), Tokens: 10, CostUSD: "0.001", Label: passlist.Label})
		}
		return out, nil
	}
	t.Cleanup(func() { runPack = old })
	return &ran
}

// setup connects a fresh home to p and queues a request signed by signer for runner (empty: this machine).
func setup(t *testing.T, p *runnerPlane, centre, signer runset.Signer, runnerID string, tamper bool) (home, machine string) {
	home = filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	var out, errb bytes.Buffer
	if code := run([]string{"connect", p.srv.URL, "odenr_ok"}, nil, &out, &errb); code != 0 {
		t.Fatalf("connect: %d %s", code, errb.String())
	}
	k, _, err := passlist.LoadOrCreateKey(home)
	if err != nil {
		t.Fatal(err)
	}
	if runnerID == "" {
		runnerID = k.MachineID
	}
	files := []runset.File{{Name: "B1.md", Body: []byte("# one\n")}, {Name: "B2.md", Body: []byte("# two\n")}}
	s, err := runset.NewSet("org_a", "basic", "3", files, runset.Envelope{}, runset.SUT{}, "u1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p.setRaw, err = runset.SignSet(s, centre)
	if err != nil {
		t.Fatal(err)
	}
	p.files = map[string][]byte{"B1.md": []byte("# one\n"), "B2.md": []byte("# two\n")}
	if tamper {
		p.files["B2.md"] = []byte("# tw0\n")
	}
	d, _ := runset.Digest(runset.SetFormat, p.setRaw)
	p.request, err = runset.SignRequest(runset.Request{RequestID: "req_1", OrgID: "org_a", SetID: "basic", SetVersion: "3",
		SetDigest: d, SUT: runset.SUT{Repository: "github.com/example/service", Commit: "c5a8f9f"}, Kind: runset.KindBaseline,
		Runs: 2, RequestedBy: "u1", RunnerID: runnerID, RequestedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}, signer)
	if err != nil {
		t.Fatal(err)
	}
	return home, k.MachineID
}

func runnerOnce(t *testing.T) (int, string, string) {
	var out, errb bytes.Buffer
	code := run([]string{"runner", "--once", "--claude", filepath.Join(t.TempDir(), "no-claude")}, nil, &out, &errb)
	return code, out.String(), errb.String()
}

func TestRunnerRunsASignedRequest(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	ran := fakePack(t)
	home, machine := setup(t, p, centre, centre, "", false)
	code, out, errs := runnerOnce(t)
	if code != 0 {
		t.Fatalf("runner: %d\n%s\n%s", code, out, errs)
	}
	if strings.Join(*ran, ",") != "B1.md,B2.md" {
		t.Fatalf("ran %v", *ran)
	}
	pl, ok := p.results["req_1"]
	if !ok {
		t.Fatalf("no result posted: %s", out)
	}
	got := runset.CheckPassList(pl, p.runnerKey)
	d, _ := runset.Digest(runset.SetFormat, p.setRaw)
	if !got.OK || got.MachineID != machine || got.PackID != "basic" || got.PackVersion != "3" || got.PackSHA256 != d || got.Passed != 2 ||
		got.RequestID != "req_1" {
		t.Fatalf("pass list: %+v", got)
	}
	if k, ok := plane.PinnedCentreKey(home); !ok || k != centre.Public() {
		t.Fatalf("centre key not pinned: %q", k)
	}
	// the local copy is byte for byte what the plane received, so the plane's pass_list_sha256 is the file's sha256
	// (a JSON body compacts an indented list on the wire: the second machine's run_71452ae1a38fa4a4 showed two hashes)
	if local, err := os.ReadFile(filepath.Join(plane.Dir(home), "runs", "req_1.passlist.json")); err != nil {
		t.Errorf("no local copy of the pass list: %v", err)
	} else if runset.SHA256(local) != runset.SHA256(pl) {
		t.Errorf("the local copy hashes %s, the plane's bytes %s:\nlocal %q\nplane %q", runset.SHA256(local), runset.SHA256(pl), local, pl)
	}
	// nothing more queued
	code, out, _ = runnerOnce(t)
	if code != 0 || !strings.Contains(out, "No run request") {
		t.Errorf("second pull: %d %s", code, out)
	}
}

// queue has p hand out raw once more.
func (p *runnerPlane) queue(raw []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.request = raw
}

func TestRunnerRunsARequestOnce(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	ran := fakePack(t)
	home, _ := setup(t, p, centre, centre, "", false)
	raw := p.request
	if code, out, errs := runnerOnce(t); code != 0 || len(*ran) != 2 {
		t.Fatalf("first: %d ran %v\n%s\n%s", code, *ran, out, errs)
	}
	first := p.results["req_1"]
	again := func(when string) {
		t.Helper()
		p.queue(raw)
		delete(p.refusals, "req_1")
		if code, out, errs := runnerOnce(t); code != 0 || !strings.Contains(out, "Refused request req_1") {
			t.Fatalf("%s: %d\n%s\n%s", when, code, out, errs)
		}
		if len(*ran) != 2 || !bytes.Equal(p.results["req_1"], first) {
			t.Fatalf("%s: it ran again: %v", when, *ran)
		}
		if !strings.Contains(p.refusals["req_1"], "a request runs once") {
			t.Fatalf("%s: refusal %q", when, p.refusals["req_1"])
		}
	}
	again("the same request again")
	var out, errb bytes.Buffer
	if code := run([]string{"disconnect"}, nil, &out, &errb); code != 0 {
		t.Fatalf("disconnect: %s", errb.String())
	}
	if code := run([]string{"connect", p.srv.URL, "odenr_ok"}, nil, &out, &errb); code != 0 {
		t.Fatalf("connect: %s", errb.String())
	}
	again("after a disconnect and a new connect")
	// a mark that cannot be read still counts
	marks, _ := filepath.Glob(filepath.Join(home, "runs-taken", "*.json"))
	if len(marks) != 1 {
		t.Fatalf("marks: %v", marks)
	}
	if err := os.WriteFile(marks[0], nil, 0o600); err != nil {
		t.Fatal(err)
	}
	again("with a damaged mark")
}

func TestRunnerSendsALostResultAgain(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	ran := fakePack(t)
	home, _ := setup(t, p, centre, centre, "", false)
	raw := p.request
	kept := filepath.Join(plane.Dir(home), "runs", "req_1.unsent.json")
	p.noResults = true
	for i := 0; i < 2; i++ {
		p.queue(raw)
		if code, _, errs := runnerOnce(t); code != 1 || !strings.Contains(errs, "did not take") {
			t.Fatalf("round %d with a plane that is down: %d %s", i, code, errs)
		}
		if _, err := os.Stat(kept); err != nil || len(*ran) != 2 || len(p.refusals) != 0 {
			t.Fatalf("round %d: kept %v, ran %v, refusals %v", i, err, *ran, p.refusals)
		}
	}
	p.noResults = false
	p.queue(raw)
	if code, out, errs := runnerOnce(t); code != 0 || !strings.Contains(out, "sent again, nothing was run") {
		t.Fatalf("again: %d\n%s\n%s", code, out, errs)
	}
	got := runset.CheckPassList(p.results["req_1"], p.runnerKey)
	if len(*ran) != 2 || !got.OK || got.RequestID != "req_1" || len(p.records["req_1"]) < 3 {
		t.Fatalf("ran %v, result %+v, records %s", *ran, got, p.records["req_1"])
	}
	if _, err := os.Stat(kept); !os.IsNotExist(err) {
		t.Fatalf("the sent result is still kept: %v", err)
	}
}

func TestRunnerKeepsNoSentResult(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	fakePack(t)
	home, _ := setup(t, p, centre, centre, "", false)
	if code, out, errs := runnerOnce(t); code != 0 {
		t.Fatalf("runner: %d\n%s\n%s", code, out, errs)
	}
	if left, _ := filepath.Glob(filepath.Join(plane.Dir(home), "runs", "*.unsent.json")); len(left) != 0 {
		t.Fatalf("still kept: %v", left)
	}
}

// A link where the runner keeps its copies: nothing is written behind it, and the plane still gets the result.
func TestRunnerWritesNoCopyBehindALink(t *testing.T) {
	for name, c := range map[string]struct {
		at   string // the link, below plane/
		gone bool   // it points to nothing
	}{
		"the runs folder":             {at: "runs"},
		"a run's records":             {at: "runs/req_1.records"},
		"a run's records, to nothing": {at: "runs/req_1.records", gone: true},
		"one record":                  {at: "runs/req_1.records/B1"},
		"one record, to nothing":      {at: "runs/req_1.records/B1", gone: true},
	} {
		t.Run(name, func(t *testing.T) {
			centre := seed(1)
			p := newRunnerPlane(t, centre)
			fakePack(t)
			home, _ := setup(t, p, centre, centre, "", false)
			out, link := t.TempDir(), filepath.Join(plane.Dir(home), filepath.FromSlash(c.at))
			target := out
			if c.gone {
				target = filepath.Join(out, "nothing")
			}
			if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, link); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			code, said, errs := runnerOnce(t)
			if code != 0 || len(p.results["req_1"]) == 0 {
				t.Fatalf("runner: %d\n%s\n%s", code, said, errs)
			}
			if left, _ := os.ReadDir(out); len(left) != 0 {
				t.Errorf("written behind the link: %v", left)
			}
			if !strings.Contains(said, "B1: the run record could not be kept on this machine") {
				t.Errorf("it does not say that the record was not kept:\n%s", said)
			}
			_, err := os.Stat(filepath.Join(plane.Dir(home), "runs", "req_1.passlist.json"))
			if kept := err == nil; kept != (c.at != "runs") {
				t.Errorf("the pass list beside it was kept: %v", kept)
			}
		})
	}
}

// A records folder that others may enter is closed before a record is written into it.
func TestRunnerClosesTheFolderOfARunsRecords(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits")
	}
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	fakePack(t)
	home, _ := setup(t, p, centre, centre, "", false)
	dir := filepath.Join(plane.Dir(home), "runs", "req_1.records")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if code, said, errs := runnerOnce(t); code != 0 {
		t.Fatalf("runner: %d\n%s\n%s", code, said, errs)
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("the folder is %v after the run", fi.Mode().Perm())
	}
	if kept, _ := os.ReadDir(filepath.Join(dir, "B1")); len(kept) == 0 {
		t.Error("no record was kept in it")
	}
}

// Connected, but the connection cannot be used: the runner says why, not that there is no connection.
func TestRunnerSaysWhyTheConnectionCannotBeUsed(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	ran := fakePack(t)
	home, _ := setup(t, p, centre, centre, "", false)
	moved := filepath.Join(t.TempDir(), "plane")
	if err := os.Rename(plane.Dir(home), moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, plane.Dir(home)); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	code, _, errs := runnerOnce(t)
	if code != 1 || len(*ran) != 0 {
		t.Fatalf("runner: %d, ran %v", code, *ran)
	}
	if !strings.Contains(errs, plane.Dir(home)+" is not a folder of its own") || strings.Contains(errs, "not connected") {
		t.Errorf("it does not name the link: %s", errs)
	}
	t.Setenv("VALOR_HOME", t.TempDir())
	if code, _, errs := runnerOnce(t); code != 1 || !strings.Contains(errs, plane.ErrNotConnected.Error()) {
		t.Errorf("without a connection: %d %s", code, errs)
	}
}

func TestRunnerRunsNothingItCannotMark(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	ran := fakePack(t)
	home, _ := setup(t, p, centre, centre, "", false)
	if err := os.WriteFile(filepath.Join(home, "runs-taken"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errs := runnerOnce(t)
	if code != 1 || len(*ran) != 0 || !strings.Contains(errs, "not run") {
		t.Fatalf("%d, ran %v: %s", code, *ran, errs)
	}
}

func TestRunnerRefusesAnotherOrganisation(t *testing.T) {
	for _, org := range []string{"org_other", ""} { // the organisation this machine is connected to
		centre := seed(1)
		p := newRunnerPlane(t, centre)
		ran := fakePack(t)
		home, _ := setup(t, p, centre, centre, "", false)
		conn := filepath.Join(plane.Dir(home), "connection.json")
		b, err := os.ReadFile(conn)
		if err != nil || !bytes.Contains(b, []byte(`"org_a"`)) {
			t.Fatalf("connection.json: %v %s", err, b)
		}
		if err := os.WriteFile(conn, bytes.Replace(b, []byte(`"org_a"`), []byte(`"`+org+`"`), 1), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, out, errs := runnerOnce(t); code != 0 {
			t.Fatalf("runner: %d\n%s\n%s", code, out, errs)
		}
		if len(*ran) != 0 || p.setGets != 0 || !strings.Contains(p.refusals["req_1"], "it is of organisation org_a") {
			t.Fatalf("connected to %q: ran %v, set asked %d times, refusal %q", org, *ran, p.setGets, p.refusals["req_1"])
		}
	}
}

func TestRunnerPrintsARefusedRequestPlainly(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	fakePack(t)
	home, _ := setup(t, p, centre, centre, "", false)
	esc := "\x1b]0;title\x07\x1b[2J\u202e"
	id, _ := json.Marshal("req" + esc)
	field, _ := json.Marshal("field" + esc)
	for name, raw := range map[string][]byte{
		"an id with control characters":    bytes.Replace(p.request, []byte(`"req_1"`), id, 1),
		"a field with control characters":  bytes.Replace(p.request, []byte(`{`), append(append([]byte(`{`), field...), []byte(`:1,`)...), 1),
		"a signer with control characters": bytes.Replace(p.request, []byte(`"signer":"`), []byte(`"signer":"\u001b[2J`), 1),
	} {
		p.queue(raw)
		code, out, errs := runnerOnce(t)
		if code != 0 || !strings.Contains(out, "Refused request ") {
			t.Fatalf("%s: %d %q %q", name, code, out, errs)
		}
		if strings.ContainsAny(out+errs, "\x1b\x07\u202e") {
			t.Errorf("%s reached the terminal: %q", name, out+errs)
		}
	}
	b, err := os.ReadFile(filepath.Join(plane.Dir(home), "runner-refusals.jsonl"))
	if err != nil || strings.Count(string(b), "\n") != 3 || strings.Contains(string(b), "u001b") {
		t.Errorf("the refusal log: %v %s", err, b)
	}
}

func TestRunnerRefuses(t *testing.T) {
	for _, tc := range []struct {
		name    string
		signer  runset.Signer
		runner  string
		tamper  bool
		swapSet bool
		want    string
	}{
		{"signed by another key (VR-F21)", seed(9), "", false, false, "not signed by this runner's centre"},
		{"addressed to another runner", seed(1), "m-someone-else", false, false, "addressed to runner m-someone-else"},
		{"a file changed after signing", seed(1), "", true, false, "do not match the signed set"},
		{"the plane serves another signed set than the request pins", seed(1), "", false, true, "is not the one the request pins"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			centre := seed(1)
			p := newRunnerPlane(t, centre)
			ran := fakePack(t)
			home, _ := setup(t, p, centre, tc.signer, tc.runner, tc.tamper)
			if tc.swapSet {
				files := []runset.File{{Name: "B1.md", Body: []byte("# one\n")}, {Name: "B2.md", Body: []byte("# two\n")}}
				s, _ := runset.NewSet("org_a", "basic", "4", files, runset.Envelope{}, runset.SUT{}, "u1", time.Now())
				p.setRaw, _ = runset.SignSet(s, centre)
			}
			code, out, errs := runnerOnce(t)
			if code != 0 {
				t.Fatalf("runner: %d\n%s\n%s", code, out, errs)
			}
			if len(*ran) != 0 || len(p.results) != 0 {
				t.Fatalf("acted on a refused request: ran %v, results %d", *ran, len(p.results))
			}
			if !strings.Contains(p.refusals["req_1"], tc.want) {
				t.Fatalf("refusal reported: %q, want %q", p.refusals["req_1"], tc.want)
			}
			b, err := os.ReadFile(filepath.Join(plane.Dir(home), "runner-refusals.jsonl"))
			if err != nil || !strings.Contains(string(b), tc.want) || !strings.Contains(string(b), `"reported":true`) {
				t.Fatalf("local refusal log: %v %s", err, b)
			}
			if !tc.tamper && !tc.swapSet && p.setGets != 0 {
				t.Errorf("fetched the set for a request it refused (%d)", p.setGets)
			}
		})
	}
}

func TestRunnerRefusesAChangedCentreKey(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	ran := fakePack(t)
	setup(t, p, centre, centre, "", false)
	if code, out, errs := runnerOnce(t); code != 0 {
		t.Fatalf("first run: %d %s %s", code, out, errs)
	}
	// The plane now presents another key, and queues a request signed with it.
	other := seed(2)
	p.mu.Lock()
	p.centreKey = other.Public()
	p.mu.Unlock()
	*ran = nil
	code, _, errs := runnerOnce(t)
	if code != 1 || !strings.Contains(errs, "not the one this machine pinned") || len(*ran) != 0 {
		t.Fatalf("a changed centre key: %d %q, ran %v", code, errs, *ran)
	}
}

func TestConnectPinsTheEnrolAnswersCentreKey(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	// an enrol answer naming the key: pinned at once; a re-connect replaces the pin.
	p.srv.Config.Handler = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/agent-record/v1/enrol" {
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]any{"credential": testCred, "org_id": "org_a", "machine_id": "m",
					"centre_public_key": p.centreKey})
				return
			}
			next.ServeHTTP(w, r)
		})
	}(p.srv.Config.Handler)
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	var out, errb bytes.Buffer
	if code := run([]string{"connect", p.srv.URL, "odenr_ok"}, nil, &out, &errb); code != 0 {
		t.Fatalf("connect: %s", errb.String())
	}
	if k, ok := plane.PinnedCentreKey(home); !ok || k != centre.Public() {
		t.Fatalf("pinned %q", k)
	}
	p.mu.Lock()
	p.centreKey = seed(2).Public()
	p.mu.Unlock()
	if code := run([]string{"connect", p.srv.URL, "odenr_ok"}, nil, &out, &errb); code != 0 {
		t.Fatalf("re-connect: %s", errb.String())
	}
	if k, _ := plane.PinnedCentreKey(home); k != seed(2).Public() {
		t.Fatalf("a re-connect kept the old pin %q", k)
	}
}
