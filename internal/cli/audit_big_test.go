// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// A long session's transcript outgrows the read limit: the audit reads its END, where this turn's calls are, so an
// honest hash in the newest call is still found (not sent back as unproven).
func TestStopAuditReadsTheEndOfALongTranscript(t *testing.T) {
	out := "ok  example.com/reverse\n"
	h := sha(out)
	dir, tp := auditSession(t, []auditCall{{id: "toolu_v1", cmd: "go vet ./...", out: out}})
	old := verdict.MaxTranscriptBytes
	verdict.MaxTranscriptBytes = 8 << 10
	defer func() { verdict.MaxTranscriptBytes = old }()
	b, _ := os.ReadFile(tp)
	pad := strings.Repeat(`{"type":"user","message":{"role":"user","content":"`+strings.Repeat("x", 200)+`"}}`+"\n", 100) // ~20 KiB
	os.WriteFile(tp, append([]byte(pad), b...), 0o600)
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"vet ran","kind":"process","evidence":[{"command":"go vet ./...","output_sha256":"`+h+`"}]}`))
	if a["decision"] == "block" || !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Fatalf("the newest call's hash was not found in a long transcript: %v", a)
	}
}
