// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// A settings file written before several sources were allowed holds one kind and still applies to the whole run.
func TestAuditSettingsOfOneKindStillRead(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ json, want string }{
		{`{"kind":"file"}`, "[file]"},
		{`{"kind":"url"}`, "[url]"},
		{`{}`, "[url]"},
		{`{"kind":"file","kinds":["url","file","url"]}`, "[url file url]"},
		{`{"kinds":["banana","file"]}`, "[url file]"},
	} {
		run := filepath.Join(dir, "r")
		if err := os.WriteFile(filepath.Join(dir, "r.onedroid.json"), []byte(tc.json), 0o644); err != nil {
			t.Fatal(err)
		}
		set, err := loadAuditSettings(run)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(set.sourceKinds()); got != tc.want {
			t.Errorf("%s: kinds %s, want %s", tc.json, got, tc.want)
		}
	}
}
