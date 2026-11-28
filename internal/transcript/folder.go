// SPDX-License-Identifier: Apache-2.0

package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Index maps each session id to its own transcript (<root>/<folder>/<id>.jsonl, not a
// sub-agent's), reading each projects folder one level deep. When two roots hold the same id the
// first root wins, as in Roots' order.
func Index(roots []string) map[string]string {
	out := map[string]string{}
	for _, root := range roots {
		dirs, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, d := range dirs {
			if !d.IsDir() {
				continue
			}
			files, err := os.ReadDir(filepath.Join(root, d.Name()))
			if err != nil {
				continue
			}
			for _, f := range files {
				name := f.Name()
				if !f.Type().IsRegular() || !strings.HasSuffix(name, ".jsonl") || strings.HasPrefix(name, "agent-") {
					continue
				}
				id := strings.TrimSuffix(name, ".jsonl")
				if _, ok := out[id]; !ok {
					out[id] = filepath.Join(root, d.Name(), name)
				}
			}
		}
	}
	return out
}

// folderTail and folderHead are how much of a transcript Folder reads: the end first (the folder
// the session is in now), then the start (a session whose last lines carry none).
const (
	folderTail = 256 << 10
	folderHead = 64 << 10
)

// Folder returns the working folder a transcript's lines name in their "cwd": the last one in
// its final 256 KiB, else the first one in its first 64 KiB, else "". Only that field is
// decoded; no text is kept.
func Folder(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	size := st.Size()
	off := size - folderTail
	if off < 0 {
		off = 0
	}
	// The window starts inside a line unless the byte before it ends one (the review of #15: a
	// window starting on a line's first byte skipped that whole line).
	mid := false
	if off > 0 {
		b := make([]byte, 1)
		if _, err := f.ReadAt(b, off-1); err != nil || b[0] != '\n' {
			mid = true
		}
	}
	if cwd := lastCwd(io.NewSectionReader(f, off, size-off), mid); cwd != "" {
		return cwd
	}
	if off == 0 {
		return ""
	}
	return firstCwd(io.LimitReader(io.NewSectionReader(f, 0, size), folderHead))
}

type cwdLine struct {
	Cwd string `json:"cwd"`
}

func cwdOf(line []byte) string {
	if !bytes.Contains(line, []byte(`"cwd"`)) {
		return ""
	}
	var c cwdLine
	if json.Unmarshal(line, &c) != nil {
		return ""
	}
	return c.Cwd
}

// lastCwd scans r's lines for the last cwd. midLine: r starts inside a line, whose rest is skipped.
func lastCwd(r io.Reader, midLine bool) string {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), folderTail+1)
	last := ""
	first := true
	for sc.Scan() {
		if first && midLine {
			first = false
			continue
		}
		first = false
		if c := cwdOf(sc.Bytes()); c != "" {
			last = c
		}
	}
	return last
}

func firstCwd(r io.Reader) string {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), folderHead+1)
	for sc.Scan() {
		if c := cwdOf(sc.Bytes()); c != "" {
			return c
		}
	}
	return ""
}
