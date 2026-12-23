// SPDX-License-Identifier: Apache-2.0

package witnessline

import "fmt"

// Answer is what a saved turn audit keeps of the witness's answer for one claim, as far as the counts need it.
type Answer struct {
	Method  string `json:"method"`
	Outcome string `json:"outcome"`
}

// Saved is a turn's saved word as `onedroid show` and the dashboard print it: "witness: 1 supported, 1 quote found, …;
// 12 credits". Any other text, such as the not-checked line, comes back as it is. The counts come from the claims' own
// answers when the audit holds them, because a word saved before v0.6.35 counted a found quote as a supported claim.
func Saved(word string, answers []Answer) string {
	saved, credits, ok := ReadWord(word)
	if !ok {
		return word
	}
	var c Counts
	for _, a := range answers {
		c.Add(a.Method, a.Outcome)
	}
	if c.Answered() == 0 {
		c = saved
	}
	return fmt.Sprintf("witness: %s; %d credits", c.Line(), credits)
}
