// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// A claim may point at a file line that holds a secret: the audit shows the line, so it must never carry the secret,
// neither in the hook's message, nor in the send-back, nor in audits/<session>.jsonl.
func TestStopAuditNeverCopiesASecret(t *testing.T) {
	dir, tp := auditSession(t, nil)
	tok := "ghp_" + strings.Repeat("Zk9Qw2", 6) // 36 characters: a GitHub token's shape
	own := "zq9-audit-own-key-5b7c1e9a3d2f4068"
	if err := recorder.AddKey(recorder.Store{Dir: recorderHome()}, "mine", own, time.Now()); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, ".env"), []byte("A=1\nGITHUB_TOKEN="+tok+"\nMINE="+own+"\n"), 0o600)
	msg := block(
		`{"id":"C-001","text":"the env file has a token line","kind":"rule","evidence":[{"file":".env","line":2}]}`,
		`{"id":"C-002","text":"and my key","kind":"rule","evidence":[{"file":".env","line":3}]}`,
		`{"id":"C-003","text":"a missing line","kind":"rule","evidence":[{"file":".env","line":9}]}`)
	var got []string
	for i := 0; i < 3; i++ { // two send-backs, then the audit
		a := stopWith(t, dir, tp, msg)
		got = append(got, a["reason"], a["systemMessage"])
	}
	b, _ := os.ReadFile(filepath.Join(os.Getenv("VALOR_HOME"), "audits", "aaaaaaaa-1111-2222-3333-444444444444.jsonl"))
	got = append(got, string(b))
	all := strings.Join(got, "\n")
	if !strings.Contains(all, "C-001") || !strings.Contains(all, ".env:2") {
		t.Fatalf("the claims were not audited:\n%s", all)
	}
	for _, secret := range []string{tok, own} {
		if strings.Contains(all, secret) {
			t.Errorf("the audit copied a secret %q…:\n%s", secret[:8], all)
		}
	}
}
