// Package valorline writes and reads Valor's commit-message lines.
//
// One self-contained line per model, parsed anywhere in a message (squash merges and editors
// move and merge paragraphs):
//
//	Valor: id=01JB... ticket=ABC-123 model=claude-opus-5-5 in=12034 out=8811 cr=402113 cw5=20110 cw1h=88000
//
// in input, out output, cr cache read, cw5 5-minute cache write, cw1h 1-hour cache write.
// Fast mode is its own model key (claude-opus-5-5:fast). ticket=- is the "no ticket" bucket.
// id is one per attributed range; (id, model) counts once however many times a line is
// copied (cherry-pick, re-squash, a concatenated squash message).
package valorline

import (
	"crypto/rand"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/transcript"
)

// NoTicket is the ticket field of a line with no key.
const NoTicket = "-"

// Line is one Valor line.
type Line struct {
	ID     string            `json:"id"`
	Ticket string            `json:"ticket"`
	Model  string            `json:"model"` // a price key: the model, or "<model>:fast"
	Tokens transcript.Tokens `json:"tokens"`
}

// String is the line as written into a message.
func (l Line) String() string {
	t := l.Ticket
	if t == "" {
		t = NoTicket
	}
	k := l.Tokens
	return fmt.Sprintf("Valor: id=%s ticket=%s model=%s in=%d out=%d cr=%d cw5=%d cw1h=%d",
		l.ID, t, l.Model, k.Input, k.Output, k.CacheRead, k.CacheWrite5m, k.CacheWrite1h)
}

// Key is what a line counts once by.
func (l Line) Key() string { return l.ID + "\x00" + l.Model }

// HasTicket says whether the line names a ticket.
func (l Line) HasTicket() bool { return l.Ticket != "" && l.Ticket != NoTicket }

// reLine finds a line anywhere: at a line start, after list or quote marks a squash or a
// reply may add ("* ", "- ", "> "), with a word boundary before "Valor:".
var reLine = regexp.MustCompile(`(?m)^[ \t*>\-]*Valor:[ \t]+(.*?)[ \t]*\r?$`)

var knownField = map[string]bool{"id": true, "ticket": true, "model": true, "in": true, "out": true, "cr": true, "cw5": true, "cw1h": true}

// Parse reads every Valor line of a message. A line without an id or a model, or with a
// count that is not a whole number, is not a Valor line. Unknown fields (a later v=) are
// skipped.
func Parse(msg string) []Line {
	var out []Line
	for _, m := range reLine.FindAllStringSubmatch(msg, -1) {
		l, ok := parseFields(m[1])
		if ok {
			out = append(out, l)
		}
	}
	return out
}

func parseFields(s string) (Line, bool) {
	var l Line
	seen := map[string]bool{}
	for _, f := range strings.Fields(s) {
		k, v, ok := strings.Cut(f, "=")
		if !ok || !knownField[k] || seen[k] {
			continue
		}
		seen[k] = true
		num := func() (int64, bool) {
			n, err := strconv.ParseInt(v, 10, 64)
			return n, err == nil && n >= 0
		}
		switch k {
		case "id":
			l.ID = v
		case "ticket":
			l.Ticket = v
		case "model":
			l.Model = v
		default:
			n, ok := num()
			if !ok {
				return Line{}, false
			}
			switch k {
			case "in":
				l.Tokens.Input = n
			case "out":
				l.Tokens.Output = n
			case "cr":
				l.Tokens.CacheRead = n
			case "cw5":
				l.Tokens.CacheWrite5m = n
			case "cw1h":
				l.Tokens.CacheWrite1h = n
			}
		}
	}
	if l.ID == "" || l.Model == "" {
		return Line{}, false
	}
	// A ticket or model outside [A-Za-z0-9._:#-] is not one Valor wrote: the line would carry
	// markup into the PR comment (a | breaking the table, an @mention, an image link) or a
	// formula into finance's spreadsheet (review 26 Oct, "before the repo goes public").
	if !Safe(l.Model) || (l.Ticket != "" && l.Ticket != NoTicket && !Safe(l.Ticket)) {
		return Line{}, false
	}
	if l.Ticket == "" {
		l.Ticket = NoTicket
	}
	return l, true
}

