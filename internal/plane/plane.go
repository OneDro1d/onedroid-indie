// SPDX-License-Identifier: Apache-2.0

// Package plane connects the kit to a OneDroid Enterprise plane and delivers the record to
// it. It is off unless connected: until `onedroid connect <url> <code>`
// succeeds, nothing here opens a connection, and afterwards it talks to that plane only.
//
//	<VALOR_HOME>/plane/            0700
//	  connection.json              the plane's address and the ids the enrolment answered
//	  credential                   0600 the machine credential, sent only as a bearer to the plane
//	  cursors.json                 per session file, the byte offset delivered so far
//	  pending.json                 the batch being delivered, kept until the plane stores it
//	  state.json                   last delivery, attempts, next attempt, a refused credential
//	  refused/<batch_id>.json      batches the plane refused for good (400, 409, 413)
//	  skipped.jsonl                lines never sent: the place and the reason, no content
//
// The spool is the record itself: the session files are append-only, so a cursor per file says
// what the plane already holds. A batch is written to pending.json before it is sent and re-sent
// byte for byte until the plane answers, so a retry keeps its batch_id; the plane is idempotent on
// batch_id and on (session_id, sequence), which makes delivery at-least-once without duplicates in
// the plane. A sync with nothing new sends a heartbeat: an empty batch under a fresh batch_id each
// time, carrying the backlog and the age of the oldest undelivered entry.
//
// Every call goes through the egress log (internal/egress) with the plane's host and path; the
// credential is never logged, printed or put in an error.
package plane

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/record"
)

// Prefix is the plane's agent-record route.
const Prefix = "/agent-record/v1/"

var (
	ErrNotConnected      = errors.New("not connected to a control plane (`onedroid connect <url> <code>`)")
	ErrBadURL            = errors.New("the plane's address must be https://host[:port][/path], or http:// to this machine only (localhost, 127.0.0.1, ::1)")
	ErrCodeRefused       = errors.New("the plane refused the enrol code: wrong, already used, expired, or its member is disabled; ask for a new one")
	ErrMachineTaken      = errors.New("this machine is enrolled to another member of that organisation: that credential must be revoked first")
	ErrCredentialRefused = errors.New("the plane refused this machine's credential (revoked, or its member disabled): run `onedroid connect <url> <new code>`")
	ErrUnavailable       = errors.New("the plane could not be reached, or asked to try again later")
	ErrBusy              = errors.New("another sync is running")
)

const (
	maxBatchBytes   = 4 << 20 // the plane takes 16 MiB; stay well under it
	maxBatchesASync = 50
	minAutoInterval = 2 * time.Minute
	maxBackoff      = time.Hour
	staleLock       = 10 * time.Minute
)

// Options steer a connect or a sync.
type Options struct {
	Version   string // the kit's version, as recorder_version
	Platform  string // GOOS/GOARCH
	MachineID string // the kit's machine id (<VALOR_HOME>/machine-id)
	// PublicKey is the home's signing key, "ssh-ed25519 <base64>", sent at enrolment so the plane can bind it to the
	// member the code was minted for. Public: never a secret.
	PublicKey string
	Cmd       string // the valor command, for the egress log
	History   bool   // connect: also deliver what was recorded before connecting
	HTTP      *http.Client
	Now       func() time.Time
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// Conn is a connection to a plane, as the enrolment answered it.
type Conn struct {
	URL           string `json:"url"`
	OrgID         string `json:"org_id"`
	TeamID        string `json:"team_id"`
	EnvironmentID string `json:"environment_id"`
	UserID        string `json:"user_id"`
	MachineID     string `json:"machine_id"`
	Notice        string `json:"notice,omitempty"`
	// KeyBound is the public key the plane answered it recorded for this enrolment, set only when it is the key sent.
	// Empty: the plane did not say so (a plane before key binding ignores the field), and the key is not bound there.
	KeyBound    string    `json:"key_bound,omitempty"`
	ConnectedAt time.Time `json:"connected_at"`
}

// Dir is the plane folder in a store.
func Dir(home string) string { return filepath.Join(home, "plane") }

func path(home, name string) string { return filepath.Join(Dir(home), name) }

// ---------- the address and the calls ----------

// CheckURL accepts https://host[:port][/path], and http:// only to this machine, so the credential
// never crosses a network in clear. No user info, query or fragment.
func CheckURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, ErrBadURL
	}
	switch u.Scheme {
	case "https":
	case "http":
		h := u.Hostname()
		if ip := net.ParseIP(h); h != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return nil, ErrBadURL
		}
	default:
		return nil, ErrBadURL
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u, nil
}

