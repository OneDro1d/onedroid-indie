// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

const snapSession = "aaaaaaaa-1111-2222-3333-444444444444" // cliHook's session

func snapshotRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(append([]string{"claims", "snapshot"}, args...), nil, &out, &errb)
	return code, out.String(), errb.String()
}

// snapSetup records one session whose turn end wrote block.
func snapSetup(t *testing.T, block string) (home, dir string) {
	t.Helper()
	home = filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	t.Setenv("ONEDROID_CHECK_PY", "")
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hi\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "bye.txt"), []byte("hello\n"), 0o600)
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "go test ./..."}})
	msg := "Done."
	if block != "" {
		msg += "\n```onedroid-claims\n" + block + "\n```"
	}
	cliHook(t, "Stop", map[string]any{"last_assistant_message": msg})
	return home, dir
}

func noFolder(t *testing.T, out string) {
	t.Helper()
	if ds, _ := filepath.Glob(filepath.Join(out, "*")); len(ds) != 0 {
		t.Fatalf("a refused snapshot left %v", ds)
	}
}

// 1a: the auditor part alone. audit.jsonl is the block byte for byte with no decision field, signed by the machine's
// key over the format's line; the manifest is 0.6, names the record by sha256 and has no witness; nothing a witness
// makes (claims.jsonl, witness/, a score) and not the record itself.
func TestSnapshotWritesTheAuditorPart(t *testing.T) {
	home, dir := snapSetup(t, witnessBlock)
	out := t.TempDir()
	code, stdout, errs := snapshotRun(t, "--dir", dir, "--out", out, "--identity", "dev@example.com", "--skip-check")
	if code != 0 {
		t.Fatalf("%d %s\n%s", code, stdout, errs)
	}
	if !strings.Contains(stdout, "NOT CHECKED") {
		t.Errorf("--skip-check must say the folder was not checked:\n%s", stdout)
	}
	if !strings.Contains(stdout, "untestable (hand it in with --output FILE)") {
		t.Errorf("no note for C-002's command pointer, whose output is not in the folder:\n%s", stdout)
	}
	b := onlyBundle(t, out)
	audit, _ := os.ReadFile(filepath.Join(b, "audit.jsonl"))
	if string(audit) != witnessBlock {
		t.Fatalf("audit.jsonl is not the block byte for byte:\n%s", audit)
	}
	for _, l := range strings.Split(string(audit), "\n") {
		var r map[string]any
		json.Unmarshal([]byte(l), &r)
		for _, k := range []string{"verdict", "confidence", "graded_by", "graded_at"} {
			if _, ok := r[k]; ok {
				t.Errorf("audit.jsonl row %v carries %s (K11)", r["id"], k)
			}
		}
	}
	for _, f := range []string{"claims.jsonl", "witness", "sessions"} {
		if _, err := os.Stat(filepath.Join(b, f)); err == nil {
			t.Errorf("%s in an auditor part", f)
		}
	}
	for _, f := range []string{"audit.jsonl.sig", "page.txt", "manifest.json", "signatures.json", "allowed_signers", "anchors.json", "sources/files/hello.txt"} {
		if _, err := os.Stat(filepath.Join(b, f)); err != nil {
			t.Errorf("no %s", f)
		}
	}
	namesNoStructuralFile(t, b)
	var m struct {
		Format  string         `json:"format"`
		Score   map[string]any `json:"score"`
		Claims  *string        `json:"claims_sha256"`
		Files   map[string]string
		Grading struct {
			Kind      string           `json:"kind"`
			Profile   string           `json:"profile"`
			Witnesses []any            `json:"witnesses"`
			Sessions  []map[string]any `json:"sessions"`
		} `json:"grading"`
	}
	mb, _ := os.ReadFile(filepath.Join(b, "manifest.json"))
	if err := json.Unmarshal(mb, &m); err != nil {
		t.Fatal(err)
	}
	if m.Format != "claims-snapshot/0.6" || m.Grading.Kind != "pre-witness" || m.Grading.Profile != claimrecord.Profile || m.Grading.Witnesses == nil || len(m.Grading.Witnesses) != 0 {
		t.Fatalf("format %q kind %q profile %q witnesses %v", m.Format, m.Grading.Kind, m.Grading.Profile, m.Grading.Witnesses)
	}
	if m.Score != nil || m.Claims != nil {
		t.Fatalf("a score or claims_sha256 without a witness: %v %v", m.Score, m.Claims)
	}
	ss, err := recorder.Find(recorder.Store{Dir: home}, snapSession)
	if err != nil {
		t.Fatal(err)
	}
	ls, _ := recorder.Claims(recorder.Store{Dir: home}, snapSession)
	prefix, _, err := recorder.RecordUpTo(ss, ls[len(ls)-1].Sequence)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(prefix)
	if len(m.Grading.Sessions) != 1 || m.Grading.Sessions[0]["record_sha256"] != hex.EncodeToString(sum[:]) || m.Grading.Sessions[0]["available"] != "on request" {
		t.Fatalf("sessions %v, want the record by sha256 %x", m.Grading.Sessions, sum)
	}
	if bytes.Contains(mb, prefix[:40]) {
		t.Fatalf("the record reached the manifest")
	}
	// the auditor's signature verifies with ssh-keygen alone
	as := sha256.Sum256(audit)
	cmd := exec.Command("ssh-keygen", "-Y", "verify", "-f", filepath.Join(b, "allowed_signers"), "-I", "dev@example.com", "-n", "claims-snapshot",
		"-s", filepath.Join(b, "audit.jsonl.sig"))
	cmd.Stdin = strings.NewReader("claims-snapshot/0.4 auditor audit.jsonl sha256:" + hex.EncodeToString(as[:]))
	if o, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("auditor signature: %v %s", err, o)
	}
	// every file the manifest lists is there with that hash
	for f, h := range m.Files {
		got, err := os.ReadFile(filepath.Join(b, filepath.FromSlash(f)))
		s := sha256.Sum256(got)
		if err != nil || hex.EncodeToString(s[:]) != h {
			t.Errorf("manifest file %s: %v", f, err)
		}
	}
	// never rewritten
	if code, _, errs := snapshotRun(t, "--dir", dir, "--out", out, "--identity", "dev@example.com", "--skip-check"); code != 1 || !strings.Contains(errs, "never rewritten") {
		t.Fatalf("second snapshot: %d %s", code, errs)
	}
}

