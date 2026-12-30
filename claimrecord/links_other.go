// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package claimrecord

import "os"

const openNoWait = 0

// linkCount is not read on this platform (os.FileInfo carries no link count here): hard links are not checked.
func linkCount(os.FileInfo) uint64 { return 1 }
