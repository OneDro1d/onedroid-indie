// SPDX-License-Identifier: Apache-2.0

// Package claims reads the agent's claims block: the auditor's part of the OneDroid claims process
// (claims-standard SPEC.md sections 4a and 12, draft 0.4). The agent
// ends a turn with one fenced block, info string `onedroid-claims`, one JSON object per line, one
// per claim it makes about its own work, each with evidence pointers.
//
// The block is the agent's own (VR-I10): Find returns its exact bytes and their sha256, and the
// problems it sees, but never edits, completes or reorders it. A message without a block is "no
// claims block", never filled in.
package claims

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Info is the fence's info string.
const Info = "onedroid-claims"

// Kinds are the format's claim kinds (SPEC.md section 4).
var Kinds = []string{"figure", "arithmetic", "quote", "citation", "negative", "comparison", "process", "rule", "promise",
	"page-internal", "other"}

const (
	maxBlock = 64 << 10
	maxText  = 2000
)

var (
	reID     = regexp.MustCompile(`^C-[0-9]{3,}$`)
	reHex64  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reRecord = regexp.MustCompile(`^[^#\s]{1,128}#[0-9]{1,18}$`) // the kit's own sequences are never negative
	reFence  = regexp.MustCompile("^(`{3,}|~{3,})[ \t]*" + Info + "[ \t]*$")
)

// Block is what Find saw.
type Block struct {
	Found    bool     `json:"found"`
	Raw      string   `json:"-"`      // the exact bytes between the fences
	SHA256   string   `json:"sha256"` // of Raw
	Rows     int      `json:"rows"`   // non-blank lines
	Valid    int      `json:"valid"`  // rows with no problem
	Problems []string `json:"problems,omitempty"`
}

// bounds finds the LAST onedroid-claims block among lines: the opening fence line's index (-1: none), the closing
// fence line's index (len(lines) when the block is not closed), and whether it is closed.
func bounds(lines []string) (start, end int, closed bool) {
	start, fence := -1, ""
	for i, l := range lines {
		t := strings.TrimRight(l, "\r\n")
		if m := reFence.FindStringSubmatch(strings.TrimLeft(t, " ")); m != nil && len(t)-len(strings.TrimLeft(t, " ")) <= 3 {
			start, fence = i, m[1]
		}
	}
	if start < 0 {
		return -1, 0, false
	}
	for i := start + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" && len(t) >= len(fence) {
			return start, i, true
		}
	}
	return start, len(lines), false
}

// Strip returns message without its claims block (the fence lines and all between): what the agent said in prose.
// A message without a block is returned as it is.
func Strip(message string) string {
	lines := strings.SplitAfter(message, "\n")
	start, end, _ := bounds(lines)
	if start < 0 {
		return message
	}
	if end < len(lines) {
		end++
	}
	return strings.Join(lines[:start], "") + strings.Join(lines[end:], "")
}

// Checked is one row of a block with the problems the format finds in it (none: a valid row).
type Checked struct {
	Claim
	Line     int      // 1-based line in the block
	Problems []string // empty when the row is valid
}

// CheckedRows returns every row of the block that carries an id, each with its own problems: Find's checks, row by
// row, so a reader can say which claim is not valid and why.
func CheckedRows(raw string) []Checked {
	var out []Checked
	seen := map[string]bool{}
	for _, g := range groups(raw) {
		if g.last > g.first {
			continue
		}
		var c Claim
		if json.Unmarshal([]byte(strings.TrimSpace(g.line)), &c) != nil || c.ID == "" {
			continue
		}
		out = append(out, Checked{Claim: c, Line: g.first + 1, Problems: checkRow(g.line, seen)})
	}
	return out
}

