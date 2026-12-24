// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
)

// The claims skill's example block is one the kit accepts (checked by the claims package's own test of
// AskText too), it names the pointer shapes an agent may write, and it tells the agent not to write record
// pointers (the spec owner's decision of 12 Nov: an agent cannot know a row's sequence).
func TestClaimsSkill(t *testing.T) {
	s := string(Claims())
	for _, want := range []string{"name: onedroid-claims", "description:", "onedroid claims submit onedroid-claims.jsonl",
		"Write tool", "onedroid claims submit <<'EOF'", `"file"`, `"command"`,
		"Do not write record pointers", "relative to the repository's top folder", "output_sha256", "one line saying what you did",
		"🟢 proven, 🔴 disproven, 🟠 unproven", "When Indie sends claims back", "still works",
		"One fact per row", "adds the\n    `output_sha256`"} {
		if !strings.Contains(s, want) {
			t.Errorf("the claims skill does not say %q", want)
		}
	}
	if len(All()) != 2 || All()["onedroid-claims"] == nil || All()["onedroid-witness"] == nil {
		t.Fatal("All() is not the two skills")
	}
	// the example's heredoc body is rows the kit accepts
	_, body, ok := strings.Cut(s, "onedroid claims submit <<'EOF'\n")
	body, _, ok2 := strings.Cut(body, "\nEOF\n")
	if !ok || !ok2 {
		t.Fatal("the skill has no submit example")
	}
	body = claims.FillHashes(body, func(claims.NoHash) (string, bool) { return strings.Repeat("ab", 32), true }) // as the submit does
	if b := claims.Find("```onedroid-claims\n" + body + "\n```"); !b.Found || b.Rows != 2 || b.Valid != 2 {
		t.Fatalf("the skill's example is not rows the kit accepts: %+v", b)
	}
}

// The skill names the command and flags the kit really has, and the format's verdicts.
func TestWitnessSkill(t *testing.T) {
	s := string(Witness())
	for _, want := range []string{"name: onedroid-witness", "description:", "onedroid witness", "--decisions", "--key", "--identity",
		"EVIDENCED", "CONTRADICTED", "NO EVIDENCE PUBLISHED", "MISSING CLAIM", "VR-I11", "never replaced"} {
		if !strings.Contains(s, want) {
			t.Errorf("the skill does not say %q", want)
		}
	}
}
