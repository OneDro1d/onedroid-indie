// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package plugins

import (
	"io/fs"
	"os"
	"syscall"
)

// euid is this account; a test plays another one.
var euid = os.Geteuid

// busy is false: a file that another program has open can be replaced. A test plays Windows.
var busy = func(error) bool { return false }

// foreign says whether an account other than this one and root owns the file or folder: it can change it at any time,
// whatever the permission bits say.
func foreign(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return !ok || st.Uid != 0 && int(st.Uid) != euid()
}
