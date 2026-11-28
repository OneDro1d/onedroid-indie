// SPDX-License-Identifier: Apache-2.0

package claimcheck

// Which test-runner outputs the witness's tests.pass reads. The kit routes a claim to tests.pass only when the output it
// would send is one the witness recognises, so the check is mechanical (1 credit, no model) and never ends in
// CANNOT_WITNESS unreadable for a log the kit could have known was unreadable.
//
// This is a port of the RECOGNITION of claim_witness/methods/tests_pass.py (tests.pass 1.0.0, the build deployed on
// the dev witness, onedroid-witness-v1 at b159895), not of its counts: whether a parser accepts the text, and in which order
// the four are tried. The witness decodes the bytes as UTF-8 (a leading byte order mark dropped), then tries:
//
//  1. Jest JSON: one JSON object with numTotalTests and testResults, whose counts read as integers and whose results
//     and assertion results are objects.
//  2. go test -json: every non-empty line (Python's str.splitlines, then strip) is a JSON object with an "Action" key,
//     and there is at least one. One stray line makes the whole parse fail.
//  3. JUnit XML: well formed, no <!DOCTYPE or <!ENTITY anywhere (compared in upper case), the root element
//     testsuites or testsuite with no namespace.
//  4. the pytest -rA summary: a line "=== <counts> in <seconds>s [(<time>)] ===" whose counts hold a number and one of
//     passed, failed, error(s), skipped, xfailed, xpassed, deselected, warning(s).
//
// Where Go and Python differ, this port follows Python in everything a test runner prints. What is left: Python's JSON
// accepts NaN and Infinity and Go's does not; the Go XML decoder does not refuse a duplicate attribute or an unbound
// prefix below the root, which expat does. In each case the witness answers CANNOT_WITNESS unreadable for a log this
// port accepted, or the reverse, which costs one credit and is never sent back to the agent.

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TestLogFormat says which parser of the witness's tests.pass accepts text: "jest", "go", "junit" or "pytest", in the
// order the witness tries them, or "" when none does (the witness answers CANNOT_WITNESS unreadable).
func TestLogFormat(text string) string {
	text = strings.TrimPrefix(text, "\ufeff") // the witness decodes utf-8-sig
	if !utf8.ValidString(text) {
		return ""
	}
	for _, p := range []struct {
		format string
		reads  func(string) bool
	}{{"jest", readsJest}, {"go", readsGoTestJSON}, {"junit", readsJUnit}, {"pytest", readsPytestSummary}} {
		if p.reads(text) {
			return p.format
		}
	}
	return ""
}

// TestLogMedia is the media type and the evidence name the kit sends a log of a TestLogFormat with.
func TestLogMedia(format string) (mediaType, name string) {
	switch format {
	case "go":
		return "application/x-ndjson", "go-test.json"
	case "jest":
		return "application/json", "jest.json"
	case "junit":
		return "application/xml", "junit.xml"
	}
	return "text/plain", "pytest.txt"
}

// pySpace is what Python's str.isspace holds: Go's unicode.IsSpace and the four separators \x1c to \x1f.
func pySpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

// pyLines is Python's str.splitlines: the line breaks are \n, \r\n, \r, \v, \f, \x1c, \x1d, \x1e, \x85,   and  .
func pyLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			out = append(out, s[start:i])
			start = i + size
		case '\r':
			out = append(out, s[start:i])
			if strings.HasPrefix(s[i+1:], "\n") {
				size++
			}
			start = i + size
		}
		i += size
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// pyTruthy is Python's truth of a decoded JSON value.
func pyTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

var rePyInt = regexp.MustCompile(`^[+-]?\p{Nd}+(?:_\p{Nd}+)*$`)

// pyIntOK says whether Python's int(v or 0) succeeds: a falsy value, a number, a true, or a string of an integer.
func pyIntOK(v any) bool {
	if !pyTruthy(v) {
		return true
	}
	switch x := v.(type) {
	case bool, float64:
		return true
	case string:
		return rePyInt.MatchString(strings.TrimFunc(x, pySpace))
	}
	return false // a list or an object: TypeError
}

