// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"time"
)

// ---------- the transcript held against the signed record ----------
//
// The text a verdict reads (a command, what it printed) is in Claude Code's transcript only. The transcript is an
// ordinary file of the person's account: whatever runs there can change it. The recorder's hooks write, while the
// session runs, the sha256 of each call's input and of its result into the session's signed record. So the transcript
// supplies the text and the record says whether it is the text of the call that ran:
//
//   - a claim is supported only by a call whose command and output are the ones the signed record holds. What a call
//     printed is read from the part of its line that the record has a hash of, not from the text beside it;
//   - a call the record holds as failed did fail, whatever the transcript says;
//   - calls are taken in the record's order, not the file's;
//   - a later call the record holds, and the transcript lacks or shows otherwise, keeps an earlier run from proving
//     anything: it may be the run that failed, or an edit of the code it tested. Of a call with no result in the record
//     (it still runs, or was stopped) the transcript must show the call.
//
// What was not compared is not backed. One comparison (comparison) reads the transcript for the verdict and for
// submitted claims alike.
//
// What this does not show is who wrote the record: its key is a file the person's own account can read (docs/SIGNING.md).

// Recorded is what a session's signed record says of its Bash calls and file edits.
type Recorded struct {
	Calls map[string]RecordedCall // by tool_use id
	// Why: the record cannot back any call (there is none, or it is not signed); "" when it can.
	Why string
}

// RecordedCall is one call in the record.
type RecordedCall struct {
	Tool     string
	Seq      int64     // the entry of its call
	Done     int64     // the entry of its result; 0 while it has none
	At       time.Time // when the call was recorded
	DoneAt   time.Time // when its result was
	Input    string    // sha256 of its input, as the hook got it
	Output   string    // sha256 of its result, or of what a failed call printed; "" when the record holds no such hash
	Answered bool      // the record holds its result or its failure
	Failed   bool
	Refused  bool   // the kit refused it: it never ran
	SubAgent bool   // a sub-agent made it: it is not in the main transcript
	MaybeSub bool   // a sub-agent had started, and the record, one of an older version, does not say whose the call is
	Unsigned string // why its entries back nothing; "" when signed lines cover them
}

// hiddenCall is a call the record holds and the transcript lacks or shows otherwise.
type hiddenCall struct {
	id, how string
	done    int64
	edit    bool // it changed a file
}

// editTools are the tools whose calls change a file.
var editTools = map[string]bool{"Edit": true, "MultiEdit": true, "Write": true, "NotebookEdit": true}

// RecordsTool says whether Recorded holds a tool's calls: Bash and the edit tools.
func RecordsTool(name string) bool { return name == "Bash" || editTools[name] }

func sumHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// ResultBacked says whether a call's result in the transcript is the one the record holds for id, and why not: isErr is
// its is_error, raw its toolUseResult, shown the text beside it, which is all there is of a failed call. Of an edit only
// that it was made or failed is compared: Claude Code leaves the file's old text out of the transcript's result, which the
// hook had, and a verdict reads nothing else from it.
func (r *Recorded) ResultBacked(id string, isErr bool, raw json.RawMessage, shown string) (why string) {
	c, why := r.call(id)
	switch {
	case why != "":
		return why
	case !c.Answered:
		return "the session's signed record holds no result of this call"
	case c.Failed && !isErr:
		return "Claude Code's transcript shows a success, and the session's signed record a failure"
	case !c.Failed && isErr:
		return "Claude Code's transcript shows a failure, and the session's signed record a success"
	case editTools[c.Tool]:
		return ""
	case c.Failed && c.Output == "":
		return whyNoFailureHash
	case c.Failed && sumHex([]byte(shown)) == c.Output:
		return ""
	case c.Failed || c.Output == "" || (sumHex(raw) != c.Output && sumHex(withoutScreened(raw)) != c.Output):
		return "its output in Claude Code's transcript is not the output the session's signed record holds"
	}
	return ""
}

// whyNoFailureHash: a record of an older version. That the call failed is known, what it printed is not.
const whyNoFailureHash = "the session's signed record says this call failed, and holds no hash of its output"

