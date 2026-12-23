// SPDX-License-Identifier: Apache-2.0

// Package demo holds the three demo scenarios as shell scripts. `onedroid demo` runs these same files out of the binary, so
// there is one copy: what a clone runs with `sh demo/run-all.sh` is what the installed program runs.
package demo

import "embed"

// Scripts are run-all.sh and what it needs. live.sh is left out: it runs Claude Code and spends real tokens.
//
//go:embed run-all.sh lib.sh 1-caught-overclaim.sh 2-leaked-key.sh 3-cost-per-commit.sh
var Scripts embed.FS
