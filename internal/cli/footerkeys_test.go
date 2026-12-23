// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

const fkSession = "aaaaaaaa-1111-2222-3333-444444444444" // cliHook's

// fkKey is a key no generic rule knows: only its registration hides it.
const fkKey = "plum-orchard-" + "seven-lanterns"

// fkHome is a home with one recorded session and one saved turn end, as a turn before the key was registered left it.
func fkHome(t *testing.T, a turnAudit) recorder.Store {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("VALOR_HOME", dir)
	t.Setenv(sessionEnv, "")
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "hello"})
	s := recorder.Store{Dir: recorderHome()}
	a.Session = fkSession
	b, _ := json.Marshal(a)
	f := auditFile(s, fkSession, ".jsonl")
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	return s
}

func fkFooter(t *testing.T) (code int, out, errs string) {
	t.Helper()
	var o, e bytes.Buffer
	code = run([]string{"claims", "footer", "--session", fkSession}, nil, &o, &e)
	return code, o.String(), e.String()
}

// A key registered after the turn end is in the saved audit; the footer goes into a public place, so it hides the keys
// registered now, in every part it prints.
func TestClaimsFooterHidesAKeyRegisteredAfterTheTurn(t *testing.T) {
	remote := func(r remoteInfo) *remoteInfo {
		r.Outcome = "NOT_SUPPORTED"
		return &r
	}
	for name, l := range map[string]auditLine{
		"text":    {ID: "C-001", Text: "the token is " + fkKey},
		"id":      {ID: "C-" + fkKey, Text: "hello"},
		"finding": {ID: "C-001", Text: "hello", Remote: remote(remoteInfo{Finding: "found " + fkKey})},
		"reason":  {ID: "C-001", Text: "hello", Remote: remote(remoteInfo{Reason: "saw " + fkKey})},
		"note":    {ID: "C-001", Text: "hello", Remote: remote(remoteInfo{Note: "saw " + fkKey})},
		"quote":   {ID: "C-001", Text: "hello", Remote: remote(remoteInfo{Method: "quote.in-source", Quote: "token=" + fkKey})},
		"failing": {ID: "C-001", Text: "hello", Remote: remote(remoteInfo{Failing: []string{"Test/" + fkKey}})},
	} {
		t.Run(name, func(t *testing.T) {
			l.Mark, l.Source = markGreen, "block"
			s := fkHome(t, turnAudit{Seq: 1, Lines: []auditLine{l}})
			if err := recorder.AddKey(s, "late", fkKey, time.Now()); err != nil {
				t.Fatal(err)
			}
			code, out, errs := fkFooter(t)
			if code != 0 || !strings.Contains(out, "## Claims and witness record\n") {
				t.Fatalf("footer: %d %s\n%s", code, errs, out)
			}
			if strings.Contains(out, fkKey) {
				t.Errorf("the footer prints a key that is registered now:\n%s", out)
			}
		})
	}
}

// The bundle's lines too. The rest of them, a public key's hint among it, stays as it is.
func TestClaimsFooterHidesALateKeyInTheBundleLines(t *testing.T) {
	s := fkHome(t, turnAudit{Seq: 7, Lines: []auditLine{{Mark: markGreen, ID: "C-001", Text: "hello", Source: "block"}}})
	hint := "key 47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="
	write := func(name, syft string) {
		if err := writeBundleExtras(s.Dir, bundleExtrasRecord{Session: fkSession, Seq: 7, Name: name,
			SBOM: "SBOM: sbom.spdx.json (Syft " + syft + ", 3 packages)", Scan: "scan: scan.json (Semgrep " + syft + ", 0 findings in 0 files)", Signed: "signed: " + name + ".sigstore.json (Cosign v2.6.6, " + hint + ", no transparency log)"}); err != nil {
			t.Fatal(err)
		}
	}
	write("release", "1.58.0")
	if err := recorder.AddKey(s, "late", fkKey, time.Now()); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := fkFooter(t); code != 0 || !strings.Contains(out, "Bundle `release`:") || !strings.Contains(out, hint) {
		t.Errorf("footer: %d %s: the bundle's lines must stay:\n%s", code, errs, out)
	}
	write("release-"+fkKey, fkKey)
	if code, out, errs := fkFooter(t); code != 0 || strings.Contains(out, fkKey) || !strings.Contains(out, "SBOM: sbom.spdx.json") || !strings.Contains(out, "scan: scan.json") {
		t.Errorf("footer: %d %s: the bundle's lines print a key that is registered now:\n%s", code, errs, out)
	}
}

// Without the list of keys nothing can be hidden, so nothing is printed.
func TestClaimsFooterPrintsNothingWhenTheKeysCannotBeRead(t *testing.T) {
	s := fkHome(t, turnAudit{Seq: 1, Lines: []auditLine{{Mark: markGreen, ID: "C-001", Text: "the token is " + fkKey, Source: "block"}}})
	if err := recorder.AddKey(s, "late", fkKey, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "keys.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := fkFooter(t)
	if code != 1 || out != "" || !strings.Contains(errs, "could not read the list of your keys") || strings.Contains(errs, fkKey) {
		t.Errorf("footer: %d, stdout %q, stderr %q", code, out, errs)
	}
}
