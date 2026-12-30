// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	return readWitnessChain(witnessKeysPath(s, addr), claimcheck.BuiltinKeys(addr))
}

// keyChain is what a file of claims-remote/keys/ holds: the key lists of one witness, each as it was published. The first
// is the one a person took (or, for a witness of OneDroid's own, the first after the kit's); each later one counts from the
// one before it (claimcheck.ReadKeyList), so all of them are kept: the newest alone could not be checked after two changes.
type keyChain struct {
	Lists []json.RawMessage `json:"lists"`
}

func readKeyChain(p string) keyChain {
	var c keyChain
	if fi, err := os.Lstat(p); p == "" || err != nil || !fi.Mode().IsRegular() || fi.Size() > maxKeyChain {
		return c
	}
	if raw, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(raw, &c)
	}
	return c
}

const maxKeyChain = 4 << 20

// readWitnessChain is the newest list that counts, starting from own (nil: the first one is taken as the person took it). A list
// older than what is known is passed over, as after an update of the kit; the reading ends at one that does not count.
func readWitnessChain(p string, own *claimcheck.KeyList) *claimcheck.KeyList {
	l := own
	for _, raw := range readKeyChain(p).Lists {
		n, err := claimcheck.ReadKeyList(raw, l)
		if errors.Is(err, claimcheck.ErrOlderKeyList) {
			continue
		}
		if err != nil {
			break
		}
		l = n
	}
	return l
}

// refusedKeys is what claims-remote/keys/<host>.refused holds after an answer that could not count because the witness's own key
// list did not help (claimcheck.NotTakenError.Refused): asking again would be paid for and not count either.
type refusedKeys struct {
	Known string `json:"known"` // the sum of the list known here then
	Why   string `json:"why"`
}

func refusedKeysPath(s recorder.Store, addr string) string {
	p := witnessKeysPath(s, addr)
	if p == "" {
		return ""
	}
	return strings.TrimSuffix(p, ".json") + ".refused"
}

func keyListSum(l *claimcheck.KeyList) string {
	b, _ := json.Marshal(l)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// noteRefusedKeys keeps that no answer of the witness at addr can count while known is what is known of its keys.
func noteRefusedKeys(s recorder.Store, addr string, known *claimcheck.KeyList, why string) {
	p := refusedKeysPath(s, addr)
	if _, rest, ok := strings.Cut(why, " is not known here, and "); ok {
		why = rest // noAnswerCounts says the first half
	}
	b, err := json.Marshal(refusedKeys{Known: keyListSum(known), Why: why})
	if err != nil || p == "" || os.MkdirAll(filepath.Dir(p), 0o700) != nil {
		return // the next turn finds it out again, for the price of a check
	}
	_ = safefile.WriteAtomic(p, b, 0o600)
}

// usableKeys is known, or a newer list, when answers of the witness at addr can count; else why is what stopped them before and
// still does. It connects only after such an answer, and then for the published key list alone: that costs nothing and
// carries no key of the user. A list a person took, or a newer Indie's, changes known, and ends it too.
func usableKeys(s recorder.Store, addr string, known *claimcheck.KeyList, o claimcheck.Options) (now *claimcheck.KeyList, why string) {
	p := refusedKeysPath(s, addr)
	var r refusedKeys
	if fi, err := os.Lstat(p); p == "" || err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return known, ""
	}
	if raw, err := os.ReadFile(p); err != nil || json.Unmarshal(raw, &r) != nil || r.Known != keyListSum(known) {
		_ = os.Remove(p)
		return known, ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	raw, err := claimcheck.FetchKeyList(ctx, addr, o)
	if err != nil {
		return known, r.Why
	}
	newer, err := claimcheck.ReadKeyList(raw, known)
	if err != nil {
		return known, err.Error()
	}
	if newer.Seq > known.Seq {
		_ = addWitnessKeys(s, addr, raw)
	}
	_ = os.Remove(p)
	return newer, ""
}

// noAnswerCounts is why nothing more is sent to a witness whose keys are not known here any more.
const noAnswerCounts = "the witness signs with a key that is not known here, so no answer of it would count"

// saveWitnessKeys keeps the list a person took, in place of what was kept before.
func saveWitnessKeys(s recorder.Store, addr string, raw []byte) error {
	if err := recorder.LogChange(s, "", "keys of the claim witness at "+witnessHost(addr)+" taken", true); err != nil {
		return err
	}
	_ = os.Remove(refusedKeysPath(s, addr)) // the person says that this list is the right one
	return writeKeyChain(s, addr, keyChain{Lists: []json.RawMessage{raw}})
}

// addWitnessKeys keeps a newer list that the client checked against the ones known.
func addWitnessKeys(s recorder.Store, addr string, raw []byte) error {
	c := readKeyChain(witnessKeysPath(s, addr))
	c.Lists = append(c.Lists, raw)
	return writeKeyChain(s, addr, c)
}

func writeKeyChain(s recorder.Store, addr string, c keyChain) error {
	p := witnessKeysPath(s, addr)
	if p == "" {
		return claimcheck.ErrBadURL
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return safefile.WriteAtomic(p, b, 0o600)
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
	if claimcheck.IsBuiltinWitness(l.Witness) {
		fmt.Fprintf(stderr, "onedroid %s: the witness at %s calls itself %s, which is the name of one of OneDroid's own. Nothing was changed.\n", cmd, witnessHost(addr), l.Witness)
		return 1
	}
	// the witness chose its name, the fingerprint is computed here: each stands on a line of its own (claimcheck.ReadKeyList
	// takes no name that could move or hide text)
	fmt.Fprintf(stdout, "%s is not one of OneDroid's own claim witnesses. It calls itself %s and signs with the key\n  %s\nCompare that line with what its operator gave you: whoever holds that key decides what counts as witnessed here.\nTake this key? [y/N] ", witnessHost(addr), l.Witness, l.Fingerprint())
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
