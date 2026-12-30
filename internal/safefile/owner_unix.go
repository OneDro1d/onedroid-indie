// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package safefile

import (
	"io/fs"
	"os"
	"syscall"
)

// euid is this account; a test plays another one.
var euid = os.Geteuid

// foreign says whether an account other than this one owns the folder: it can open it again at any time. Root owns every
// folder in effect, so root is told of none, and a folder of root's is judged by its mode.
func foreign(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && euid() != 0 && st.Uid != 0 && int(st.Uid) != euid()
}
