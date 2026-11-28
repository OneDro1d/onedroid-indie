// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"os/exec"
	"syscall"
)

// detach puts the background sync in its own session, so it outlives the hook that started it and
// no signal to the hook's process group reaches it. Its standard streams stay closed (nil).
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
