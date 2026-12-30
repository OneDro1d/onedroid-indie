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
	many := func(f string) string {
		var b strings.Builder
		for i := 0; b.Len() < 1<<17; i++ {
			b.WriteString(strings.ReplaceAll(f, "N", fmt.Sprint(i)))
		}
		return b.String()
	}
	was := shellcmd.NamesHaveNoCase
	t.Cleanup(func() { shellcmd.NamesHaveNoCase = was })
	for _, noCase := range []bool{false, true} {
		shellcmd.NamesHaveNoCase = noCase // macOS compares file names so, and it has to be as fast there
		t.Run(fmt.Sprintf("no case %v", noCase), func(t *testing.T) { changesInIsFast(t, many) })
	}
}

func changesInIsFast(t *testing.T, many func(string) string) {
	for _, line := range []string{many("cd aN; "), many("cd aN; rm x; "), many("cd /aN && rm x; "), many("cd aN; echo > bN; "), many("cd /h/.kit/aN; "), many("(cd aN); "), many("cd -; "),
		many("echo a | xargs rm; "), "echo a" + many(" | xargs rm"), "echo a | xargs " + many("-I b ") + "sh -c '" + many("rm c; ") + "'",
		"parallel '" + many("true | xargs rm {}; ") + "' ::: " + many("nN "), "parallel '" + many("rm {}; ") + "' ::: " + many("nN "), "parallel '" + many("(echo {}) | xargs rm; ") + "' ::: " + many("nN "),
		"parallel '" + many("cd {//}; ") + "' ::: " + many("nN "), "parallel 'cd {//}; rm {/}' ::: " + many("nN "),
		"(" + many("echo aN; ") + ") | xargs rm", many("(echo aN | ") + "cat" + many(")"), many("{ echo aN | ") + "cat;" + many(" }; "), many("find / / / -name xN; "), "find" + many(" /") + many(" -name xN") + " -delete", "cd a; cd b; cd c; rm" + many(" xN"), many("find /h -name xN -delete; ")} {
		start := time.Now()
		if by := ChangesIn(line, "/w", "/h", "/h/.kit", "", func() []string { return []string{"keys.json"} }); by != "" {
			t.Errorf("%.40s: refused for %s", line, by)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%.40s: %v", line, d)
		} else {
			t.Logf("%.40q: %v", line, d)
		}
	}
}

// A line that hands very many names to commands in very many folders is not read to its end: it counts as one that changes something,
// and what changes something at its end is not waited for.
func TestChangesInReadsNotTooManyNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	text, names := "", ""
	for i := range 4000 {
		text += fmt.Sprintf("cd a%d; rm {}; ", i)
		names += fmt.Sprintf("../n%d ../m%d ", i, i)
	}
	cds, few := "", ""
	for i := range 4000 {
		cds += fmt.Sprintf("cd {//}/%d; ", i)
		if i < 16 {
			few += fmt.Sprintf("cd a%d; ", i)
		}
	}
	for line, want := range map[string]string{"parallel '" + text + "' ::: " + names: TooManyNames,
		"parallel '" + cds + "' ::: " + names:                                                              TooManyNames, // each cd leads elsewhere
		few + "echo " + strings.Repeat(names, 20) + " | xargs rm":                                          TooManyNames, // in one command, which is read once
		"parallel 'rm {}' ::: " + names:                                                                    "",
		"parallel '" + text + "' ::: " + strings.ReplaceAll(names, "../", ""):                              "", // from these folders such names lead nowhere near
		"parallel '" + strings.Repeat("true | xargs rm {}; ", 1000) + "rm /h/.kit/keys.json' ::: " + names: "rm"} {
		start := time.Now()
		if by := ChangesIn(line, "/w", "/h", "/h/.kit", "", func() []string { return nil }); by != want {
			t.Errorf("%.40s: %q, want %q", line, by, want)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%.40s: %v", line, d)
		}
	}
}

// A cd to a pattern may lead above the folder, and the names count from there.
func TestChangesInFollowsNamesFromAPattern(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	for line, want := range map[string]string{"cd /?; parallel 'rm {}' ::: .kit/keys.json": "rm", "cd /?; parallel 'rm {}' ::: other/keys.json": ""} {
		if by := ChangesIn(line, "/w", "/h", "/h/.kit", "", func() []string { return nil }); by != want {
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
	if by := ChangesIn(line+"rm keys.json", "/w", "/h", "/h/.kit", "", func() []string { return nil }); by != "rm" {
		t.Errorf("%q", by)
	}
}
