// SPDX-License-Identifier: Apache-2.0

package plugins

import "io/fs"

// foreign is false: Windows files have no owner id to compare.
func foreign(fs.FileInfo) bool { return false }
