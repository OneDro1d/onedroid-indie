// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// The time grows with the length, however many folders the shell may stand in.
func TestChangesInIsFast(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	was := shellcmd.NamesHaveNoCase
	t.Cleanup(func() { shellcmd.NamesHaveNoCase = was })
	for _, noCase := range []bool{false, true} {
		shellcmd.NamesHaveNoCase = noCase // macOS compares file names so, and it has to be as fast there
		t.Run(fmt.Sprintf("no case %v", noCase), func(t *testing.T) { changesInIsFast(t) })
	}
}

// tooSlow: over 30 s, or over 5 s and more than the line's length asks for. GitHub's Macs are up to 10 times slower than a person's machine,
// so there a line a quarter as long says whether the time grows with the length (4 times) or with its square (16 times).
func tooSlow(took time.Duration, quarter string) bool {
	if took <= 5*time.Second || took > 30*time.Second {
		return took > 30*time.Second
	}
	start := time.Now()
	ChangesIn(quarter, "/w", "/h", "/h/.kit", "", func() []string { return []string{"keys.json"} })
	return took > 8*time.Since(start)
}

func changesInIsFast(t *testing.T) {
	quarters := longLines(1 << 15)
	for i, line := range longLines(1 << 17) {
		start := time.Now()
		if by, _ := ChangesIn(line, "/w", "/h", "/h/.kit", "", func() []string { return []string{"keys.json"} }); by != "" {
			t.Errorf("%.40s: refused for %s", line, by)
		}
		if d := time.Since(start); tooSlow(d, quarters[i]) {
			t.Errorf("%.40s: %v", line, d)
		} else {
			t.Logf("%.40q: %v", line, d)
		}
	}
}

// longLines are lines of this length or a small number of times as long, each of one kind of command again and again.
func longLines(size int) []string {
	many := func(f string) string {
		var b strings.Builder
		for i := 0; b.Len() < size; i++ {
			b.WriteString(strings.ReplaceAll(f, "N", fmt.Sprint(i)))
		}
		return b.String()
	}
	return []string{many("cd aN; "), many("cd aN; rm x; "), many("cd /aN && rm x; "), many("cd aN; echo > bN; "), many("cd /h/.kit/aN; "), many("(cd aN); "), many("cd -; "),
		many("echo a | xargs rm; "), "echo a" + many(" | xargs rm"), "echo a | xargs " + many("-I b ") + "sh -c '" + many("rm c; ") + "'",
		"parallel '" + many("true | xargs rm {}; ") + "' ::: " + many("nN "), "parallel '" + many("rm {}; ") + "' ::: " + many("nN "), "parallel '" + many("(echo {}) | xargs rm; ") + "' ::: " + many("nN "),
		"parallel '" + many("cd {//}; ") + "' ::: " + many("nN "), "parallel 'cd {//}; rm {/}' ::: " + many("nN "),
		"(" + many("echo aN; ") + ") | xargs rm", many("(echo aN | ") + "cat" + many(")"), many("{ echo aN | ") + "cat;" + many(" }; "), many("find / / / -name xN; "), "find" + many(" /") + many(" -name xN") + " -delete", "cd a; cd b; cd c; rm" + many(" xN"), many("find /h -name xN -delete; "),
		"cp a b" + many(" -S x"), "cp a b -" + many("v"), "rsync a b" + many(" --exclude xN"), many("mv -vtdN a; "), "curl x" + many(" -soN"), "curl -" + many("o"), "tar xf a" + many(" -CdN"),
		"tar " + many("C") + many(" dN"), "tar c" + many("f") + many(" dN"),
		"sort a" + many(" -o bN"), "patch a -d b" + many(" -r cN"), "gzip" + many(" aN"), "gzip a" + many(" -S x"), "find a" + many(" -fprint bN"), "chmod" + many(" -w"), "touch a" + many(" -r bN")}
}

// A line that hands very many names to commands in very many folders is not read to its end: it counts as one that changes something,
// and what changes something at its end is not waited for.
func TestChangesInReadsNotTooManyNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	quarters := linesOfManyNames(1000)
	for i, c := range linesOfManyNames(4000) {
		start := time.Now()
		if by, _ := ChangesIn(c.line, "/w", "/h", "/h/.kit", "", func() []string { return nil }); by != c.want {
			t.Errorf("%.40s: %q, want %q", c.line, by, c.want)
		}
		if d := time.Since(start); tooSlow(d, quarters[i].line) {
			t.Errorf("%.40s: %v", c.line, d)
		} else {
			t.Logf("%.40q: %v", c.line, d)
		}
	}
}

type lineOfNames struct{ line, want string }

func linesOfManyNames(n int) []lineOfNames {
	text, names, cds, few := "", "", "", ""
	for i := range n {
		text += fmt.Sprintf("cd a%d; rm {}; ", i)
		names += fmt.Sprintf("../n%d ../m%d ", i, i)
		cds += fmt.Sprintf("cd {//}/%d; ", i)
		if i < 16 {
			few += fmt.Sprintf("cd a%d; ", i)
		}
	}
	return []lineOfNames{
		{"parallel '" + text + "' ::: " + names, TooManyNames},
		{"parallel '" + cds + "' ::: " + names, TooManyNames},                     // each cd leads elsewhere
		{few + "echo " + strings.Repeat(names, 20) + " | xargs rm", TooManyNames}, // in one command, which is read once
		{"parallel 'rm {}' ::: " + names, ""},
		{"parallel '" + text + "' ::: " + strings.ReplaceAll(names, "../", ""), ""}, // from these folders such names lead nowhere near
		{"parallel '" + strings.Repeat("true | xargs rm {}; ", n/4) + "rm /h/.kit/keys.json' ::: " + names, "rm"},
	}
}

// A cd to a pattern may lead above the folder, and the names count from there.
func TestChangesInFollowsNamesFromAPattern(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	for line, want := range map[string]string{"cd /?; parallel 'rm {}' ::: .kit/keys.json": "rm", "cd /?; parallel 'rm {}' ::: other/keys.json": ""} {
		if by, _ := ChangesIn(line, "/w", "/h", "/h/.kit", "", func() []string { return nil }); by != want {
			t.Errorf("%s: %q, want %q", line, by, want)
		}
	}
}

// After very many folders the one that counts is still known.
func TestChangesInKeepsTheFolderAmongMany(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	line := "cd /h/.kit; "
	for i := range 500 {
		line += fmt.Sprintf("cd /nowhere/%d; ", i)
	}
	if by, _ := ChangesIn(line+"rm keys.json", "/w", "/h", "/h/.kit", "", func() []string { return nil }); by != "rm" {
		t.Errorf("%q", by)
	}
}