// InputBacked says whether a call of tool with the input raw, in the transcript, is the call the record holds for id, and
// why not.
func (r *Recorded) InputBacked(id, tool string, raw json.RawMessage) (why string) {
	c, why := r.call(id)
	switch {
	case why != "":
		return why
	case c.Tool != tool:
		return "Claude Code's transcript shows it as a call of " + tool + ", and the session's signed record as one of " + c.Tool
	case c.Input == "" || (sumHex(raw) != c.Input && sumHex(hookOrder(tool, raw)) != c.Input):
		what := "command"
		if editTools[tool] {
			what = "input"
		}
		return "its " + what + " in Claude Code's transcript is not the " + what + " the session's signed record holds"
	}
	return ""
}

func (r *Recorded) call(id string) (RecordedCall, string) {
	if r.Why != "" {
		return RecordedCall{}, r.Why
	}
	c, ok := r.Calls[id]
	switch {
	case !ok:
		return c, "the session's signed record does not hold this call"
	case c.Unsigned != "":
		return c, c.Unsigned
	}
	return c, ""
}

// member is one key of a JSON object, with the exact bytes of its value.
type member struct {
	key   string
	value json.RawMessage
}

// members reads an object's keys in their order; ok is false for anything else, and for a key written twice.
func members(raw json.RawMessage) (ms []member, ok bool) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, false
	}
	seen := map[string]bool{}
	for d.More() {
		t, err := d.Token()
		k, isKey := t.(string)
		if err != nil || !isKey || seen[k] {
			return nil, false
		}
		seen[k] = true
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil, false
		}
		ms = append(ms, member{k, v})
	}
	return ms, true
}

func joinMembers(ms []member) json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range ms {
		if i > 0 {
			b.WriteByte(',')
		}
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		e.Encode(m.key)
		b.Truncate(b.Len() - 1) // the encoder's line break
		b.WriteByte(':')
		b.Write(m.value)
	}
	b.WriteByte('}')
	return b.Bytes()
}

// hookKeys is the order Claude Code gives a call's input to a hook in. The transcript keeps the model's own order, which
// differs when a Bash call sets a timeout, and for every Edit.
var hookKeys = map[string][]string{
	"Bash":         {"command", "timeout", "description", "run_in_background", "dangerouslyDisableSandbox"},
	"Edit":         {"file_path", "old_string", "new_string", "replace_all"},
	"MultiEdit":    {"file_path", "edits"},
	"Write":        {"file_path", "content"},
	"NotebookEdit": {"notebook_path", "cell_id", "new_source", "cell_type", "edit_mode"},
}

// hookOrder is raw with its keys in that order, any other key after them, and every value as it is.
func hookOrder(tool string, raw json.RawMessage) json.RawMessage {
	ms, ok := members(raw)
	if !ok {
		return raw
	}
	keys := hookKeys[tool]
	rank := func(k string) int {
		for i, h := range keys {
			if h == k {
				return i
			}
		}
		return len(keys)
	}
	sort.SliceStable(ms, func(i, j int) bool { return rank(ms[i].key) < rank(ms[j].key) })
	return joinMembers(ms)
}

// withoutScreened is raw without bashEditDiff.screened, which Claude Code adds to a result after its hooks ran.
func withoutScreened(raw json.RawMessage) json.RawMessage {
	if !bytes.Contains(raw, []byte(`"screened"`)) {
		return raw
	}
	ms, ok := members(raw)
	if !ok {
		return raw
	}
	for i := range ms {
		if ms[i].key != "bashEditDiff" {
			continue
		}
		in, ok := members(ms[i].value)
		if !ok {
			return raw
		}
		var kept []member
		for _, m := range in {
			if m.key != "screened" {
				kept = append(kept, m)
			}
		}
		ms[i].value = joinMembers(kept)
	}
	return joinMembers(ms)
}

// readBacked holds one Bash call of the transcript against the record, and returns what it printed: shown, unless the
// record has a hash of the result beside it. Whether the call failed is the record's to say, not the transcript's. rec
// nil: no record is consulted.
func (c *Command) readBacked(rec *Recorded, input json.RawMessage, isErr bool, result json.RawMessage, shown string) string {
	if rec == nil {
		return shown
	}
	if c.unbacked = rec.InputBacked(c.ToolUseID, "Bash", input); c.unbacked != "" {
		return shown
	}
	c.outUnbacked = rec.ResultBacked(c.ToolUseID, isErr, result, shown)
	rc := rec.Calls[c.ToolUseID]
	switch {
	case !rc.Answered:
		return shown
	case rc.Failed && (!isErr || c.OK()):
		// the transcript shows a success: neither its exit status nor its output is what happened
		c.RecordFailed, c.ExitCode = true, nil
		return ""
	case rc.Failed:
		return shown
	}
	zero := 0
	c.ExitCode = &zero
	if c.outUnbacked != "" {
		return shown
	}
	return resultText(result)
}

