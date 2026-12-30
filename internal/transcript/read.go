package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/prices"
)

// Tokens are one message's counts. CacheWrite5m and CacheWrite1h together are the cache
// write (usage.cache_creation_input_tokens); the 1-hour part is
// usage.cache_creation.ephemeral_1h_input_tokens.
type Tokens struct {
	Input        int64 `json:"in"`
	Output       int64 `json:"out"`
	CacheRead    int64 `json:"cr"`
	CacheWrite5m int64 `json:"cw5"`
	CacheWrite1h int64 `json:"cw1h"`
}

// CacheWrite is both cache-write tiers together.
func (t Tokens) CacheWrite() int64 { return t.CacheWrite5m + t.CacheWrite1h }

// Total is every token counted.
func (t Tokens) Total() int64 { return t.Input + t.Output + t.CacheRead + t.CacheWrite() }

// Add adds u to t.
func (t *Tokens) Add(u Tokens) {
	t.Input += u.Input
	t.Output += u.Output
	t.CacheRead += u.CacheRead
	t.CacheWrite5m += u.CacheWrite5m
	t.CacheWrite1h += u.CacheWrite1h
}

func (t Tokens) minus(u Tokens) Tokens {
	d := func(a, b int64) int64 {
		if a > b {
			return a - b
		}
		return 0
	}
	return Tokens{d(t.Input, u.Input), d(t.Output, u.Output), d(t.CacheRead, u.CacheRead), d(t.CacheWrite5m, u.CacheWrite5m), d(t.CacheWrite1h, u.CacheWrite1h)}
}

// Message is one assistant message, counted once.
type Message struct {
	ID        string    `json:"id"`
	Session   string    `json:"session"`
	File      string    `json:"file"`
	Sub       bool      `json:"sub,omitempty"`
	Sidechain bool      `json:"sidechain,omitempty"`
	Model     string    `json:"model"` // normalised (prices.NormModel)
	At        time.Time `json:"at"`
	CWD       string    `json:"cwd,omitempty"`
	Branch    string    `json:"branch,omitempty"`
	Fast      bool      `json:"fast,omitempty"`
	Tokens    Tokens    `json:"tokens"`
	// Adjust: a later line of a message already handed over carried more output; Tokens is
	// what it adds (non-consecutive lines of one message across two reads).
	Adjust bool `json:"adjust,omitempty"`
	// Turn is the turn of its file the message belongs to: the number of prompts read in
	// that file before it (see FileState.Turn).
	Turn int `json:"turn,omitempty"`
	// Tools are the message's tool calls, in memory only (for the attribution's path
	// matching). Never written to the state.
	Tools []ToolCall `json:"-"`

	lastLine int64
}

// ToolCall is one tool call of a message: the tool's name and its input (raw JSON).
type ToolCall struct {
	Name  string
	Input json.RawMessage
}

// TurnInfo is what the attribution keeps about one turn of a file: the repository folders
// its tool calls named, split into edited and only read, and the owners decided when the
// turn ended. Folders only, never text.
type TurnInfo struct {
	N      int      `json:"n"`
	Edit   []string `json:"edit,omitempty"`
	Read   []string `json:"read,omitempty"`
	Owners []string `json:"owners,omitempty"`
	Ended  bool     `json:"ended,omitempty"`
}

// Observer sees a file's lines in order while it is read: each prompt (a new turn starts)
// and each assistant line's tool calls. The attribution keeps its per-file state in the
// FileState it is handed (Turns, Sticky), so it moves with the offsets.
type Observer interface {
	// Prompt: a user prompt was read; st.Turn is already the new turn's number. The text is
	// handed over for the ticket pattern only and must not be kept.
	Prompt(st *FileState, f File, text string)
	// Tools: an assistant line of turn st.Turn called tools.
	Tools(st *FileState, f File, cwd, branch string, calls []ToolCall)
}

// done is a message already handed over, remembered to catch a later line of it.
type done struct {
	ID     string `json:"id"`
	Tokens Tokens `json:"tokens"`
}

// doneKept bounds how many handed-over messages a file's state remembers.
const doneKept = 256

