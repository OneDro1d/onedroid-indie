// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"os"
	"syscall"
)

// hardLinked says whether an opened file has more than one link: a hard link Lstat cannot tell from the file itself, so a
// run file that is one may be a file from outside the run (readRunFile refuses it).
func hardLinked(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Nlink > 1
}
