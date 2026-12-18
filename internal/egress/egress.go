// SPDX-License-Identifier: Apache-2.0

// Package egress records every connection the kit itself opens: one line per call in
// <VALOR_HOME>/egress.jsonl with the time, the command, the way out (gh or https), the host, the
// method, the path without its query, the payload bytes each way, how long it took and the error.
// It never keeps a header, a token, a query, a body or an answer.
//
// The kit opens connections only to GitHub, for `onedroid post` and `onedroid report --pr`, and, once
// `onedroid connect` has connected one, to that OneDroid Enterprise plane (internal/plane), and, once the user
// turned on `onedroid claims remote show|fix`, to the OneDroid claim witness (internal/claimcheck) at the end of
// a turn that has a claims block, and, once the user turned on `onedroid claims github on`, to GitHub at the end of a
// turn where the agent says it pushed (internal/ghclaims through internal/post; logged as "stop github"). The price
// list and the basic pack are built into the binary, so nothing else is fetched.
package egress

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// Conn is one connection the kit opened.
type Conn struct {
	TS       time.Time `json:"ts"`
	Cmd      string    `json:"cmd"`  // the valor command that opened it
	Via      string    `json:"via"`  // gh | https
	Dest     string    `json:"dest"` // the host
	Method   string    `json:"method"`
	Path     string    `json:"path"`      // without the query
	BytesOut int       `json:"bytes_out"` // request payload, not wire bytes
	BytesIn  int       `json:"bytes_in"`  // response payload, not wire bytes
	Millis   int64     `json:"ms"`
	Err      string    `json:"error,omitempty"`
}

// Path is the log's file in a store directory.
func Path(home string) string { return filepath.Join(home, "egress.jsonl") }

// API is the shape of a GitHub caller (internal/post.API).
type API interface {
	Do(method, path string, body []byte) ([]byte, error)
}

// Logged records each call of the API it wraps. A log that cannot be written is said on Warn and
// never stops the call.
type Logged struct {
	API      API
	Home     string
	Cmd, Via string
	Dest     string
	Now      func() time.Time
	Warn     io.Writer
}

// Do makes the call and records it.
func (l Logged) Do(method, path string, body []byte) ([]byte, error) {
	now := l.Now
	if now == nil {
		now = time.Now
	}
	start := now()
	b, err := l.API.Do(method, path, body)
	end := now()
	c := Conn{TS: start.UTC(), Cmd: l.Cmd, Via: l.Via, Dest: l.Dest, Method: method, Path: stripQuery(path),
		BytesOut: len(body), BytesIn: len(b), Millis: end.Sub(start).Milliseconds()}
	if err != nil {
		c.Err = err.Error()
	}
	if werr := Append(l.Home, c); werr != nil && l.Warn != nil {
		fmt.Fprintf(l.Warn, "onedroid: this connection to %s was made but not recorded: %v\n", l.Dest, werr)
	}
	return b, err
}

func stripQuery(p string) string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		return p[:i]
	}
	return p
}

// Append adds one line to the log, creating the store folder (0700) and the file (0600).
func Append(home string, c Conn) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return safefile.Append(Path(home), append(b, '\n')) // never through a link planted at the log's name
}

// Read returns the log's lines, oldest first; none when there is no log yet. A line that cannot be
// read is an error, never skipped.
func Read(home string) ([]Conn, error) {
	f, err := os.Open(Path(home))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Conn
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for n := 1; sc.Scan(); n++ {
		var c Conn
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			return out, fmt.Errorf("%s line %d: %v", Path(home), n, err)
		}
		out = append(out, c)
	}
	return out, sc.Err()
}
