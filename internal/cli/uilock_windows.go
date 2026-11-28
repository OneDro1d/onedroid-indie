// SPDX-License-Identifier: Apache-2.0

//go:build windows

package cli

import (
	"os"
	"syscall"
)

// tryLock opens the file at path with no sharing, so no one else can open it while it is held; errLocked when
// another holder has it. The lock lasts until the returned file is closed or the process ends.
func tryLock(path string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS,
		syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if err == syscall.Errno(32) { // ERROR_SHARING_VIOLATION
			return nil, errLocked
		}
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

// stopProcess ends the dashboard: Windows has no SIGTERM for another process (os.Process.Signal supports only Kill).
func stopProcess(p *os.Process) error { return p.Kill() }
