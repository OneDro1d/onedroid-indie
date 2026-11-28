// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Found by the sixth check of #22, each run for real: inside "...", bash drops a backslash-newline pair and keeps a
// backslash before any character but $ ` " \ and newline. The tokenizer took the byte after every backslash as it was,
// so "\<newline>--output=x" read as a plain word while bash passed --output=x, and "--format=%\<newline>GS" hid a
// signature field. And `> "\/dev/null"` read as /dev/null while bash wrote the file \/dev/null.
func TestReadOnlyRefusesWhatTheSixthCheckOf22Ran(t *testing.T) {
	const nl = "\\\n" // a backslash, then a newline
	for _, c := range []string{
		`git log "--format=%` + nl + `GS" -3`,
		`git log "--format=%+` + nl + `GS" -3`,
		`git show -s "--format=%` + nl + `G?" HEAD`,
		`git for-each-ref "--format=%(sig` + nl + `nature:grade)" refs/tags`,
		`git for-each-ref "--format=%(*sig` + nl + `nature)" refs/tags`,
		`git log "` + nl + `--show-signature" -1`,
		`git log "` + nl + `--output=out.txt" -1`,
		`git diff "` + nl + `--output=out.txt" HEAD~1`,
		`sort "` + nl + `-o" out.txt a.txt`,
		`find victim "` + nl + `-delete"`,
		`rg "` + nl + `--pre=./x.sh" needle a.txt`,
		`git grep "` + nl + `--open-files-in-pager=./x.sh" needle`,
		`tree "` + nl + `-o" out.txt victim2`,
		`find a.txt "` + nl + `-exec" ./x.sh ";"`,
		`echo written > "\/dev/null"`,
	} {
		if ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = true; bash reads it as an option, a signature field or another file", c)
		}
	}
	// read as bash reads it, so the same answer as the plain form (log's -c is its combined diff: it reads)
	if a, b := ReadOnly(`git log "`+nl+`-c" -1`), ReadOnly(`git log -c -1`); a != b {
		t.Errorf(`git log "\<newline>-c" -1 = %v, git log -c -1 = %v: want the same`, a, b)
	}
	for _, c := range []string{
		`echo "a` + nl + `b"`, `echo "a\"b"`, `echo "a\\b"`, `grep -n "a\.b" a.txt`, `echo "x" 2>/dev/null`,
	} {
		if !ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = false; it only reads", c)
		}
	}
}

// The words bash makes of a double-quoted string, backslashes included.
func TestDoubleQuotedBackslashesAsBashReadsThem(t *testing.T) {
	for in, want := range map[string]string{
		"echo \"a\\\nb\"": "ab",    // a backslash-newline is removed
		`echo "a\"b"`:     `a"b`,   // \" is a quote
		`echo "a\\b"`:     `a\b`,   // \\ is one backslash
		`echo "a\.b"`:     `a\.b`,  // before any other character the backslash stays
		`echo "\/dev"`:    `\/dev`, //
		`echo "a\`:        "",      // unterminated: not in the grammar
	} {
		segs, ok := plainSegments(in)
		got := ""
		if ok && len(segs) == 1 && len(segs[0]) == 2 {
			got = segs[0][1].text
		}
		if got != want {
			t.Errorf("plainSegments(%q) word 2 = %q (ok %v), want %q", in, got, ok, want)
		}
	}
}
