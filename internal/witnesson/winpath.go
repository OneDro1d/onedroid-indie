// SPDX-License-Identifier: Apache-2.0

package witnesson

import (
	"runtime"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// goos is runtime.GOOS; a test sets it to read a command as Windows does.
var goos = runtime.GOOS

// bashAbsOnWindows reads a folder that starts with `/` as Git Bash does on Windows (shellcmd.BashAbs): `/c/x` is C:/x,
// never joined to the call's folder. On any other system, and for any other folder, it says no.
func bashAbsOnWindows(p string) (string, bool) {
	if goos != "windows" {
		return "", false
	}
	return shellcmd.BashAbs(p)
}
