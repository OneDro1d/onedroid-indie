// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package recorder

// oNonblock: no FIFOs to guard against here.
const oNonblock = 0
