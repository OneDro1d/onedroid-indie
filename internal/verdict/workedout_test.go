// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// Reading a line both ways, the options that name a place, and the folders that are worked out of a name take time that grows with the length.
func TestChangesInWorksOutFoldersFast(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	lines := func(size int) []string {
		many := func(part string) string { return strings.Repeat(part, size/len(part)) }
		return []string{
			"echo a|" + many("parallel --wd {} ") + "rm x", "echo a|" + many("xargs -I b -n2 ") + "rm b", "echo a|xargs -I{} sh -c '" + many("env -C {} ") + "rm x'",
			"echo a|xargs -I b -n2 sh -c '" + many("rm b;") + "'", "echo a|xargs " + many("-I b -n2 ") + "rm " + many("b "),
			"parallel '" + many("cd $(realpath {}); rm {/}; ") + "' ::: " + many("a/b "), "parallel 'cd $(realpath {}); rm x' ::: " + many("a/"),
			"echo a|xargs -I% sh -c '" + many("cd "+strings.Repeat("{a", 2000)+"%; ") + "'", "echo a|xargs -I% sh -c 'cd " + many("{$(%") + "'",
			"parallel " + many("--rpl 'x s:a:b:' ") + "'" + many("rm x;") + "' ::: a", "parallel --parens ,,,, '" + many("cd ,,a,,; rm x;") + "' ::: " + many("a "), "parallel --parens ,,.. '" + many("cd ,,a;") + "' ::: a",
		}
	}
	quarters := lines(1 << 15)
	for i, line := range lines(1 << 17) {
		start := time.Now()
		if _, whole := shellcmd.Given(line); !whole { // the guard refuses it then, and asks no further
			t.Logf("%.40q: not read to its end after %v", line, time.Since(start))
			continue
		}
		ChangesIn(line, "/w", "/h", "/h/.kit", "", func() []string { return []string{"keys.json"} })
		if d := time.Since(start); tooSlow(d, quarters[i]) {
			t.Errorf("%.40s: %v", line, d)
		} else {
			t.Logf("%.40q: %v", line, d)
		}
	}
}
