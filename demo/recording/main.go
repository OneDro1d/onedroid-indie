// SPDX-License-Identifier: Apache-2.0

// Command recording makes the recording at the top of the README. It replays one Claude Code session in a throwaway
// home: the agent's messages are scripted; `go test` really runs, and every OneDroid Indie line is what the given
// onedroid binary answered to the hooks. No Claude login is used and no tokens are spent.
//
//	go run ./demo/recording /path/to/onedroid >docs/recording.svg    the picture
//	go run ./demo/recording -text /path/to/onedroid                  the same as text
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	text := flag.Bool("text", false, "print the replay as text instead of SVG")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: go run ./demo/recording [-text] /path/to/onedroid")
		os.Exit(2)
	}
	bin, err := filepath.Abs(flag.Arg(0))
	if err != nil {
		fail(err)
	}
	scenes, version, err := run(bin)
	if err != nil {
		fail(err)
	}
	if *text {
		fmt.Println(version)
		for _, s := range scenes {
			fmt.Printf("\n[%s] %s\n%s\n", s.who, s.title, s.text)
		}
		return
	}
	version, _, _ = strings.Cut(version, " (") // "onedroid 0.6.34"
	fmt.Print(draw(scenes, version))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "recording:", err)
	os.Exit(1)
}
