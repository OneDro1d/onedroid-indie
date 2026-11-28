// SPDX-License-Identifier: Apache-2.0

//go:build linux && (amd64 || arm64)

package recorder

import (
	"runtime"
	"syscall"
	"unsafe"
)

// exchangeOnce exchanges the entries at a and b in one step, renameat2(RENAME_EXCHANGE), as the checker's xchg() does:
// the name is never missing, so a look and the open after it can see the two sides. syscall has no SYS_RENAMEAT2 on
// amd64, so the number is here (amd64 316, arm64 276).
func exchangeOnce(a, b string) (ok, atomic bool) {
	nr := uintptr(316)
	if runtime.GOARCH == "arm64" {
		nr = 276
	}
	pa, err := syscall.BytePtrFromString(a)
	if err != nil {
		return false, true
	}
	pb, err := syscall.BytePtrFromString(b)
	if err != nil {
		return false, true
	}
	const atFDCWD, renameExchange = -100, 2
	fd := atFDCWD
	_, _, e := syscall.Syscall6(nr, uintptr(fd), uintptr(unsafe.Pointer(pa)), uintptr(fd), uintptr(unsafe.Pointer(pb)), renameExchange, 0)
	return e == 0, true
}
