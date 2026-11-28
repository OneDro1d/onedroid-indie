// SPDX-License-Identifier: Apache-2.0

package egress

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeAPI struct {
	resp []byte
	err  error
}

func (f fakeAPI) Do(method, path string, body []byte) ([]byte, error) { return f.resp, f.err }

func clock() func() time.Time {
	t := time.Date(2026, 11, 10, 22, 0, 0, 0, time.UTC)
	return func() time.Time { t = t.Add(250 * time.Millisecond); return t }
}

// Every call through the wrapper is one line: who, where, what, how many bytes each way, how long.
func TestLoggedWritesOneLinePerCall(t *testing.T) {
	home := t.TempDir()
	var warn strings.Builder
	l := Logged{API: fakeAPI{resp: []byte(`{"ok":true}`)}, Home: home, Cmd: "post", Via: "gh", Dest: "api.github.com", Now: clock(), Warn: &warn}
	if b, err := l.Do("GET", "repos/o/r/pulls?state=open&head=o:feat/secret-branch", nil); err != nil || string(b) != `{"ok":true}` {
		t.Fatalf("Do = %q, %v", b, err)
	}
	if _, err := l.Do("PATCH", "repos/o/r/issues/comments/5", []byte(`{"body":"hello"}`)); err != nil {
		t.Fatal(err)
	}
	cs, err := Read(home)
	if err != nil || len(cs) != 2 {
		t.Fatalf("Read = %v, %v", cs, err)
	}
	c := cs[0]
	if c.Cmd != "post" || c.Via != "gh" || c.Dest != "api.github.com" || c.Method != "GET" || c.Path != "repos/o/r/pulls" || c.BytesOut != 0 || c.BytesIn != 11 || c.Millis != 250 || c.Err != "" || c.TS.IsZero() {
		t.Errorf("first line: %+v", c)
	}
	if cs[1].Method != "PATCH" || cs[1].BytesOut != 16 || cs[1].Path != "repos/o/r/issues/comments/5" {
		t.Errorf("second line: %+v", cs[1])
	}
	if warn.Len() != 0 {
		t.Errorf("warned: %s", warn.String())
	}
}

// Only the shape of a call is kept: never the query, the body or the answer.
func TestLoggedKeepsNoContent(t *testing.T) {
	home := t.TempDir()
	l := Logged{API: fakeAPI{resp: []byte("RESPONSE-CONTENT-77")}, Home: home, Cmd: "post", Via: "https", Dest: "api.github.com", Now: clock()}
	l.Do("POST", "repos/o/r/issues/7/comments?token=QUERY-CONTENT-55", []byte("BODY-CONTENT-99"))
	b, err := os.ReadFile(Path(home))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"RESPONSE-CONTENT-77", "QUERY-CONTENT-55", "BODY-CONTENT-99", "token="} {
		if strings.Contains(string(b), s) {
			t.Errorf("the log keeps %q:\n%s", s, b)
		}
	}
}

// A failed call is a connection too, with its error; the caller gets the API's error unchanged.
func TestLoggedRecordsFailures(t *testing.T) {
	home := t.TempDir()
	boom := errors.New("dial tcp: lookup api.github.com: no such host")
	l := Logged{API: fakeAPI{err: boom}, Home: home, Cmd: "report --pr", Via: "https", Dest: "api.github.com", Now: clock()}
	if _, err := l.Do("GET", "user", nil); err != boom {
		t.Fatalf("err = %v, want the API's own error", err)
	}
	cs, _ := Read(home)
	if len(cs) != 1 || cs[0].Err != boom.Error() || cs[0].Cmd != "report --pr" {
		t.Fatalf("lines: %+v", cs)
	}
}

// A log that cannot be written never stops the command, and never goes unsaid.
func TestLoggedWarnsWhenTheLogCannotBeWritten(t *testing.T) {
	home := filepath.Join(t.TempDir(), "file")
	os.WriteFile(home, []byte("x"), 0o600) // a file where the folder should be
	var warn strings.Builder
	l := Logged{API: fakeAPI{resp: []byte("ok")}, Home: home, Cmd: "post", Via: "gh", Dest: "api.github.com", Now: clock(), Warn: &warn}
	if b, err := l.Do("GET", "user", nil); err != nil || string(b) != "ok" {
		t.Fatalf("Do = %q, %v", b, err)
	}
	if !strings.Contains(warn.String(), "not recorded") {
		t.Errorf("no warning: %q", warn.String())
	}
}

func TestReadMissingIsEmpty(t *testing.T) {
	cs, err := Read(t.TempDir())
	if err != nil || len(cs) != 0 {
		t.Fatalf("Read = %v, %v", cs, err)
	}
}
