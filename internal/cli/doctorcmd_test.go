// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// doctor finds the kit's hooks whatever the binary is called (a review of #33: a copy named kitx was told "none
// of the kit's hooks").
func TestDoctorUnderAnotherName(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	cfg := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	bin := filepath.Join(t.TempDir(), "kitx")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	if _, err := recorder.InstallClaude(recorder.Store{Dir: home}, filepath.Join(cfg, "settings.json"), bin, time.Now()); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"doctor"}, nil, &out, &errb); code != 0 || strings.Contains(out.String(), "none of the kit's hooks") {
		t.Fatalf("doctor under the name kitx: %d\n%s", code, out.String())
	}
}

// doctor's exit code, and its closing line only when a finding is about a session's record.
func TestDoctorCommand(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	cfg := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	bin := filepath.Join(t.TempDir(), "valor")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)

	var out, errb bytes.Buffer
	if code := run([]string{"doctor"}, nil, &out, &errb); code != 1 || !strings.Contains(out.String(), "no Claude Code settings") {
		t.Fatalf("no settings: %d\n%s", code, out.String())
	}
	if strings.Contains(out.String(), "written into that session's record") {
		t.Errorf("closing line printed with no session finding:\n%s", out.String())
	}
	// The test binary is not named valor, so install as `onedroid init --claude` would from a real one.
	if _, err := recorder.InstallClaude(recorder.Store{Dir: home}, filepath.Join(cfg, "settings.json"), bin, time.Now()); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := run([]string{"doctor"}, nil, &out, &errb); code != 0 || !strings.HasPrefix(strings.Split(out.String(), "\n\n")[1], "OK:") {
		t.Fatalf("after init: %d\n%s", code, out.String())
	}
}
