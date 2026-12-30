// SPDX-License-Identifier: Apache-2.0

package safefile

import "io/fs"

func foreign(fs.FileInfo) bool { return false }
