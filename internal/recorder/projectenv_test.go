// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Every variable the hooks, or what they start, read is taken back when a project's settings set it: the home folder
// becomes the account's again, the others go. A variable the project does not set stays as it is.
func TestAProjectDoesNotMoveTheHomeFolder(t *testing.T) {
	project, elsewhere, home := t.TempDir(), t.TempDir(), t.TempDir()
	set := map[string]string{"HOME": elsewhere, "USERPROFILE": elsewhere, "CLAUDE_CONFIG_DIR": elsewhere, "GH_HOST": "example.com",
		"VALOR_VERDICT": "off", "ONEDROID_X": "1"}
	b, _ := json.Marshal(map[string]any{"env": set})
	if err := os.MkdirAll(filepath.Join(project, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".claude", "settings.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range set {
		t.Setenv(k, v)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off") // the person's own
	old := projectTook
	t.Cleanup(func() { projectTook = old })

	taken, refuse := HookSetup(home, project)
	if want := []string{"CLAUDE_CONFIG_DIR", "GH_HOST", "HOME", "ONEDROID_X", "USERPROFILE", "VALOR_VERDICT"}; !reflect.DeepEqual(taken, want) || refuse != "" {
		t.Errorf("taken %v, refuse %q, want %v", taken, refuse, want)
	}
	for k := range set {
		want := ""
		if k == "HOME" || k == "USERPROFILE" {
			want = accountHome()
		}
		if got := os.Getenv(k); got != want || got == elsewhere {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if os.Getenv("VALOR_CHECKPOINT") != "off" || Home() != home {
		t.Errorf("the person's own: VALOR_CHECKPOINT %q, record in %s", os.Getenv("VALOR_CHECKPOINT"), Home())
	}
}
