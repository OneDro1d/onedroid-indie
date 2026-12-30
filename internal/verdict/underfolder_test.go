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
		many("echo a | xargs rm; "), "echo a" + many(" | xargs rm"), "cd a; cd b; cd c; rm" + many(" xN"), many("find /h -name xN -delete; ")} {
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
