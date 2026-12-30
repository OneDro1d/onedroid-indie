// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// TestMainAtATerminal is no test of its own: the one below starts it in a terminal of its own.
func TestMainAtATerminal(t *testing.T) {
	if args := os.Getenv("PLAINTERM_ARGS"); args != "" {
		os.Exit(Main(strings.Fields(args)))
	}
}

// The program itself, at a real terminal (util-linux's script makes one): a prompt with a character that turns the text
// around is shown with its code, also from a record that an older onedroid wrote. In a pipe it is as it was.
func TestShowAtATerminalIsPlain(t *testing.T) {
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("no script(1) here")
	}
	home := textHome(t)
	in := "{\"session_id\":\"s1\",\"prompt\":\"run \u202e txt.exe\"}"
	recorder.Hook(recorder.Store{Dir: home}, "UserPromptSubmit", strings.NewReader(in), time.Now())
	cmd := exec.Command(script, "-qec", os.Args[0]+" -test.run=^TestMainAtATerminal$", filepath.Join(t.TempDir(), "typescript"))
	cmd.Env = append(os.Environ(), "PLAINTERM_ARGS=show s1")
	b, err := cmd.CombinedOutput()
	if out := string(b); err != nil || !strings.Contains(out, "run <U+202E> txt.exe") || strings.Contains(out, "\u202e") {
		t.Errorf("at a terminal: %v %q", err, out)
	}
	piped := exec.Command(os.Args[0], "-test.run=^TestMainAtATerminal$")
	piped.Env = cmd.Env
	if b, err := piped.CombinedOutput(); err != nil || !strings.Contains(string(b), "run \u202e txt.exe") {
		t.Errorf("in a pipe: %v %q", err, b)
	}
}