// Dedupe keeps each (id, model) once. Two copies with different counts (an amend that
// replaced the line and an old copy of it) keep the larger: an amend only ever extends a
// range.
func Dedupe(lines []Line) []Line {
	at := map[string]int{}
	var out []Line
	for _, l := range lines {
		if i, ok := at[l.Key()]; ok {
			if l.Tokens.Total() > out[i].Tokens.Total() {
				out[i] = l
			}
			continue
		}
		at[l.Key()] = len(out)
		out = append(out, l)
	}
	return out
}

// Strip removes every Valor line from a message, and a paragraph left empty by it.
func Strip(msg string) string { return strip(msg, func(Line) bool { return true }) }

// StripID removes the Valor lines of one range (id) and leaves every other line: an amend
// replaces its own commit's lines, never those a squash brought in (review 26 Oct, bug 7).
func StripID(msg, id string) string {
	if id == "" {
		return msg
	}
	return strip(msg, func(l Line) bool { return l.ID == id })
}

func strip(msg string, drop func(Line) bool) string {
	lines := strings.Split(msg, "\n")
	var out []string
	removed := false
	for _, ln := range lines {
		if m := reLine.FindStringSubmatch(ln); m != nil {
			if l, ok := parseFields(m[1]); ok && drop(l) {
				removed = true
				continue
			}
		}
		out = append(out, ln)
	}
	if !removed {
		return msg
	}
	// Collapse the blank lines a removed paragraph leaves.
	var res []string
	for i, ln := range out {
		if strings.TrimSpace(ln) == "" && i > 0 && strings.TrimSpace(out[i-1]) == "" {
			continue
		}
		res = append(res, ln)
	}
	return strings.Join(res, "\n")
}

