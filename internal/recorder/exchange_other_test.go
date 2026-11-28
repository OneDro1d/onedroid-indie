// SPDX-License-Identifier: Apache-2.0

//go:build unix && !(linux && (amd64 || arm64))

package recorder

// exchangeOnce: no renameat2 here; the caller exchanges by three renames.
func exchangeOnce(a, b string) (ok, atomic bool) { return false, false }
