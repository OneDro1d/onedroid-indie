// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
)

const signSession = "5a1e5a1e-0000-4000-8000-000000000001"

// signedSession records a short session through the hooks, as Claude Code would call them.
func signedSession(t *testing.T, s Store) Session {
	t.Helper()
	sid := map[string]any{"session_id": signSession}
	with := func(kv ...any) map[string]any {
		m := map[string]any{"session_id": signSession}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	fire(t, s, "SessionStart", with("source", "startup"))
	fire(t, s, "UserPromptSubmit", with("prompt", "What does clause 7 of the lease say?"))
	fire(t, s, "PreToolUse", with("tool_name", "Bash", "tool_use_id", "t1", "tool_input", map[string]any{"command": "grep -n clause lease.txt"}))
	fire(t, s, "PostToolUse", with("tool_name", "Bash", "tool_use_id", "t1", "tool_response", map[string]any{"stdout": "7: the tenant shall"}))
	fire(t, s, "Stop", with("last_assistant_message", "Clause 7 says the tenant shall repair."))
	fire(t, s, "SessionEnd", sid)
	ss, err := Find(s, signSession)
	if err != nil {
		t.Fatal(err)
	}
	return ss
}

func homeKey(t *testing.T, s Store) (string, ed25519.PrivateKey) {
	k, _, err := passlist.LoadOrCreateKey(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return claimrecord.AuthorizedKey(k.Private().Public().(ed25519.PublicKey)), k.Private()
}

func sigLines(t *testing.T, ss Session) []SigLine {
	b, err := os.ReadFile(strings.TrimSuffix(ss.File, ".jsonl") + ".sigs")
	if err != nil {
		t.Fatal(err)
	}
	var out []SigLine
	for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var x SigLine
		if err := json.Unmarshal(l, &x); err != nil {
			t.Fatal(err)
		}
		out = append(out, x)
	}
	return out
}

func TestSessionRecordSignedAtTheSource(t *testing.T) {
	s := store(t)
	ss := signedSession(t, s)
	key, _ := homeKey(t, s)
	v, err := VerifySession(s, ss, "")
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := os.ReadFile(ss.File)
	if !v.OK() || v.Key != key || v.SignedRecord != int64(len(rec)) || v.RecordBytes != int64(len(rec)) {
		t.Fatalf("verify = %+v (key %s, record %d bytes)", v, key, len(rec))
	}
	// one line per append: the six hooks each appended once
	if v.Lines != 6 {
		t.Errorf("signature lines = %d, want 6 (one per hook call)", v.Lines)
	}
	// the same key given explicitly, with a comment after it, verifies too
	if v2, _ := VerifySession(s, ss, key+" agent@example"); !v2.OK() {
		t.Errorf("verify with --key: %+v", v2)
	}
	// the session list does not take the .sigs file for a session
	list, err := Sessions(s)
	if err != nil || len(list) != 1 {
		t.Errorf("sessions = %v %v", list, err)
	}
}

// A long session: the .sigs file grows far past the tail lastSigPrev reads, and the chain still holds.
func TestLongSessionChainHolds(t *testing.T) {
	s := store(t)
	for i := 0; i < 120; i++ {
		fire(t, s, "PreToolUse", map[string]any{"session_id": signSession, "tool_name": "Bash", "tool_use_id": "t",
			"tool_input": map[string]any{"command": strings.Repeat("x", i)}})
	}
	ss, err := Find(s, signSession)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(strings.TrimSuffix(ss.File, ".jsonl") + ".sigs"); fi.Size() < 4*sigTail {
		t.Fatalf(".sigs is %d bytes: too short to test the tail", fi.Size())
	}
	if v, _ := VerifySession(s, ss, ""); !v.OK() || v.Lines != 120 {
		t.Fatalf("verify = %+v", v)
	}
}

// Each signature line checks with ssh-keygen alone, with no OneDroid code: what a third party runs.
func TestSessionSignatureChecksWithSSHKeygen(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not on PATH")
	}
	s := store(t)
	ss := signedSession(t, s)
	key, _ := homeKey(t, s)
	dir := t.TempDir()
	allowed := filepath.Join(dir, "allowed_signers")
	os.WriteFile(allowed, []byte(`agent namespaces="onedroid-session" `+key+"\n"), 0o600)
	for i, l := range sigLines(t, ss) {
		msg, sig := filepath.Join(dir, "line"), filepath.Join(dir, "line.sig")
		os.WriteFile(msg, []byte(l.Line), 0o600)
		os.WriteFile(sig, []byte(l.Signature), 0o600)
		in, _ := os.Open(msg)
		cmd := exec.Command("ssh-keygen", "-Y", "verify", "-f", allowed, "-I", "agent", "-n", SigNamespace, "-s", sig)
		cmd.Stdin = in
		out, err := cmd.CombinedOutput()
		in.Close()
		if err != nil {
			t.Fatalf("line %d: ssh-keygen -Y verify: %v %s", i+1, err, out)
		}
		// and a changed line does not
		os.WriteFile(msg, []byte(l.Line+" "), 0o600)
		in, _ = os.Open(msg)
		cmd = exec.Command("ssh-keygen", "-Y", "verify", "-f", allowed, "-I", "agent", "-n", SigNamespace, "-s", sig)
		cmd.Stdin = in
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("line %d: ssh-keygen accepted a changed line: %s", i+1, out)
		}
		in.Close()
	}
}