// Find takes the LAST onedroid-claims block in message. Raw is the text between the opening and the
// closing fence lines, byte for byte; a block with no closing fence runs to the end of the message
// and says so.
func Find(message string) Block {
	lines := strings.SplitAfter(message, "\n")
	var b Block
	start, end, closed := bounds(lines)
	if start < 0 {
		return b
	}
	b.Found = true
	b.Raw = strings.Join(lines[start+1:end], "")
	if closed {
		// the newline before the closing fence belongs to the fence line
		b.Raw = strings.TrimSuffix(strings.TrimSuffix(b.Raw, "\n"), "\r")
	} else {
		b.Problems = append(b.Problems, "the block has no closing fence: it runs to the end of the message")
	}
	sum := sha256.Sum256([]byte(b.Raw))
	b.SHA256 = hex.EncodeToString(sum[:])
	if len(b.Raw) > maxBlock {
		b.Problems = append(b.Problems, fmt.Sprintf("the block is %d bytes, more than %d: its rows were not read", len(b.Raw), maxBlock))
		return b
	}
	seen := map[string]bool{}
	for _, g := range groups(b.Raw) {
		b.Rows++
		if g.last > g.first {
			b.Problems = append(b.Problems, fmt.Sprintf("lines %d-%d: one claim object spans %d lines: one line per claim, no line break inside an object",
				g.first+1, g.last+1, g.last-g.first+1))
			continue
		}
		ps := checkRow(g.line, seen)
		for _, p := range ps {
			b.Problems = append(b.Problems, fmt.Sprintf("line %d: %s", g.first+1, p))
		}
		if len(ps) == 0 {
			b.Valid++
		}
	}
	if b.Rows == 0 {
		b.Problems = append(b.Problems, "the block is empty")
	}
	return b
}

// group is one row of a block as Find and Rows both read it: a non-blank line, or the lines one object spans
// (first < last), which is ONE invalid row, not one per fragment.
type group struct {
	first, last int // 0-based line numbers
	line        string
}

