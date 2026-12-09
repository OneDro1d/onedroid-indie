// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// `onedroid audit resume RUN --regrade-ended`: grade again, once, the units that ended.
//
// A grading unit whose answer fails VR-04 twice in one attempt ends "incomplete" (the other ways a unit ends are in
// ledgerWhy and auditEndedCauses), and the toolkit then fails the run on every resume before anything is sent (S-35). The flag is the
// way out, and it is single-use. The hand-off to the plugin is a fresh token in <id>.onedroid.json ("regrade_token"):
// the toolkit's `grade next` sets the ended units' attempts aside for a token it has not used yet (they stay in the
// ledger, marked superseded by the token) and records the token in RUN/regrade.json. This side removes the token when
// claude ends, and a resume without the flag removes a token a crash left behind, so a flag never regrades twice.

// auditEndedUnit is a grading unit that has no rows, is not split and whose ledger holds an ending.
type auditEndedUnit struct {
	pass, unit string
	claims     int
	why        string
}

// ledgerAttempt and gradeLedger are what the Go side reads of RUN/grade/<pass>/<unit>.json.
type ledgerAttempt struct {
	Attempt    int    `json:"attempt"`
	Outcome    string `json:"outcome"`
	Code       string `json:"code"`
	Superseded string `json:"superseded"`
}

type gradeLedger struct {
	Unit     string          `json:"unit"`
	IDs      []string        `json:"ids"`
	Attempts []ledgerAttempt `json:"attempts"`
	Rows     json.RawMessage `json:"rows"`
	Into     json.RawMessage `json:"into"`
}

// ledgerWhy is the cause a unit's ledger holds that fails the run, "" when there is none. It is grade_run.py's _ending:
// the same rules, attempts set aside by a regrade not counted. The toolkit is the authority; this only previews.
func ledgerWhy(l gradeLedger) string {
	var live []ledgerAttempt
	for _, a := range l.Attempts {
		if a.Superseded == "" {
			live = append(live, a)
		}
	}
	refused, model := 0, 0
	for _, a := range live {
		switch {
		case a.Outcome == "incomplete":
			switch a.Code {
			case "PASS_INCOMPLETE":
				return "VR-04 after the retry"
			case "TURN_LIMIT":
				return "over its turn limit"
			case "CLAUDE_CODE_TOO_OLD":
				return auditOldClaudeCode
			case "":
				return "incomplete"
			}
			return a.Code
		case a.Outcome == "refused":
			refused++
		case a.Outcome == "error" && (a.Code == "STOP_REASON" || a.Code == "EMPTY_ANSWER" || a.Code == "LEASE_EXPIRED"):
			model++
		}
	}
	if refused >= 2 {
		return "refused twice"
	}
	if model >= 2 {
		return "a model error on a second attempt"
	}
	if len(l.IDs) == 1 {
		for _, a := range live {
			if a.Outcome == "split" {
				return "cut off at max_tokens with one claim"
			}
		}
	}
	return ""
}

// unitOrder sorts b002 before b002.1 before b003.
func unitOrder(a, b string) bool {
	pa, pb := strings.Split(strings.TrimPrefix(a, "b"), "."), strings.Split(strings.TrimPrefix(b, "b"), ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x < y
		}
	}
	return len(pa) < len(pb)
}

// auditEndedUnits reads the run's grade ledgers: the units a flagged resume would grade again, prove before disprove.
func auditEndedUnits(runDir string) []auditEndedUnit {
	var out []auditEndedUnit
	for _, pass := range []string{"prove", "disprove"} {
		dir := filepath.Join(runDir, "grade", pass)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var found []auditEndedUnit
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".json") || strings.HasPrefix(e.Name(), ".") || !e.Type().IsRegular() {
				continue
			}
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			var l gradeLedger
			if err != nil || json.Unmarshal(b, &l) != nil || len(l.Rows) > 0 || len(l.Into) > 0 {
				continue
			}
			if why := ledgerWhy(l); why != "" {
				found = append(found, auditEndedUnit{pass: pass, unit: strings.TrimSuffix(e.Name(), ".json"), claims: len(l.IDs), why: why})
			}
		}
		sort.Slice(found, func(i, j int) bool { return unitOrder(found[i].unit, found[j].unit) })
		out = append(out, found...)
	}
	return out
}

// auditRegradeEstimate is what is shown before a flagged resume sends anything: only the units to grade again. The
// graders are Claude Code agents on the person's own plan, so grading again costs no OneDroid credits; the witness step
// that follows is the one the run was started with, and stops as it always does (over --max-credits, or a 401, 402 or 403).
func auditRegradeEstimate(units []auditEndedUnit) string {
	var b strings.Builder
	claims := 0
	for _, u := range units {
		claims += u.claims
	}
	fmt.Fprintf(&b, "Grade again, once: %d unit%s, %d claim%s.\n", len(units), plural(len(units)), claims, plural(claims))
	old := false
	for _, u := range units {
		fmt.Fprintf(&b, "  %s %s (%d claim%s): ended with %s\n", u.pass, u.unit, u.claims, plural(u.claims), u.why)
		old = old || u.why == auditOldClaudeCode
	}
	if old {
		b.WriteString(auditUpdateClaudeCode + "\n")
	}
	b.WriteString("Every other unit keeps its rows as they are. The old attempts stay in the run's ledgers, marked as set aside.\n")
	fmt.Fprintf(&b, "Cost of grading again: no OneDroid credits (0) for the %d claim%s: the graders are Claude Code agents, on your own Claude Code plan. ", claims, plural(claims))
	b.WriteString("The witness step that follows is as the run was started: it stops when its estimate is over --max-credits, or when the witness answers 401, 402 or 403 (out of credits).\n")
	b.WriteString("If a unit ends again, the run fails again, and nothing is sent again unless you resume with --regrade-ended once more.\n")
	return b.String()
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// auditRegradeAsk shows the estimate and asks, on a terminal, before anything is sent. 0 to go on.
func auditRegradeAsk(units []auditEndedUnit, stdin io.Reader, stdout, stderr io.Writer) int {
	fmt.Fprint(stdout, auditRegradeEstimate(units))
	if !auditTTY(stdin) {
		fmt.Fprintln(stderr, "onedroid audit resume: --regrade-ended needs you to agree in a terminal, and this is not one, so nothing was sent")
		return 2
	}
	fmt.Fprint(stdout, "Grade these units again? [y/N] ")
	ans, _ := bufio.NewReader(stdin).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" {
		fmt.Fprintln(stderr, "onedroid audit resume: not agreed; nothing was sent")
		return 2
	}
	return 0
}

// auditSetRegradeToken sets "regrade_token" in the settings file to token, or removes it when token is "", and keeps the
// file's other keys. It reports whether the file was rewritten: a file with no token to remove is left byte for byte.
func auditSetRegradeToken(settingsPath, token string) (bool, error) {
	b, err := os.ReadFile(settingsPath)
	if err != nil {
		return false, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return false, fmt.Errorf("%s is not JSON: %v", filepath.Base(settingsPath), err)
	}
	_, had := m["regrade_token"]
	if token == "" {
		if !had {
			return false, nil
		}
		delete(m, "regrade_token")
	} else {
		v, _ := json.Marshal(token)
		m["regrade_token"] = v
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return false, err
	}
	return true, safefile.WriteAtomic(settingsPath, append(out, '\n'), 0o644)
}

// newRegradeToken is a fresh token for one flagged resume.
func newRegradeToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "rg-" + hex.EncodeToString(b[:]), nil
}
