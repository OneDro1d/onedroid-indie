//go:build !windows

package proc

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

// On Linux a process's command line is read with its argument boundaries (the NULs) kept.
// (info exists only off Windows, so this test lives in a !windows file.)
func TestCmdlineKeepsArguments(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/proc is Linux")
	}
	if len(os.Args) < 2 {
		t.Skip("the test binary has one argument")
	}
	cmd, _ := info(os.Getpid())
	if !strings.Contains(cmd, "\x00") {
		t.Errorf("command line lost its argument boundaries: %q", cmd)
	}
}
