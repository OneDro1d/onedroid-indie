package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Two local files of one name, from different folders, are told apart in the report without naming either folder.
func TestAuditReportTellsApartTwoFilesOfOneName(t *testing.T) {
	runs := t.TempDir()
	run := filepath.Join(runs, "a-run")
	if err := os.WriteFile(filepath.Join(runs, "a-run.sources.json"), []byte(`[{"file":"/home/me/a/notes.md"},{"url":"https://example.com/"},{"file":"/home/me/b/notes.md"},{"file":"/home/me/c/notes.md"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := loadReportSources(run)
	want := []string{"notes.md", "https://example.com/", "notes.md #2", "notes.md #3"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sources %q, want %q", got, want)
	}
}