// FileState is where a file's reading stands: the byte offset after the last complete
// line read, the messages not handed over yet, and the last ones handed over.
type FileState struct {
	Offset int64      `json:"offset"`
	Size   int64      `json:"size"`
	Open   []*Message `json:"open,omitempty"`
	Done   []done     `json:"done,omitempty"`
	// Turn counts the prompts read in this file; Turns and Sticky are the attribution's
	// (see Observer).
	Turn   int        `json:"turn,omitempty"`
	Turns  []TurnInfo `json:"turns,omitempty"`
	Sticky []string   `json:"sticky,omitempty"`
}

// Options steer one read.
type Options struct {
	// Since: lines stamped before it are skipped.
	Since time.Time
	// Until: lines stamped at or after it are skipped (a backfill stops where the mark began).
	Until time.Time
	// Deadline: reading stops at the first line after it; the state resumes there.
	Deadline time.Time
	// MaxBytes: when more than this many bytes lie past the offset, only this many are read and the
	// result is Partial; the state resumes there. 0 reads to the end.
	MaxBytes int64
	// Final hands over every open message. Otherwise the message of the last line read stays
	// open, since its next lines may not be written yet.
	Final bool
	// Observer, when set, sees prompts and tool calls in file order.
	Observer Observer
}

// Skips count the lines left out, by why.
type Skips struct {
	Resumed   int `json:"resumed"`   // carried over from the conversation a resumed session continued
	Synthetic int `json:"synthetic"` // model <synthetic> (Claude Code's own placeholder messages)
	Malformed int `json:"malformed"`
	Early     int `json:"early"` // stamped before Options.Since
}

func (s *Skips) add(o Skips) {
	s.Resumed += o.Resumed
	s.Synthetic += o.Synthetic
	s.Malformed += o.Malformed
	s.Early += o.Early
}

// Result is what one read gave.
type Result struct {
	Messages []Message
	Partial  bool // stopped by the deadline
	Capped   bool // more than Options.MaxBytes lay past the offset: the rest is for the next read
	Bytes    int64
	Skips    Skips
}

const deadlineEvery = 64

