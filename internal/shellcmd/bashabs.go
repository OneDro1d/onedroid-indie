// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"path"
	"strings"
)

// BashAbs reads a folder as Git Bash does on Windows, when it starts with `/`: absolute, so it is never joined to the
// folder the session is in. `/c/x` is C:/x; any other (`/tmp`, `/usr/src`) is in Git Bash's own tree, which onedroid does not
// know, and stays as written: no Windows folder equals it.
func BashAbs(t string) (string, bool) {
	if !strings.HasPrefix(t, "/") {
		return t, false
	}
	if strings.HasPrefix(t, "//") {
		return t, true // a share
	}
	t = path.Clean(t) // before the drive is read: `/c/../tmp` is /tmp, not C:/tmp
	if len(t) >= 2 && (t[1] >= 'a' && t[1] <= 'z' || t[1] >= 'A' && t[1] <= 'Z') && (len(t) == 2 || t[2] == '/') {
		rest := t[2:]
		if rest == "" {
			rest = "/"
		}
		return strings.ToUpper(t[1:2]) + ":" + rest, true
	}
	return t, true
}
