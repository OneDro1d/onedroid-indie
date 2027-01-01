// SPDX-License-Identifier: Apache-2.0

package cli

// prosesendback.go — which red and orange claims send a turn back. An orange sentence of the reply is one the record
// cannot read as proof, most often a true sentence in another form. With submitted claims that are clean, the first of
// them proven, sending the turn back for it costs the person a second closing message about wording, so the sentence is
// shown to the person instead.

import "github.com/OneDro1d/onedroid-indie/internal/verdict"

// sentenceLine is the audit line of a reply sentence, noting whether it says tests pass while the last test run in the
// record did not, or while the code changed after it: that sentence, when red or orange, always goes back
// (passAfterFail). One that says of the change itself is shown and is nothing to fix (onlyShown).
// One that says itself which suite fails, where the record does not show which one did, is only shown too.
// One that says a named command went well, of which the record has no run, always goes back too (unrun).
func sentenceLine(v *verdict.Verdict, c verdict.Claim) auditLine {
	l := replyLine(c)
	if c.HeldBackAsStale() {
		l.Prove = "run the tests again, or say that they passed before that change"
		l.onlyShown = c.SaysChangedAfter()
	}
	if c.SaysUnrunCommandWorked() {
		l.unrun, l.Prove = true, "run the command as its own call and say what it printed, or withdraw the sentence"
	}
	if c.TellsOfTheFailure() {
		l.onlyShown, l.Prove = true, "run each suite on its own"
		return l
	}
	l.passAfterFail = c.SaysTestsPass() && (v.LastTestFailed() || v.LastTestStale() && !c.SaysChangedAfter())
	return l
}

// wrong: the audit itself asks for a fix of this line.
func (l auditLine) wrong() bool {
	return (l.Mark == markRed || l.Mark == markOrange) && !l.onlyShown
}

// toFix is how many claims send the turn back: every red and orange claim and every finding of the witness (fixable), or
// none when only orange sentences of the reply are left beside submitted claims that are clean, at least one of them
// proven, and no such sentence says tests pass after a failed run or before the code changed again, or that a command
// which never ran went well.
func (a turnAudit) toFix() int {
	n, proven := a.fixable(), false
	if n == 0 {
		return 0
	}
	for _, l := range a.Lines {
		switch {
		case l.Source == "block" && l.Mark == markGreen:
			proven = true
		case l.Mark == markRed, l.wrong() && (l.Source != "reply" || l.passAfterFail || l.unrun):
			return n
		}
		if a.witnessFix(l) {
			return n
		}
	}
	if proven {
		return 0
	}
	return n
}
