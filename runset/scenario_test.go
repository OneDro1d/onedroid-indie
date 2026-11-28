// SPDX-License-Identifier: Apache-2.0

package runset

import (
	"os"
	"strings"
	"testing"
)

func TestCheckScenario(t *testing.T) {
	b1, err := os.ReadFile("../internal/pack/basic/B1.md")
	if err != nil {
		t.Fatal(err)
	}
	if p := CheckScenario(File{Name: "B1.md", Body: b1}); len(p) != 0 {
		t.Fatalf("the open pack's B1 does not check: %v", p)
	}
	// the right content under another name: the line would say B1, the item B2
	if p := CheckScenario(File{Name: "B2.md", Body: b1}); len(p) != 1 || !strings.Contains(p[0], `metadata ID is "B1", its file name says "B2"`) {
		t.Errorf("a file named unlike its ID: %v", p)
	}
	// not a scenario at all: the parser's own problems, and no ID comparison on top
	p := CheckScenario(File{Name: "B1.md", Body: []byte("# one\n")})
	if len(p) == 0 || strings.Contains(strings.Join(p, ";"), "file name says") {
		t.Errorf("a file that does not parse: %v", p)
	}
}
