// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/plane"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// rotateTTY says whether a person can answer the question; a test replaces it.
var rotateTTY = isTerminal

// keyRotateCmd: onedroid key rotate [--yes] (recorder/signingkeys.go). Exit 0 when the key was replaced, 1 when not, 2 on usage.
func keyRotateCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("key rotate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	yes := fs.Bool("yes", false, "replace the key without asking (for a script of your own)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: onedroid key rotate [--yes]")
		return 2
	}
	s := store()
	if passlist.PublicOf(s.Dir) == "" {
		fmt.Fprintf(stderr, "onedroid key rotate: %s holds no signing key that can be replaced (onedroid key). Nothing was changed.\n", s.Dir)
		return 1
	}
	if c, connected, err := plane.Load(s.Dir); err != nil || connected {
		if err != nil {
			fmt.Fprintf(stderr, "onedroid key rotate: whether this home is connected to a plane cannot be read: %v. Nothing was changed.\n", err)
		} else {
			fmt.Fprintf(stderr, "onedroid key rotate: this home is connected to %s, which knows its present key. Run `onedroid disconnect` first, and connect again after it. Nothing was changed.\n", c.URL)
		}
		return 1
	}
	if !*yes {
		if !rotateTTY(stdin) {
			fmt.Fprintln(stderr, "onedroid key rotate: a person has to agree before the signing key is replaced. Run it in a terminal, or add --yes in a script of your own. Nothing was changed.")
			return 1
		}
		fmt.Fprint(stdout, "This makes a new signing key for this home and deletes the present one. What it signed so far still verifies here; what somebody signs with a copy of it from now on does not.\nWhoever checks your pass lists or claims needs the new public key.\nType rotate to go on: ")
		line, _ := bufio.NewReader(io.LimitReader(stdin, 4096)).ReadString('\n')
		if strings.TrimSpace(line) != "rotate" {
			fmt.Fprintln(stdout, "\nNothing was changed.")
			return 1
		}
	}
	c, err := recorder.RotateKey(s, time.Now())
	if err != nil {
		fmt.Fprintln(stderr, "onedroid key rotate:", err)
		return 1
	}
	fmt.Fprintf(stdout, "The signing key is replaced. The earlier one was %s\n", c.Old)
	if err := recorder.LogChange(s, "", "the home's signing key was replaced (`onedroid key` lists the earlier ones)", false); err != nil {
		fmt.Fprintf(stderr, "onedroid key rotate: the key is replaced, but the log of changes does not say so: %v\n", err)
	}
	if !printKey(stdout, stderr, "onedroid key rotate") {
		return 1
	}
	return 0
}

// sayEarlierKeys names the keys this home had before.
func sayEarlierKeys(s recorder.Store, stdout io.Writer) (ok bool) {
	cs, problem, err := recorder.KeyChanges(s)
	for _, c := range cs {
		fmt.Fprintf(stdout, "An earlier key, replaced %s: %s\n", c.At.Local().Format("2006-01-02 15:04"), c.Old)
	}
	if err == nil && problem != "" {
		fmt.Fprintf(stdout, "PROBLEM: %s. What an earlier key signed may not verify.\n", problem)
	}
	return err == nil && problem == ""
}
