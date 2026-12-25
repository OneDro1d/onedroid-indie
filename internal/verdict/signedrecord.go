// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
//     anything: it may be the run that failed.
//
// What this does not show is who wrote the record: its key is a file the person's own account can read (docs/SIGNING.md).

// Recorded is what a session's signed record says of its Bash calls and file edits.
type Recorded struct {
	Calls map[string]RecordedCall // by tool_use id
	// Why: the record cannot back any call (there is none, or it is not signed); "" when it can.
	Why string
	// SubAgentCall says whether a call the main transcript lacks is a sub-agent's, for a record that does not say so
	// itself (RecordedCall.SubAgent). nil: none is.
	SubAgentCall func(id string) bool
}

// RecordedCall is one call in the record.
type RecordedCall struct {
	Tool     string
	Seq      int64     // the entry of its call
	Done     int64     // the entry of its result; 0 while it has none
	At       time.Time // when the call was recorded
	Input    string    // sha256 of its input, as the hook got it
	Output   string    // sha256 of its result, or of what a failed call printed; "" when the record holds no such hash
	Answered bool      // the record holds its result or its failure
	Failed   bool
	Refused  bool   // the kit refused it: it never ran
	SubAgent bool   // a sub-agent made it: it is not in the main transcript
	Unsigned string // why its entries back nothing; "" when signed lines cover them
}

// hiddenCall is a call the record holds and the transcript lacks or shows otherwise.
type hiddenCall struct {
	id, how string
	done    int64
}

// editTools are the tools whose calls change a file.
var editTools = map[string]bool{"Edit": true, "MultiEdit": true, "Write": true, "NotebookEdit": true}

// RecordsTool says whether Recorded holds a tool's calls: Bash and the edit tools.
func RecordsTool(name string) bool { return name == "Bash" || editTools[name] }

func sumHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// OutputBacked says whether a call's result in the transcript is the one the record holds for id, and why not: raw is
// its toolUseResult, shown the text beside it, which is all there is of a failed call.
func (r *Recorded) OutputBacked(id string, raw json.RawMessage, shown string) (why string) {
	c, why := r.call(id)
	switch {
	case why != "":
		return why
	case !c.Answered:
		return "the session's signed record holds no result of this call"
	case c.Failed && c.Output == "":
		return "the session's signed record says this call failed, and holds no hash of its output"
	case c.Failed && sumHex([]byte(shown)) == c.Output:
		return ""
	case c.Failed || c.Output == "" || (sumHex(raw) != c.Output && sumHex(withoutScreened(raw)) != c.Output):
		return "its output in Claude Code's transcript is not the output the session's signed record holds"
	}
	return ""
}

// InputBacked says whether raw, a call's input in the transcript, is the input the record holds for id, and why not.
func (r *Recorded) InputBacked(id string, raw json.RawMessage) (why string) {
	c, why := r.call(id)
	if why != "" {
		return why
	}
	if c.Input == "" || (sumHex(raw) != c.Input && sumHex(hookOrder(raw)) != c.Input) {
		return "its command in Claude Code's transcript is not the command the session's signed record holds"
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

// hookKeys is the order Claude Code gives a Bash call's input to a hook in. The transcript keeps the model's own order,
// which differs when the call sets a timeout.
var hookKeys = []string{"command", "timeout", "description", "run_in_background", "dangerouslyDisableSandbox"}

// hookOrder is raw with its keys in that order, any other key after them, and every value as it is.
func hookOrder(raw json.RawMessage) json.RawMessage {
	ms, ok := members(raw)
	if !ok {
		return raw
	}
	rank := func(k string) int {
		for i, h := range hookKeys {
			if h == k {
				return i
			}
		}
		return len(hookKeys)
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
// record has a hash of the result beside it. rec nil: no record is consulted.
func (c *Command) readBacked(rec *Recorded, input, result json.RawMessage, shown string) string {
	if rec == nil {
		return shown
	}
	if c.unbacked = rec.InputBacked(c.ToolUseID, input); c.unbacked != "" {
		return shown
	}
	failed := rec.Calls[c.ToolUseID].Failed
	c.outUnbacked = rec.OutputBacked(c.ToolUseID, result, shown)
	switch {
	case failed && c.OK():
		// the transcript shows a success: neither its exit status nor its output is what happened
		c.RecordFailed, c.ExitCode = true, nil
		return ""
	case failed || c.outUnbacked != "":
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

// useRecord puts the calls in the record's order and notes the calls the transcript lacks or shows otherwise. called is
// every call the main transcript holds, by id; until is the turn end judged (zero: the whole session).
func (v *Verdict) useRecord(rec *Recorded, called map[string]bool, until time.Time) {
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

	shown := map[string]string{}
	for _, c := range v.Commands {
		switch rc := rec.Calls[c.ToolUseID]; {
		case c.neverRan() && rc.Answered:
			shown[c.ToolUseID] = "Claude Code's transcript says it was refused before it ran"
		case c.unbacked != "":
			shown[c.ToolUseID] = c.unbacked
		}
	}
	for id, rc := range rec.Calls {
		if !rc.Answered || rc.Refused || rc.SubAgent || !until.IsZero() && rc.At.After(until) {
			continue
		}
		how := shown[id]
		if how == "" && !called[id] && !(rec.SubAgentCall != nil && rec.SubAgentCall(id)) {
			how = "Claude Code's transcript does not hold it"
		}
		if how != "" {
			v.hidden = append(v.hidden, hiddenCall{id: id, how: how, done: rc.Done})
		}
	}
	sort.Slice(v.hidden, func(i, j int) bool { return v.hidden[i].done < v.hidden[j].done })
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
	for _, h := range v.hidden {
		if h.done > oldest {
			return fmt.Sprintf("the session's signed record holds a later call (%s, record #%d) and %s, so this run may not be the last one", h.id, h.done, h.how)
		}
	}
	return ""
}

// Unbacked reads the transcript and says of each Bash call why the record does not back its command or its output, by
// tool_use id. A call the record backs is not in it. An id on several lines is backed only when each of them is.
func Unbacked(transcript string, rec *Recorded) map[string]string {
	out := map[string]string{}
	f, err := os.Open(transcript)
	if err != nil {
		return out
	}
	defer f.Close()
	bash := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var l line
		var blocks []block
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Message == nil || json.Unmarshal(l.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			id, why := b.ID, ""
			switch {
			case l.Type == "assistant" && b.Type == "tool_use" && b.Name == "Bash":
				bash[id] = true
				why = rec.InputBacked(id, b.Input)
			case l.Type == "user" && b.Type == "tool_result" && bash[b.ToolUseID]:
				id = b.ToolUseID
				why = rec.OutputBacked(id, l.Result, contentText(b.Content))
			}
			if why != "" && out[id] == "" {
				out[id] = why
			}
		}
	}
	return out
}
