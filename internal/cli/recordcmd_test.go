// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	recCommit  = "917612aa3c4d5e6f7081920a1b2c3d4e5f607182"
	recScope   = "At commit 917612a the plane refused a batch with a negative sequence; one run, on app-dev, nothing more."
	recResult  = `{"format":"onedroid-test-result/1","verdict":"pass","duration_ms":4200,"checks":[{"name":"negative sequence refused","verdict":"held"},{"name":"answers 400","verdict":"held"}]}`
	recRerunOK = `{"format":"onedroid-test-result/1","verdict":"pass","duration_ms":3900,"checks":[{"name":"answers 400","verdict":"held"},{"name":"negative sequence refused","verdict":"held"}]}`
	recRerunNo = `{"format":"onedroid-test-result/1","verdict":"fail","duration_ms":3900,"checks":[{"name":"answers 400","verdict":"broken"},{"name":"negative sequence refused","verdict":"held"}]}`
)

func recCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(append([]string{"record"}, args...), nil, &out, &errb)
	return code, out.String(), errb.String()
}

// recInputs writes a scenario, an environment, a result and a log, and answers the record run arguments for them.
func recInputs(t *testing.T, extra ...string) []string {
	t.Helper()
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	d := t.TempDir()
	w := func(n, s string) string {
		p := filepath.Join(d, n)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	args := []string{"run", "--scenario", w("s-f17.yaml", "id: S-F17\nsteps: [post a batch with sequence -1]\n"), "--scenario-id", "S-F17",
		"--sut-repo", "github.com/example/service", "--commit", recCommit, "--env", w("app-dev.json", `{"name":"app-dev","namespace":"onedroid-enterprise-dev"}`+"\n"),
		"--env-name", "app-dev", "--result", w("result.json", recResult+"\n"), "--log", w("corr-7f3a.log", "corr-7f3a POST /agent-record/v1/batches 400\n"),
		"--scope", recScope, "--started", "2026-11-12T10:00:00Z", "--finished", "2026-11-12T10:00:05Z"}
	return append(args, extra...)
}

func decisions(t *testing.T, rows ...string) string {
	p := filepath.Join(t.TempDir(), "d.jsonl")
	os.WriteFile(p, []byte(strings.Join(rows, "\n")+"\n"), 0o600)
	return p
}

var allEvidenced = []string{
	`{"id":"C-001","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0,1,2],"counter":[]},"note":"scenario, sut and environment hash as recorded"}`,
	`{"id":"C-002","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0],"counter":[]},"note":"both named checks held"}`,
	`{"id":"C-003","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0],"counter":[]},"note":"the refusal check held at that commit"}`,
}

func recPart(t *testing.T, extra ...string) string {
	t.Helper()
	part := filepath.Join(t.TempDir(), "part")
	args := append(recInputs(t, extra...), "--out", part)
	if code, out, errs := recCLI(t, args...); code != 0 {
		t.Fatalf("record run: %d %s %s", code, out, errs)
	}
	return part
}

func readManifest(t *testing.T, b string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(b, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(raw, &m)
	return m
}

// namesNoStructuralFile: the manifest's files names content, never a structural file. signatures.json and
// allowed_signers grow with every signature and the manifest's own signature lands after the manifest is hashed, so a
// manifest naming them can never be witnessed or versioned.
// Every file in files is present with that sha256, so nothing it names is stale.
func namesNoStructuralFile(t *testing.T, b string) {
	t.Helper()
	files, _ := readManifest(t, b)["files"].(map[string]any)
	if len(files) == 0 {
		t.Fatalf("%s: the manifest's files is empty", b)
	}
	for _, s := range []string{"manifest.json", "signatures.json", "allowed_signers", "anchors.json", "CHECK.json", "CHECK.txt"} {
		if _, ok := files[s]; ok {
			t.Errorf("the manifest's files names %s", s)
		}
	}
	for f, sha := range files {
		raw, err := os.ReadFile(filepath.Join(b, filepath.FromSlash(f)))
		if err != nil {
			t.Errorf("files names %s: %v", f, err)
			continue
		}
		if got := sha256.Sum256(raw); hex.EncodeToString(got[:]) != sha {
			t.Errorf("files names %s with a stale sha256", f)
		}
	}
}

// Test-run profile (SPEC 13): a run part, a read witness with another key, the published folder; check.py
// (the edited 0.5 + section 13 one, ONEDROID_CHECK_PY) passes it.
func TestRecordReadRoundTrip(t *testing.T) {
	part := recPart(t, "--identity", "runner@example.com")
	code, out, errs := recCLI(t, "witness", "--part", part, "--method", "read")
	if code != 0 || !strings.Contains(out, "hash matches") || !strings.Contains(out, "negative sequence refused: held") {
		t.Fatalf("witness view: %d %s %s", code, out, errs)
	}
	k := sshKeyFor(t)
	if code, out, errs := recCLI(t, "witness", "--part", part, "--method", "read", "--name", "alice", "--decisions", decisions(t, allEvidenced...),
		"--key", k, "--identity", "alice@example.com"); code != 0 {
		t.Fatalf("witness: %d %s %s", code, out, errs)
	}
	outDir := t.TempDir()
	if code, out, errs := recCLI(t, "bundle", "--part", part, "--out", outDir); code != 0 {
		t.Fatalf("bundle: %d %s %s", code, out, errs)
	}
	b := onlyBundle(t, outDir)
	if !strings.HasPrefix(filepath.Base(b), "S-F17-917612a-") {
		t.Fatalf("folder name %s", b)
	}
	namesNoStructuralFile(t, b)
	m := readManifest(t, b)
	subj := m["subject"].(map[string]any)
	if m["taken_at"] != subj["finished_at"] || subj["kind"] != "test-run" || m["grading"].(map[string]any)["profile"] != "test-run" {
		t.Fatalf("manifest %v", m)
	}
	if m["evidence_locator"].(map[string]any)["held_by"] != "folder" {
		t.Fatalf("locator %v", m["evidence_locator"])
	}
	audit, _ := os.ReadFile(filepath.Join(b, "audit.jsonl"))
	if n := strings.Count(string(audit), "\n"); n != 3 || !strings.Contains(string(audit), `"kind":"other"`) {
		t.Fatalf("audit %s", audit)
	}
	for _, f := range []string{"sources/artefacts/result.json", "sources/artefacts/sut.json", "sources/artefacts/corr-7f3a.log", "audit.jsonl.sig", "witness/alice.jsonl.sig"} {
		if _, err := os.Stat(filepath.Join(b, f)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	if o := checkPy(t, b, 0); o != "" && !strings.Contains(o, "K13 PASS") {
		t.Fatalf("check.py: %s", o)
	}
}

// A re-run witness compares named checks and verdicts, never bytes; with no image digest it says it rebuilt the commit.
func TestRecordRerun(t *testing.T) {
	part := recPart(t, "--identity", "runner@example.com")
	rr := filepath.Join(t.TempDir(), "rerun-result.json")
	os.WriteFile(rr, []byte(recRerunOK), 0o600)
	k := sshKeyFor(t)
	code, out, errs := recCLI(t, "witness", "--part", part, "--method", "re-run", "--rerun-result", rr, "--name", "bob", "--model", "claude-haiku",
		"--decisions", decisions(t, allEvidenced...), "--key", k, "--identity", "bob@example.com")
	if code != 0 || !strings.Contains(out, "every named check agrees") {
		t.Fatalf("re-run witness: %d %s %s", code, out, errs)
	}
	w, _ := os.ReadFile(filepath.Join(part, "witness", "bob.jsonl"))
	if !strings.Contains(string(w), `"method":"re-run"`) || !strings.Contains(string(w), `"rerun_result":{"artefact":"rerun-result.json"`) ||
		!strings.Contains(string(w), "rebuilt commit "+recCommit) {
		t.Fatalf("header %s", w)
	}
	outDir := t.TempDir()
	if code, out, errs := recCLI(t, "bundle", "--part", part, "--out", outDir); code != 0 {
		t.Fatalf("bundle: %d %s %s", code, out, errs)
	}
	b := onlyBundle(t, outDir)
	if _, err := os.Stat(filepath.Join(b, "sources/rerun/bob/rerun-result.json")); err != nil {
		t.Fatal(err)
	}
	checkPy(t, b, 0)
}

// A re-run that disagrees on a named check contradicts C-002; the witness refuses an EVIDENCED C-002.
func TestRecordRerunDisagrees(t *testing.T) {
	part := recPart(t, "--identity", "runner@example.com")
	rr := filepath.Join(t.TempDir(), "rerun-result.json")
	os.WriteFile(rr, []byte(recRerunNo), 0o600)
	code, out, errs := recCLI(t, "witness", "--part", part, "--method", "re-run", "--rerun-result", rr, "--name", "bob", "--decisions", decisions(t, allEvidenced...))
	if code != 1 || !strings.Contains(errs, "C-002: the re-run disagrees") || !strings.Contains(out, "DISAGREES: answers 400: held in the run, broken in the re-run") {
		t.Fatalf("want refusal: %d %s %s", code, out, errs)
	}
	ok := []string{allEvidenced[0],
		`{"id":"C-002","verdict":"CONTRADICTED","confidence":"high","on":{"proofs":[],"counter":[0]},"note":"answers 400 broke on the re-run"}`,
		`{"id":"C-003","verdict":"NO EVIDENCE PUBLISHED","confidence":"low","on":{"proofs":[],"counter":[]},"note":"the run and the re-run disagree"}`}
	if code, out, errs := recCLI(t, "witness", "--part", part, "--method", "re-run", "--rerun-result", rr, "--name", "bob", "--decisions", decisions(t, ok...)); code != 0 {
		t.Fatalf("contradicted: %d %s %s", code, out, errs)
	}
}

// The mutant: one byte of the result changed where the witness fetched it: the hash check fails, and the witness
// can only decide the claims that name it CONTRADICTED. The same byte changed in the published folder fails check.py.
func TestRecordOneByteChanged(t *testing.T) {
	part := recPart(t, "--identity", "runner@example.com")
	fetched := t.TempDir()
	for _, n := range []string{"s-f17.yaml", "sut.json", "app-dev.json", "result.json", "corr-7f3a.log"} {
		b, _ := os.ReadFile(filepath.Join(part, "artefacts", n))
		if n == "result.json" {
			b = bytes.Replace(b, []byte(`"held"`), []byte(`"helD"`), 1)
		}
		os.WriteFile(filepath.Join(fetched, n), b, 0o600)
	}
	code, out, errs := recCLI(t, "witness", "--part", part, "--method", "read", "--fetched", fetched, "--name", "alice", "--decisions", decisions(t, allEvidenced...))
	if code != 1 || !strings.Contains(out, "result.json") || !strings.Contains(out, "BYTES DO NOT HASH") ||
		!strings.Contains(errs, "C-002: result.json does not hash") || !strings.Contains(errs, "C-003: result.json does not hash") {
		t.Fatalf("want the hash check to fail: %d %s %s", code, out, errs)
	}
	contra := []string{allEvidenced[0],
		`{"id":"C-002","verdict":"CONTRADICTED","confidence":"high","on":{"proofs":[],"counter":[0]},"note":"result.json fetched does not hash to the record"}`,
		`{"id":"C-003","verdict":"CONTRADICTED","confidence":"high","on":{"proofs":[],"counter":[0]},"note":"result.json fetched does not hash to the record"}`}
	k := sshKeyFor(t)
	if code, out, errs := recCLI(t, "witness", "--part", part, "--method", "read", "--fetched", fetched, "--name", "alice", "--decisions", decisions(t, contra...),
		"--key", k, "--identity", "alice@example.com"); code != 0 {
		t.Fatalf("contradicted: %d %s %s", code, out, errs)
	}
	outDir := t.TempDir()
	if code, out, errs := recCLI(t, "bundle", "--part", part, "--out", outDir); code != 0 {
		t.Fatalf("bundle: %d %s %s", code, out, errs)
	}
	b := onlyBundle(t, outDir)
	checkPy(t, b, 0) // the record is intact; it says the fetched copy was not
	p := filepath.Join(b, "sources/artefacts/result.json")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, bytes.Replace(raw, []byte(`"held"`), []byte(`"helD"`), 1), 0o644)
	if o := checkPy(t, b, 1); o != "" && !strings.Contains(o, "K2 FAIL") {
		t.Fatalf("one byte in the published result: %s", o)
	}
}

// The writer refuses, before any file is written, what the checker would fail.
func TestRecordRunRefuses(t *testing.T) {
	cases := map[string][]string{
		"must name the commit":     {"--scope", "At commit 1234567 the plane refused it.", "--identity", "r@example.com"},
		"after it finished":        {"--started", "2026-11-12T11:00:00Z", "--identity", "r@example.com"},
		"held_by \"cloud\"":        {"--held-by", "cloud", "--identity", "r@example.com"},
		"needs where":              {"--held-by", "fleet", "--identity", "r@example.com"},
		"say who stands behind":    {},
		"named check":              nil, // set below: a result without checks
		"one sentence on one line": {"--scope", "At commit 917612a\nit held.", "--identity", "r@example.com"},
	}
	for want, extra := range cases {
		t.Run(want, func(t *testing.T) {
			args := recInputs(t, extra...)
			if want == "named check" {
				bad := filepath.Join(t.TempDir(), "result.json")
				os.WriteFile(bad, []byte(`{"format":"onedroid-test-result/1","verdict":"pass","checks":[]}`), 0o600)
				for i := range args {
					if args[i] == "--result" {
						args[i+1] = bad
					}
				}
				args = append(args, "--identity", "r@example.com")
			}
			part := filepath.Join(t.TempDir(), "part")
			code, out, errs := recCLI(t, append(args, "--out", part)...)
			if code != 1 || !strings.Contains(errs, want) {
				t.Fatalf("want refusal %q: %d %s %s", want, code, out, errs)
			}
			if _, err := os.Stat(part); err == nil {
				t.Fatal("a refused run part was written")
			}
		})
	}
}

// VR-I11: the key that signed the run part never signs its witness.
func TestRecordWitnessIsNeverTheRunner(t *testing.T) {
	k := sshKeyFor(t)
	part := recPart(t, "--identity", "ci-fleet", "--key", k)
	code, out, errs := recCLI(t, "witness", "--part", part, "--method", "read", "--name", "ci", "--decisions", decisions(t, allEvidenced...), "--key", k, "--identity", "someone-else")
	if code != 1 || !strings.Contains(errs, "the witness is never the runner") {
		t.Fatalf("want refusal: %d %s %s", code, out, errs)
	}
}

// An unsigned run part is written and bundled, said everywhere, and K13 fails it by design (SPEC 13, Signing).
func TestRecordUnsignedFailsK13(t *testing.T) {
	part := recPart(t, "--allow-unsigned")
	k := sshKeyFor(t)
	if code, out, errs := recCLI(t, "witness", "--part", part, "--method", "read", "--name", "alice", "--decisions", decisions(t, allEvidenced...),
		"--key", k, "--identity", "alice@example.com"); code != 0 {
		t.Fatalf("witness: %d %s %s", code, out, errs)
	}
	outDir := t.TempDir()
	code, out, errs := recCLI(t, "bundle", "--part", part, "--out", outDir)
	if code != 0 || !strings.Contains(out, "UNSIGNED: a run record nobody stands behind") {
		t.Fatalf("bundle: %d %s %s", code, out, errs)
	}
	if o := checkPy(t, onlyBundle(t, outDir), 1); o != "" && !strings.Contains(o, "K13 FAIL") {
		t.Fatalf("check.py: %s", o)
	}
}

// Artefacts held by the plane are listed by hash only: the folder carries no bytes, and the checker cannot test them.
func TestRecordHeldElsewhere(t *testing.T) {
	part := recPart(t, "--identity", "runner@example.com", "--held-by", "fleet", "--where", "https://plane.example/runs/r-1", "--expires", "2027-11-12T00:00:00Z")
	k := sshKeyFor(t)
	if code, out, errs := recCLI(t, "witness", "--part", part, "--method", "read", "--name", "alice", "--decisions", decisions(t, allEvidenced...),
		"--key", k, "--identity", "alice@example.com"); code != 0 {
		t.Fatalf("witness: %d %s %s", code, out, errs)
	}
	outDir := t.TempDir()
	if code, out, errs := recCLI(t, "bundle", "--part", part, "--out", outDir); code != 0 || !strings.Contains(out, "held by fleet") {
		t.Fatalf("bundle: %d %s %s", code, out, errs)
	}
	b := onlyBundle(t, outDir)
	if _, err := os.Stat(filepath.Join(b, "sources", "artefacts")); err == nil {
		t.Fatal("artefacts held by the plane were published in the folder")
	}
	m := readManifest(t, b)
	loc := m["evidence_locator"].(map[string]any)
	if loc["held_by"] != "fleet" || loc["expires_at"] != "2027-11-12T00:00:00Z" {
		t.Fatalf("locator %v", loc)
	}
	if o := checkPy(t, b, 0); o != "" && !strings.Contains(o, "K5 WARN") {
		t.Fatalf("check.py: %s", o)
	}
}
