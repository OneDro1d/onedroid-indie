// SPDX-License-Identifier: Apache-2.0

package recorder

// The claims block at Stop (VR-I10; claims-standard SPEC.md 4a, 12):
// at each turn's end the agent's final message is read for its claims block, which is kept as the
// agent wrote it, byte for byte, with its sha256, in claims/<session>.jsonl (0600, append-only: one
// line per turn end). A turn end without a block is a line saying so, never filled in.
//
// When the developer turned it on (`onedroid claims ask on`), a turn that changed something (Edit,
// Write, MultiEdit, NotebookEdit or Bash since the last prompt) and ended without a block is sent
// back once with claims.AskText: Claude Code's Stop answer {"decision":"block"} keeps the turn going.
// It asks once per turn end (stop_hook_active stops a second ask), and any error asks nothing: a Stop
// answer must never trap the agent.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/record"
)

// ClaimsLine is one turn end's line in claims/<session>.jsonl.
type ClaimsLine struct {
	SessionID string    `json:"session_id"`
	Sequence  int64     `json:"sequence"` // the Stop entry's sequence in the session record
	TS        time.Time `json:"ts"`
	Found     bool      `json:"found"`
	SHA256    string    `json:"block_sha256,omitempty"`
	Block     *string   `json:"block,omitempty"` // as written, plus the hashes in Filled; absent when none, or withheld
	Withheld  string    `json:"withheld,omitempty"`
	Rows      int       `json:"rows"`
	Valid     int       `json:"valid"`
	Problems  []string  `json:"problems,omitempty"`
	Asked     bool      `json:"asked"`               // this turn end sent the agent back for a block
	AfterAsk  bool      `json:"after_ask"`           // this turn end followed an ask (stop_hook_active)
	Submitted bool      `json:"submitted,omitempty"` // the block came from `onedroid claims submit`, not the reply (claimsubmit.go)
	// Filled: the hashes the agent left out of the submitted rows and Indie put in; every other byte is the agent's.
	Filled []HashFill `json:"hash_filled,omitempty"`
}

func claimsPath(s Store, session string) string {
	return filepath.Join(s.Dir, "claims", fileKey(session)+".jsonl")
}

func appendClaims(s Store, l ClaimsLine) error {
	if err := os.MkdirAll(filepath.Join(s.Dir, "claims"), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return appendFile(claimsPath(s, l.SessionID), append(b, '\n')) // fsynced, like the record
}

// Claims reads a session's claims lines, oldest first: none and no error when there are none.
func Claims(s Store, session string) ([]ClaimsLine, error) {
	f, err := os.Open(claimsPath(s, session))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []ClaimsLine
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for n := 1; sc.Scan(); n++ {
		var l ClaimsLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			return out, fmt.Errorf("claims line %d is not valid JSON: %w", n, err)
		}
		out = append(out, l)
	}
	return out, sc.Err()
}

// WitnessDir is where the witness files for one turn end's claims block live:
// witness/<session>-<sequence>/<name>.jsonl, with <name>.jsonl.sig, signatures.json and
// allowed_signers beside them (the format's layout, so the bundle copies them as they are).
func WitnessDir(s Store, session string, seq int64) string {
	return filepath.Join(s.Dir, "witness", fmt.Sprintf("%s-%d", fileKey(session), seq))
}

// SessionEntries reads a session's record entries (for the witness: what a record pointer names).
func SessionEntries(s Store, session string) ([]record.Entry, error) {
	return sessionEntries(s, session)
}

// Credentials names the credentials the kit's guard finds in text (generic rules and the developer's
// own keys), and whether text was longer than what was checked: the bundle publishes only the hash of
// a file that holds one, or that was too long to check whole.
func Credentials(s Store, text string) (rules []string, cut bool) {
	ms, cut := loadGuard(s).findings(text)
	for _, m := range ms {
		rules = append(rules, m.RuleID)
	}
	return rules, cut
}

