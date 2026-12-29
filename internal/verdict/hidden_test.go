// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"testing"
	"time"
)

// Which calls of the record, missing from the transcript, count as hidden: what excuses one needs a signature.
func TestWhichHiddenCallsCountHeldAgainstTheRecord(t *testing.T) {
	turnEnd := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	before, after := turnEnd.Add(-time.Hour), turnEnd.Add(time.Hour)
	call := func(change func(*RecordedCall)) RecordedCall {
		c := RecordedCall{Tool: "Bash", Seq: 7, Done: 8, At: before, DoneAt: before, Answered: true}
		change(&c)
		return c
	}
	for _, c := range []struct {
		name   string
		call   RecordedCall
		hidden bool
		done   int64
		edit   bool
	}{
		{"a call", call(func(*RecordedCall) {}), true, 8, false},
		{"an edit", call(func(c *RecordedCall) { c.Tool = "Edit" }), true, 8, true},
		{"a call with no result", call(func(c *RecordedCall) { c.Answered, c.Done, c.DoneAt = false, 0, time.Time{} }), true, 7, false},
		{"a refused call", call(func(c *RecordedCall) { c.Refused = true }), false, 0, false},
		{"a sub-agent's call", call(func(c *RecordedCall) { c.SubAgent = true }), false, 0, false},
		{"a failed edit", call(func(c *RecordedCall) { c.Tool, c.Failed = "Edit", true }), false, 0, false},
		{"a call of a later turn", call(func(c *RecordedCall) { c.At, c.DoneAt = after, after }), false, 0, false},
		{"a failed edit, unsigned", call(func(c *RecordedCall) { c.Tool, c.Failed, c.Unsigned = "Edit", true, "x" }), true, 8, false},
		{"a call of a later turn, unsigned", call(func(c *RecordedCall) { c.At, c.DoneAt, c.Unsigned = after, after, "x" }), true, 8, false},
	} {
		v := Verdict{}
		v.useRecord(newComparison(&Recorded{Calls: map[string]RecordedCall{"a": c.call}}), turnEnd)
		if c.hidden != (len(v.hidden) == 1) || c.hidden && (v.hidden[0].done != c.done || v.hidden[0].edit != c.edit) {
			t.Errorf("%s: %+v", c.name, v.hidden)
		}
	}
}
