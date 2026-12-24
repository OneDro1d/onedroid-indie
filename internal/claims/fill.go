// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"encoding/json"
	"strings"
)

// NoHash is an evidence pointer that names a command or a test and has no output_sha256: {"command":"…"} or
// {"test":"…"} and nothing else in it.
type NoHash struct {
	Line     int    // 1-based line in the block
	ID       string // the row's id, "" when it is not a valid one
	Evidence int    // 1-based place in the row's evidence
	Text     string // the command, or the test's name
}

// FillHashes returns the rows with an output_sha256 put into each pointer that has none, as hash gives it; a pointer
// hash has no answer for (false) stays as it is. Only the missing field is put in, at the pointer's end: every other
// byte of the rows is the agent's. An object over several lines, or a line that is not JSON, is left alone: Find names it.
//
// It is for `onedroid claims submit`, before the rows are received. A block in a reply is never filled in.
func FillHashes(raw string, hash func(NoHash) (string, bool)) string {
	if len(raw) > maxBlock {
		return raw // Find reads no row of it
	}
	lines := strings.Split(raw, "\n")
	for _, g := range groups(raw) {
		var c Claim
		if json.Unmarshal([]byte(g.line), &c) != nil {
			continue // not JSON, or the first line of an object over several
		}
		if !reID.MatchString(c.ID) {
			c.ID = ""
		}
		l, from, out := lines[g.first], 0, ""
		for _, p := range hashless(g.line) {
			if h, ok := hash(NoHash{Line: g.first + 1, ID: c.ID, Evidence: p.n, Text: p.text}); ok {
				out += l[from:p.end] + `,"output_sha256":"` + h + `"`
				from = p.end
			}
		}
		lines[g.first] = out + l[from:]
	}
	return strings.Join(lines, "\n")
}

type hashlessPointer struct {
	n, end int // its place in the evidence, and where its closing brace is in the line
	text   string
}

// hashless finds a row's pointers with no output_sha256. The last "evidence" of a row counts, as for its readers.
func hashless(line string) []hashlessPointer {
	d := json.NewDecoder(strings.NewReader(line))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []hashlessPointer
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return nil
		}
		if name, _ := k.(string); !strings.EqualFold(name, "evidence") {
			var skip json.RawMessage
			if d.Decode(&skip) != nil {
				return nil
			}
			continue
		}
		out = nil
		if t, err := d.Token(); err != nil || t != json.Delim('[') {
			return nil
		}
		for n := 1; d.More(); n++ {
			var e json.RawMessage
			if d.Decode(&e) != nil {
				return nil
			}
			if text := noHashText(e); text != "" {
				out = append(out, hashlessPointer{n: n, end: int(d.InputOffset()) - 1, text: text})
			}
		}
		if _, err := d.Token(); err != nil {
			return nil
		}
	}
	return out
}

// noHashText is the command or test a pointer names when that is all it holds, else "".
func noHashText(e json.RawMessage) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(e, &m) != nil || len(m) != 1 {
		return ""
	}
	for _, k := range []string{"command", "test"} {
		var s string
		if v, ok := m[k]; ok && json.Unmarshal(v, &s) == nil && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