func TestSessionTamperingIsNamed(t *testing.T) {
	type tamper struct {
		name string
		do   func(t *testing.T, s Store, ss Session)
		want string
	}
	edit := func(path string, f func([]byte) []byte) {
		b, _ := os.ReadFile(path)
		os.WriteFile(path, f(b), 0o600)
	}
	sigs := func(ss Session) string { return strings.TrimSuffix(ss.File, ".jsonl") + ".sigs" }
	for _, c := range []tamper{
		{"one byte of the record changed", func(t *testing.T, s Store, ss Session) {
			edit(ss.File, func(b []byte) []byte { i := bytes.Index(b, []byte("prompt")); b[i] = 'P'; return b })
		}, "changed since they were signed"},
		{"a line appended to the record by hand", func(t *testing.T, s Store, ss Session) {
			edit(ss.File, func(b []byte) []byte { return append(b, []byte(`{"kind":"prompt","summary":"planted"}`+"\n")...) })
		}, "not covered by any signed line"},
		{"the record cut short", func(t *testing.T, s Store, ss Session) {
			edit(ss.File, func(b []byte) []byte { return b[:len(b)-10] })
		}, "runs past the file's end"},
		{"a manifest changed", func(t *testing.T, s Store, ss Session) {
			edit(strings.TrimSuffix(ss.File, ".jsonl")+".manifests.jsonl", func(b []byte) []byte {
				i := bytes.Index(b, []byte(`"total_size":`)) + len(`"total_size":`)
				b[i] = '9'
				return b
			})
		}, "manifests bytes"},
		{"a signature line removed from the middle", func(t *testing.T, s Store, ss Session) {
			edit(sigs(ss), func(b []byte) []byte {
				ls := bytes.SplitAfter(b, []byte("\n"))
				return bytes.Join(append(ls[:2:2], ls[3:]...), nil)
			})
		}, "the chain is broken"},
		{"a signed text changed", func(t *testing.T, s Store, ss Session) {
			edit(sigs(ss), func(b []byte) []byte { return bytes.Replace(b, []byte("seq=0..1"), []byte("seq=0..2"), 1) })
		}, "does not verify"},
		{"every line re-signed with another key", func(t *testing.T, s Store, ss Session) {
			_, other := homeKey(t, Store{Dir: t.TempDir()})
			var out []byte
			for _, l := range sigLines(t, ss) {
				l.Key = claimrecord.AuthorizedKey(other.Public().(ed25519.PublicKey))
				l.Signature = string(claimrecord.SignSSH(other, SigNamespace, []byte(l.Line)))
				b, _ := json.Marshal(l)
				out = append(append(out, b...), '\n')
			}
			os.WriteFile(sigs(ss), out, 0o600)
		}, "not the expected key"},
		{"the signature file removed", func(t *testing.T, s Store, ss Session) {
			os.Remove(sigs(ss))
		}, "no signature file"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := store(t)
			ss := signedSession(t, s)
			c.do(t, s, ss)
			v, err := VerifySession(s, ss, "")
			if err != nil {
				t.Fatal(err)
			}
			if v.OK() {
				t.Fatalf("verify passed after %s: %+v", c.name, v)
			}
			if !strings.Contains(strings.Join(v.Problems, "\n"), c.want) {
				t.Errorf("problems do not say %q:\n%s", c.want, strings.Join(v.Problems, "\n"))
			}
		})
	}
}