// RecordUpTo returns a session record's stored lines up to and including the entry with sequence seq,
// byte for byte, and how many collection_gap entries they hold: the part of the record that produced
// the turn end at seq (the bundle hashes it, so the hash holds while the session goes on).
func RecordUpTo(ss Session, seq int64) ([]byte, int, error) {
	raw, err := os.ReadFile(ss.File)
	if err != nil {
		return nil, 0, err
	}
	var out []byte
	var tally gapTally
	for len(raw) > 0 {
		i := bytes.IndexByte(raw, '\n')
		line := raw
		if i >= 0 {
			line = raw[:i+1]
		}
		raw = raw[len(line):]
		out = append(out, line...)
		var e record.Entry
		if json.Unmarshal(bytes.TrimSpace(line), &e) != nil {
			continue
		}
		tally.add(e)
		if e.Sequence == seq {
			return out, tally.n(), nil
		}
	}
	return nil, 0, fmt.Errorf("the session record holds no entry #%d", seq)
}

// turnDidWork says whether the session made a tool call since its turn started (turn.go) that can change something
// (worktools.go: the file tools, a Bash call not noted as harmless, an MCP tool whose name says it writes).
func turnDidWork(s Store, c Config, session string) bool {
	es, err := sessionEntries(s, session)
	if err != nil {
		return false
	}
	start, _ := TurnPrompt(es)
	did := false
	for _, e := range es {
		switch {
		case e.Sequence < start.Sequence || did || e.Kind != record.KindToolCall:
		case e.ToolName == "Bash":
			did = bashIsWork(s, session, e.ToolUseID)
		default:
			did = WorkTool(c, e.ToolName)
		}
	}
	return did
}

// claimsAtStop reads the block in the final message, decides whether to ask for one, and returns the
// line to write (its Sequence is set once the Stop entry is in), the summary's tally and the answer.
func claimsAtStop(s Store, g *guard, h payload, now time.Time) (ClaimsLine, string, []byte) {
	b := claims.Find(h.LastMessage)
	rows, filled, submitted := takeReceived(s, h.SessionID)
	submitted = submitted && !b.Found // a block in the reply is the agent's last word
	if submitted {
		b = claims.Find("```" + claims.Info + "\n" + rows + "\n```")
	}
	l := ClaimsLine{SessionID: h.SessionID, TS: now.UTC(), Found: b.Found, SHA256: b.SHA256, Rows: b.Rows, Valid: b.Valid,
		Problems: b.Problems, AfterAsk: h.StopHookActive, Submitted: submitted}
	if submitted {
		l.Filled = filled
	}
	if b.Found {
		// Kept as written, unless it carries a credential: then only its hash (VR-I4 before VR-I10).
		if ms, cut := g.findings(b.Raw); len(ms) > 0 {
			l.Withheld = fmt.Sprintf("the block holds a credential (%s): only its hash is kept", ms[0].RuleID)
		} else if cut {
			l.Withheld = fmt.Sprintf("the block is longer than the %d bytes checked for credentials: only its hash is kept", maxScan)
		} else {
			raw := b.Raw
			l.Block = &raw
		}
		where := "in the claims block"
		if submitted {
			where = "submitted (onedroid claims submit)"
		}
		tally := fmt.Sprintf(" | claims: %d (%d valid) %s, block %s", b.Rows, b.Valid, where, b.SHA256[:12])
		return l, tally, nil
	}
	if !h.StopHookActive && askNeeded(s, g, h, now) { // askneeded.go
		if a, err := json.Marshal(map[string]string{"decision": "block", "reason": askReason(s, g, h, now)}); err == nil {
			l.Asked = true
			return l, " | claims: none, asked for a block", a
		}
	}
	if h.StopHookActive {
		return l, " | claims: none after the ask", nil
	}
	return l, " | claims: none", nil
}
