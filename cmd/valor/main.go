// SPDX-License-Identifier: Apache-2.0

// Command valor is the old name of `onedroid`, kept as an alias for one release, so that
// `go install …/cmd/valor@dev` and the hooks already installed under that name keep working. It
// runs the same code and says once per call (never from a hook) that the name has changed.
package main

import (
	"os"

	"github.com/OneDro1d/onedroid-indie/internal/cli"
)

func main() {
	if !cli.AliasQuiet(os.Args[1:]) {
		os.Stderr.WriteString(cli.AliasNote)
	}
	os.Exit(cli.Main(os.Args[1:]))
}
