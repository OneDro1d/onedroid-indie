// SPDX-License-Identifier: Apache-2.0

// Command onedroid is OneDroid Indie: what each ticket cost in AI tokens, the black box for Claude
// Code, the open basic pack, and `onedroid connect` to an Enterprise plane. The code is in
// internal/cli.
package main

import (
	"os"

	"github.com/OneDro1d/onedroid-indie/internal/cli"
)

func main() { os.Exit(cli.Main(os.Args[1:])) }
