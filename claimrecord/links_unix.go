// SPDX-License-Identifier: Apache-2.0

//go:build unix

package claimrecord

import (
	"os"
	"syscall"
)

// openNoWait: opening a named pipe returns at once, so that it can be refused, instead of waiting for a writer.
const openNoWait = syscall.O_NONBLOCK

// linkCount is how many directory entries name the file. Above one, another name may sit outside --dir (a hard link
// no path check can see), so the bundle does not read it.
func linkCount(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink)
	}
	return 1
}
