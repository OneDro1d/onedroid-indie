// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import "syscall"

// oNonblock: an open of a FIFO swapped in after the look returns at once instead of waiting for a writer.
const oNonblock = syscall.O_NONBLOCK
