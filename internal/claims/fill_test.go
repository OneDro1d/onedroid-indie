// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"strings"
	"testing"
)

// FillHashes puts the hash into the pointers that have none and changes no other byte.
func TestFillHashesPutsInOnlyWhatIsMissing(t *testing.T) {
	h := strings.Repeat("ab", 32)
	put := `,"output_sha256":"` + h + `"`
	for _, c := range []struct{ name, in, want string }{
		{"a command", `{"id":"C-001","evidence":[{"command":"a"}]}`, `{"id":"C-001","evidence":[{"command":"a"` + put + `}]}`},
		{"a test", `{"id":"C-001","evidence":[{"test":"a"}]}`, `{"id":"C-001","evidence":[{"test":"a"` + put + `}]}`},
		{"two on a line, a file between", `{"id":"C-001","evidence":[{"command":"a"},{"file":"f","line":1},{"command":"}]"}]}`,
			`{"id":"C-001","evidence":[{"command":"a"` + put + `},{"file":"f","line":1},{"command":"}]"` + put + `}]}`},
		{"spaces, a blank line, CRLF", " {\"evidence\" : [ { \"command\" : \"a\" } ] } \r\n\n{\"evidence\":[{\"command\":\"é\"}]}\r",
			" {\"evidence\" : [ { \"command\" : \"a\" " + put + "} ] } \r\n\n{\"evidence\":[{\"command\":\"é\"" + put + "}]}\r"},
		{"the last evidence counts", `{"evidence":[{"command":"a"}],"evidence":[{"command":"b"}]}`, `{"evidence":[{"command":"a"}],"evidence":[{"command":"b"` + put + `}]}`},
		{"the field in capitals, as its readers take it", `{"Evidence":[{"command":"a"}]}`, `{"Evidence":[{"command":"a"` + put + `}]}`},
		{"a written hash", `{"evidence":[{"command":"a","output_sha256":"x"}]}`, ""},
		{"an empty hash", `{"evidence":[{"command":"a","output_sha256":""}]}`, ""},
		{"another field beside it", `{"evidence":[{"command":"a","note":"b"}]}`, ""},
		{"both names", `{"evidence":[{"command":"a","test":"b"}]}`, ""},
		{"a blank command", `{"evidence":[{"command":" "}]}`, ""},
		{"not a string", `{"evidence":[{"command":3}]}`, ""},
		{"a file and a record", `{"evidence":[{"file":"f","line":1},{"record":"s#1"}]}`, ""},
		{"a pointer in the text", `{"text":"{\"command\":\"a\"}","evidence":[]}`, ""},
		{"not in the evidence", `{"note":{"command":"a"},"evidence":[]}`, ""},
		{"evidence that is no list", `{"evidence":{"command":"a"}}`, ""},
		{"a pointer inside evidence that is no list", `{"evidence":{"x":{"command":"a"}}}`, ""},
		{"not JSON", `{"evidence":[{"command":"a"}]`, ""},
		{"text after the object", `{"evidence":[{"command":"a"}]}}`, ""},
		{"an object over two lines", "{\"evidence\":[\n{\"command\":\"a\"}]}", ""},
	} {
		if c.want == "" {
			c.want = c.in
		}
		if got := FillHashes(c.in, func(NoHash) (string, bool) { return h, true }); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// The caller learns which pointer it is, and a pointer with no answer stays as it is.
func TestFillHashesNamesThePointer(t *testing.T) {
	in := `{"id":"C-007","evidence":[{"file":"f","line":1},{"command":"no"},{"command":"yes"}]}` + "\n\n" + `{"id":"made up","evidence":[{"test":"no"}]}`
	var got []NoHash
	out := FillHashes(in, func(p NoHash) (string, bool) { got = append(got, p); return "H", p.Text == "yes" })
	if want := strings.Replace(in, `"yes"`, `"yes","output_sha256":"H"`, 1); out != want {
		t.Errorf("got %q, want %q", out, want)
	}
	want := []NoHash{{1, "C-007", 2, "no"}, {1, "C-007", 3, "yes"}, {3, "", 1, "no"}}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// Rows Find does not read are not filled in either.
func TestFillHashesLeavesABlockTooLongToRead(t *testing.T) {
	in := `{"id":"C-001","text":"` + strings.Repeat("x", maxBlock) + `","evidence":[{"command":"a"}]}`
	if FillHashes(in, func(NoHash) (string, bool) { return "H", true }) != in {
		t.Error("a block over the limit was changed")
	}
}