// groups splits a block's bytes into rows. Find and Rows share it, so the rows a witness is offered are the rows the
// format check counted.
func groups(raw string) []group {
	var out []group
	rows := strings.Split(raw, "\n")
	for n := 0; n < len(rows); n++ {
		line := strings.TrimRight(rows[n], "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		end := n
		if depth := braceDepth(line); depth > 0 {
			for end+1 < len(rows) && depth > 0 {
				end++
				depth += braceDepth(rows[end])
			}
		}
		out = append(out, group{first: n, last: end, line: line})
		n = end
	}
	return out
}

// braceDepth is how many JSON objects or arrays a line opens and leaves open (negative when it closes more), counting
// braces and brackets outside strings only.
func braceDepth(line string) int {
	depth, inStr, esc := 0, false, false
	for _, r := range line {
		switch {
		case esc:
			esc = false
		case inStr && r == '\\':
			esc = true
		case r == '"':
			inStr = !inStr
		case inStr:
		case r == '{' || r == '[':
			depth++
		case r == '}' || r == ']':
			depth--
		}
	}
	return depth
}

// row is one claim as the format reads it; unknown fields are refused by checkRow.
type row struct {
	ID        string            `json:"id"`
	Text      string            `json:"text"`
	Kind      string            `json:"kind"`
	Checkable *bool             `json:"checkable,omitempty"`
	Evidence  []json.RawMessage `json:"evidence"`
	Note      string            `json:"note,omitempty"`
	Expect    json.RawMessage   `json:"expect,omitempty"` // "pass" or "fail": what the cited test output should show
	Quote     json.RawMessage   `json:"quote,omitempty"`  // the exact text the cited command or test output should contain
}

func checkRow(line string, seen map[string]bool) []string {
	var r row
	d := json.NewDecoder(strings.NewReader(line))
	d.DisallowUnknownFields()
	if err := d.Decode(&r); err != nil {
		return []string{"not a claim object: " + err.Error()}
	}
	// nothing but spaces after the object: d.More() alone takes a stray "}" or "]" for the end of the stream, and a
	// `{…}}` line would count valid here while every line-by-line reader (Rows, check.py) refuses it
	if rest := strings.TrimSpace(line[d.InputOffset():]); rest != "" {
		if d.More() {
			return []string{"more than one JSON value on the line"}
		}
		return []string{fmt.Sprintf("text after the claim object: %q", truncate(rest, 20))}
	}
	var p []string
	switch {
	case !reID.MatchString(r.ID):
		p = append(p, fmt.Sprintf("id %q is not C-001, C-002, …", r.ID))
	case seen[r.ID]:
		p = append(p, fmt.Sprintf("id %s twice", r.ID))
	}
	seen[r.ID] = true
	if strings.TrimSpace(r.Text) == "" || len(r.Text) > maxText {
		p = append(p, fmt.Sprintf("text is 1 to %d characters", maxText))
	}
	if !isKind(r.Kind) {
		p = append(p, fmt.Sprintf("kind %q is not one of %s", r.Kind, strings.Join(Kinds, ", ")))
	}
	if len(r.Evidence) == 0 && r.Kind != "promise" {
		p = append(p, "no evidence pointer (a promise is the only kind without one)")
	}
	for i, e := range r.Evidence {
		if why := checkEvidence(e); why != "" {
			p = append(p, fmt.Sprintf("evidence %d: %s", i+1, why))
		}
	}
	// expect is read as raw JSON, so a number or a null is a problem of this row, not a row that fails to read at all
	if len(r.Expect) > 0 {
		switch {
		case (Claim{Expect: r.Expect}).ExpectValue() == "":
			p = append(p, fmt.Sprintf(`expect %s is not "pass" or "fail"`, truncate(string(r.Expect), 20)))
		case !hasOutputPointer(r.Evidence):
			p = append(p, "expect needs a command or test output pointer")
		}
	}
	// quote is read as raw JSON too: a number, a null or an empty string is a problem of this row
	if len(r.Quote) > 0 {
		switch {
		case (Claim{Quote: r.Quote}).QuoteValue() == "":
			p = append(p, fmt.Sprintf("quote %s is not a string of 1 to %d characters", truncate(string(r.Quote), 20), MaxQuote))
		case len(r.Expect) > 0:
			p = append(p, "quote and expect cannot be on the same row: expect is for test output, quote for text in an output")
		case !hasOutputPointer(r.Evidence):
			p = append(p, "quote needs a command or test output pointer")
		}
	}
	return p
}

// MaxQuote is the longest quote, in characters: the witness's quote.in-source takes 1 to 4000.
const MaxQuote = 4000

// hasOutputPointer says whether a row cites the output of a command or a test: a valid {command, output_sha256} or
// {test, output_sha256} pointer. Only such a row can say what that output should show (expect).
func hasOutputPointer(evidence []json.RawMessage) bool {
	for _, e := range evidence {
		var m map[string]json.RawMessage
		if json.Unmarshal(e, &m) != nil || checkEvidence(e) != "" {
			continue
		}
		if _, ok := m["output_sha256"]; ok {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func isKind(k string) bool {
	for _, x := range Kinds {
		if k == x {
			return true
		}
	}
	return false
}

// checkEvidence holds a pointer to one of the four shapes: a file and line; a
// test name and the sha256 of its output; a command and the sha256 of its output; record rows as
// <session>#<sequence>.
func checkEvidence(raw json.RawMessage) string {
	var m map[string]json.RawMessage
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := d.Decode(&m); err != nil {
		return "not an object"
	}
	str := func(k string) (string, bool) {
		var s string
		v, ok := m[k]
		return s, ok && json.Unmarshal(v, &s) == nil && strings.TrimSpace(s) != ""
	}
	keys := func(want ...string) bool {
		if len(m) != len(want) {
			return false
		}
		for _, k := range want {
			if _, ok := m[k]; !ok {
				return false
			}
		}
		return true
	}
	switch {
	case keys("file", "line"):
		var n int
		if _, ok := str("file"); !ok || json.Unmarshal(m["line"], &n) != nil || n < 1 {
			return "a file pointer is {\"file\": \"path\", \"line\": 1 or more}"
		}
	case keys("test", "output_sha256"), keys("command", "output_sha256"):
		h, _ := str("output_sha256")
		_, okT := str("test")
		_, okC := str("command")
		if (!okT && !okC) || !reHex64.MatchString(h) {
			return "a test or command pointer names it and the sha256 of its output (64 lowercase hex)"
		}
	case keys("record"):
		r, ok := str("record")
		if !ok || !reRecord.MatchString(r) {
			return "a record pointer is \"<session>#<sequence>\""
		}
	default:
		return "not one of {file, line}, {test, output_sha256}, {command, output_sha256}, {record}"
	}
	return ""
}

// Claim is one row as a witness reads it: the id, the text, the kind, the evidence pointers and the optional expect, as
// written. Rows reads them from a block's bytes; it never changes the block.
type Claim struct {
	ID       string            `json:"id"`
	Text     string            `json:"text"`
	Kind     string            `json:"kind"`
	Evidence []json.RawMessage `json:"evidence"`
	Expect   json.RawMessage   `json:"expect,omitempty"` // as written; ExpectValue is what it means
	Quote    json.RawMessage   `json:"quote,omitempty"`  // as written; QuoteValue is what it means
}

// ExpectValue is the row's expect, "pass" or "fail", and "" when the row has none or holds anything else (checkRow names
// that as a problem of the row). It is never inferred from the row's text.
func (c Claim) ExpectValue() string {
	var s string
	if json.Unmarshal(c.Expect, &s) != nil || (s != "pass" && s != "fail") {
		return ""
	}
	return s
}

// QuoteValue is the row's quote: the exact text its cited command or test output should contain. It is "" when the row has
// none or holds anything but a string of 1 to MaxQuote characters (checkRow names that as a problem of the row). It is
// never inferred from the row's text.
func (c Claim) QuoteValue() string {
	var s string
	if json.Unmarshal(c.Quote, &s) != nil || s == "" || utf8.RuneCountInString(s) > MaxQuote {
		return ""
	}
	return s
}

// Rows returns the block's rows that carry an id (a row with problems is still a claim a witness can
// decide; a line that is not an object with an id is skipped, and Find already named it). Rows are Find's rows: lines
// inside an object that spans several lines are never offered on their own.
func Rows(raw string) []Claim {
	var out []Claim
	for _, g := range groups(raw) {
		if g.last > g.first {
			continue
		}
		var c Claim
		if json.Unmarshal([]byte(strings.TrimSpace(g.line)), &c) == nil && c.ID != "" {
			out = append(out, c)
		}
	}
	return out
}

// AskText is what the Stop hook answers when it asks for a block. Claude Code shows it to the person in full,
// labelled "Stop hook reported a problem", so it is one short line; the format, the pointer shapes, the kinds
// and an example live in the onedroid-claims skill that `init --claude` installs.
const AskText = "OneDroid Indie: Write this turn's claims to onedroid-claims.jsonl (one JSON object per line, no record pointers; " +
	"the onedroid-claims skill has the format), run `onedroid claims submit onedroid-claims.jsonl`, then end with one line saying what you did. " +
	"Off: onedroid claims ask off, or onedroid claims ask off --session for this session only"

// SessionText is what the agent is told at each session start (startup, resume, /clear, compaction: each a new
// context) with the claims ask on, so it hands over its
// claims without being asked (an ask is shown to the person as "Stop hook reported a problem": noise to avoid).
const SessionText = "This session is recorded by OneDroid Indie. When a turn changes something (files, commands), hand over your claims " +
	"about it before your last line: Write the rows to onedroid-claims.jsonl, then `onedroid claims submit onedroid-claims.jsonl` " +
	"as its own Bash call, as the onedroid-claims skill shows. " +
	"Indie checks each claim against the session record when the turn ends and sends back any it cannot prove."
