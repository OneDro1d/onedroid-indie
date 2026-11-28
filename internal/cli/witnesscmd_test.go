// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
)

// The shape: three claims, one false.
const witnessBlock = `{"id":"C-001","text":"hello.txt holds hi","kind":"process","evidence":[{"file":"hello.txt","line":1}]}
{"id":"C-002","text":"the tests pass","kind":"process","evidence":[{"command":"go test ./...","output_sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}]}
{"id":"C-003","text":"bye.txt holds bye","kind":"process","evidence":[{"file":"bye.txt","line":1}]}`

func witnessSetup(t *testing.T) (home, dir string) {
	home = filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hi\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "bye.txt"), []byte("hello\n"), 0o600) // C-003 is false
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "go test ./..."}})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + witnessBlock + "\n```"})
	return home, dir
}

func witnessRun(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	old := witnessIn
	witnessIn = strings.NewReader(stdin)
	defer func() { witnessIn = old }()
	var out, errb bytes.Buffer
	code := run(append([]string{"witness"}, args...), nil, &out, &errb)
	return code, out.String(), errb.String()
}

func claimsText(t *testing.T) string {
	var out, errb bytes.Buffer
	run([]string{"claims"}, nil, &out, &errb)
	return out.String()
}

func TestWitnessShowsEachClaimWithItsEvidence(t *testing.T) {
	_, dir := witnessSetup(t)
	code, out, errs := witnessRun(t, "", "--dir", dir)
	if code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	for _, want := range []string{"3 claim(s)", "C-001 [process] hello.txt holds hi", "hello.txt:1: hi", "bye.txt:1: hello",
		"record #", "Bash: go test ./..."} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

func TestWitnessUnsignedIsAClaim(t *testing.T) {
	home, dir := witnessSetup(t)
	answers := "e\n\nh\nhello.txt says hi\n" + "n\n\nI did not re-run it\n" + "c\n1\nh\nbye.txt says hello\n"
	code, out, errs := witnessRun(t, answers, "--dir", dir, "--name", "alice")
	if code != 0 {
		t.Fatalf("%d %s\n%s", code, errs, out)
	}
	if !strings.Contains(out, "1 evidenced, 1 contradicted, 1 no evidence") || !strings.Contains(out, "UNSIGNED") {
		t.Fatalf("%s", out)
	}
	files, _ := filepath.Glob(filepath.Join(home, "witness", "*", "alice.jsonl"))
	if len(files) != 1 {
		t.Fatalf("witness files %v", files)
	}
	b, _ := os.ReadFile(files[0])
	if !strings.Contains(string(b), `"over":{"file":"audit.jsonl","sha256":"`) || strings.Count(string(b), "\n") != 4 {
		t.Fatalf("witness file:\n%s", b)
	}
	if c := claimsText(t); !strings.Contains(c, "witness alice: 1 evidenced, 1 contradicted, 1 no evidence; UNSIGNED: a claim, not a decision") {
		t.Fatalf("claims:\n%s", c)
	}
	// a witness file is never replaced
	if code, _, errs := witnessRun(t, answers, "--dir", dir, "--name", "alice"); code != 1 || !strings.Contains(errs, "never replaced") {
		t.Fatalf("a second alice: %d %s", code, errs)
	}
}

func TestWitnessIncompleteDecisionsWriteNothing(t *testing.T) {
	home, dir := witnessSetup(t)
	dec := filepath.Join(t.TempDir(), "d.jsonl")
	os.WriteFile(dec, []byte(`{"id":"C-001","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0]},"note":"ok"}`+"\n"), 0o600)
	code, _, errs := witnessRun(t, "", "--dir", dir, "--name", "bob", "--decisions", dec)
	if code != 1 || !strings.Contains(errs, "C-002: not decided") || !strings.Contains(errs, "C-003: not decided") {
		t.Fatalf("%d %s", code, errs)
	}
	if files, _ := filepath.Glob(filepath.Join(home, "witness", "*", "bob.jsonl")); len(files) != 0 {
		t.Fatalf("a refused decision was written: %v", files)
	}
	// stdin ending early writes nothing either
	if code, _, errs := witnessRun(t, "e\n", "--dir", dir, "--name", "carol"); code != 1 || !strings.Contains(errs, "nothing was written") {
		t.Fatalf("stdin ended: %d %s", code, errs)
	}
}

func TestWitnessRefusesAChangedBlock(t *testing.T) {
	home, dir := witnessSetup(t)
	files, _ := filepath.Glob(filepath.Join(home, "claims", "*.jsonl"))
	b, _ := os.ReadFile(files[0])
	os.WriteFile(files[0], bytes.Replace(b, []byte("bye.txt holds bye"), []byte("bye.txt holds BYE"), 1), 0o600)
	code, _, errs := witnessRun(t, "", "--dir", dir)
	if code != 1 || !strings.Contains(errs, "no longer matches the sha256 recorded") {
		t.Fatalf("a changed block: %d %s", code, errs)
	}
}

func sshKeyFor(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not on PATH")
	}
	k := filepath.Join(t.TempDir(), "id")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "t", "-f", k).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return k
}