var reTrailer = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*:[ \t]`)

// Insert puts lines into a message: into the trailer block when the message ends with one
// (before its first trailer, so a closing Co-Authored-By stays last), else as a paragraph of
// their own at the end of the text. Comment lines (starting with comment, "#" by default)
// and git's scissors at the end of an editor buffer stay below.
func Insert(msg string, lines []Line, comment string) string {
	if len(lines) == 0 {
		return msg
	}
	if comment == "" {
		comment = "#"
	}
	// `git commit -v` (or commit.verbose): git cuts the message at its scissors line and
	// drops everything below it, the diff included. The lines go above it (review 26 Oct,
	// bug 5).
	msg, below := cutScissors(msg, comment)
	all := strings.Split(msg, "\n")
	// The text ends where the trailing comment block starts.
	end := len(all)
	for end > 0 {
		t := strings.TrimSpace(all[end-1])
		if t == "" || strings.HasPrefix(all[end-1], comment) {
			end--
			continue
		}
		break
	}
	text, tail := all[:end], all[end:]
	var ls []string
	for _, l := range lines {
		ls = append(ls, l.String())
	}
	// The last paragraph of the text, if it is not the first one.
	start := len(text)
	for start > 0 && strings.TrimSpace(text[start-1]) != "" {
		start--
	}
	// Trailers right under the subject, with no blank line (a hook that appends a
	// Signed-off-by to a one-line message): git reads them as the trailer block too. The
	// subject gets its blank line, then Valor's lines and the trailers.
	glued := start == 0 && len(text) > 1
	if glued {
		start = 1
	}
	isTrailers := start > 0 && start < len(text)
	for _, ln := range text[start:] {
		if !reTrailer.MatchString(ln) && !strings.HasPrefix(ln, " ") {
			isTrailers = false
			break
		}
	}
	var out []string
	switch {
	case len(text) == 0:
		out = append(out, ls...)
	case isTrailers && glued:
		out = append(out, text[0], "")
		out = append(out, ls...)
		out = append(out, text[1:]...)
	case isTrailers:
		out = append(out, text[:start]...)
		out = append(out, ls...)
		out = append(out, text[start:]...)
	default:
		out = append(out, text...)
		out = append(out, "")
		out = append(out, ls...)
	}
	return strings.Join(out, "\n") + "\n" + strings.Join(tail, "\n") + below
}

// scissors is the line git writes above the diff in a verbose commit's editor buffer, after
// the comment character and a space (wt-status.c, cut_line).
const scissors = "------------------------ >8 ------------------------"

// cutScissors splits a message at git's scissors line: above is the message, below (from the
// scissors line on, with the newline before it) is what git drops. No scissors: below is "".
func cutScissors(msg, comment string) (above, below string) {
	if comment == "" {
		comment = "#"
	}
	start := 0
	for start <= len(msg) {
		end := strings.IndexByte(msg[start:], '\n')
		ln := msg[start:]
		if end >= 0 {
			ln = msg[start : start+end]
		}
		if strings.TrimRight(ln, "\r") == comment+" "+scissors {
			if start == 0 {
				return "", msg
			}
			return msg[:start-1], msg[start-1:]
		}
		if end < 0 {
			break
		}
		start += end + 1
	}
	return msg, ""
}

// HasText says whether a message holds anything but comment lines, blank lines and Valor
// lines (git aborts a commit whose message is empty; Valor must not make it non-empty).
// verbatim: no line is a comment (git commit -m keeps a line starting with "#").
func HasText(msg, comment string, verbatim bool) bool {
	if comment == "" {
		comment = "#"
	}
	// The diff below a verbose commit's scissors is not message text: a message empty above
	// them must stay empty, so git still aborts.
	msg, _ = cutScissors(msg, comment)
	for _, ln := range strings.Split(Strip(msg), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		if !verbatim && strings.HasPrefix(ln, comment) {
			continue
		}
		return true
	}
	return false
}

// HasID says whether a message holds a line of a range.
func HasID(msg, id string) bool {
	for _, l := range Parse(msg) {
		if l.ID == id {
			return true
		}
	}
	return false
}

// Safe says whether a ticket or model holds only [A-Za-z0-9._:#-], the characters a Valor
// line may carry in those fields.
func Safe(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !safeRune(r) {
			return false
		}
	}
	return true
}

func safeRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:#-", r)
}

// Lines builds one line per model of a range, in model order. A ticket Parse would refuse
// becomes the no-ticket bucket, and a model's other characters become "-", so every line
// written can be read back and its spend is never dropped.
func Lines(id, ticket string, byModel map[string]transcript.Tokens) []Line {
	if ticket != "" && ticket != NoTicket && !Safe(ticket) {
		ticket = NoTicket
	}
	var keys []string
	for k, t := range byModel {
		if t.Total() > 0 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []Line
	for _, k := range keys {
		out = append(out, Line{ID: id, Ticket: ticket, Model: safeModel(k), Tokens: byModel[k]})
	}
	return out
}

func safeModel(m string) string {
	if Safe(m) {
		return m
	}
	b := []rune(m)
	for i, r := range b {
		if !safeRune(r) {
			b[i] = '-'
		}
	}
	if len(b) == 0 {
		return "unknown"
	}
	return string(b)
}

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewID is a ULID: 48 bits of milliseconds and 80 random bits, 26 characters.
func NewID(now time.Time) string {
	var b [16]byte
	ms := uint64(now.UnixMilli())
	for i := 5; i >= 0; i-- {
		b[i] = byte(ms)
		ms >>= 8
	}
	if _, err := rand.Read(b[6:]); err != nil {
		for i := 6; i < 16; i++ {
			b[i] = byte(now.UnixNano() >> (i * 3))
		}
	}
	// 128 bits as 26 base-32 digits (the first carries 3 bits).
	var out [26]byte
	var acc uint64
	bits := 0
	idx := 25
	for i := 15; i >= 0; i-- {
		acc |= uint64(b[i]) << bits
		bits += 8
		for bits >= 5 && idx >= 0 {
			out[idx] = crockford[acc&31]
			acc >>= 5
			bits -= 5
			idx--
		}
	}
	for idx >= 0 {
		out[idx] = crockford[acc&31]
		acc >>= 5
		idx--
	}
	return string(out[:])
}