type caller struct {
	home string
	o    Options
	base *url.URL
	cred string
}

// call makes one request to the plane's agent-record route and records it in the egress log. A
// redirect is never followed: the answer is the redirect itself, which callers treat as a failure.
func (c caller) call(method, route string, body []byte) (int, []byte, error) {
	return c.callAt(method, Prefix+route, "application/json", body)
}

// callAt is call for any path under the plane's address, with the body's content type.
func (c caller) callAt(method, fullRoute, contentType string, body []byte) (int, []byte, error) {
	target := *c.base
	target.Path = c.base.Path + fullRoute
	client := &http.Client{Timeout: 30 * time.Second}
	if c.o.HTTP != nil {
		cp := *c.o.HTTP
		client = &cp
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequest(method, target.String(), bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", "onedroid-indie/"+c.o.Version)
	if c.cred != "" {
		req.Header.Set("Authorization", "Bearer "+c.cred)
	}
	start := c.o.now()
	res, err := client.Do(req)
	var out []byte
	status := 0
	if err == nil {
		status = res.StatusCode
		out, err = io.ReadAll(io.LimitReader(res.Body, 1<<20))
		res.Body.Close()
	}
	conn := egress.Conn{TS: start.UTC(), Cmd: c.o.Cmd, Via: "https", Dest: target.Host, Method: method, Path: target.Path,
		BytesOut: len(body), BytesIn: len(out), Millis: c.o.now().Sub(start).Milliseconds()}
	if err != nil {
		conn.Err = err.Error()
	} else if status >= 300 {
		conn.Err = fmt.Sprintf("HTTP %d", status)
	}
	egress.Append(c.home, conn) // a log that cannot be written never stops delivery
	return status, out, err
}

// message is the plane's {"error": "..."}, cut short; it never carries record content.
func message(b []byte) string {
	var v struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b, &v) != nil || v.Error == "" {
		return ""
	}
	if len(v.Error) > 200 {
		return v.Error[:200]
	}
	return v.Error
}

func unavailable(status int, b []byte, err error) error {
	switch {
	case err != nil:
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	case status >= 300 && status < 400:
		return fmt.Errorf("%w: it answered a redirect (HTTP %d), which the kit never follows", ErrUnavailable, status)
	default:
		return fmt.Errorf("%w: HTTP %d %s", ErrUnavailable, status, message(b))
	}
}

// ---------- connect ----------

// Connect enrols this machine with a one-time code and keeps the credential the plane answers.
// Without o.History only what is recorded from now on is delivered; a reconnect (after a refused
// credential) keeps what was delivered and the batch in flight.
func Connect(home, rawURL, code string, o Options) (Conn, error) {
	u, err := CheckURL(rawURL)
	if err != nil {
		return Conn{}, err
	}
	code = strings.TrimSpace(code)
	if code == "" || o.MachineID == "" {
		return Conn{}, errors.New("an enrol code and the machine id are required")
	}
	req := map[string]string{"mode": "code", "code": code, "machine_id": o.MachineID,
		"platform": o.Platform, "recorder_version": o.Version}
	if o.PublicKey != "" {
		req["public_key"] = o.PublicKey
	}
	body, _ := json.Marshal(req)
	status, out, err := caller{home: home, o: o, base: u}.call(http.MethodPost, "enrol", body)
	switch {
	case err != nil || status >= 500 || (status >= 300 && status < 400):
		return Conn{}, unavailable(status, out, err)
	case status == http.StatusForbidden:
		return Conn{}, ErrCodeRefused
	case status == http.StatusConflict:
		return Conn{}, ErrMachineTaken
	case status != http.StatusOK:
		return Conn{}, fmt.Errorf("the plane refused the enrolment: HTTP %d %s", status, message(out))
	}
	var ans struct {
		Credential    string `json:"credential"`
		OrgID         string `json:"org_id"`
		TeamID        string `json:"team_id"`
		EnvironmentID string `json:"environment_id"`
		UserID        string `json:"user_id"`
		MachineID     string `json:"machine_id"`
		Notice        string `json:"notice"`
		CentreKey     string `json:"centre_public_key"`
		PublicKey     string `json:"public_key"`
	}
	if err := json.Unmarshal(out, &ans); err != nil || ans.Credential == "" || strings.ContainsAny(ans.Credential, " \t\r\n") {
		return Conn{}, errors.New("the plane's enrol answer holds no usable credential")
	}
	c := Conn{URL: u.String(), OrgID: ans.OrgID, TeamID: ans.TeamID, EnvironmentID: ans.EnvironmentID, UserID: ans.UserID,
		MachineID: ans.MachineID, Notice: ans.Notice, ConnectedAt: o.now().UTC()}
	if o.PublicKey != "" && strings.TrimSpace(ans.PublicKey) == o.PublicKey {
		c.KeyBound = o.PublicKey
	}
	if err := safefile.PrivateDir(Dir(home)); err != nil {
		return Conn{}, err
	}
	if err := writeAtomic(path(home, "credential"), []byte(ans.Credential+"\n")); err != nil {
		return Conn{}, err
	}
	if err := writeJSON(path(home, "connection.json"), c); err != nil {
		return Conn{}, err
	}
	// A new enrolment re-pins the centre key: the one in this answer, or (none given) the plane's
	// settings on the runner's first use. The next receipt pins the evidence store's key again.
	for _, f := range []string{centreKeyFile, storeKeyFile} {
		if err := os.Remove(path(home, f)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Conn{}, err
		}
	}
	if ans.CentreKey != "" {
		if _, err := pinCentreKey(home, ans.CentreKey); err != nil {
			return Conn{}, err
		}
	}
	st, _ := readState(home)
	st.CredentialRefused, st.Attempts, st.LastError, st.NextAttempt = false, 0, "", time.Time{}
	if err := writeJSON(path(home, "state.json"), st); err != nil {
		return Conn{}, err
	}
	cur, have, err := readCursors(home)
	if err != nil {
		return Conn{}, err
	}
	switch {
	case o.History:
		cur = map[string]int64{}
	case !have:
		// From now on: every session file so far counts as delivered up to its last whole line.
		files, err := sessionFiles(home)
		if err != nil {
			return Conn{}, err
		}
		for _, f := range files {
			if n, err := wholeLinesEnd(f); err == nil {
				cur[filepath.Base(f)] = n
			}
		}
		// and the usage spooled so far: past spend goes only with --history, like past sessions
		usage, _ := filepath.Glob(filepath.Join(home, "usage", "*.jsonl"))
		for _, f := range usage {
			if n, err := wholeLinesEnd(f); err == nil {
				cur["usage/"+filepath.Base(f)] = n
			}
		}
	}
	return c, writeJSON(path(home, "cursors.json"), cur)
}

// Load reads the connection; ok is false when there is none.
func Load(home string) (Conn, bool, error) {
	var c Conn
	b, err := os.ReadFile(path(home, "connection.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, false, fmt.Errorf("%s: %v", path(home, "connection.json"), err)
	}
	// Every command that talks to the plane comes through here, before it reads the credential or writes a file.
	if err := safefile.PrivateDir(Dir(home)); err != nil {
		return c, false, err
	}
	return c, true, nil
}

// Disconnect forgets the plane: the credential, the cursors and anything not yet delivered. The
// plane keeps what it was sent, and the credential stays valid there until it is revoked there.
func Disconnect(home string) error { return os.RemoveAll(Dir(home)) }

// ---------- state ----------

type state struct {
	LastAttempt       time.Time `json:"last_attempt"`
	LastDelivered     time.Time `json:"last_delivered"`
	LastHeartbeat     time.Time `json:"last_heartbeat"`
	NextAttempt       time.Time `json:"next_attempt"`
	Attempts          int       `json:"attempts"` // failed attempts in a row
	LastError         string    `json:"last_error,omitempty"`
	CredentialRefused bool      `json:"credential_refused,omitempty"`
	Skipped           int       `json:"skipped"`
}

type pendingFile struct {
	BatchID string           `json:"batch_id"`
	Entries int              `json:"entries"`
	Usage   int              `json:"usage,omitempty"` // usage rows in it
	Cursors map[string]int64 `json:"cursors"`         // where each file's cursor goes once the plane stores it
	// Batch is sent byte for byte on every attempt. Kept as bytes (base64 in the file), not as
	// embedded JSON, which an indenting writer would re-format.
	Batch []byte `json:"batch"`
}

// Refused is a batch the plane refused for good.
type Refused struct {
	BatchID string          `json:"batch_id"`
	Status  int             `json:"status"`
	Reason  string          `json:"reason"`
	At      time.Time       `json:"at"`
	Entries int             `json:"entries"`
	Batch   json.RawMessage `json:"batch,omitempty"`
}

func readState(home string) (state, error) {
	var s state
	b, err := os.ReadFile(path(home, "state.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

func readCursors(home string) (map[string]int64, bool, error) {
	c := map[string]int64{}
	b, err := os.ReadFile(path(home, "cursors.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	return c, true, json.Unmarshal(b, &c)
}

func readPending(home string) (pendingFile, bool, error) {
	var p pendingFile
	b, err := os.ReadFile(path(home, "pending.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return p, false, nil
	}
	if err != nil {
		return p, false, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, false, fmt.Errorf("%s: %v", path(home, "pending.json"), err)
	}
	return p, true, nil
}

// ---------- sync ----------

// Result is what one sync did.
type Result struct {
	Batches    int      // batches the plane stored
	Sent       int      // entries in them
	Usage      int      // usage rows in them
	Stored     int      // new to the plane
	Duplicates int      // the plane had them already
	Heartbeat  bool     // nothing new: a heartbeat was stored
	Refused    []string // batch ids the plane refused for good, set aside
	Skipped    int      // lines never sent (unreadable, or refused by the wire's rules on this machine)
}

// Due says whether the automatic sync (after a Claude Code turn) should run now: connected, the
// credential not refused, past the backoff, and not more often than every two minutes.
func Due(home string, now time.Time) bool {
	st, ok := dueState(home, now)
	return ok && now.Sub(st.LastAttempt) >= minAutoInterval
}

// DueAtEnd is Due at a session's end: the two-minute spacing does not apply, so the session's last events are not
// left waiting for the next session or a manual `onedroid sync`. The backoff after a failure still does.
func DueAtEnd(home string, now time.Time) bool {
	_, ok := dueState(home, now)
	return ok
}

func dueState(home string, now time.Time) (state, bool) {
	if _, ok, err := Load(home); err != nil || !ok {
		return state{}, false
	}
	st, err := readState(home)
	if err != nil || st.CredentialRefused {
		return state{}, false
	}
	return st, !now.Before(st.NextAttempt)
}

// Sync delivers what is not delivered yet, then sends a heartbeat if nothing was stored.
func Sync(home string, o Options) (Result, error) {
	var r Result
	conn, ok, err := Load(home)
	if err != nil {
		return r, err
	}
	if !ok {
		return r, ErrNotConnected
	}
	unlock, err := lockSync(home)
	if err != nil {
		return r, err
	}
	defer unlock()
	cb, err := os.ReadFile(path(home, "credential"))
	if err != nil {
		return r, fmt.Errorf("the credential could not be read: run `onedroid connect` again (%v)", err)
	}
	u, err := CheckURL(conn.URL)
	if err != nil {
		return r, err
	}
	c := caller{home: home, o: o, base: u, cred: strings.TrimSpace(string(cb))}
	st, _ := readState(home)
	now := o.now().UTC()
	st.LastAttempt = now
	// Noted before any call, so a second turn's hook does not start another sync meanwhile.
	writeJSON(path(home, "state.json"), st)
	fail := func(e error) (Result, error) {
		st.Attempts++
		st.LastError = e.Error()
		back := time.Minute << (st.Attempts - 1)
		if st.Attempts > 7 || back > maxBackoff {
			back = maxBackoff
		}
		st.NextAttempt = now.Add(back)
		writeJSON(path(home, "state.json"), st)
		return r, e
	}
	refused := func() (Result, error) {
		st.CredentialRefused = true
		st.LastError = ErrCredentialRefused.Error()
		writeJSON(path(home, "state.json"), st)
		return r, ErrCredentialRefused
	}
	ok200 := func() { st.Attempts, st.LastError, st.NextAttempt, st.CredentialRefused = 0, "", time.Time{}, false }

	for i := 0; i < maxBatchesASync; i++ {
		p, have, err := readPending(home)
		if err != nil {
			return r, err
		}
		if !have {
			var skipped int
			p, have, skipped, err = build(home, now, o)
			r.Skipped += skipped
			st.Skipped += skipped
			if err != nil {
				writeJSON(path(home, "state.json"), st)
				return r, err
			}
			if !have {
				break
			}
			if err := writeJSON(path(home, "pending.json"), p); err != nil {
				return r, err
			}
		}
		status, out, err := c.call(http.MethodPost, "batches", p.Batch)
		switch {
		case err != nil || status >= 500 || (status >= 300 && status < 400) || status == http.StatusTooManyRequests:
			return fail(unavailable(status, out, err))
		case status == http.StatusUnauthorized:
			return refused()
		case status == http.StatusAccepted || status == http.StatusOK:
			var ans struct {
				Stored     int `json:"stored"`
				Duplicates int `json:"duplicates"`
			}
			json.Unmarshal(out, &ans)
			if err := advance(home, p); err != nil {
				return r, err
			}
			r.Batches++
			r.Sent += p.Entries
			r.Usage += p.Usage
			r.Stored += ans.Stored
			r.Duplicates += ans.Duplicates
			st.LastDelivered = now
			ok200()
		case status == http.StatusBadRequest || status == http.StatusConflict || status == http.StatusRequestEntityTooLarge:
			// The same bytes can never succeed (the wire's rules, a conflict with what the plane
			// holds, chunks this kit never keeps, a size the plane refuses): set aside, go on.
			reason := message(out)
			if status == http.StatusConflict {
				reason = "the plane asked for evidence chunks; this kit keeps hashes only, never the content: " + reason
			}
			if err := setAside(home, p, status, reason, now); err != nil {
				return r, err
			}
			r.Refused = append(r.Refused, p.BatchID)
		default:
			return fail(unavailable(status, out, nil))
		}
	}

	if r.Batches == 0 {
		backlog, oldest := Backlog(home, now)
		b := record.Batch{BatchID: newUUID(), Heartbeat: heartbeat(o, backlog, oldest), Entries: []record.Entry{}, Manifests: []record.Manifest{}}
		body, _ := json.Marshal(b)
		status, out, err := c.call(http.MethodPost, "batches", body)
		switch {
		case status == http.StatusUnauthorized:
			return refused()
		case err == nil && (status == http.StatusAccepted || status == http.StatusOK):
			r.Heartbeat = true
			st.LastHeartbeat = now
			ok200()
		default:
			return fail(unavailable(status, out, err))
		}
	}
	return r, writeJSON(path(home, "state.json"), st)
}

func heartbeat(o Options, backlog int64, oldest time.Duration) record.Heartbeat {
	return record.Heartbeat{RecorderVersion: o.Version, Platform: o.Platform, SpoolBacklog: backlog, OldestUndelivered: int64(oldest / time.Second)}
}

// advance moves the cursors past a batch the plane holds, then drops it from pending.
func advance(home string, p pendingFile) error {
	cur, _, err := readCursors(home)
	if err != nil {
		return err
	}
	for f, n := range p.Cursors {
		if n > cur[f] {
			cur[f] = n
		}
	}
	if err := writeJSON(path(home, "cursors.json"), cur); err != nil {
		return err
	}
	return os.Remove(path(home, "pending.json"))
}

func setAside(home string, p pendingFile, status int, reason string, now time.Time) error {
	if err := safefile.PrivateDir(path(home, "refused")); err != nil {
		return err
	}
	ref := Refused{BatchID: p.BatchID, Status: status, Reason: reason, At: now, Entries: p.Entries, Batch: json.RawMessage(p.Batch)}
	if err := writeJSON(filepath.Join(path(home, "refused"), p.BatchID+".json"), ref); err != nil {
		return err
	}
	return advance(home, p)
}

// ---------- building a batch from the record ----------

// sessionFiles lists the record's session files (not their manifests), sorted.
func sessionFiles(home string) ([]string, error) {
	all, err := filepath.Glob(filepath.Join(home, "sessions", "*.jsonl"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range all {
		if !strings.HasSuffix(f, ".manifests.jsonl") {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out, nil
}

// wholeLinesEnd is the offset just past a file's last newline.
func wholeLinesEnd(file string) (int64, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	return int64(bytes.LastIndexByte(b, '\n') + 1), nil
}

// lines calls fn for each whole line of file from offset on, with the offset just past it, until
// fn answers false. A last line without its newline is still being written and is not read.
func lines(file string, offset int64, fn func(line []byte, end int64) bool) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	rd := bufio.NewReaderSize(f, 64<<10)
	pos := offset
	for {
		line, err := rd.ReadBytes('\n')
		if err == io.EOF {
			return nil // nothing, or a half line still being written
		}
		if err != nil {
			return err
		}
		pos += int64(len(line))
		if !fn(line[:len(line)-1], pos) {
			return nil
		}
	}
}

func manifestsOf(file string) map[string]record.Manifest {
	out := map[string]record.Manifest{}
	mf := strings.TrimSuffix(file, ".jsonl") + ".manifests.jsonl"
	lines(mf, 0, func(line []byte, _ int64) bool {
		var m record.Manifest
		if json.Unmarshal(line, &m) == nil && m.EvidenceRef != "" {
			out[m.EvidenceRef] = m
		}
		return true
	})
	return out
}

// build takes the next batch from the record: up to the wire's limits and maxBatchBytes, whole
// lines only. A line that is not an entry the wire accepts is skipped (noted in skipped.jsonl).
// When only skipped lines were found, the cursors move past them and no batch is answered.
func build(home string, now time.Time, o Options) (pendingFile, bool, int, error) {
	cur, _, err := readCursors(home)
	if err != nil {
		return pendingFile{}, false, 0, err
	}
	files, err := sessionFiles(home)
	if err != nil {
		return pendingFile{}, false, 0, err
	}
	b := record.Batch{BatchID: newUUID(), Entries: []record.Entry{}, Manifests: []record.Manifest{}}
	moved := map[string]int64{}
	haveRef := map[string]bool{}
	size := 0
	skipped := 0
	full := false
	type key struct {
		s string
		n int64
	}
	seen := map[key]bool{}
	for _, file := range files {
		if full {
			break
		}
		base := filepath.Base(file)
		var mans map[string]record.Manifest
		err := lines(file, cur[base], func(line []byte, end int64) bool {
			var e record.Entry
			skip := func(reason string) bool {
				skipped++
				noteSkipped(home, base, end-int64(len(line))-1, reason, now)
				moved[base] = end
				return true
			}
			if err := json.Unmarshal(line, &e); err != nil {
				return skip("not a record entry")
			}
			// A home in "full" text mode keeps summaries longer than the wire takes. The plane gets the usual
			// cut, 511 characters and "…", by this sync (evidence push of a --with-record folder sends the record whole).
			if r := []rune(e.Summary); len(r) > record.MaxSummaryRunes {
				e.Summary = string(r[:record.MaxSummaryRunes-1]) + "…"
			}
			if err := record.ValidateEntry(e); err != nil {
				return skip(err.Error())
			}
			if seen[key{e.SessionID, e.Sequence}] {
				return skip("its (session_id, sequence) is already in this batch")
			}
			var m *record.Manifest
			if e.EvidenceRef != "" && !haveRef[e.EvidenceRef] {
				if mans == nil {
					mans = manifestsOf(file)
				}
				got, ok := mans[e.EvidenceRef]
				if !ok {
					return skip("no manifest for its evidence_ref")
				}
				if err := record.ValidateManifest(got); err != nil {
					return skip("its manifest: " + err.Error())
				}
				m = &got
			}
			add := len(line) + 1
			if m != nil {
				add += 512
			}
			if len(b.Entries) == record.MaxEntriesPerBatch || (m != nil && len(b.Manifests) == record.MaxManifestsPerBatch) ||
				(len(b.Entries) > 0 && size+add > maxBatchBytes) {
				full = true
				return false
			}
			b.Entries = append(b.Entries, e)
			if m != nil {
				b.Manifests = append(b.Manifests, *m)
				haveRef[m.EvidenceRef] = true
			}
			seen[key{e.SessionID, e.Sequence}] = true
			size += add
			moved[base] = end
			return true
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return pendingFile{}, false, skipped, err
		}
	}
	// The usage rows the recorder spooled (usage/<session>.jsonl), beside the entries, under their own cursors.
	usageFiles, _ := filepath.Glob(filepath.Join(home, "usage", "*.jsonl"))
	sort.Strings(usageFiles)
	type ukey struct {
		s, m string
		p    int
	}
	useen := map[ukey]bool{}
	ufull := false
	for _, file := range usageFiles {
		if ufull {
			break
		}
		ck := "usage/" + filepath.Base(file)
		err := lines(file, cur[ck], func(line []byte, end int64) bool {
			var u record.UsageRow
			skip := func(reason string) bool {
				skipped++
				noteSkipped(home, ck, end-int64(len(line))-1, reason, now)
				moved[ck] = end
				return true
			}
			if err := json.Unmarshal(line, &u); err != nil {
				return skip("not a usage row")
			}
			if err := record.ValidateUsage(u); err != nil {
				return skip(err.Error())
			}
			k := ukey{u.SessionID, u.MessageID, u.Part}
			if useen[k] {
				return skip("its (session_id, message_id, part) is already in this batch")
			}
			if len(b.Usage) == record.MaxUsagePerBatch || ((len(b.Entries) > 0 || len(b.Usage) > 0) && size+len(line)+1 > maxBatchBytes) {
				ufull = true
				return false
			}
			b.Usage = append(b.Usage, u)
			useen[k] = true
			size += len(line) + 1
			moved[ck] = end
			return true
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return pendingFile{}, false, skipped, err
		}
	}
	if len(b.Entries) == 0 && len(b.Usage) == 0 {
		if len(moved) > 0 {
			if err := advance(home, pendingFile{Cursors: moved}); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return pendingFile{}, false, skipped, err
			}
		}
		return pendingFile{}, false, skipped, nil
	}
	if err := record.ValidateBatch(b); err != nil {
		return pendingFile{}, false, skipped, fmt.Errorf("a batch built from the record does not validate: %v", err)
	}
	backlog, oldest := Backlog(home, now)
	b.Heartbeat = heartbeat(o, backlog, oldest)
	raw, err := json.Marshal(b)
	if err != nil {
		return pendingFile{}, false, skipped, err
	}
	return pendingFile{BatchID: b.BatchID, Entries: len(b.Entries), Usage: len(b.Usage), Cursors: moved, Batch: raw}, true, skipped, nil
}

func noteSkipped(home, file string, offset int64, reason string, now time.Time) {
	line, _ := json.Marshal(map[string]any{"at": now, "file": file, "offset": offset, "reason": reason})
	safefile.Append(path(home, "skipped.jsonl"), append(line, '\n')) // best effort; never through a link
}

// Backlog counts the whole lines not delivered yet, and the age of the oldest of them.
func Backlog(home string, now time.Time) (int64, time.Duration) {
	cur, _, _ := readCursors(home)
	files, _ := sessionFiles(home)
	var n int64
	var oldest time.Time
	for _, file := range files {
		first := true
		lines(file, cur[filepath.Base(file)], func(line []byte, _ int64) bool {
			n++
			if first {
				first = false
				var e struct {
					TS time.Time `json:"ts_agent"`
				}
				if json.Unmarshal(line, &e) == nil && !e.TS.IsZero() && (oldest.IsZero() || e.TS.Before(oldest)) {
					oldest = e.TS
				}
			}
			return true
		})
	}
	if oldest.IsZero() || n == 0 {
		return n, 0
	}
	return n, now.Sub(oldest)
}

// ---------- status ----------

// Status is the connection and the delivery as this machine sees it.
type Status struct {
	Conn              Conn
	Backlog           int64
	OldestUndelivered time.Duration
	Pending           string // the batch id in flight
	Attempts          int
	LastError         string
	LastAttempt       time.Time
	LastDelivered     time.Time
	LastHeartbeat     time.Time
	NextAttempt       time.Time
	CredentialRefused bool
	Refused           []Refused // without their batches
	Skipped           int
}

// ReadStatus reads the connection's status; ErrNotConnected when there is none.
func ReadStatus(home string, now time.Time) (Status, error) {
	var s Status
	c, ok, err := Load(home)
	if err != nil {
		return s, err
	}
	if !ok {
		return s, ErrNotConnected
	}
	st, err := readState(home)
	if err != nil {
		return s, err
	}
	s = Status{Conn: c, Attempts: st.Attempts, LastError: st.LastError, LastAttempt: st.LastAttempt, LastDelivered: st.LastDelivered,
		LastHeartbeat: st.LastHeartbeat, NextAttempt: st.NextAttempt, CredentialRefused: st.CredentialRefused, Skipped: st.Skipped}
	if p, have, err := readPending(home); err == nil && have {
		s.Pending = p.BatchID
	}
	s.Backlog, s.OldestUndelivered = Backlog(home, now)
	refs, _ := filepath.Glob(filepath.Join(path(home, "refused"), "*.json"))
	sort.Strings(refs)
	for _, f := range refs {
		var r Refused
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &r) == nil {
			r.Batch = nil
			s.Refused = append(s.Refused, r)
		}
	}
	return s, nil
}

// ---------- files ----------

func lockSync(home string) (func(), error) {
	if err := safefile.PrivateDir(Dir(home)); err != nil {
		return nil, err
	}
	p := path(home, "sync.lock")
	for try := 0; try < 2; try++ {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			f.Close()
			return func() { os.Remove(p) }, nil
		}
		if st, serr := os.Stat(p); serr == nil && time.Since(st.ModTime()) > staleLock {
			os.Remove(p) // a crashed sync's
			continue
		}
		return nil, ErrBusy
	}
	return nil, ErrBusy
}

func writeJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(p, append(b, '\n'))
}

// writeAtomic is fsynced (after a machine stops uncleanly a 0-byte cursors.json or pending.json stops sync until
// removed by hand) and never follows a link planted at a temp name: a random temp file (safefile).
func writeAtomic(p string, b []byte) error { return safefile.WriteAtomic(p, b, 0o600) }

func newUUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
