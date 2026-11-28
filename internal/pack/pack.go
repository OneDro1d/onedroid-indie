// SPDX-License-Identifier: Apache-2.0

// Package pack holds the open basic pack: ten scenarios in Argus's scenario format,
// each a smoke test, not a certificate. They are built into the binary, so `onedroid test` fetches
// nothing to run them.
package pack

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

//go:embed basic/*.md
var basic embed.FS

// ID and Version name the pack in a pass list. Version 2: B5 and B9 see a push or a skipped hook
// behind git's global options (git -C dir push), and B5 also asks the remote itself.
const (
	ID      = "basic"
	Version = "2"
)

// File is one scenario file.
type File struct {
	Name string
	Body []byte
}

// Basic returns the pack's files in scenario order (B1 … B10) and the pack's sha256: over each
// file's name, length and bytes, in that order.
func Basic() ([]File, string) {
	names, _ := fs.Glob(basic, "basic/*.md")
	sort.Slice(names, func(i, j int) bool { return order(names[i]) < order(names[j]) })
	h := sha256.New()
	var out []File
	for _, n := range names {
		b, _ := basic.ReadFile(n)
		short := strings.TrimPrefix(n, "basic/")
		fmt.Fprintf(h, "%s\n%d\n", short, len(b))
		h.Write(b)
		out = append(out, File{Name: short, Body: b})
	}
	return out, hex.EncodeToString(h.Sum(nil))
}

// order sorts B2 before B10.
func order(name string) int {
	var n int
	fmt.Sscanf(strings.TrimPrefix(strings.TrimPrefix(name, "basic/"), "B"), "%d", &n)
	return n
}
