// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
)

// purges.go: `onedroid uninstall --purge` deletes the record, the log of changes and the key that signed them. What is left
// is one line in <home>/purges.jsonl: when, how many sessions, and what the command saw of where it ran. It holds nothing
// of a session, and is signed with the key that goes, which stands in the line: a copy of the record, or a plane, that
// knows the key can tell that it was this home.

// PurgesName is the file that a purge leaves in the home.
const PurgesName = "purges.jsonl"

const purgeNamespace = "onedroid-purge"

// Purge is what a line of purges.jsonl says.
type Purge struct {
	At         time.Time `json:"at"`
	Sessions   int       `json:"sessions"`
	Terminal   bool      `json:"terminal"`
	ClaudeCode bool      `json:"claude_code"`
	Key        string    `json:"key"` // the public half of the key that signed the line
}

var rePurge = regexp.MustCompile(`^onedroid-purge/1 at=(\S+) sessions=(\d+) terminal=(true|false) claude_code=(true|false)$`)

// LogPurge writes the line, before anything is deleted.
func LogPurge(s Store, sessions int, now time.Time) error {
	k, _, err := passlist.LoadOrCreateKey(s.Dir)
	if err != nil {
		return err
	}
	priv := k.Private()
	text := fmt.Sprintf("onedroid-purge/1 at=%s sessions=%d terminal=%t claude_code=%t", now.UTC().Format(time.RFC3339), sessions, onTerminal(), os.Getenv("CLAUDECODE") == "1")
	b, err := json.Marshal(SigLine{Line: text, Key: claimrecord.AuthorizedKey(priv.Public().(ed25519.PublicKey)),
		Signature: string(claimrecord.SignSSH(priv, purgeNamespace, []byte(text)))})
	if err != nil {
		return err
	}
	return appendFile(filepath.Join(s.Dir, PurgesName), append(b, '\n'))
}

// Purges reads the lines, oldest first, and counts those that are none or whose signature does not hold.
func Purges(s Store) (ps []Purge, bad int, err error) {
	b, err := os.ReadFile(filepath.Join(s.Dir, PurgesName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	for _, raw := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var l SigLine
		if json.Unmarshal(raw, &l) != nil || claimrecord.VerifySSH(l.Key, purgeNamespace, []byte(l.Line), []byte(l.Signature)) != nil {
			bad++
			continue
		}
		m := rePurge.FindStringSubmatch(l.Line)
		if m == nil {
			bad++
			continue
		}
		at, _ := time.Parse(time.RFC3339, m[1])
		n, _ := strconv.Atoi(m[2])
		ps = append(ps, Purge{At: at, Sessions: n, Terminal: m[3] == "true", ClaudeCode: m[4] == "true", Key: l.Key})
	}
	return ps, bad, nil
}
