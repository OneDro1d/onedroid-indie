// SPDX-License-Identifier: Apache-2.0

package plugins

import (
	"errors"
	"io/fs"
	"syscall"
)

// foreign is false: Windows files have no owner id to compare.
func foreign(fs.FileInfo) bool { return false }

// busy says whether err can come from a file that another program has open: "Access is denied" for replacing it, or
// ERROR_SHARING_VIOLATION. A folder nobody may write to gives the first one too.
var busy = func(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.Errno(32))
}
