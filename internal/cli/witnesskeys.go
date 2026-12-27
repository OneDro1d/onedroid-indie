// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// The keys a claim witness signs with (claimcheck/verify.go). The kit holds OneDroid's own. Another witness's (a private
// Evidence instance) are taken once, by a person who sees whose they are; an agent's command cannot take them.

var reNotHost = regexp.MustCompile(`[^a-z0-9.-]+`)

func witnessKeysPath(s recorder.Store, addr string) string {
	u, err := url.Parse(strings.TrimSpace(addr))
	if err != nil || u.Host == "" {
		return ""
	}
	return filepath.Join(remoteDir(s), "keys", reNotHost.ReplaceAllString(strings.ToLower(u.Host), "_")+".json")
}

// witnessKeys is the key list to check addr's answers with; nil when none is known. For OneDroid's own witnesses it is
// the kit's, or a newer one that a key of the kit's signed.
func witnessKeys(s recorder.Store, addr string) *claimcheck.KeyList {
	own := claimcheck.BuiltinKeys(addr)
	p := witnessKeysPath(s, addr)
	if fi, err := os.Lstat(p); p == "" || err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return own
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return own
	}
	if l, err := claimcheck.ReadKeyList(raw, own); err == nil {
		return l
	}
	return own
}

func saveWitnessKeys(s recorder.Store, addr string, raw []byte) error {
	p := witnessKeysPath(s, addr)
	if p == "" {
		return claimcheck.ErrBadURL
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return safefile.WriteAtomic(p, raw, 0o600)
}

// noWitnessKeys is what to say, and do, when a witness's keys are not known here.
func noWitnessKeys(addr string) string {
	return fmt.Sprintf("the signing key of the claim witness at %s is not known here, so its answers could not be checked and nothing was sent. In a terminal, run once: onedroid claims remote url %s", witnessHost(addr), addr)
}

// readWitnessKeys is the key list of the witness at addr, from a file or an address, or as the witness publishes it.
func readWitnessKeys(ctx context.Context, addr, from string, o claimcheck.Options) ([]byte, error) {
	switch {
	case from == "":
		return claimcheck.FetchKeyList(ctx, addr, o)
	case strings.Contains(from, "://"):
		return claimcheck.FetchKeyListAt(ctx, from, o)
	}
	if fi, err := os.Stat(from); err != nil {
		return nil, err
	} else if !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return nil, fmt.Errorf("%s is not a file of at most 1 MiB", from)
	}
	return os.ReadFile(from)
}

// witnessTTY says whether the input is a terminal; a test replaces it.
var witnessTTY = isTerminal

// acceptWitness makes sure the keys of the witness at addr are known: OneDroid's own are, and so are those a person took
// before. Any other list is shown to a person, who compares it with what the witness's operator gave them. --yes does not
// answer this question: whatever runs a command could then name a witness of its own, and it would sign what it likes.
//
// from is where the list is: a file, or an address; empty asks the witness itself. A private instance does not publish it
// beside its claims address. With from, a list taken before is replaced, as its operator may have changed the key.
func acceptWitness(s recorder.Store, addr, from string, stdin io.Reader, in *bufio.Reader, stdout, stderr io.Writer, cmd string) int {
	switch {
	case from != "" && claimcheck.BuiltinKeys(addr) != nil:
		fmt.Fprintf(stderr, "onedroid %s: %s is OneDroid's own claim witness, whose keys are part of this program: --keys is not for it. Nothing was changed.\n", cmd, witnessHost(addr))
		return 2
	case from == "" && witnessKeys(s, addr) != nil:
		return 0
	}
	if !witnessTTY(stdin) {
		fmt.Fprintf(stderr, "onedroid %s: %s is not one of OneDroid's own claim witnesses. Its signing key must be taken by a person, once, in a terminal, and --yes does not do it. Nothing was changed.\n", cmd, witnessHost(addr))
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	raw, err := readWitnessKeys(ctx, addr, from, claimcheck.Options{Home: s.Dir, Cmd: cmd, Version: kitVersion()})
	var l *claimcheck.KeyList
	if err == nil {
		l, err = claimcheck.ReadKeyList(raw, nil)
	}
	if err != nil {
		fmt.Fprintf(stderr, "onedroid %s: the signing key of the witness at %s could not be read: %v. Nothing was changed.\n", cmd, witnessHost(addr), err)
		if from == "" {
			fmt.Fprintf(stderr, "If its operator gave you the key list, or its address (https://.../.well-known/witness.json): onedroid claims remote url %s --keys FILE-OR-ADDRESS\n", addr)
		}
		return 1
	}
	fmt.Fprintf(stdout, "%s is not one of OneDroid's own claim witnesses. It signs its answers as\n  %s\nCompare this with what its operator gave you: whoever holds that key decides what counts as witnessed here.\nTake this key? [y/N] ", witnessHost(addr), l.Fingerprint())
	ans, _ := in.ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" {
		fmt.Fprintf(stderr, "onedroid %s: the key was not taken. Nothing was changed.\n", cmd)
		return 1
	}
	if err := saveWitnessKeys(s, addr, raw); err != nil {
		fmt.Fprintf(stderr, "onedroid %s: %v\n", cmd, err)
		return 1
	}
	return 0
}