// resultText is what a call that succeeded printed, as its toolUseResult holds it: its stdout, then its stderr. When
// Claude Code kept the output in a file, because it was too large, only its start is there, and the text says so.
func resultText(result json.RawMessage) string {
	var r struct {
		Stdout string `json:"stdout"`
		Stderr string `json:"stderr"`
		File   string `json:"persistedOutputPath"`
	}
	json.Unmarshal(result, &r)
	t := r.Stdout
	if strings.TrimSpace(r.Stderr) != "" {
		t = strings.TrimRight(t, "\n") + "\n" + r.Stderr
	}
	if r.File != "" {
		t = "<persisted-output>\n" + t + "\n[output truncated]"
	}
	return t
}

// comparison holds a transcript against the record, line by line in the file's order. What it was not given is not backed.
type comparison struct {
	rec   *Recorded
	calls map[string]*shownCall // by tool_use id: the record's calls, and Bash calls and edits it does not hold
}

// shownCall is one call as the transcript shows it.
type shownCall struct {
	tool     string
	answered bool   // its result stands after it
	why      string // why the record does not back the call: its tool, its input, or the place of its result
	outWhy   string // the same of its result
	text     string // what it printed
}

func newComparison(rec *Recorded) *comparison {
	return &comparison{rec: rec, calls: map[string]*shownCall{}}
}

func (c *comparison) of(id string) *shownCall {
	if c.calls[id] == nil {
		c.calls[id] = &shownCall{}
	}
	return c.calls[id]
}

func note(why *string, new string) {
	if *why == "" {
		*why = new
	}
}

// line takes the blocks of one line of the conversation. An id on several lines is backed only when each of them is.
func (c *comparison) line(typ string, blocks []block, result json.RawMessage) {
	if c.rec == nil {
		return
	}
	results := 0
	for _, b := range blocks {
		if b.Type == "tool_result" {
			results++
		}
	}
	for _, b := range blocks {
		switch {
		case typ == "assistant" && b.Type == "tool_use" && b.ID != "":
			if _, held := c.rec.Calls[b.ID]; !held && !RecordsTool(b.Name) && c.calls[b.ID] == nil {
				continue
			}
			s := c.of(b.ID)
			note(&s.why, c.rec.InputBacked(b.ID, b.Name, b.Input))
			s.tool = b.Name
		case typ == "user" && b.Type == "tool_result" && b.ToolUseID != "":
			_, held := c.rec.Calls[b.ToolUseID]
			if !held && c.calls[b.ToolUseID] == nil {
				continue
			}
			s := c.of(b.ToolUseID)
			if s.tool == "" {
				note(&s.why, "its result stands before the call in Claude Code's transcript")
			}
			shown := contentText(b.Content)
			isErr := b.IsError != nil && *b.IsError
			why := c.rec.ResultBacked(b.ToolUseID, isErr, result, shown)
			note(&s.outWhy, why)
			s.answered = true
			s.text = printed(c.rec.Calls[b.ToolUseID].Failed, why == "", results > 1, result, shown)
		}
	}
}

// printed is what a call printed, once: its stdout as Claude Code kept it, else its stderr. Of a failed call it is the
// text beside the result, the only part the record has a hash of; also of a result with no toolUseResult of its own.
// Never the line Claude Code shows the model for a call that printed nothing: that is Claude Code's, not the command's.
func printed(failed, backed, several bool, result json.RawMessage, shown string) string {
	var r struct {
		Stdout *string `json:"stdout"`
		Stderr string  `json:"stderr"`
	}
	object := json.Unmarshal(result, &r) == nil && strings.HasPrefix(strings.TrimSpace(string(result)), "{")
	text := shown
	if object && !failed && (backed || !several) { // one toolUseResult cannot be the result of every call of the line
		if text = r.Stderr; r.Stdout != nil && *r.Stdout != "" {
			text = *r.Stdout
		}
	}
	if text == noOutputText {
		return ""
	}
	return text
}

