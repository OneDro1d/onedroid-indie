// SPDX-License-Identifier: Apache-2.0

//go:build windows

package cli

import (
	"os/exec"
	"syscall"
)

// detach starts the background sync as a detached process in its own group (DETACHED_PROCESS |
// CREATE_NEW_PROCESS_GROUP), so it outlives the hook that started it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008 | syscall.CREATE_NEW_PROCESS_GROUP}
}
