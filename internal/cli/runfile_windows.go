// SPDX-License-Identifier: Apache-2.0

//go:build windows

package cli

import "os"

// hardLinked is false on Windows: os.FileInfo carries no link count there (a known limit of readRunFile).
func hardLinked(os.FileInfo) bool { return false }
