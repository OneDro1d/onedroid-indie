// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
		{"the text, short", Config{Text: ModeFull}, Config{}, false},
		{"the text, hash", Config{}, Config{Text: ModeHash, HashText: true}, false},
		{"the witness, show", Config{ClaimsRemote: "fix"}, Config{ClaimsRemote: "show"}, false},
		{"the witness, releases", Config{ClaimsRemote: "show"}, Config{ClaimsRemote: "releases"}, false},
		{"fewer kinds", Config{ClaimsRemote: "releases"}, Config{ClaimsRemote: "releases", ClaimsRemoteOnly: []string{"deploy"}}, false},
		{"other kinds", Config{ClaimsRemote: "releases", ClaimsRemoteOnly: []string{"release", "deploy"}}, Config{ClaimsRemote: "releases", ClaimsRemoteOnly: []string{"deploy"}}, false},
		{"fewer rounds", Config{ClaimsRemote: "fix"}, Config{ClaimsRemote: "fix", ClaimsRemoteRounds: 1}, false},
		{"github", Config{ClaimsGitHub: "on"}, Config{}, false},
		{"a word skipped", Config{}, Config{WorkTools: &WorkTools{Skip: []string{"delete"}}}, false},
		{"a word not counted", Config{WorkTools: &WorkTools{Count: []string{"send"}}}, Config{}, false},
	} {
		s := Store{Dir: t.TempDir()}
		for _, x := range []Config{c.slack, c.tight, c.slack} {
			if err := SaveConfig(s, x); err != nil {
				t.Fatal(err)
			}
		}
		cs := changesOf(t, s)
		if n := len(cs); n < 2 || !cs[n-1].Loosens || cs[n-2].Loosens != c.back {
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
		if c.Kind != ChangeKeys || c.Loosens == strings.Contains(c.What, "added") {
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

// The same when the log can still be read and only not written to.
func TestASaveThatCannotBeLoggedIsNotMade(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := errors.Join(SaveConfig(s, Config{BlockAll: true}), AddKey(s, "work", "zq9-demo-own-key-7f3a91c2d8e4b605", time.Now()),
		os.Mkdir(s.changesBase()+".lock", 0o700)); err != nil {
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
	if cs := changesOf(t, s); len(cs) != 2 {
		t.Errorf("%+v", cs)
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
		{"status of the first line", func(s Store, _ Alert) error {
			b, err := os.ReadFile(alertsPath(s))
			if err != nil {
				return err
			}
			return os.WriteFile(alertsPath(s), bytes.Replace(b, []byte(`"status":"open"`), []byte(`"status":"false_positive"`), 1), 0o600)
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

func doctorSays(s Store, now time.Time) string {
	var out []string
	for _, f := range Doctor(s, filepath.Join(s.Dir, "settings.json"), "", now).Findings {
		if strings.Contains(f.Text, "onedroid changes") {
			out = append(out, f.Severity+": "+f.Text)
		}
	}
	return strings.Join(out, "\n")
}

// What something else wrote into a settings file stays named after the next change through onedroid.
func TestAnEditOutsideIsNotHidden(t *testing.T) {
	const one, two = "zq9-demo-own-key-7f3a91c2d8e4b605", "zq9-demo-own-key-0011223344556677"
	for _, c := range []struct {
		name string
		edit func(s Store) error
		next func(s Store) error
		want string
	}{
		{"a setting", func(s Store) error { return os.WriteFile(configPath(s), []byte(`{"block_all":false}`), 0o600) },
			func(s Store) error { c := LoadConfig(s); c.Text = ModeFull; return SaveConfig(s, c) }, "config.json was changed by something other than onedroid, or by an older onedroid; it holds: block_all: false; claims_ask: false"},
		{"a setting, and nothing changed after it", func(s Store) error { return os.WriteFile(configPath(s), []byte(`{"block_all":false}`), 0o600) },
			func(s Store) error { return SaveConfig(s, LoadConfig(s)) }, "it holds: block_all: false"},
		{"the settings gone", func(s Store) error { return os.Remove(configPath(s)) },
			func(s Store) error { return SaveConfig(s, Config{ClaimsAsk: true}) }, "config.json was removed by something other than onedroid"},
		{"a key", func(s Store) error {
			kf, err := loadKeys(s)
			if err != nil {
				return err
			}
			kf.Keys = kf.Keys[:0]
			b, _ := json.Marshal(kf)
			return os.WriteFile(keysPath(s), b, 0o600)
		}, func(s Store) error { return AddKey(s, "other", two, time.Now()) }, "keys.json was changed by something other than onedroid, or by an older onedroid; it holds: no own key"},
	} {
		s := Store{Dir: t.TempDir()}
		if err := errors.Join(SaveConfig(s, Config{BlockAll: true}), AddKey(s, "work", one, time.Now()), c.edit(s)); err != nil {
			t.Fatal(err)
		}
		n := len(changesOf(t, s))
		if err := c.next(s); err != nil {
			t.Fatal(err)
		}
		cs := changesOf(t, s)
		if len(cs) != n+2 || !cs[n].Outside || !strings.Contains(cs[n].What, c.want) || cs[n+1].Outside || cs[n+1].What == "" {
			t.Errorf("%s: %+v", c.name, cs[n:])
		}
		if got := doctorSays(s, time.Now()); !strings.Contains(got, "note: 1 time(s) in the last 30 days") || !strings.Contains(got, c.want) || strings.Contains(got, "is not as onedroid last wrote it") {
			t.Errorf("%s: doctor: %s", c.name, got)
		}
		if got := doctorSays(s, time.Now().Add(31*24*time.Hour)); strings.Contains(got, "time(s) in the last 30 days") {
			t.Errorf("%s: a month later: %s", c.name, got)
		}
		signedWhole(t, s)
	}
}

// Two commands at the same moment both keep their change, and one that waits for a person takes only its own along.
func TestTwoCommandsAtOnceKeepBothChanges(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	const n = 12
	errs := make(chan error, 2*n)
	for i := range n {
		go func() { errs <- AddKey(s, fmt.Sprintf("k%d", i), fmt.Sprintf("zq9-demo-own-key-%016d", i), time.Now()) }()
		go func() {
			c := LoadConfig(s)
			switch i % 4 {
			case 0:
				c.BlockAll = true
			case 1:
				c.ClaimsAsk = true
			case 2:
				c.ClaimsRemoteRounds = 5
			case 3:
				c.ClaimsGitHub = "on"
			}
			errs <- SaveConfig(s, c)
		}()
	}
	for range 2 * n {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	labels, _, err := KeyLabels(s)
	if c := LoadConfig(s); err != nil || len(labels) != n || !c.BlockAll || !c.ClaimsAsk || c.ClaimsRemoteRounds != 5 || c.ClaimsGitHub != "on" {
		t.Errorf("%d keys %v, settings %+v", len(labels), err, c)
	}
	signedWhole(t, s)

	slow := LoadConfig(s)
	other := LoadConfig(s)
	other.BlockAll = false
	if err := other.SetTextMode(ModeHash); err != nil {
		t.Fatal(err)
	}
	slow.ClaimsRemote, slow.ClaimsGitHub = "show", ""
	if err := errors.Join(SaveConfig(s, other), SaveConfig(s, slow)); err != nil {
		t.Fatal(err)
	}
	if c := LoadConfig(s); c.BlockAll || c.TextMode() != ModeHash || c.ClaimsRemote != "show" || c.ClaimsGitHub != "" || !c.ClaimsAsk {
		t.Errorf("%+v", c)
	}
	short := LoadConfig(s)
	if err := errors.Join(short.SetTextMode(ModeShort), SaveConfig(s, short)); err != nil || LoadConfig(s).TextMode() != ModeShort {
		t.Errorf("the text mode in two fields: %v %+v", err, LoadConfig(s))
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "settings.lock")); err == nil {
		t.Error("the lock was left behind")
	}
}

// The text mode stands in two fields. A save that changes one of them takes the other along, so that the mode is the one
// that was chosen, whatever another command wrote meanwhile.
func TestTwoCommandsAtOnceKeepOneTextMode(t *testing.T) {
	for _, c := range []struct{ home, meanwhile, chosen string }{
		{`{}`, ModeHash, ModeFull},
		{`{"text_mode":"hash"}`, ModeFull, ModeHash},
	} {
		s := Store{Dir: t.TempDir()}
		if err := os.WriteFile(configPath(s), []byte(c.home), 0o600); err != nil {
			t.Fatal(err)
		}
		slow, other := LoadConfig(s), LoadConfig(s)
		if err := errors.Join(other.SetTextMode(c.meanwhile), SaveConfig(s, other), slow.SetTextMode(c.chosen), SaveConfig(s, slow)); err != nil {
			t.Fatal(err)
		}
		if now := LoadConfig(s); now.TextMode() != c.chosen || now.Text != c.chosen || now.HashText != (c.chosen == ModeHash) {
			t.Errorf("%+v: text_mode %q, hash_text %v", c, now.Text, now.HashText)
		}
	}
}

// A doctor that runs while commands and hooks write takes nothing for somebody else's work, and no line for one without a
// signature. The log is longer than one read, so that a look takes a moment.
func TestDoctorBesideAWriterFindsNothing(t *testing.T) {
	was := onTerminal
	onTerminal = func() bool { return true }
	defer func() { onTerminal = was }()
	s := Store{Dir: t.TempDir()}
	for i := range 80 {
		if err := s.logChanges(Change{Kind: ChangeSettings, What: fmt.Sprintf("line %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	stop, done := make(chan bool), make(chan error, 3)
	writer := func(change func(i int) error) {
		var err error
		for i := 0; err == nil; i++ {
			select {
			case <-stop:
				done <- nil
				return
			default:
				err = change(i)
			}
		}
		done <- err
	}
	seen := func() (Alert, error) {
		a := Alert{AlertID: newUUID(), SessionID: "s1", RuleID: "jwt", Status: "open", OpenedAt: time.Now()}
		return a, raiseAlerts(s, []Alert{a})
	}
	go writer(func(i int) error {
		c := LoadConfig(s)
		c.BlockAll = i%2 == 0
		return SaveConfig(s, c)
	})
	go writer(func(int) error { _, err := seen(); return err })
	go writer(func(int) error {
		a, err := seen()
		if err == nil {
			_, err = SetAlertStatus(s, a.AlertID, "acknowledged", time.Now())
		}
		return err
	})
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		checkChanges(s, time.Now(), func(sev, _, text string) { t.Errorf("doctor: %s: %s", sev, text) })
		if v, err := VerifyChanges(s); err != nil || !v.OK() {
			t.Errorf("the check of the log: %v %v", err, v.Problems)
		}
		if gone, err := MissingAlerts(s); err != nil || len(gone) > 0 {
			t.Errorf("alerts that are there are called gone: %+v %v", gone, err)
		}
		if t.Failed() {
			break
		}
	}
	close(stop)
	for range 3 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

// Between the first line of a new log and the end of that change, no line is lost.
func TestTheFirstLineIsNoLoss(t *testing.T) {
	for range 60 {
		s := Store{Dir: t.TempDir()}
		done := make(chan error, 1)
		go func() { done <- s.logChanges(Change{Kind: ChangeSettings, What: "the first"}) }()
		for running := true; running; {
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
				running = false
			default:
			}
			if lost := LostChanges(s); lost != "" {
				t.Fatal(lost)
			}
		}
	}
}

// Lines of the log that are gone are said, as long as one of the files beside it is left.
func TestLinesOfTheLogThatAreGone(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(log string) error
		want string
	}{
		{"nothing", func(string) error { return nil }, ""},
		{"deleted", func(log string) error { return os.Remove(log) }, "its lines are gone"},
		{"emptied", func(log string) error { return os.Truncate(log, 0) }, "its lines are gone"},
		{"garbage", func(log string) error { return os.WriteFile(log, []byte("garbage\n"), 0o600) }, "its lines are gone"},
		{"only the counter left", func(log string) error {
			return errors.Join(os.Remove(log), os.Remove(strings.TrimSuffix(log, ".jsonl")+".sigs"))
		}, "its lines are gone"},
		{"the end cut", func(log string) error {
			for _, p := range []string{log, strings.TrimSuffix(log, ".jsonl") + ".sigs"} {
				b, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				lines := bytes.SplitAfter(b, []byte("\n"))
				if err := os.WriteFile(p, bytes.Join(lines[:len(lines)-2], nil), 0o600); err != nil {
					return err
				}
			}
			return nil
		}, "changes.seq says that 1 came after it"},
		{"all of it", func(log string) error {
			base := strings.TrimSuffix(log, ".jsonl")
			return errors.Join(os.Remove(log), os.Remove(base+".sigs"), os.Remove(base+".seq"))
		}, ""},
	} {
		s := Store{Dir: t.TempDir()}
		if err := errors.Join(SaveConfig(s, Config{BlockAll: true}), SaveConfig(s, Config{BlockAll: true, ClaimsAsk: true}), c.do(s.changesBase()+".jsonl")); err != nil {
			t.Fatal(err)
		}
		if got := LostChanges(s); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", c.name, got)
		}
		if got := doctorSays(s, time.Now()); strings.Contains(got, "problem: ") != (c.want != "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: doctor: %q", c.name, got)
		}
	}
	if got := LostChanges(Store{Dir: t.TempDir()}); got != "" {
		t.Errorf("a new home: %q", got)
	}
}

// With a damaged signing key a person can still make the guard stricter, and is told that the line is not signed.
func TestAChangeWhoseLineCannotBeSigned(t *testing.T) {
	var out strings.Builder
	SayTo(&out)
	defer SayTo(nil)
	s := Store{Dir: t.TempDir()}
	if err := SaveConfig(s, Config{ClaimsAsk: true}); err != nil || out.String() != "" {
		t.Fatalf("%v %q", err, out.String())
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "passlist.key"), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(s, Config{ClaimsAsk: true, BlockAll: true}); err != nil || !LoadConfig(s).BlockAll {
		t.Errorf("the change was not made: %v", err)
	}
	if !strings.Contains(out.String(), "its line is not signed") {
		t.Errorf("said: %q", out.String())
	}
	if cs := changesOf(t, s); len(cs) != 2 {
		t.Errorf("%+v", cs)
	}
}

// Doctor shows less after both, so both are in the log.
func TestTakenOutIsLogged(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	settings := filepath.Join(t.TempDir(), "settings.json")
	if _, err := InstallClaude(s, settings, "/opt/onedroid", time.Now()); err != nil {
		t.Fatal(err)
	}
	if removed, err := UninstallClaude(s, settings); err != nil || len(removed) == 0 {
		t.Fatal(removed, err)
	}
	if cs := changesOf(t, s); len(cs) != 1 || !cs[0].Loosens || cs[0].What != fmt.Sprintf("%d hook(s) taken out of %s", len(ClaudeEvents), settings) {
		t.Errorf("%+v", cs)
	}
}

func TestALossIsLogged(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := gap(s, "lost-1", time.Now(), "one"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.sessions(), "lost-1.seq"), []byte("4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AcceptLoss(s, "lost-1"); err != nil {
		t.Fatal(err)
	}
	if cs := changesOf(t, s); len(cs) != 1 || !cs[0].Loosens || cs[0].What != "the loss of 3 entries of session lost-1 accepted" {
		t.Errorf("%+v", cs)
	}
}

// A session's own setting is judged against what held for the session before.
func TestASessionsWeakerWitnessIsMarked(t *testing.T) {
	const id = "aaaaaaaa-1111-2222-3333-444444444444"
	for _, c := range []struct {
		home, own, then string // "" is none
		want            bool
	}{
		{"fix", "", "show", true}, {"fix", "", "releases", true}, {"fix", "", "off", true}, {"show", "", "fix", false},
		{"fix", "show", "fix", false}, {"", "fix", "", true}, {"fix", "show", "", false}, {"", "", "show", false},
	} {
		s := Store{Dir: t.TempDir()}
		if err := SaveConfig(s, Config{ClaimsRemote: c.home, ClaimsAsk: true}); err != nil {
			t.Fatal(err)
		}
		for _, m := range []string{c.own, c.then} {
			var r *SessionRemote
			if m != "" {
				r = &SessionRemote{Mode: m}
			}
			if err := SetSessionRemote(s, id, r); err != nil {
				t.Fatal(err)
			}
		}
		cs := changesOf(t, s)
		if got := cs[len(cs)-1]; got.SessionID != id || got.Loosens != c.want {
			t.Errorf("home %q, session %q then %q: %+v", c.home, c.own, c.then, got)
		}
	}
}

// A home without the log (made by an older onedroid) has nothing to compare with, and its first change is no edit of
// somebody else.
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
	if err := SaveConfig(s, Config{BlockAll: true, ClaimsAsk: true}); err != nil {
		t.Fatal(err)
	}
	if cs := changesOf(t, s); len(cs) != 1 || cs[0].Outside || cs[0].What != "claims_ask: false -> true" {
		t.Errorf("the first change: %+v", cs)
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
