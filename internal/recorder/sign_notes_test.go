// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
)

// resign rewrites a session's .sigs with edit applied to each signed text, re-chained and re-signed with the home key:
// what someone holding the key could write.
func resign(t *testing.T, s Store, ss Session, edit func(i int, line string) string) {
	t.Helper()
	_, priv := homeKey(t, s)
	prev := zeroPrev
	rePrev := regexp.MustCompile(`prev=sha256:[0-9a-f]{64}$`)
	var out []byte
	for i, l := range sigLines(t, ss) {
		l.Line = rePrev.ReplaceAllString(edit(i, l.Line), "prev=sha256:"+prev)
		l.Signature = string(claimrecord.SignSSH(priv, SigNamespace, []byte(l.Line)))
		sum := sha256.Sum256([]byte(l.Line))
		prev = hex.EncodeToString(sum[:])
		b, _ := json.Marshal(l)
		out = append(append(out, b...), '\n')
	}
	os.WriteFile(strings.TrimSuffix(ss.File, ".jsonl")+".sigs", out, 0o600)
}

// A validly signed line whose own sequences run backwards is a problem.
func TestVerifySequencesRunForwards(t *testing.T) {
	s := store(t)
	ss := signedSession(t, s)
	resign(t, s, ss, func(i int, line string) string { return line }) // re-signing as is changes nothing
	if v, _ := VerifySession(s, ss, ""); !v.OK() {
		t.Fatalf("an unchanged re-sign does not verify: %+v", v)
	}
	n := len(sigLines(t, ss))
	reSeq := regexp.MustCompile(`seq=(\d+)\.\.(\d+)`)
	resign(t, s, ss, func(i int, line string) string {
		if i != n-1 {
			return line
		}
		m := reSeq.FindStringSubmatch(line)
		return strings.Replace(line, m[0], "seq="+m[1]+".."+"0", 1) // the last line: from..0
	})
	v, _ := VerifySession(s, ss, "")
	if v.OK() || !strings.Contains(strings.Join(v.Problems, "\n"), "run backwards") {
		t.Fatalf("verify = %+v", v)
	}
}

// Problems are capped, the rest counted, and the result still fails.
func TestVerifyProblemsCapped(t *testing.T) {
	s := store(t)
	ss := signedSession(t, s)
	os.WriteFile(strings.TrimSuffix(ss.File, ".jsonl")+".sigs", []byte(strings.Repeat("{not json}\n", 300)), 0o600)
	v, err := VerifySession(s, ss, "")
	if err != nil {
		t.Fatal(err)
	}
	// 100 kept, the rest counted, and the closing coverage summary kept on top of the cap
	if v.OK() || len(v.Problems) != MaxProblems+2 || v.Omitted == 0 || v.Lines != 300 {
		t.Fatalf("problems %d, omitted %d, lines %d, ok %v", len(v.Problems), v.Omitted, v.Lines, v.OK())
	}
	last := strings.Join(v.Problems[MaxProblems:], "\n")
	if !strings.Contains(last, "the record's bytes 0 to") || !strings.Contains(last, "the manifests' bytes 0 to") {
		t.Errorf("the coverage summary is not kept past the cap:\n%s", last)
	}
}

// A key made for a NEW session, in a home that already holds signed sessions, is logged.
func TestNewKeyForNewSessionLogged(t *testing.T) {
	s := store(t)
	signedSession(t, s)
	os.Remove(filepath.Join(s.Dir, "passlist.key"))
	os.Remove(filepath.Join(s.Dir, "machine-id"))
	fire(t, s, "SessionStart", map[string]any{"session_id": "0ther5e5-0000-4000-8000-000000000002", "source": "startup"})
	b, _ := os.ReadFile(filepath.Join(s.Dir, "errors.log"))
	if !strings.Contains(string(b), "new one was made") {
		t.Errorf("errors.log does not say a new key was made: %q", b)
	}
	// a fresh home's first key is not a loss: nothing logged
	s2 := store(t)
	fire(t, s2, "SessionStart", map[string]any{"session_id": signSession, "source": "startup"})
	if b, err := os.ReadFile(filepath.Join(s2.Dir, "errors.log")); err == nil {
		t.Errorf("a fresh home logged: %q", b)
	}
}