// ReadFile reads a file from its state's offset and hands over the messages completed.
// A line without its line break is not read (it is still being written); a file that
// shrank was written anew and is read from the start.
func ReadFile(f File, st *FileState, opt Options) (Result, error) {
	var res Result
	// Look before opening: opening a FIFO with no writer blocks, and a device (/dev/zero) never ends.
	pre, err := os.Stat(f.Path)
	if err != nil {
		return res, err
	}
	if !pre.Mode().IsRegular() {
		return res, fmt.Errorf("%s is not a regular file", filepath.Base(f.Path))
	}
	fh, err := os.Open(f.Path)
	if err != nil {
		return res, err
	}
	defer fh.Close()
	info, err := fh.Stat()
	if err != nil {
		return res, err
	}
	if !info.Mode().IsRegular() { // swapped between the two looks
		return res, fmt.Errorf("%s is not a regular file", filepath.Base(f.Path))
	}
	if info.Size() < st.Offset {
		*st = FileState{}
	}
	st.Size = info.Size()
	if _, err := fh.Seek(st.Offset, io.SeekStart); err != nil {
		return res, err
	}
	open := map[string]*Message{}
	for _, m := range st.Open {
		open[m.ID] = m
	}
	doneAt := map[string]int{}
	for i, d := range st.Done {
		doneAt[d.ID] = i
	}
	var order []*Message
	order = append(order, st.Open...)
	var adjusts []Message

	var src io.Reader = fh
	if opt.MaxBytes > 0 {
		src = io.LimitReader(fh, opt.MaxBytes)
		if info.Size()-st.Offset > opt.MaxBytes {
			// The rest waits for the next read, which resumes at the offset. Not Partial: like the end of a
			// file, the cut falls on a line boundary, and a later line of a message handed over is counted
			// as its next part (Adjust), so open messages need not pile up in the state.
			res.Capped = true
		}
	}
	r := bufio.NewReaderSize(src, 1<<20)
	pos := st.Offset
	var lineNo int64
	for {
		if !opt.Deadline.IsZero() && lineNo%deadlineEvery == 0 && time.Now().After(opt.Deadline) {
			res.Partial = true
			break
		}
		line, err := readLine(r)
		if err != nil {
			break // EOF, or a last line still being written
		}
		lineNo++
		start := pos
		pos += int64(len(line))
		body := bytes.TrimRight(line, "\r\n")
		if text, ok := promptOf(body, f); ok {
			st.Turn++
			if opt.Observer != nil {
				opt.Observer.Prompt(st, f, text)
			}
			continue
		}
		m, skip := parseLine(body, f, opt)
		res.Skips.add(skip)
		if m == nil {
			continue
		}
		m.lastLine = start
		m.Turn = st.Turn
		if opt.Observer != nil && len(m.Tools) > 0 {
			opt.Observer.Tools(st, f, m.CWD, m.Branch, m.Tools)
		}
		if cur, ok := open[m.ID]; ok {
			merge(cur, m)
			continue
		}
		if i, ok := doneAt[m.ID]; ok {
			prev := st.Done[i].Tokens
			if m.Tokens.Output > prev.Output {
				d := *m
				d.Tokens = m.Tokens.minus(prev)
				d.Adjust = true
				d.Tools = nil
				st.Done[i].Tokens = m.Tokens
				if d.Tokens.Total() > 0 {
					adjusts = append(adjusts, d)
				}
			}
			continue
		}
		open[m.ID] = m
		order = append(order, m)
	}
	res.Bytes = pos - st.Offset
	st.Offset = pos

	// Hand over every open message but the one of the last line read (unless Final).
	var keep *Message
	if !opt.Final && !res.Partial {
		for _, m := range order {
			if keep == nil || m.lastLine > keep.lastLine {
				keep = m
			}
		}
	}
	st.Open = nil
	for _, m := range order {
		if m == keep {
			st.Open = append(st.Open, m)
			continue
		}
		if res.Partial && !opt.Final {
			// Stopped early: the rest of the file may hold more lines of any of them.
			st.Open = append(st.Open, m)
			continue
		}
		st.Done = append(st.Done, done{ID: m.ID, Tokens: m.Tokens})
		if m.Tokens.Total() > 0 {
			res.Messages = append(res.Messages, *m)
		}
	}
	res.Messages = append(res.Messages, adjusts...)
	if len(st.Done) > doneKept {
		st.Done = append([]done(nil), st.Done[len(st.Done)-doneKept:]...)
	}
	return res, nil
}

// readLine returns one line with its line break, or an error when no complete line is left.
func readLine(r *bufio.Reader) ([]byte, error) {
	var acc []byte
	for {
		b, err := r.ReadSlice('\n')
		if err == nil {
			if acc == nil {
				return b, nil
			}
			return append(acc, b...), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			acc = append(acc, b...)
			continue
		}
		return nil, err
	}
}

// merge folds a later line of an open message into it: the line with the most output
// gives the counts (a tie takes the later line), tool inputs add up.
func merge(cur, m *Message) {
	if m.Tokens.Output >= cur.Tokens.Output {
		cur.Tokens = m.Tokens
		cur.Fast = m.Fast
	}
	if cur.Model == "" {
		cur.Model = m.Model
	}
	if cur.CWD == "" {
		cur.CWD = m.CWD
	}
	if cur.Branch == "" {
		cur.Branch = m.Branch
	}
	cur.Tools = append(cur.Tools, m.Tools...)
	if m.lastLine > cur.lastLine {
		cur.lastLine = m.lastLine
	}
}

