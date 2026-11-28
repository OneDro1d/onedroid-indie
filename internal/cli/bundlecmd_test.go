// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
)

type ed25519PublicKey = ed25519.PublicKey

func bundleRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(append([]string{"claims", "bundle"}, args...), nil, &out, &errb)
	return code, out.String(), errb.String()
}

// signedWitness makes the witness: two evidenced… here one evidenced, one no evidence, one contradicted,
// signed by alice's own key.
func signedWitness(t *testing.T, dir string) {
	t.Helper()
	k := sshKeyFor(t)
	if code, out, errs := witnessRun(t, "", "--dir", dir, "--name", "alice", "--decisions", signedDecisions(t), "--key", k, "--identity", "alice@example.com"); code != 0 {
		t.Fatalf("witness: %d %s %s", code, out, errs)
	}
}

func onlyBundle(t *testing.T, out string) string {
	t.Helper()
	ds, _ := filepath.Glob(filepath.Join(out, "*"))
	if len(ds) != 1 {
		t.Fatalf("bundle folders %v", ds)
	}
	return ds[0]
}

// The bundle's audit.jsonl is the block byte for byte, the witness file is signed with another key than the
// auditor's, the score is computed from the verdicts, and the format's checker exits 0 (run when ONEDROID_CHECK_PY
// names check.py 0.5: the checker belongs to the format, not to the kit).
func TestBundleRoundTrip(t *testing.T) {
	home, dir := witnessSetup(t)
	signedWitness(t, dir)
	outDir := t.TempDir()
	code, out, errs := bundleRun(t, "--dir", dir, "--out", outDir, "--identity", "dev@example.com")
	if code != 0 {
		t.Fatalf("%d %s\n%s", code, out, errs)
	}
	b := onlyBundle(t, outDir)
	audit, _ := os.ReadFile(filepath.Join(b, "audit.jsonl"))
	if string(audit) != witnessBlock {
		t.Fatalf("audit.jsonl is not the block byte for byte:\n%s", audit)
	}
	var m map[string]any
	mb, _ := os.ReadFile(filepath.Join(b, "manifest.json"))
	if err := json.Unmarshal(mb, &m); err != nil {
		t.Fatal(err)
	}
	if m["format"] != claimrecord.Format || m["grading"].(map[string]any)["profile"] != claimrecord.Profile {
		t.Fatalf("format/profile: %v %v", m["format"], m["grading"])
	}
	c := m["counts"].(map[string]any)
	s := m["score"].(map[string]any)
	// 1 evidenced, 1 contradicted (high), 1 no evidence of 3: 33% backed (band D from 25), 33% contradicted (caps at D)
	if c["evidenced"] != 1.0 || c["contradicted"] != 1.0 || c["no_evidence"] != 1.0 || s["coverage_pct"] != 33.0 || s["band"] != "D" {
		t.Fatalf("counts %v score %v", c, s)
	}
	for _, f := range []string{"audit.jsonl.sig", "witness/alice.jsonl", "witness/alice.jsonl.sig", "claims.jsonl", "page.txt",
		"sources/files/hello.txt", "sources/files/bye.txt", "signatures.json", "allowed_signers", "anchors.json"} {
		if _, err := os.Stat(filepath.Join(b, f)); err != nil {
			t.Errorf("no %s in the bundle", f)
		}
	}
	if _, err := os.Stat(filepath.Join(b, "sessions")); err == nil {
		t.Errorf("the session record was published without --with-record")
	}
	namesNoStructuralFile(t, b)
	// the witness file is the witness step's, unchanged
	wd, _ := filepath.Glob(filepath.Join(home, "witness", "*"))
	src, _ := os.ReadFile(filepath.Join(wd[0], "alice.jsonl"))
	got, _ := os.ReadFile(filepath.Join(b, "witness", "alice.jsonl"))
	if !bytes.Equal(src, got) {
		t.Fatalf("the witness file changed on the way into the bundle")
	}
	// the auditor's signature verifies with ssh-keygen alone, over the format's line, by the machine's key
	k, _, _ := passlist.LoadOrCreateKey(home)
	sum := sha256.Sum256(audit)
	line := "claims-snapshot/0.4 auditor audit.jsonl sha256:" + hex.EncodeToString(sum[:])
	cmd := exec.Command("ssh-keygen", "-Y", "verify", "-f", filepath.Join(b, "allowed_signers"), "-I", "dev@example.com", "-n", "claims-snapshot",
		"-s", filepath.Join(b, "audit.jsonl.sig"))
	cmd.Stdin = strings.NewReader(line)
	if o, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("auditor signature: %v %s", err, o)
	}
	as, _ := os.ReadFile(filepath.Join(b, "allowed_signers"))
	if !strings.Contains(string(as), "alice@example.com") || strings.Count(string(as), "\n") != 2 {
		t.Fatalf("allowed_signers:\n%s", as)
	}
	_ = k
	// the notes say what a reader cannot check from the folder
	if !strings.Contains(out, "untestable (hand it in with --output FILE)") {
		t.Errorf("no note for the command pointer's output:\n%s", out)
	}
	// a bundle is never rewritten
	if code, _, errs := bundleRun(t, "--dir", dir, "--out", outDir, "--identity", "dev@example.com"); code != 1 || !strings.Contains(errs, "never rewritten") {
		t.Fatalf("second bundle: %d %s", code, errs)
	}
	checkPy(t, b, 0)
	if keep := os.Getenv("ONEDROID_BUNDLE_KEEP"); keep != "" {
		os.CopyFS(filepath.Join(keep, filepath.Base(b)), os.DirFS(b))
	}
}

