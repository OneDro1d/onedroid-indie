// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package recorder

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/witnesson"
)

func openHome(t *testing.T) Store {
	t.Helper()
	s := Store{Dir: filepath.Join(t.TempDir(), "valor")}
	if err := os.Mkdir(s.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(s.Dir, 0o777); err != nil { // not by the umask
		t.Fatal(err)
	}
	return s
}

// A command can be the first to write into a home, before any hook has closed it.
func TestEveryWriterClosesTheHome(t *testing.T) {
	now := time.Now()
	for name, write := range map[string]func(Store) error{
		"the settings":     func(s Store) error { return SaveConfig(s, Config{}) },
		"an own key":       func(s Store) error { return AddKey(s, "mine", "a-value-of-some-length-1234", now) },
		"an alert":         func(s Store) error { return appendAlerts(s, []Alert{{}}) },
		"the witness list": func(s Store) error { return SaveWitnessOn(s, witnesson.Extra{AddPaths: []string{"x"}}) },
		"a note": func(s Store) error {
			_, err := noteDir(s, "claims-readonly", "aaaaaaaa-1111-2222-3333-444444444444", true)
			return err
		},
		"the claims folder": func(s Store) error {
			r, err := openClaims(s, true)
			if err == nil {
				r.Close()
			}
			return err
		},
		"errors.log":         func(s Store) error { s.logError("x", errors.New("y")); return nil },
		"the log of changes": func(s Store) error { return LogChange(s, "", "x", false) },
		"the signing key":    func(s Store) error { _, _, err := passlist.LoadOrCreateKey(s.Dir); return err },
		"a connection":       func(s Store) error { return egress.Append(s.Dir, egress.Conn{TS: now}) },
		"a program's run":    func(s Store) error { return egress.AppendRun(s.Dir, egress.Run{TS: now}) },
	} {
		s := openHome(t)
		if err := write(s); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if fi, err := os.Stat(s.Dir); err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s was written and the home is still open: %v %v", name, fi.Mode(), err)
		}
	}
}

// Whoever can write in the home can put a link in a folder's place, so it is closed before the folder is looked at.
func TestARefusedAskClosesTheHome(t *testing.T) {
	s := openHome(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(s.Dir, "claims-ask")); err != nil {
		t.Fatal(err)
	}
	if err := SetSessionAsk(s, "aaaaaaaa-1111-2222-3333-444444444444", true); err == nil {
		t.Error("written through a link")
	}
	if fi, err := os.Stat(s.Dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the home is still open: %v %v", fi.Mode(), err)
	}
}

// A new writer that makes the home with os.MkdirAll would leave an open one open.
func TestNoWriterMakesTheHomeItself(t *testing.T) {
	byHand := regexp.MustCompile(`os\.MkdirAll\((s\.Dir|[a-z.]*home|recorder\.Home\(\)), `)
	files := 0
	if err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		files++
		if m := byHand.Find(b); m != nil {
			t.Errorf("%s: %s...: use safefile.Home, which closes an open home", p, m)
		}
		return err
	}); err != nil || files < 100 {
		t.Fatalf("%d files read: %v", files, err)
	}
}

func TestDoctorNamesAnOpenHome(t *testing.T) {
	s := openHome(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	named := func(r Report) string {
		for _, f := range r.Findings {
			if strings.Contains(f.Text, "signing key, and it") {
				return f.Severity + ": " + f.Text
			}
		}
		return ""
	}
	for name, look := range map[string]func() Report{
		"doctor":   func() Report { return Doctor(s, settings, "", time.Now()) },
		"the page": func() Report { return Inspect(s, settings, "", time.Now()) },
	} {
		if got := named(look()); !strings.HasPrefix(got, "problem: "+s.Dir) || !strings.Contains(got, "can be written by other users (mode 0777)") {
			t.Errorf("%s on an open home: %q", name, got)
		}
	}
	if err := os.Chmod(s.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := named(Doctor(s, settings, "", time.Now())); got != "" {
		t.Errorf("doctor on a closed home: %q", got)
	}
}
