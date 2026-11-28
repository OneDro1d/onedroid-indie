// SPDX-License-Identifier: Apache-2.0

//go:build unix

package claimrecord

import (
	"os"
	"syscall"
)

// linkCount is how many directory entries name the file. Above one, another name may sit outside --dir (a hard link
// no path check can see), so the bundle does not read it.
func linkCount(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink)
	}
	return 1
}