// Withheld case (a): a turn end that wrote no claims block gives no folder.
func TestSnapshotRefusesATurnWithoutABlock(t *testing.T) {
	_, dir := snapSetup(t, "")
	out := t.TempDir()
	if code, _, errs := snapshotRun(t, "--dir", dir, "--out", out, "--skip-check"); code != 1 || !strings.Contains(errs, "no kept claims block") {
		t.Fatalf("%d %s", code, errs)
	}
	noFolder(t, out)
}

// Withheld case (c): a block holding a credential was kept as a hash only at Stop; the snapshot refuses it.
func TestSnapshotRefusesAWithheldBlock(t *testing.T) {
	block := `{"id":"C-001","text":"the token is ghp_` + strings.Repeat("a1B2", 9) + `","kind":"process","evidence":[{"file":"hello.txt","line":1}]}`
	_, dir := snapSetup(t, block)
	out := t.TempDir()
	code, stdout, errs := snapshotRun(t, "--dir", dir, "--out", out, "--skip-check")
	if code != 1 || !strings.Contains(errs, "withheld") {
		t.Fatalf("%d %s %s", code, stdout, errs)
	}
	if strings.Contains(stdout+errs, "ghp_") {
		t.Fatalf("the credential was printed")
	}
	noFolder(t, out)
}

// Withheld case (c), later: a credential the guard learns after Stop (the developer adds an own key) is caught when
// the snapshot is made, not only at Stop.
func TestSnapshotRescansTheBlockForCredentials(t *testing.T) {
	secret := "projkey-" + strings.Repeat("Zq7", 6)
	block := `{"id":"C-001","text":"configured ` + secret + ` for hello.txt","kind":"process","evidence":[{"file":"hello.txt","line":1}]}`
	home, dir := snapSetup(t, block)
	if err := recorder.AddKey(recorder.Store{Dir: home}, "proj", secret, time.Now()); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	code, stdout, errs := snapshotRun(t, "--dir", dir, "--out", out, "--skip-check")
	if code != 1 || !strings.Contains(errs, "credential") {
		t.Fatalf("%d %s %s", code, stdout, errs)
	}
	if strings.Contains(stdout+errs, secret) {
		t.Fatalf("the credential was printed")
	}
	noFolder(t, out)
}