type rawLine struct {
	Type        string `json:"type"`
	SessionID   string `json:"sessionId"`
	Timestamp   string `json:"timestamp"`
	CWD         string `json:"cwd"`
	GitBranch   string `json:"gitBranch"`
	IsSidechain bool   `json:"isSidechain"`
	RequestID   string `json:"requestId"`
	UUID        string `json:"uuid"`
	Copied
	Message *struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Usage   json.RawMessage `json:"usage"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type block struct {
	Type  string          `json:"type"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// Copied is what a line says of the session it was copied from. forkedFrom names that session, on every copied line. The
// copy that `claude -p --resume ID --fork-session` writes has none: there only the assistant's lines have a mark,
// requestSessionId, the session that made the request.
type Copied struct {
	ForkedFrom  fork    `json:"forkedFrom"`
	RequestedBy textual `json:"requestSessionId"`
}

// Another shape than Claude Code's names no session, and the line still counts.
type (
	fork    string
	textual string
)

func (k *fork) UnmarshalJSON(b []byte) error {
	var v struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(b, &v)
	*k = fork(v.SessionID)
	return nil
}

func (k *textual) UnmarshalJSON(b []byte) error {
	var v string
	_ = json.Unmarshal(b, &v)
	*k = textual(v)
	return nil
}

// From is the other sessions the line names, none for a line of session's own.
func (c Copied) From(session string) []string {
	var out []string
	for _, id := range []string{string(c.ForkedFrom), string(c.RequestedBy)} {
		if id != "" && id != session {
			out = append(out, id)
		}
	}
	return out
}

// carriedOver: a line that a resumed session took over from the conversation it continued. It is that one's, counted in its
// own file. Claude Code left the earlier sessionId on such a line; since about 2.1.335 it writes the new one there, and
// names the earlier session beside it (Copied). The sub-agents' files it copies whole: their lines keep the earlier sessionId.
func carriedOver(sessionID string, c Copied, f File) bool {
	return sessionID != "" && sessionID != f.Session || len(c.From(f.Session)) > 0
}

var assistantMark = []byte(`"assistant"`)

func parseLine(line []byte, f File, opt Options) (*Message, Skips) {
	var sk Skips
	if !bytes.Contains(line, assistantMark) {
		return nil, sk
	}
	var j rawLine
	if err := json.Unmarshal(line, &j); err != nil {
		sk.Malformed++
		return nil, sk
	}
	if j.Type != "assistant" || j.Message == nil {
		return nil, sk
	}
	if carriedOver(j.SessionID, j.Copied, f) {
		sk.Resumed++
		return nil, sk
	}
	var at time.Time
	if j.Timestamp != "" {
		if t, err := time.Parse(time.RFC3339Nano, j.Timestamp); err == nil {
			at = t.UTC()
		}
	}
	if !opt.Until.IsZero() && !at.IsZero() && !at.Before(opt.Until) {
		return nil, sk
	}
	if !opt.Since.IsZero() && !at.IsZero() && at.Before(opt.Since) {
		sk.Early++
		return nil, sk
	}
	model := prices.NormModel(j.Message.Model)
	if model == "<synthetic>" {
		sk.Synthetic++
		return nil, sk
	}
	id := j.Message.ID
	if id == "" {
		id = j.RequestID
	}
	if id == "" {
		id = j.UUID
	}
	if id == "" {
		sk.Malformed++
		return nil, sk
	}
	tok, fast := tokensOf(j.Message.Usage)
	branch := j.GitBranch
	if branch == "HEAD" {
		branch = ""
	}
	m := &Message{
		ID: id, Session: f.Session, File: f.Path, Sub: f.Sub, Sidechain: j.IsSidechain,
		Model: model, At: at, CWD: j.CWD, Branch: branch, Fast: fast, Tokens: tok,
	}
	if c := bytes.TrimSpace(j.Message.Content); len(c) > 0 && c[0] == '[' {
		var bs []block
		if json.Unmarshal(c, &bs) == nil {
			for _, b := range bs {
				if b.Type == "tool_use" && len(b.Input) > 0 {
					m.Tools = append(m.Tools, ToolCall{Name: b.Name, Input: b.Input})
				}
			}
		}
	}
	return m, sk
}

var (
	userMark       = []byte(`"user"`)
	toolResultMark = []byte(`"tool_result"`)
)

type rawUser struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	Copied
	IsMeta           bool `json:"isMeta"`
	IsCompactSummary bool `json:"isCompactSummary"`
	Message          *struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// promptOf says whether a line is a person's prompt (a new turn), and its text. A tool's
// result, Claude Code's own meta lines and a compaction summary are not prompts; neither
// is a line a resumed session carried over. The text is for the ticket pattern only.
func promptOf(line []byte, f File) (string, bool) {
	if !bytes.Contains(line, userMark) || bytes.Contains(line, toolResultMark) {
		return "", false
	}
	var u rawUser
	if json.Unmarshal(line, &u) != nil || u.Type != "user" || u.Message == nil || u.IsMeta || u.IsCompactSummary {
		return "", false
	}
	if carriedOver(u.SessionID, u.Copied, f) {
		return "", false
	}
	c := bytes.TrimSpace(u.Message.Content)
	if len(c) == 0 {
		return "", false
	}
	if c[0] == '"' {
		var t string
		if json.Unmarshal(c, &t) != nil {
			return "", false
		}
		return t, true
	}
	if c[0] != '[' {
		return "", false
	}
	var bs []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(c, &bs) != nil {
		return "", false
	}
	var parts []string
	for _, b := range bs {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "\n"), true
}

// FirstPrompt reads a transcript from its start to its first prompt (at most limit bytes)
// and hands the prompt's text to fn, for the ticket pattern only. It answers false when
// no prompt was found within the limit.
func FirstPrompt(f File, limit int64, fn func(text string)) bool {
	fh, err := os.Open(f.Path)
	if err != nil {
		return false
	}
	defer fh.Close()
	r := bufio.NewReaderSize(io.LimitReader(fh, limit), 1<<20)
	for {
		line, err := readLine(r)
		if err != nil {
			return false
		}
		if text, ok := promptOf(bytes.TrimRight(line, "\r\n"), f); ok {
			fn(text)
			return true
		}
	}
}

// tokensOf reads a usage object: its top level, or the sum of its iterations when the top
// level is all zeros (measured). A number that is not a finite count is 0.
func tokensOf(raw json.RawMessage) (Tokens, bool) {
	var u map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &u) != nil || u == nil {
		return Tokens{}, false
	}
	fast := false
	if s, ok := u["speed"]; ok {
		var v string
		fast = json.Unmarshal(s, &v) == nil && v == "fast"
	}
	top := oneUsage(u)
	if top.Total() > 0 {
		return top, fast
	}
	var its []map[string]json.RawMessage
	if it, ok := u["iterations"]; !ok || json.Unmarshal(it, &its) != nil {
		return top, fast
	}
	var sum Tokens
	for _, x := range its {
		sum.Add(oneUsage(x))
	}
	return sum, fast
}

