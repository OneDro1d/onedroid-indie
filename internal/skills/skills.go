// SPDX-License-Identifier: Apache-2.0

// Package skills holds the agent skills the kit ships, built into the binary: the claims block's
// (the agent that did the work) and the witness's. `onedroid init --claude` installs them
// into Claude Code's skills folder.
package skills

import "embed"

//go:embed claims/SKILL.md witness/SKILL.md
var files embed.FS

func read(p string) []byte {
	b, _ := files.ReadFile(p)
	return b
}

// Claims is the onedroid-claims skill (SKILL.md).
func Claims() []byte { return read("claims/SKILL.md") }

// Witness is the onedroid-witness skill (SKILL.md).
func Witness() []byte { return read("witness/SKILL.md") }

// All is every skill, by the folder name Claude Code finds it under.
func All() map[string][]byte {
	return map[string][]byte{"onedroid-claims": Claims(), "onedroid-witness": Witness()}
}