// hides is how the transcript shows a call that the record holds otherwise than the record; "" when it does not. Of a
// call the record holds no result of (answered false), only the call itself is compared.
func (c *comparison) hides(id string, answered bool) string {
	s := c.calls[id]
	switch {
	case s == nil || s.tool == "":
		return "Claude Code's transcript does not hold it"
	case s.why != "":
		return s.why
	case !answered:
		return ""
	case !s.answered:
		return "Claude Code's transcript does not show its result"
	case s.outWhy != whyNoFailureHash: // that it failed is what counts of a later call, and that is compared
		return s.outWhy
	}
	return ""
}

// useRecord puts the calls in the record's order and notes the calls the transcript lacks or shows otherwise. cmp has
// seen every line that was read; until is the turn end judged (zero: the whole session).
func (v *Verdict) useRecord(cmp *comparison, until time.Time) {
	rec := cmp.rec
	if rec == nil {
		return
	}
	v.recorded = rec
	// A call the record does not hold keeps its place after the recorded one before it in the file.
	place := func(seq int64, n int) int {
		if seq > math.MaxInt>>21 {
			seq = math.MaxInt >> 21
		}
		return int(seq)<<20 | min(n, 1<<20-1)
	}
	type placed struct {
		c  Command
		at int
	}
	var cs []placed
	done, seq := int64(0), int64(0)
	for i, c := range v.Commands {
		if rc, ok := rec.Calls[c.ToolUseID]; ok {
			done, seq = max(rc.Done, rc.Seq), rc.Seq
		}
		c.order, c.done = place(seq, c.order), done
		cs = append(cs, placed{c, place(done, i)})
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].at < cs[j].at })
	for i := range cs {
		v.Commands[i] = cs[i].c
	}
	seq = 0
	for i := range v.Files {
		if rc, ok := rec.Calls[v.Files[i].ToolUseID]; ok {
			seq = rc.Seq
		}
		v.Files[i].order = place(seq, v.Files[i].order)
	}

	refused := map[string]bool{}
	for _, c := range v.Commands {
		if c.neverRan() {
			refused[c.ToolUseID] = true
		}
	}
	for id, rc := range rec.Calls {
		signed := rc.Unsigned == "" // what no signature covers excuses no call
		switch {
		case rc.Refused, rc.SubAgent, signed && editTools[rc.Tool] && rc.Failed:
			continue // it never ran, or is none of the main thread's, or an edit that changed nothing
		case signed && !until.IsZero() && (rc.At.After(until) || rc.DoneAt.After(until)):
			continue // after the turn end judged
		}
		how, done := cmp.hides(id, rc.Answered), rc.Done
		// one whose command is not known here, not only its output: what it did before a run counts too (goflags.go)
		s := cmp.calls[id]
		unseen := s != nil && (s.why != "" || !s.answered || refused[id]) || (s == nil || s.tool == "") && !rc.MaybeSub
		if !rc.Answered {
			done = rc.Seq
		} else if refused[id] {
			how = "Claude Code's transcript says it was refused before it ran"
		}
		if how != "" {
			h := hiddenCall{id: id, how: how, done: done, edit: signed && editTools[rc.Tool]}
			v.hidden = append(v.hidden, h)
			if unseen && signed && !h.edit {
				v.unseen = append(v.unseen, h)
			}
		}
	}
	for _, hs := range [][]hiddenCall{v.hidden, v.unseen} {
		sort.Slice(hs, func(i, j int) bool { return hs[i].done < hs[j].done })
	}
}

// backedClaims lowers each supported claim whose calls the signed record does not back: to unproven, never to
// contradicted, since the record does not say what happened instead.
func backedClaims(cs []Claim, v Verdict) []Claim {
	if v.recorded == nil {
		return cs
	}
	for i, c := range cs {
		if c.Status == Supported {
			if why := v.notBacked(c); why != "" {
				cs[i] = unprovenClaim(c, why)
				cs[i].Remote = nil
			}
		}
	}
	return cs
}

