// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The session's file: empty is on (as versions before the off wrote it), "off" is off, anything else is no choice and
// is said in errors.log.
func TestSessionAskFileHoldsOnOffOrNothingKnown(t *testing.T) {
	for _, c := range []struct {
		body       string
		on, chosen bool
		bad        bool
	}{{"", true, true, false}, {"off\n", false, true, false}, {"on\n", false, false, true}, {strings.Repeat("x", 100), false, false, true}} {
		s := store(t)
		dir := filepath.Join(s.Dir, "claims-ask")
		os.MkdirAll(dir, 0o700)
		os.WriteFile(filepath.Join(dir, askID), []byte(c.body), 0o600)
		on, chosen, err := SessionAskState(s, askID)
		if on != c.on || chosen != c.chosen || (err != nil) != c.bad {
			t.Errorf("%.10q: on %v chosen %v err %v", c.body, on, chosen, err)
		}
		// no choice: the home's setting holds
		if got, _ := AskInForce(s, Config{ClaimsAsk: true}, askID); got != (c.on || !c.chosen) {
			t.Errorf("%.10q: in force %v with the home on", c.body, got)
		}
		b, _ := os.ReadFile(filepath.Join(s.Dir, "errors.log"))
		if strings.Contains(string(b), "claims ask") != c.bad {
			t.Errorf("%.10q: errors.log %q", c.body, b)
		}
	}
}

func TestAskInForceSaysWhoChose(t *testing.T) {
	s := store(t)
	for _, c := range []struct {
		cfg        Config
		on, chosen bool
	}{
		{Config{}, false, false}, // never chosen, also a home from before the mark
		{Config{ClaimsAskSet: true}, false, true},
		{Config{ClaimsAsk: true}, true, true},
	} {
		if on, chosen := AskInForce(s, c.cfg, askID); on != c.on || chosen != c.chosen {
			t.Errorf("%+v: on %v chosen %v", c.cfg, on, chosen)
		}
	}
}
