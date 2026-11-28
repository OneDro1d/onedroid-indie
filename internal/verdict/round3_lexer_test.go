// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 3 (A): a recorded line the tokenizer does not fully understand never supports a claim.
func TestLexerConstructsNeverSupportAClaim(t *testing.T) {
	for _, cmd := range []string{
		"echo $'a\\' ; go test ./... ; true \\''",
		"echo ${x:-; go test ./... ; }",
		"go() { echo fake; }; go test ./...",
		"shopt -s expand_aliases\nalias go=true\ngo test ./...",
		"bash -n -c 'go test ./...'",
		"sh -nc 'go test ./...'",
		"export PATH=/tmp/fake:$PATH; go test ./...",
		"export GOFLAGS=-run=XXX; go test ./...",
		"GOFLAGS=-run=X; go test ./...",
		"go\\\ntest ./...",
		"echo a ; go test ./...",
	} {
		if c := statusOf(t, cmd, 0, sayTests, "tests_pass"); c.Status == Supported {
			t.Errorf("tests pass: %q is supported: %+v", cmd, c)
		}
		if c := statusOf(t, cmd, 0, sayRan, "ran"); c.Status == Supported {
			t.Errorf("ran: %q is supported: %+v", cmd, c)
		}
	}
	for _, cmd := range []string{"git() { echo fake; }; git push", "export PATH=/tmp/fake:$PATH\ngit push origin main"} {
		if c := statusOf(t, cmd, 0, "I pushed it.", "pushed"); c.Status == Supported {
			t.Errorf("pushed: %q is supported: %+v", cmd, c)
		}
	}
}

// The honest heredoc commit stays supported: a $(cat <<'EOF' ... EOF) used as an argument is understood.
func TestHeredocCommitStaysSupported(t *testing.T) {
	cmd := "git commit -m \"$(cat <<'EOF'\nfix the thing\n\nbody with ${not_expanded} and $'x'\nEOF\n)\""
	if c := statusOf(t, cmd, 0, "I committed the change.", "committed"); c.Status != Supported {
		t.Errorf("%+v", c)
	}
}