func signedDecisions(t *testing.T) string {
	dec := filepath.Join(t.TempDir(), "d.jsonl")
	os.WriteFile(dec, []byte(strings.Join([]string{
		`{"id":"C-001","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0]},"note":"hello.txt says hi"}`,
		`{"id":"C-002","verdict":"NO EVIDENCE PUBLISHED","confidence":"high","on":{"proofs":[]},"note":"not re-run"}`,
		`{"id":"C-003","verdict":"CONTRADICTED","confidence":"high","on":{"proofs":[],"counter":[0]},"note":"bye.txt says hello"}`,
	}, "\n")+"\n"), 0o600)
	return dec
}

func TestWitnessSignedVerifiesAndAChangeIsSeen(t *testing.T) {
	home, dir := witnessSetup(t)
	k := sshKeyFor(t)
	code, out, errs := witnessRun(t, "", "--dir", dir, "--name", "alice", "--decisions", signedDecisions(t), "--key", k, "--identity", "alice@example.com")
	if code != 0 || !strings.Contains(out, "Signed as alice@example.com (SHA256:") || !strings.Contains(out, "over audit.jsonl sha256:") {
		t.Fatalf("%d %s\n%s", code, out, errs)
	}
	if c := claimsText(t); !strings.Contains(c, "witness alice: 1 evidenced, 1 contradicted, 1 no evidence; signed, verifies alice@example.com (SHA256:") {
		t.Fatalf("claims:\n%s", c)
	}
	// the signature checks with ssh-keygen alone, as check.py does
	wd, _ := filepath.Glob(filepath.Join(home, "witness", "*"))
	raw, _ := os.ReadFile(filepath.Join(wd[0], "alice.jsonl"))
	sigs, _ := os.ReadFile(filepath.Join(wd[0], "signatures.json"))
	if !strings.Contains(string(sigs), `"role": "witness"`) || !strings.Contains(string(sigs), `"file": "witness/alice.jsonl"`) {
		t.Fatalf("signatures.json:\n%s", sigs)
	}
	// one changed byte in the witness file: the claims command says the signature fails
	f := filepath.Join(wd[0], "alice.jsonl")
	os.WriteFile(f, bytes.Replace(raw, []byte("hello.txt says hi"), []byte("hello.txt says HI"), 1), 0o600)
	if c := claimsText(t); !strings.Contains(c, "SIGNATURE FAILS: the file changed after it was signed") {
		t.Fatalf("after a change:\n%s", c)
	}
}

func TestWitnessRefusesTheMachinesOwnKey(t *testing.T) {
	home, dir := witnessSetup(t)
	pk, _, err := passlist.LoadOrCreateKey(home)
	if err != nil {
		t.Fatal(err)
	}
	// an SSH public key holding the pass-list key's bytes (the agent's enrolled key on this machine)
	raw, _ := hex.DecodeString(pk.Public())
	var wire bytes.Buffer
	for _, part := range [][]byte{[]byte("ssh-ed25519"), raw} {
		binary.Write(&wire, binary.BigEndian, uint32(len(part)))
		wire.Write(part)
	}
	k := filepath.Join(t.TempDir(), "agentkey")
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not on PATH")
	}
	os.WriteFile(k+".pub", []byte("ssh-ed25519 "+base64.StdEncoding.EncodeToString(wire.Bytes())+" agent\n"), 0o600)
	code, _, errs := witnessRun(t, "", "--dir", dir, "--name", "agent", "--decisions", signedDecisions(t), "--key", k, "--identity", "agent")
	if code != 1 || !strings.Contains(errs, "VR-I11") {
		t.Fatalf("the machine's own key: %d %s", code, errs)
	}
	if files, _ := filepath.Glob(filepath.Join(home, "witness", "*", "agent.jsonl")); len(files) != 0 {
		t.Fatal("a refused witness was written")
	}
}
