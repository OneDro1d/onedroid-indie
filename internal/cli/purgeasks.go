// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// purgeTTY says whether a person can answer the question; a test replaces it.
var purgeTTY = isTerminal

// holdsRecord: the home has something that a purge deletes.
func holdsRecord(dir string) bool {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if isStoreName(e.Name()) || e.Name() == "witness" && e.IsDir() {
			return true
		}
	}
	return false
}

// purgeAgreed asks a person before the record is deleted. With --yes, or when there is nothing to delete, it asks nothing.
func purgeAgreed(dir string, yes bool, stdin io.Reader, stdout, stderr io.Writer) bool {
	if yes || !holdsRecord(dir) {
		return true
	}
	if !purgeTTY(stdin) {
		fmt.Fprintf(stderr, "onedroid uninstall --purge: a person has to agree before the record in %s is deleted. Run it in a terminal, or add --yes in a script of your own. Nothing was changed.\n", dir)
		return false
	}
	fmt.Fprintf(stdout, "This deletes the record in %s: %d session(s), the alerts, the settings, your registered keys and the key that signed the record. Nothing brings them back.\nType purge to go on: ",
		dir, len(sessionIDs(filepath.Join(dir, "sessions"))))
	line, _ := bufio.NewReader(io.LimitReader(stdin, 4096)).ReadString('\n')
	if strings.TrimSpace(line) != "purge" {
		fmt.Fprintln(stdout, "\nNothing was changed.")
		return false
	}
	return true
}

// sayPurges names the purges of this home.
func sayPurges(s recorder.Store, stdout io.Writer) {
	ps, bad, err := recorder.Purges(s)
	if err != nil {
		fmt.Fprintf(stdout, "%s cannot be read: %v\n", recorder.PurgesName, err)
	}
	for _, p := range ps {
		where := "without a terminal"
		if p.Terminal {
			where = "at a terminal"
		}
		if p.ClaudeCode {
			where += ", in Claude Code"
		}
		fmt.Fprintf(stdout, "Purged %s: %d session(s), %s. Signed by the key of that time, %s\n", p.At.Local().Format("2006-01-02 15:04:05"), p.Sessions, where, p.Key)
	}
	if bad > 0 {
		fmt.Fprintf(stdout, "PROBLEM: %d line(s) of %s are not as onedroid wrote them.\n", bad, recorder.PurgesName)
	}
}
