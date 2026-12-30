// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func changesOf(t *testing.T, s Store) []Change {
	t.Helper()
	cs, err := Changes(s)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func signedWhole(t *testing.T, s Store) {
	t.Helper()
	v, err := VerifyChanges(s)
	if err != nil || !v.OK() {
		t.Fatalf("the log of changes does not verify: %v %v", err, v.Problems)
	}
}

// Every setting that changes is a signed line of the log, with what it was and what it is; a save that changes nothing
// adds none.
func TestSettingsChangesAreLogged(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	save := func(c Config) {
		t.Helper()
		if err := SaveConfig(s, c); err != nil {
			t.Fatal(err)
		}
	}
	save(Config{BlockAll: true})
	save(Config{BlockAll: true})
	save(Config{BlockAll: false, ClaimsRemoteURL: "https://witness.example/v1"})
	cs := changesOf(t, s)
	if len(cs) != 2 {
		t.Fatalf("%d changes, want 2: %+v", len(cs), cs)
	}
	if cs[0].What != "block_all: false -> true" || cs[0].Loosens {
		t.Errorf("first change: %+v", cs[0])
	}
	if cs[1].What != `block_all: true -> false; claims_remote_url: not set -> "https://witness.example/v1"` || !cs[1].Loosens {
		t.Errorf("second change: %+v", cs[1])
	}
	if cs[1].Kind != ChangeSettings || cs[1].From != "command" || cs[1].Sequence != 1 || cs[1].At.IsZero() {
		t.Errorf("second change: %+v", cs[1])
	}
	signedWhole(t, s)
}

// Each setting that makes the guard refuse or show less is marked by itself, and the way back is not. An address of the
// claim witness is marked either way: what is sent goes to somebody else.
func TestEachLooseningSettingIsMarked(t *testing.T) {
	const addr = "https://witness.example/v1"
	for _, c := range []struct {
		name         string
		tight, slack Config
		back         bool
	}{
		{"block all", Config{BlockAll: true}, Config{}, false},
		{"send back", Config{}, Config{ClaimsFixOff: true}, false},
		{"the ask", Config{ClaimsAsk: true}, Config{}, false},
		{"the witness off", Config{ClaimsRemote: "show"}, Config{ClaimsRemote: "off"}, false},
		{"the witness's address", Config{}, Config{ClaimsRemoteURL: addr}, true},
		{"the text mode", Config{}, Config{Text: ModeFull}, false},
	} {
		s := Store{Dir: t.TempDir()}
		for _, x := range []Config{c.slack, c.tight, c.slack} {
			if err := SaveConfig(s, x); err != nil {
				t.Fatal(err)
			}
		}
		cs := changesOf(t, s)
		if n := len(cs); n < 2 || cs[n-1].Loosens != (c.name != "the text mode") || cs[n-2].Loosens != c.back {
			t.Errorf("%s: %+v", c.name, cs)
		}
	}
}