// readsJest is parse_jest: one JSON document, an object with numTotalTests and testResults, and the walk and the integer
// reads that follow do not raise.
func readsJest(text string) bool {
	var doc map[string]any
	if json.Unmarshal([]byte(text), &doc) != nil {
		return false
	}
	_, hasTotal := doc["numTotalTests"]
	results, hasResults := doc["testResults"]
	if !hasTotal || !hasResults {
		return false
	}
	// for suite in results or []: for a in suite.get("assertionResults") or []: a.get(...): each level is a list of objects
	// (Python also iterates a string, a number or an object, and every such read raises)
	objects := func(v any) ([]map[string]any, bool) {
		if !pyTruthy(v) {
			return nil, true
		}
		list, ok := v.([]any)
		if !ok {
			return nil, false
		}
		out := make([]map[string]any, 0, len(list))
		for _, e := range list {
			m, ok := e.(map[string]any)
			if !ok {
				return nil, false
			}
			out = append(out, m)
		}
		return out, true
	}
	suites, ok := objects(results)
	if !ok {
		return false
	}
	for _, s := range suites {
		if _, ok := objects(s["assertionResults"]); !ok {
			return false
		}
	}
	for _, k := range []string{"numFailedTests", "numPassedTests", "numPendingTests", "numTodoTests", "numRuntimeErrorTestSuites"} {
		if !pyIntOK(doc[k]) {
			return false
		}
	}
	return true
}

// readsGoTestJSON is parse_go: every non-empty line is a JSON object with an "Action" key, and there is one at least.
func readsGoTestJSON(text string) bool {
	n := 0
	for _, line := range pyLines(text) {
		line = strings.TrimFunc(line, pySpace)
		if line == "" {
			continue
		}
		var e map[string]json.RawMessage
		if json.Unmarshal([]byte(line), &e) != nil {
			return false
		}
		if _, ok := e["Action"]; !ok {
			return false
		}
		n++
	}
	return n > 0
}

// readsJUnit is parse_junit: no DOCTYPE or ENTITY, well formed with one root, which is testsuites or testsuite.
func readsJUnit(text string) bool {
	up := strings.ToUpper(text)
	if strings.Contains(up, "<!DOCTYPE") || strings.Contains(up, "<!ENTITY") {
		return false
	}
	d := xml.NewDecoder(strings.NewReader(text))
	// expat reads the text as it is, whatever encoding its declaration names (the witness hands it a decoded str)
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	depth, roots, rootOK := 0, 0, false
	for {
		offset := d.InputOffset()
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
				rootOK = roots == 1 && t.Name.Space == "" && (t.Name.Local == "testsuites" || t.Name.Local == "testsuite")
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && strings.Trim(string(t), " \t\r\n") != "" {
				return false // text outside the root
			}
		case xml.ProcInst:
			if t.Target == "xml" && offset != 0 {
				return false // a declaration that is not first
			}
		case xml.Directive:
			return false
		}
	}
	return roots == 1 && rootOK && depth == 0
}

var (
	rePytestFinal = regexp.MustCompile(`^=+ (.*?) in [0-9.]+s(?: \([^)]*\))? =+$`)
	rePytestCount = regexp.MustCompile(`\p{Nd}+ (?:passed|failed|errors?|skipped|xfailed|xpassed|deselected|warnings?)`)
)

// readsPytestSummary is parse_pytest_summary: some line is the final bar of a pytest run with a count in it.
func readsPytestSummary(text string) bool {
	for _, line := range pyLines(text) {
		line = strings.TrimFunc(line, pySpace)
		if m := rePytestFinal.FindStringSubmatch(line); m != nil && rePytestCount.MatchString(m[1]) {
			return true
		}
	}
	return false
}