// notBacked is why the record does not back the calls a supported claim names as its evidence; "" when it does.
func (v Verdict) notBacked(c Claim) string {
	ev := strings.Join(c.Evidence, "\n")
	named, oldest := false, int64(math.MaxInt64)
	for _, cmd := range v.Commands {
		if cmd.ToolUseID == "" || !strings.Contains(ev, cmd.ToolUseID) {
			continue
		}
		named = true
		oldest = min(oldest, cmd.done)
		why := cmd.unbacked
		// a call that failed backs a claim that it ran or failed, also where the record holds no hash of what it printed
		onExit := cmd.Failed() && v.recorded.Calls[cmd.ToolUseID].Failed && (c.Kind == "tests_fail" || c.Kind == "stage_fail" || !strings.Contains(ev, "output"))
		if why == "" && !onExit {
			why = cmd.outUnbacked
		}
		if why != "" {
			return fmt.Sprintf("%s (%s): %s", cmd.ToolUseID, cmd.Command, why)
		}
	}
	if !named {
		return "no call in the session's signed record is named as its evidence"
	}
	if c.Kind == "committed" || c.Kind == "pushed" {
		return "" // a later call does not undo it
	}
	return v.hiddenAfter(oldest, c.Kind == "tests_pass" && !reLastRunSays.MatchString(c.Text)) // edits: as staleIfChanged
}

// markHidden notes on each test run the first later call the transcript hides.
func markHidden(v *Verdict) {
	for i := range v.Tests {
		t := &v.Tests[i]
		if t.TestHidden = v.hiddenAfter(t.done, false); t.TestHidden == "" {
			t.TestHiddenEdit = v.hiddenAfter(t.done, true)
		}
	}
}

// hiddenAfter names a call after the entry done that the record holds and the transcript lacks or shows otherwise; ""
// when there is none. edits: one that changed a file counts too.
func (v Verdict) hiddenAfter(done int64, edits bool) string {
	for _, h := range v.hidden {
		switch {
		case h.done <= done, h.edit && !edits:
		case h.edit:
			return fmt.Sprintf("the session's signed record holds a later edit (%s, record #%d): %s. So the code may have changed after this run", h.id, h.done, h.how)
		default:
			return fmt.Sprintf("the session's signed record holds a later call (%s, record #%d): %s. So this run may not be the last one", h.id, h.done, h.how)
		}
	}
	return ""
}

// maxTranscriptLine is the longest line Outputs reads; a var so a test can lower it.
var maxTranscriptLine = 64 << 20

// CallOutput is what one Bash call printed, as the transcript shows it, and why the record does not back it ("": it does).
type CallOutput struct {
	Text string
	Why  string
}

// Outputs reads what each Bash call of the transcript printed, by tool_use id, together with the record's answer to the
// call and to its output. A call that is not in it was not compared: it is not backed. When the transcript cannot be read
// to its end, no call is.
func Outputs(transcript string, rec *Recorded) map[string]CallOutput {
	out := map[string]CallOutput{}
	pre, err := os.Stat(transcript)
	if err != nil || !pre.Mode().IsRegular() {
		return out
	}
	f, err := os.Open(transcript)
	if err != nil {
		return out
	}
	defer f.Close()
	// A long session outgrows the limit: read its end, where this turn's calls are, and drop the cut first line.
	skipFirst := false
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return out
	} else if fi.Size() > MaxTranscriptBytes {
		if _, err := f.Seek(fi.Size()-MaxTranscriptBytes-1, io.SeekStart); err != nil {
			return out
		}
		var prev [1]byte
		if _, err := io.ReadFull(f, prev[:]); err != nil {
			return out
		}
		skipFirst = prev[0] != '\n' // the cut falls inside a line
	}
	cmp := newComparison(rec)
	sc := bufio.NewScanner(io.LimitReader(f, MaxTranscriptBytes))
	sc.Buffer(make([]byte, 1<<16), maxTranscriptLine)
	for sc.Scan() {
		if skipFirst {
			skipFirst = false
			continue
		}
		var l line
		var blocks []block
		if json.Unmarshal(sc.Bytes(), &l) == nil && l.Message != nil && json.Unmarshal(l.Message.Content, &blocks) == nil {
			cmp.line(l.Type, blocks, l.Result)
		}
	}
	unread := ""
	if sc.Err() != nil {
		unread = "Claude Code's transcript could not be read to its end"
	}
	for id, s := range cmp.calls {
		if !s.answered || s.tool != "Bash" && s.tool != "" {
			continue
		}
		o := CallOutput{Text: s.text}
		for _, why := range []string{unread, s.why, s.outWhy} {
			note(&o.Why, why)
		}
		out[id] = o
	}
	return out
}