func oneUsage(u map[string]json.RawMessage) Tokens {
	write := num(u["cache_creation_input_tokens"])
	var hour int64
	if cc, ok := u["cache_creation"]; ok {
		var c map[string]json.RawMessage
		if json.Unmarshal(cc, &c) == nil {
			hour = num(c["ephemeral_1h_input_tokens"])
		}
	}
	if hour > write {
		hour = write
	}
	return Tokens{
		Input:        num(u["input_tokens"]),
		Output:       num(u["output_tokens"]),
		CacheRead:    num(u["cache_read_input_tokens"]),
		CacheWrite5m: write - hour,
		CacheWrite1h: hour,
	}
}

func num(raw json.RawMessage) int64 {
	if len(raw) == 0 {
		return 0
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f > 1e15 {
		return 0
	}
	return int64(f)
}

// Key is what totals are kept by: the model and whether it ran in fast mode.
type Key struct {
	Model string `json:"model"`
	Fast  bool   `json:"fast,omitempty"`
}

// Total is one model's tokens and messages.
type Total struct {
	Key
	Tokens   Tokens `json:"tokens"`
	Messages int    `json:"messages"`
}

// Totals adds messages up per model (and fast mode), sorted by model.
func Totals(msgs []Message) []Total {
	by := map[Key]*Total{}
	for _, m := range msgs {
		k := Key{Model: m.Model, Fast: m.Fast}
		t := by[k]
		if t == nil {
			t = &Total{Key: k}
			by[k] = t
		}
		t.Tokens.Add(m.Tokens)
		if !m.Adjust {
			t.Messages++
		}
	}
	out := make([]Total, 0, len(by))
	for _, t := range by {
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Model != out[j].Model {
			return out[i].Model < out[j].Model
		}
		return !out[i].Fast && out[j].Fast
	})
	return out
}
