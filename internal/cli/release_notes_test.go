// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// .github/release-notes.sh prints a tag's CHANGELOG entry for the release page. Only a pushed tag runs it, a run that
// cannot be repeated, so it is tested here.
func releaseNotes(t *testing.T, tag, changelog string) (string, bool) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "CHANGELOG.md")
	if err := os.WriteFile(f, []byte(changelog), 0o600); err != nil {
		t.Fatal(err)
	}
	var o, e bytes.Buffer
	c := exec.Command("sh", filepath.Join("..", "..", ".github", "release-notes.sh"), tag, f)
	c.Stdout, c.Stderr = &o, &e
	err := c.Run()
	if (err != nil) != strings.Contains(e.String(), "release-notes.sh: ") || err != nil && o.Len() > 0 {
		t.Errorf("%s: err %v, stdout %q, stderr %q", tag, err, o.String(), e.String())
	}
	return strings.Trim(o.String(), "\n"), err == nil
}

func TestReleaseNotesAreTheTagsEntry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the release runs on Linux")
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	// every entry of the real file, taken here by its headings alone (none of them has a fence with a heading in it)
	text := string(b)
	heads := regexp.MustCompile(`(?m)^## (v\S+).*$`).FindAllStringSubmatchIndex(text, -1)
	if len(heads) < 4 {
		t.Fatalf("%d entries in CHANGELOG.md", len(heads))
	}
	for i, h := range heads {
		end := len(text)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		tag, want := text[h[2]:h[3]], strings.Trim(text[h[1]:end], "\n")
		if got, ok := releaseNotes(t, tag, text); !ok || got != want {
			t.Errorf("%s: ok %v, %d bytes, want %d", tag, ok, len(got), len(want))
		}
	}

	f := "```"
	for _, c := range []struct {
		name, tag, file, want string
	}{
		{"a heading in a fence does not end the entry", "v2", "## v2\nOne.\n" + f + "sh\n## not a heading\n" + f + "\nTwo.\n## v1\nOld.\n", "One.\n" + f + "sh\n## not a heading\n" + f + "\nTwo."},
		{"a heading in a newer entry's fence is not the entry", "v1", "## v2\n" + f + "\n## v1\nWRONG\n" + f + "\n## v1\nRight.\n", "Right."},
		{"a tilde fence", "v1", "## v2\n~~~\n## v1\nWRONG\n~~~\n## v1\nRight.\n", "Right."},
		{"a fence closes only with its own sign", "v1", "## v2\n~~~\n" + f + "\n## v1\nWRONG\n~~~\n## v1\nRight.\n", "Right."},
		{"a fence closes only with as many signs", "v1", "## v2\n" + f + "`\n" + f + "\n## v1\nWRONG\n" + f + "`\n## v1\nRight.\n", "Right."},
		{"a fence line with text after it does not close", "v1", "## v2\n" + f + "\n" + f + " x\n## v1\nWRONG\n" + f + "\n## v1\nRight.\n", "Right."},
		{"an indented fence", "v1", "## v2\n   " + f + "\n## v1\nWRONG\n   " + f + "\n## v1\nRight.\n", ""},
		{"a fence closes indented", "v1", "## v2\n" + f + "\n## v1\nWRONG\n   " + f + "\n## v1\nRight.\n", "Right."},
		{"a fence in a list item, which the list's end closes", "v1", "## v2\n- item\n\n   " + f + "\n## v1\nRight.\n", ""},
		{"a heading in an HTML comment", "v1", "## v2\n<!--\n## v1\nWRONG\n-->\n## v1\nRight.\n", ""},
		{"a heading in an indented pre", "v1", "## v2\n  <pre>\n## v1\nWRONG\n  </pre>\n## v1\nRight.\n", ""},
		{"HTML in a fence is code", "v1", "## v2\n" + f + "\n<!-- x\n ## y\n##\tz\n" + f + "\n## v1\nRight.\n", "Right."},
		{"HTML in a line", "v2", "## v2\nOne <b>two</b>.\n", "One <b>two</b>."},
		{"a next heading indented by one", "v2", "## v2\nOne.\n ## v1\nOld.\n", ""},
		{"a next heading indented by two", "v2", "## v2\nOne.\n  ## v1\nOld.\n", ""},
		{"a next heading indented by three", "v2", "## v2\nOne.\n   ## v1\nOld.\n", ""},
		{"a next heading with a tab", "v2", "## v2\nOne.\n##\tv1\nOld.\n", ""},
		{"a next heading with no text", "v2", "## v2\nOne.\n##\nOld.\n", ""},
		{"an indented next heading with no text", "v2", "## v2\nOne.\n ##\nOld.\n", ""},
		{"an indented sub-heading", "v2", "## v2\nOne.\n ### Part\nTwo.\n", "One.\n ### Part\nTwo."},
		{"what is below the entry does not matter", "v2", "## v2\nOne.\n## v1\n<!-- x -->\n" + f + "\n", "One."},
		{"code in a line is no fence", "v1", "## v2\n" + f + "x" + f + " is code\n## v1\nRight.\n", "Right."},
		{"an indented heading is code or text, not the entry", "v1", "## v2\n    ## v1\nWRONG\n## v1\nRight.\n", "Right."},
		{"an indented heading does not end the entry", "v2", "## v2\nOne.\n    ## v1\nTwo.\n## v1\n", "One.\n    ## v1\nTwo."},
		{"a sub-heading does not end the entry", "v2", "## v2\n### Part\nOne.\n## v1\n", "### Part\nOne."},
		{"text that looks like code or a format", "v2", "## v2\n{{ .Tag }} %s \\n $x\n## v1\n", "{{ .Tag }} %s \\n $x"},
		{"the date is not part of it", "v2", "## v2 (1 Dec 2026)\nOne.\n", "One."},
		{"no entry", "v3", "## v2\nOne.\n", ""},
		{"a prefix", "v2", "## v2.1\nOne.\n", ""},
		{"a release candidate with no entry of its own", "v2-rc1", "## v2\nOne.\n", ""},
		{"a number", "1", "## 1.0\nOne.\n", ""},
		{"an empty entry", "v2", "## v2\n \n## v1\nOne.\n", ""},
		{"a fence left open in the entry", "v2", "## v2\nOne.\n" + f + "\n## v1\nOld.\n", ""},
		{"a fence left open before the entry", "v1", "## v2\n" + f + "\nOne.\n## v1\nOld.\n", ""},
	} {
		if got, ok := releaseNotes(t, c.tag, c.file); got != c.want || ok != (c.want != "") {
			t.Errorf("%s: ok %v, got %q, want %q", c.name, ok, got, c.want)
		}
	}
}
