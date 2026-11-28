package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every file the kit writes in its record folder is named in the README's "What stays on your
// machine" and in the install guide's file table, so a reader can see all of it before they
// run `init --claude`. storeNames is the list a purge deletes, so it is the list of what is written.
func TestDocsNameEveryFileInTheRecordFolder(t *testing.T) {
	read := func(parts ...string) string {
		b, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, parts...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	readme, guide := read("README.md"), read("docs", "INSTALL-CODER.md")
	section := readme[strings.Index(readme, "## What stays on your machine"):]
	section = section[:strings.Index(section, "## What it does")]
	for _, n := range storeNames {
		if !strings.Contains(section, n) {
			t.Errorf("README \"What stays on your machine\" does not name %s", n)
		}
		if !strings.Contains(guide, n) {
			t.Errorf("docs/INSTALL-CODER.md does not name %s", n)
		}
	}
	for _, n := range []string{"claude-settings.backup-", "credential", "centre.pub", "connection.json", "state.json",
		"cursors.json", "pending.json", "skipped.jsonl", "runner-refusals.jsonl", "sync.lock", "refused", "runs"} {
		if !strings.Contains(guide, n) {
			t.Errorf("docs/INSTALL-CODER.md does not name %s (written under plane/ or by init)", n)
		}
	}
	if !strings.Contains(section, "private signing key") || !strings.Contains(section, "secret") {
		t.Error("the README must say plainly that passlist.key is a private signing key to keep secret")
	}
}