// Withheld case (b), as read: a record pointer to an entry the recorded session does not hold is refused; one to an
// entry it holds is kept.
func TestSnapshotRecordPointersMustBeInTheRecord(t *testing.T) {
	bad := `{"id":"C-001","text":"I ran the tests","kind":"process","evidence":[{"record":"` + snapSession + `#999"}]}`
	_, dir := snapSetup(t, bad)
	out := t.TempDir()
	if code, _, errs := snapshotRun(t, "--dir", dir, "--out", out, "--skip-check"); code != 1 || !strings.Contains(errs, "C-001") || !strings.Contains(errs, "does not back") {
		t.Fatalf("%d %s", code, errs)
	}
	noFolder(t, out)

	other := `{"id":"C-001","text":"I ran the tests","kind":"process","evidence":[{"record":"bbbbbbbb-0000-0000-0000-000000000000#1"}]}`
	_, dir = snapSetup(t, other)
	if code, _, errs := snapshotRun(t, "--dir", dir, "--out", out, "--skip-check"); code != 1 || !strings.Contains(errs, "another session") {
		t.Fatalf("%d %s", code, errs)
	}
	noFolder(t, out)

	good := `{"id":"C-001","text":"I ran the tests","kind":"process","evidence":[{"record":"` + snapSession + `#1"}]}`
	_, dir = snapSetup(t, good)
	if code, stdout, errs := snapshotRun(t, "--dir", dir, "--out", out, "--skip-check"); code != 0 {
		t.Fatalf("a pointer to an entry of the record: %d %s %s", code, stdout, errs)
	}
}

// Withheld case (d), the reviewer's Q1 answer: a file pointer to a line beyond the file is NOT refused. The writer records what
// the agent said; the checker WARNs on K5 and the witness decides.
func TestSnapshotKeepsAPointerBeyondTheFile(t *testing.T) {
	block := `{"id":"C-001","text":"hello.txt holds hi on line 9","kind":"process","evidence":[{"file":"hello.txt","line":9}]}`
	_, dir := snapSetup(t, block)
	out := t.TempDir()
	if code, stdout, errs := snapshotRun(t, "--dir", dir, "--out", out, "--skip-check"); code != 0 {
		t.Fatalf("a pointer beyond the file was refused: %d %s %s", code, stdout, errs)
	}
	audit, _ := os.ReadFile(filepath.Join(onlyBundle(t, out), "audit.jsonl"))
	if string(audit) != block {
		t.Fatalf("audit.jsonl is not the block:\n%s", audit)
	}
}

// The self-check runs the format's own checker, and only the one pinned: never a copy of its rules, never another file.
func TestSnapshotCheckerIsThePinnedOne(t *testing.T) {
	_, dir := snapSetup(t, witnessBlock)
	out := t.TempDir()
	// none named: refused before anything is written, with the line that fetches the pinned one
	code, _, errs := snapshotRun(t, "--dir", dir, "--out", out)
	if code != 1 || !strings.Contains(errs, snapshotCheckCommit) || !strings.Contains(errs, snapshotCheckSHA) {
		t.Fatalf("no checker: %d %s", code, errs)
	}
	noFolder(t, out)
	// another file: refused by its sha256
	fake := filepath.Join(t.TempDir(), "check.py")
	os.WriteFile(fake, []byte("print('SUMMARY: 1 checks, 0 failed, 0 warnings: PASS')\n"), 0o600)
	if code, _, errs := snapshotRun(t, "--dir", dir, "--out", out, "--check-py", fake); code != 1 || !strings.Contains(errs, "is not the pinned check.py") {
		t.Fatalf("a fake checker: %d %s", code, errs)
	}
	noFolder(t, out)
}

// The self-check with the pinned checker: the folder is written only on "0 failed", and the summary says so. Run when
// ONEDROID_CHECK_PY names the pinned check.py (the format belongs to its public repository, not to the kit).
func TestSnapshotSelfCheckWithThePinnedChecker(t *testing.T) {
	py := os.Getenv("ONEDROID_CHECK_PY")
	b, err := os.ReadFile(py)
	if py == "" || err != nil || sha256Hex(b) != snapshotCheckSHA {
		t.Skip("ONEDROID_CHECK_PY is not the pinned check.py")
	}
	_, dir := snapSetup(t, witnessBlock)
	out := t.TempDir()
	code, stdout, errs := snapshotRun(t, "--dir", dir, "--out", out, "--identity", "dev@example.com", "--check-py", py)
	if code != 0 || !strings.Contains(stdout, "checked: SUMMARY: 15 checks, 0 failed") {
		t.Fatalf("%d %s\n%s", code, stdout, errs)
	}
	onlyBundle(t, out)
}

func TestCheckRecordPointersUnit(t *testing.T) {
	prefix := []byte(`{"sequence":1,"kind":"session_start"}` + "\n" + `{"sequence":2,"kind":"tool_call"}` + "\n")
	ok := []byte(`{"id":"C-001","text":"x","kind":"process","evidence":[{"record":"s1#2"},{"file":"a","line":1}]}`)
	if err := claimrecord.CheckRecordPointers(ok, "s1", prefix); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"s1#3", "s2#1", "s1", "s1#x", "#1"} {
		b := []byte(`{"id":"C-001","text":"x","kind":"process","evidence":[{"record":"` + p + `"}]}`)
		if err := claimrecord.CheckRecordPointers(b, "s1", prefix); err == nil {
			t.Errorf("%q accepted", p)
		}
	}
}
