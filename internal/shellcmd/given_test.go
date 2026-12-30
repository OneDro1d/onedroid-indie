// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"slices"
	"testing"
)

func TestGivenTakesOffWhatTheShellTakesOff(t *testing.T) {
	for in, want := range map[string]string{
		`rm`: "rm", `\rm`: "rm", `r"m"`: "rm", `'r'm`: "rm", `"a b"`: "a b", `a\ b`: "a b", `"a\ b"`: `a\ b`, `"a\"b\$c"`: `a"b$c`, `'a\b'`: `a\b`,
		`'it'\''s'`: "it's", `$'\x72m'`: "rm", `$'\162m'`: "rm", `$'\u0072m'`: "rm", `$'a\tb'`: "a\tb", `$'a\'b'`: "a'b", `$"rm"`: "rm", `$x`: "$x", `"$x"`: "$x",
		`a\`: `a\`, `""`: "", `"'"`: "'", `'"'`: `"`, `$'é\u00e9'`: "éé", `a$`: "a$",
	} {
		if got := given(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestGivenJoinsLines(t *testing.T) {
	for in, want := range map[string]string{"a\\\nb": "ab", "a \\\n b": "a  b", "a\\\\\nb": "a\\\\\nb", "a\\\n\\\nb": "ab", "a\\": "a\\"} {
		if got := joinLines(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestGivenListsWhatIsOpenedForWriting(t *testing.T) {
	_, got := Given(`a >1 2>>"t wo" &>3 | b >|4 <>5 >&6x 2>&1 >&2 3>&- <in 2>&1-; (c) > 7; if x; then y; fi >8; bash -c "d > 9"; echo '> no' "$(e {fd}> 10)" >`)
	if want := []string{"1", "t wo", "3", "4", "5", "6x", "7", "8", "10", "9"}; !slices.Equal(got, want) {
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// The reading for proof stays as it was: a word there keeps its spelling.
func TestTheOtherReadingsKeepTheSpelling(t *testing.T) {
	for _, parse := range []func(string) []Cmd{Parse, ParseLenient} {
		if cs := parse(`\go t"est" ./...`); len(cs) != 1 || !slices.Equal(cs[0].Words, []string{`\go`, `t"est"`, "./..."}) {
			t.Errorf("%+v", cs)
		}
	}
}
