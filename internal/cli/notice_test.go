// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"strings"
	"testing"
)

// The copyright holder is OneDroid.ai. The NOTICE's provenance paragraphs (the costing logic and the recorder
// contract were first written by PWW for earlier tools and relicensed by it) are a record of where code came
// from, and stay.
func TestNoticeNamesTheHolderAndKeepsProvenance(t *testing.T) {
	b, err := os.ReadFile("../../NOTICE")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	if len(lines) < 2 || lines[1] != "Copyright 2026 OneDroid.ai" {
		t.Errorf("NOTICE line 2 = %q", lines[1])
	}
	text := string(b)
	for _, want := range []string{"first written by PWW", "By decision of 2026-10-21, PWW relicenses", "By decision of 2026-11-07, PWW relicenses"} {
		if !strings.Contains(text, want) {
			t.Errorf("NOTICE lost its provenance sentence %q", want)
		}
	}
	if strings.Contains(text, "Providentia Worldwide") {
		t.Error("NOTICE still names Providentia Worldwide")
	}
	g, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(g), "Providentia") || !strings.Contains(string(g), "publisher: OneDroid.ai") {
		t.Error(".goreleaser.yaml publisher is not OneDroid.ai")
	}
	c, err := os.ReadFile("../../CONTRIBUTING.md")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(c), "PWW maintainers") || strings.Contains(string(c), "internal to PWW") {
		t.Error("CONTRIBUTING.md still says PWW maintainers")
	}
}
