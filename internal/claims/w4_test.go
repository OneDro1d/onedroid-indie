// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"strings"
	"testing"
)

const good = `{"id":"C-001","text":"the tests pass","kind":"process","evidence":[{"file":"a.go","line":1}]}`

// An object broken over lines is ONE invalid row, not one per fragment.
func TestBrokenObjectIsOneRow(t *testing.T) {
	broken := "{\"id\":\"C-002\",\n\"text\":\"a {brace} in text\",\"kind\":\"rule\",\n\"evidence\":[{\"file\":\"a.go\",\"line\":2}]}"
	b := Find("x\n```onedroid-claims\n" + good + "\n" + broken + "\n```")
	if b.Rows != 2 || b.Valid != 1 || len(b.Problems) != 1 || !strings.Contains(b.Problems[0], "lines 2-4: one claim object spans 3 lines") {
		t.Fatalf("rows %d valid %d problems %v", b.Rows, b.Valid, b.Problems)
	}
	// a lone brace inside a string is text, not structure: two valid one-line claims stay two valid rows
	lone := `{"id":"C-002","text":"the { in the template is literal","kind":"rule","evidence":[{"file":"a.go","line":3}]}`
	b = Find("```onedroid-claims\n" + lone + "\n" + good + "\n```")
	if b.Rows != 2 || b.Valid != 2 || len(b.Problems) != 0 {
		t.Fatalf("a brace in a string: rows %d valid %d problems %v", b.Rows, b.Valid, b.Problems)
	}
	// a stray line that only opens and never closes is still one row with its problem
	b = Find("```onedroid-claims\n{\"id\":\"C-001\",\n```")
	if b.Rows != 1 || b.Valid != 0 || len(b.Problems) != 1 {
		t.Fatalf("an unclosed object: rows %d valid %d problems %v", b.Rows, b.Valid, b.Problems)
	}
}

// A record pointer names one of the kit's own sequences, never a negative one.
func TestRecordPointerNoNegative(t *testing.T) {
	for ptr, ok := range map[string]bool{"s1#5": true, "s1#0": true, "s1#-5": false, "s1#": false} {
		row := `{"id":"C-001","text":"t","kind":"process","evidence":[{"record":"` + ptr + `"}]}`
		b := Find("```onedroid-claims\n" + row + "\n```")
		if (b.Valid == 1) != ok {
			t.Errorf("%s: valid %d, problems %v", ptr, b.Valid, b.Problems)
		}
	}
}

// The ask offers no record pointer (an agent's would be a guess); the format still accepts one from callers that know
// the sequence.
func TestAskTextOffersNoRecordPointer(t *testing.T) {
	if strings.Contains(AskText, `{\"record\"`) || strings.Contains(AskText, `"record":`) || !strings.Contains(AskText, "no record pointers") {
		t.Fatalf("the ask still offers a record pointer:\n%s", AskText)
	}
	row := `{"id":"C-001","text":"t","kind":"process","evidence":[{"record":"s1#5"}]}`
	if b := Find("```onedroid-claims\n" + row + "\n```"); b.Valid != 1 {
		t.Fatalf("a record pointer is no longer accepted: %v", b.Problems)
	}
}

func TestAskTextSaysOneLinePerClaim(t *testing.T) {
	// one line per claim; the skill the ask names says "never break an object over several lines"
	if !strings.Contains(AskText, "one JSON object per line") || len(AskText) > 340 {
		t.Errorf("the ask does not say one object per line, or is longer than one short line (%d)", len(AskText))
	}
}