// A registered key is named by its label, never by its value or its hashes.
func TestKeyChangesAreLoggedByLabel(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	const one, two = "zq9-demo-own-key-7f3a91c2d8e4b605", "zq9-demo-own-key-0011223344556677"
	for _, v := range []string{one, two} {
		if err := AddKey(s, "work", v, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := RemoveKey(s, "work"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	var got []string
	for _, c := range changesOf(t, s) {
		got = append(got, c.What)
		if c.Kind != ChangeKeys || c.Loosens != strings.Contains(c.What, "removed") {
			t.Errorf("%+v", c)
		}
	}
	if want := "own key work added|own key work replaced|own key work removed"; strings.Join(got, "|") != want {
		t.Errorf("got %q", got)
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir, "changes.jsonl"))
	kb, _ := os.ReadFile(keysPath(s))
	if bytes.Contains(b, []byte("zq9")) || bytes.Contains(b, []byte(`"mac"`)) || len(kb) == 0 {
		t.Errorf("the log holds more than the label: %s", b)
	}
	signedWhole(t, s)
}

// A change that cannot be logged is not made.
func TestAChangeThatCannotBeLoggedIsNotMade(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := SaveConfig(s, Config{BlockAll: true}); err != nil {
		t.Fatal(err)
	}
	if err := AddKey(s, "work", "zq9-demo-own-key-7f3a91c2d8e4b605", time.Now()); err != nil {
		t.Fatal(err)
	}
	a := Alert{AlertID: newUUID(), SessionID: "s1", RuleID: "aws-access-key-id", Status: "open", OpenedAt: time.Now()}
	if err := raiseAlerts(s, []Alert{a}); err != nil {
		t.Fatal(err)
	}
	const id = "11111111-2222-4333-8444-555555555555"
	if err := SetSessionAsk(s, id, true); err != nil {
		t.Fatal(err)
	}
	if err := SetSessionRemote(s, id, &SessionRemote{Mode: "show", Consent: "2026-12-30T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(s.Dir, "changes.jsonl")
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(log, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(s, Config{}); err == nil || !LoadConfig(s).BlockAll {
		t.Errorf("block_all was turned off without a line in the log: %v", err)
	}
	if _, err := RemoveKey(s, "work"); err == nil {
		t.Error("a key was removed without a line in the log")
	}
	if ls, _, _ := KeyLabels(s); len(ls) != 1 {
		t.Errorf("labels: %v", ls)
	}
	if _, err := SetAlertStatus(s, a.AlertID, "false_positive", time.Now()); err == nil {
		t.Error("an alert was marked without a line in the log")
	}
	if as, _ := Alerts(s); len(as) != 1 || as[0].Status != "open" {
		t.Errorf("alerts: %+v", as)
	}
	if err := SetSessionAsk(s, id, false); err == nil || !SessionAsk(s, id) {
		t.Errorf("a session's ask was turned off without a line in the log: %v", err)
	}
	for _, r := range []*SessionRemote{{Mode: "off"}, nil} {
		err := SetSessionRemote(s, id, r)
		if now, _ := SessionRemoteState(s, id); err == nil || now == nil || now.Mode != "show" {
			t.Errorf("a session's witness setting was changed to %+v without a line in the log: %v", r, err)
		}
	}
}

// An alert is in the signed log in every text mode, without its excerpt; its later status is too, and an alert taken out
// of alerts.jsonl is named.
func TestAlertsAreInTheSignedLogInEveryMode(t *testing.T) {
	for _, mode := range []string{ModeShort, ModeFull, ModeHash} {
		t.Run(mode, func(t *testing.T) {
			s := Store{Dir: t.TempDir()}
			c := Config{}
			c.SetTextMode(mode)
			if err := SaveConfig(s, c); err != nil {
				t.Fatal(err)
			}
			in := `{"session_id":"s1","hook_event_name":"UserPromptSubmit","prompt":"zebra AKIAIOSFODNN7EXAMPLE giraffe"}`
			Hook(s, "UserPromptSubmit", strings.NewReader(in), time.Now())
			as, err := Alerts(s)
			if err != nil || len(as) != 1 {
				t.Fatalf("alerts: %+v %v", as, err)
			}
			cs := changesOf(t, s)
			last := cs[len(cs)-1]
			if last.Kind != ChangeAlert || last.AlertID != as[0].AlertID || last.SessionID != "s1" || last.From != "hook" ||
				last.What != "credential seen: "+as[0].RuleID+" in prompt" {
				t.Errorf("%+v", last)
			}
			if gone, err := MissingAlerts(s); err != nil || len(gone) != 0 {
				t.Errorf("missing: %+v %v", gone, err)
			}
			if _, err := SetAlertStatus(s, as[0].AlertID, "false_positive", time.Now()); err != nil {
				t.Fatal(err)
			}
			cs = changesOf(t, s)
			last = cs[len(cs)-1]
			if last.Kind != ChangeStatus || last.AlertID != as[0].AlertID || last.What != "alert "+as[0].AlertID[:8]+" ("+as[0].RuleID+"): open -> false_positive" || !last.Loosens {
				t.Errorf("%+v", last)
			}
			b, _ := os.ReadFile(filepath.Join(s.Dir, "changes.jsonl"))
			if bytes.Contains(b, []byte("AKIA")) || bytes.Contains(b, []byte("zebra")) {
				t.Errorf("the log holds text of the prompt: %s", b)
			}
			if err := os.Truncate(alertsPath(s), 0); err != nil {
				t.Fatal(err)
			}
			gone, err := MissingAlerts(s)
			if err != nil || len(gone) != 1 || gone[0].AlertID != as[0].AlertID {
				t.Errorf("missing: %+v %v", gone, err)
			}
			signedWhole(t, s)
		})
	}
}

// doctor names what is not as the log says: a settings file changed by something else, an alert that is gone, a status
// that the log does not hold, and a log that was changed.
func TestDoctorComparesTheHomeWithItsLog(t *testing.T) {
	start := func(t *testing.T) (Store, Alert) {
		s := Store{Dir: t.TempDir()}
		if err := SaveConfig(s, Config{BlockAll: true}); err != nil {
			t.Fatal(err)
		}
		if err := AddKey(s, "work", "zq9-demo-own-key-7f3a91c2d8e4b605", time.Now()); err != nil {
			t.Fatal(err)
		}
		a := Alert{AlertID: newUUID(), SessionID: "s1", RuleID: "aws-access-key-id", Status: "open", OpenedAt: time.Now()}
		if err := raiseAlerts(s, []Alert{a}); err != nil {
			t.Fatal(err)
		}
		return s, a
	}
	found := func(s Store) string {
		var out []string
		for _, f := range Doctor(s, filepath.Join(s.Dir, "settings.json"), "", time.Now()).Findings {
			if strings.Contains(f.Text, "onedroid changes") {
				out = append(out, f.Severity+": "+f.Text)
			}
		}
		return strings.Join(out, "\n")
	}
	for _, c := range []struct {
		name string
		do   func(s Store, a Alert) error
		want string // "" is nothing found
	}{
		{"nothing", func(Store, Alert) error { return nil }, ""},
		{"config", func(s Store, _ Alert) error { return os.WriteFile(configPath(s), []byte("{}\n"), 0o600) }, "note: config.json"},
		{"config gone", func(s Store, _ Alert) error { return os.Remove(configPath(s)) }, "note: config.json"},
		{"keys", func(s Store, _ Alert) error { return os.WriteFile(keysPath(s), []byte("{}\n"), 0o600) }, "note: keys.json"},
		{"alert gone", func(s Store, _ Alert) error { return os.Remove(alertsPath(s)) }, "note: 1 alert"},
		{"status", func(s Store, a Alert) error {
			now := time.Now().Add(time.Second)
			return appendAlerts(s, []Alert{{AlertID: a.AlertID, Status: "false_positive", ChangedAt: &now}})
		}, "note: 1 alert"},
		{"a status of its own", func(s Store, a Alert) error {
			_, err := SetAlertStatus(s, a.AlertID, "acknowledged", time.Now())
			return err
		}, ""},
		{"the log", func(s Store, _ Alert) error {
			p := filepath.Join(s.Dir, "changes.jsonl")
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(p, bytes.Replace(b, []byte("block_all: false"), []byte("block_all: folse"), 1), 0o600)
		}, "problem: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, a := start(t)
			if err := c.do(s, a); err != nil {
				t.Fatal(err)
			}
			got := found(s)
			if c.want == "" && got != "" || !strings.HasPrefix(got, c.want) || strings.Contains(got, "\n") {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// doctor counts the changes that loosen the guard, made without a terminal in the last 30 days, and names the last.
func TestDoctorNamesLooseningWithoutATerminal(t *testing.T) {
	was := onTerminal
	defer func() { onTerminal = was }()
	now := time.Now()
	for _, c := range []struct {
		name     string
		terminal bool
		at       time.Time
		loosens  bool
		want     bool
	}{
		{"told", false, now.Add(-29 * 24 * time.Hour), true, true},
		{"at a terminal", true, now, true, false},
		{"long ago", false, now.Add(-31 * 24 * time.Hour), true, false},
		{"tightens", false, now, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := Store{Dir: t.TempDir()}
			onTerminal = func() bool { return c.terminal }
			if err := s.logChanges(Change{At: c.at, Kind: ChangeSettings, What: "zebra", Loosens: c.loosens}); err != nil {
				t.Fatal(err)
			}
			got := false
			for _, f := range Doctor(s, filepath.Join(s.Dir, "settings.json"), "", now).Findings {
				if strings.Contains(f.Text, "zebra") {
					got = f.Severity == "note" && strings.HasPrefix(f.Text, "1 change(s) of the last 30 days")
				}
			}
			if got != c.want {
				t.Errorf("told: %v, want %v", got, c.want)
			}
		})
	}
}

// A home without the log (made by an older onedroid) has nothing to compare with.
func TestAHomeWithoutALogIsNotCompared(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := os.WriteFile(configPath(s), []byte(`{"block_all":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := appendAlerts(s, []Alert{{AlertID: newUUID(), Status: "open", OpenedAt: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	for _, f := range Doctor(s, filepath.Join(s.Dir, "settings.json"), "", time.Now()).Findings {
		if strings.Contains(f.Text, "onedroid changes") {
			t.Errorf("%+v", f)
		}
	}
	if cs := changesOf(t, s); len(cs) != 0 {
		t.Errorf("%+v", cs)
	}
}

// The log is no session: no list, no sync and no sweep takes it for one.
func TestTheLogOfChangesIsNoSession(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := SaveConfig(s, Config{BlockAll: true}); err != nil {
		t.Fatal(err)
	}
	if list, err := Sessions(s); err != nil || len(list) != 0 {
		t.Errorf("sessions: %+v %v", list, err)
	}
	if n := FlagOpen(s, time.Now().Add(48*time.Hour), ""); n != 0 {
		t.Errorf("flagged %d", n)
	}
}

// A pause and a resume say where they came from.
func TestAPauseSaysWhereItCameFrom(t *testing.T) {
	for by, want := range map[string]string{"": "from=command", "page": "from=page"} {
		s := Store{Dir: t.TempDir(), By: by}
		if err := Pause(s, "s1", "looks wrong", time.Now()); err != nil {
			t.Fatal(err)
		}
		if p, err := heldInRecord(s, "s1"); err != nil || p == nil || p.Reason != "looks wrong" {
			t.Errorf("%+v %v", p, err)
		}
		if ok, err := Resume(s, "s1", time.Now()); !ok || err != nil {
			t.Fatal(ok, err)
		}
		ss, err := Find(s, "s1")
		if err != nil {
			t.Fatal(err)
		}
		es, _ := Entries(ss)
		if len(es) != 2 {
			t.Fatalf("%+v", es)
		}
		for _, e := range es {
			if !strings.Contains(e.Summary, want) {
				t.Errorf("%q does not say %q", e.Summary, want)
			}
		}
	}
}