// checkPy runs the format's checker on a bundle when ONEDROID_CHECK_PY names it.
func checkPy(t *testing.T, b string, want int) string {
	t.Helper()
	py := os.Getenv("ONEDROID_CHECK_PY")
	if py == "" {
		t.Log("ONEDROID_CHECK_PY not set: check.py not run")
		return ""
	}
	out, err := exec.Command("python3", "-I", py, b).CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if code != want {
		t.Fatalf("check.py exit %d, want %d:\n%s", code, want, out)
	}
	if keep := os.Getenv("ONEDROID_BUNDLE_KEEP"); keep != "" {
		os.WriteFile(filepath.Join(keep, filepath.Base(b)+".check.txt"), out, 0o644)
	}
	return string(out)
}

// copyDir copies a bundle folder for a mutant.
func copyDir(t *testing.T, src string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), filepath.Base(src))
	filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		rel, _ := filepath.Rel(src, p)
		if fi.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, _ := os.ReadFile(p)
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	return dst
}

// A mutated bundle fails a named check. Each mutant changes one thing of the good bundle; the checker must
// exit 1 and name the check (the id and its FAIL line), never by an exit code alone.
func TestBundleMutantsFailNamedChecks(t *testing.T) {
	if os.Getenv("ONEDROID_CHECK_PY") == "" {
		t.Skip("ONEDROID_CHECK_PY not set: the mutants need the format's checker")
	}
	home, dir := witnessSetup(t)
	signedWitness(t, dir)
	outDir := t.TempDir()
	if code, out, errs := bundleRun(t, "--dir", dir, "--out", outDir, "--identity", "dev@example.com"); code != 0 {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	good := onlyBundle(t, outDir)
	edit := func(b, f string, from, to string) {
		t.Helper()
		raw, _ := os.ReadFile(filepath.Join(b, f))
		if !bytes.Contains(raw, []byte(from)) {
			t.Fatalf("%s holds no %q", f, from)
		}
		os.WriteFile(filepath.Join(b, f), bytes.Replace(raw, []byte(from), []byte(to), 1), 0o644)
	}
	k, _, _ := passlist.LoadOrCreateKey(home)
	cases := []struct {
		name  string
		mut   func(b string)
		wants []string
	}{
		{"one byte of audit.jsonl", func(b string) { edit(b, "audit.jsonl", "hello.txt holds hi", "hello.txt holds ho") },
			[]string{"K11 FAIL", "K13 FAIL"}},
		{"one verdict of the witness file", func(b string) {
			edit(b, "witness/alice.jsonl", `"verdict":"NO EVIDENCE PUBLISHED"`, `"verdict":"WITHDRAWN"`)
		}, []string{"K11 FAIL", "K12 FAIL", "K13 FAIL"}},
		{"a witness file that is not JSON lines", func(b string) {
			edit(b, "witness/alice.jsonl", `"verdict":"NO EVIDENCE PUBLISHED"`, `"verdict":"NO EVIDENCE PUBLISHED","x":"`)
		}, []string{"K11 FAIL", "unreadable"}},
		{"one verdict flipped and re-merged", func(b string) {
			edit(b, "claims.jsonl", `"verdict": "NO EVIDENCE PUBLISHED"`, `"verdict": "WITHDRAWN"`)
		}, []string{"K2 FAIL", "K12 FAIL"}},
		{"one evidence pointer", func(b string) {
			edit(b, "audit.jsonl", `"line":1}]}`+"\n"+`{"id":"C-002"`, `"line":9}]}`+"\n"+`{"id":"C-002"`)
		},
			[]string{"K11 FAIL", "K13 FAIL"}},
		{"the witness key replaced by the auditor's", func(b string) {
			// re-sign alice's line with the machine's enrolled key, and list that key for alice: VR-I11
			wf, _ := os.ReadFile(filepath.Join(b, "witness", "alice.jsonl"))
			audit, _ := os.ReadFile(filepath.Join(b, "audit.jsonl"))
			ws, as := sha256.Sum256(wf), sha256.Sum256(audit)
			line := claimrecord.SignedLine("witness", "witness/alice.jsonl", hex.EncodeToString(ws[:]), hex.EncodeToString(as[:]))
			os.WriteFile(filepath.Join(b, "witness", "alice.jsonl.sig"), claimrecord.SignSSH(k.Private(), claimrecord.Namespace, []byte(line)), 0o644)
			allowed, _ := os.ReadFile(filepath.Join(b, "allowed_signers"))
			var keep []string
			for _, l := range strings.Split(strings.TrimSpace(string(allowed)), "\n") {
				if !strings.HasPrefix(l, "alice@example.com ") {
					keep = append(keep, l)
				}
			}
			pub := k.Private().Public()
			keep = append(keep, strings.TrimSpace(claimrecord.AllowedSignersLine("alice@example.com", pub.(ed25519PublicKey))))
			os.WriteFile(filepath.Join(b, "allowed_signers"), []byte(strings.Join(keep, "\n")+"\n"), 0o644)
		}, []string{"K13 FAIL", "the witness is never the auditor"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := copyDir(t, good)
			c.mut(b)
			out := checkPy(t, b, 1)
			for _, w := range c.wants {
				if !strings.Contains(out, w) {
					t.Errorf("no %q in:\n%s", w, out)
				}
			}
		})
	}
}

func TestBundleOutputAndRecordMakePointersCheckable(t *testing.T) {
	_, dir := witnessSetup(t)
	signedWitness(t, dir)
	// C-002's pointer names this sha256; no file has it: the bundle refuses an output no pointer names
	other := filepath.Join(t.TempDir(), "out.txt")
	os.WriteFile(other, []byte("ok\n"), 0o600)
	outDir := t.TempDir()
	if code, _, errs := bundleRun(t, "--dir", dir, "--out", outDir, "--output", other); code != 1 || !strings.Contains(errs, "is named by no command or test pointer") {
		t.Fatalf("a stray output: %d %s", code, errs)
	}
	code, out, errs := bundleRun(t, "--dir", dir, "--out", outDir, "--with-record")
	if code != 0 {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	b := onlyBundle(t, outDir)
	ss, _ := filepath.Glob(filepath.Join(b, "sessions", "*.jsonl"))
	if len(ss) != 1 {
		t.Fatalf("record not published: %v", ss)
	}
	rec, _ := os.ReadFile(ss[0])
	var m struct {
		Grading struct {
			Sessions []map[string]any `json:"sessions"`
		} `json:"grading"`
	}
	mb, _ := os.ReadFile(filepath.Join(b, "manifest.json"))
	json.Unmarshal(mb, &m)
	sum := sha256.Sum256(rec)
	if len(m.Grading.Sessions) != 1 || m.Grading.Sessions[0]["record_sha256"] != hex.EncodeToString(sum[:]) || m.Grading.Sessions[0]["file"] == nil {
		t.Fatalf("sessions %v", m.Grading.Sessions)
	}
	// the record ends at the turn end: its last line is the Stop entry the block belongs to
	lines := strings.Split(strings.TrimSpace(string(rec)), "\n")
	if !strings.Contains(lines[len(lines)-1], `"kind":"assistant_message"`) {
		t.Fatalf("the published record does not end at the turn end: %s", lines[len(lines)-1])
	}
	checkPy(t, b, 0)
}

func TestBundleRefusesWhatTheCheckerWouldFail(t *testing.T) {
	home, dir := witnessSetup(t)
	outDir := t.TempDir()
	// no witness yet
	if code, _, errs := bundleRun(t, "--dir", dir, "--out", outDir); code != 1 || !strings.Contains(errs, "no witness file") {
		t.Fatalf("no witness: %d %s", code, errs)
	}
	// an unsigned witness is a claim: not the primary unless asked
	answers := "e\n\nh\nhi\n" + "n\n\nnot re-run\n" + "c\n1\nh\nhello\n"
	if code, _, errs := witnessRun(t, answers, "--dir", dir, "--name", "bob"); code != 0 {
		t.Fatalf("witness: %s", errs)
	}
	if code, _, errs := bundleRun(t, "--dir", dir, "--out", outDir); code != 1 || !strings.Contains(errs, "no witness file of this block is signed") {
		t.Fatalf("unsigned primary: %d %s", code, errs)
	}
	code, out, errs := bundleRun(t, "--dir", dir, "--out", outDir, "--allow-unsigned")
	if code != 0 || !strings.Contains(out, "witness bob is UNSIGNED: its verdicts are a claim, not a decision") {
		t.Fatalf("--allow-unsigned: %d %s %s", code, out, errs)
	}
	var m map[string]any
	mb, _ := os.ReadFile(filepath.Join(onlyBundle(t, outDir), "manifest.json"))
	json.Unmarshal(mb, &m)
	w := m["grading"].(map[string]any)["witnesses"].([]any)[0].(map[string]any)
	if w["status"] != "unsigned: a claim, not a decision" || w["signer"] != nil {
		t.Fatalf("unsigned witness entry: %v", w)
	}
	// a changed block is refused (VR-I10)
	files, _ := filepath.Glob(filepath.Join(home, "claims", "*.jsonl"))
	raw, _ := os.ReadFile(files[0])
	os.WriteFile(files[0], bytes.Replace(raw, []byte("bye.txt holds bye"), []byte("bye.txt holds BYE"), 1), 0o600)
	if code, _, errs := bundleRun(t, "--dir", dir, "--out", t.TempDir(), "--allow-unsigned"); code != 1 || !strings.Contains(errs, "no longer matches the sha256") {
		t.Fatalf("changed block: %d %s", code, errs)
	}
}

func TestBundleHashOnlyForACredentialOrAPathOutside(t *testing.T) {
	_, dir := witnessSetup(t)
	signedWitness(t, dir)
	// hello.txt now holds a credential-shaped string: published by hash only
	os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hi ghp_"+strings.Repeat("a1B2", 9)+"\n"), 0o600)
	outDir := t.TempDir()
	code, out, errs := bundleRun(t, "--dir", dir, "--out", outDir)
	if code != 0 {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	b := onlyBundle(t, outDir)
	if _, err := os.Stat(filepath.Join(b, "sources", "files", "hello.txt")); err == nil {
		t.Fatalf("a file holding a credential was copied into the bundle")
	}
	if !strings.Contains(out, "hello.txt: hash only (holds a credential") {
		t.Fatalf("no note:\n%s", out)
	}
	mb, _ := os.ReadFile(filepath.Join(b, "manifest.json"))
	if bytes.Contains(mb, []byte("ghp_")) {
		t.Fatalf("the credential reached the manifest")
	}
	// C-001 now rests on a file held by hash: the checker warns (untestable), it does not fail
	checkPy(t, b, 0)
}