// Numbers that do not fit, or ranges whose sum overflows, are named problems, never a panic.
func TestVerifyOddRangesNamedNotPanic(t *testing.T) {
	for _, rng := range []string{"record=9223372036854775807+1", "record=10+9223372036854775807", "record=99999999999999999999+1",
		"record=0+99999999999999999999", "record=5+5"} {
		t.Run(rng, func(t *testing.T) {
			s := store(t)
			ss := signedSession(t, s)
			line := "onedroid-session-sig/1 session=" + signSession + " seq=0..1 " + rng + ":sha256:" + strings.Repeat("a", 64) +
				" manifests=0+0:sha256:" + strings.Repeat("b", 64) + " prev=sha256:" + zeroPrev
			b, _ := json.Marshal(SigLine{Line: line, Key: "x", Signature: "x"})
			os.WriteFile(strings.TrimSuffix(ss.File, ".jsonl")+".sigs", append(b, '\n'), 0o600)
			v, err := VerifySession(s, ss, "")
			if err != nil {
				t.Fatal(err)
			}
			if v.OK() || len(v.Problems) == 0 {
				t.Fatalf("verify = %+v", v)
			}
		})
	}
}

// Verify never makes a key, and a key made under a session that has signed lines is logged.
func TestKeyNeverMadeSilently(t *testing.T) {
	s := store(t)
	ss := signedSession(t, s)
	os.Remove(filepath.Join(s.Dir, "passlist.key"))
	os.Remove(filepath.Join(s.Dir, "machine-id"))
	if _, err := VerifySession(s, ss, ""); err == nil || !strings.Contains(err.Error(), "no signing key") {
		t.Fatalf("verify with no key: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "passlist.key")); err == nil {
		t.Fatal("verify made a key")
	}
	fire(t, s, "UserPromptSubmit", map[string]any{"session_id": signSession, "prompt": "again"})
	b, _ := os.ReadFile(filepath.Join(s.Dir, "errors.log"))
	if !strings.Contains(string(b), "new one was made") {
		t.Errorf("errors.log does not say a new key was made: %q", b)
	}
}

// With hash_text on, a prompt's text, the agent's answer and a tool call's input never reach the
// record, only their sha256.
func TestHashTextKeepsNoText(t *testing.T) {
	s := store(t)
	if err := SaveConfig(s, Config{HashText: true}); err != nil {
		t.Fatal(err)
	}
	ss := signedSession(t, s)
	// a prompt carrying a credential raises an alert; with hash text on, its excerpt keeps none of the text
	fire(t, s, "UserPromptSubmit", map[string]any{"session_id": signSession,
		"prompt": "About clause 7 of the lease: the key is AKIAIOSFODNN7EXAMPLE, ok?"})
	if b, err := os.ReadFile(filepath.Join(s.Dir, "alerts.jsonl")); err != nil || len(b) == 0 {
		t.Fatalf("no alert was raised, so the excerpt is not tested: %v", err)
	}
	es := entries(t, s, signSession)
	want := map[string]string{
		"prompt":            "prompt: " + TextHash("What does clause 7 of the lease say?"),
		"tool_call":         "Bash: " + TextHash("grep -n clause lease.txt"),
		"assistant_message": TextHash("Clause 7 says the tenant shall repair."),
	}
	for _, e := range es {
		if w, ok := want[string(e.Kind)]; ok {
			if !strings.HasSuffix(e.Summary, w) && e.Summary != w {
				t.Errorf("%s summary = %q, want it to end in %q", e.Kind, e.Summary, w)
			}
			delete(want, string(e.Kind))
		}
	}
	if len(want) != 0 {
		t.Errorf("no entry of kind %v", want)
	}
	// no file in the home holds the text, the record and its signatures included
	for _, needle := range []string{"clause 7", "lease.txt", "tenant shall"} {
		filepath.Walk(s.Dir, func(p string, fi os.FileInfo, err error) error {
			if err == nil && !fi.IsDir() {
				if b, _ := os.ReadFile(p); bytes.Contains(bytes.ToLower(b), []byte(needle)) {
					t.Errorf("%s holds %q", p, needle)
				}
			}
			return nil
		})
	}
	// the record is still signed with the text hashed
	if v, _ := VerifySession(s, ss, ""); !v.OK() {
		t.Errorf("verify = %+v", v)
	}
	// off: the text is kept as before
	s2 := store(t)
	signedSession(t, s2)
	found := false
	for _, e := range entries(t, s2, signSession) {
		if e.Kind == "prompt" && strings.Contains(e.Summary, "clause 7") {
			found = true
		}
	}
	if !found {
		t.Error("with hash_text off the prompt's text is no longer in its summary")
	}
}
