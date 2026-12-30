// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/plane"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

func planeOptions(cmd string) plane.Options {
	return plane.Options{Version: kitVersion(), Platform: runtime.GOOS + "/" + runtime.GOARCH, Cmd: cmd}
}

// connectCmd enrols this machine with an Enterprise plane, or, with no address, shows the
// connection and the delivery. The enrol code "-" is read from stdin, so that it is not in the process's arguments,
// where other processes, and anything that logs commands, can read it.
func connectCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("connect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	history := fs.Bool("history", false, "also send what was recorded before connecting")
	asJSON := fs.Bool("json", false, "with no address: the status, machine-readable")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	home := recorder.Home()
	switch fs.NArg() {
	case 0:
		return connectStatus(home, *asJSON, stdout, stderr)
	case 2:
	default:
		fmt.Fprintln(stderr, "usage: onedroid connect [--history] <plane url> <enrol code | - to read it from stdin>   (or `onedroid connect` for the status)")
		return 2
	}
	code := fs.Arg(1)
	if code == "-" {
		var err error
		if code, err = readHidden(stdin, stderr, "enrol code", "printenv ENROL_CODE | onedroid connect <plane url> -"); err != nil {
			fmt.Fprintln(stderr, "onedroid connect:", err)
			return 2
		}
	}
	k, _, err := passlist.LoadOrCreateKey(home)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid connect: the machine id:", err)
		return 1
	}
	o := planeOptions("connect")
	o.MachineID, o.History, o.PublicKey = k.MachineID, *history, homeAuthorizedKey(k)
	c, err := plane.Connect(home, fs.Arg(0), code, o)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid connect:", err)
		return 1
	}
	if err := recorder.LogChange(store(), "", "connected to "+c.URL, false); err != nil {
		fmt.Fprintln(stderr, "onedroid connect: connected, but not in the log of changes:", errors.Unwrap(err))
	}
	defer func() {
		if c.KeyBound != "" {
			fmt.Fprintf(stdout, "The plane recorded this home's signing key for member %s: %s\n", c.UserID, c.KeyBound)
		} else {
			fmt.Fprintf(stdout, "The plane did not say it recorded this home's signing key (%s): on this plane the key is not bound to member %s.\n", o.PublicKey, c.UserID)
		}
	}()
	host := c.URL
	if u, err := url.Parse(c.URL); err == nil {
		host = u.Host
	}
	fmt.Fprintf(stdout, "Connected to %s.\n", c.URL)
	fmt.Fprintf(stdout, "  organisation %s, team %s, environment %s, member %s, machine %s\n", c.OrgID, c.TeamID, c.EnvironmentID, c.UserID, c.MachineID)
	if c.Notice != "" {
		fmt.Fprintf(stdout, "  %s\n", c.Notice)
	}
	fmt.Fprintf(stdout, "The record stays on this machine as before; it is also sent to %s after each Claude Code turn (at most every %s) and on `onedroid sync`.\n", host, "2 minutes")
	if *history {
		fmt.Fprintln(stdout, "Everything recorded on this machine is sent, earlier sessions included.")
	} else {
		fmt.Fprintln(stdout, "Only what is recorded from now on is sent (`onedroid connect --history <url> <code>` sends the earlier sessions too).")
	}
	fmt.Fprintf(stdout, "The machine credential is in %s (0600) and is never printed. `onedroid connect` shows the delivery; `onedroid disconnect` stops it.\n", filepath.Join(plane.Dir(home), "credential"))
	return 0
}

type connStatusJSON struct {
	URL               string          `json:"url"`
	OrgID             string          `json:"org_id"`
	TeamID            string          `json:"team_id"`
	EnvironmentID     string          `json:"environment_id"`
	UserID            string          `json:"user_id"`
	MachineID         string          `json:"machine_id"`
	ConnectedAt       time.Time       `json:"connected_at"`
	Backlog           int64           `json:"backlog"`
	OldestUndelivered int64           `json:"oldest_undelivered_seconds"`
	Pending           string          `json:"pending_batch_id,omitempty"`
	Attempts          int             `json:"failed_attempts"`
	LastError         string          `json:"last_error,omitempty"`
	LastDelivered     *time.Time      `json:"last_delivered,omitempty"`
	LastHeartbeat     *time.Time      `json:"last_heartbeat,omitempty"`
	NextAttempt       *time.Time      `json:"next_attempt,omitempty"`
	CredentialRefused bool            `json:"credential_refused"`
	Refused           []plane.Refused `json:"refused"`
	Skipped           int             `json:"skipped"`
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func when(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func connectStatus(home string, asJSON bool, stdout, stderr io.Writer) int {
	now := time.Now()
	s, err := plane.ReadStatus(home, now)
	if errors.Is(err, plane.ErrNotConnected) {
		fmt.Fprintln(stdout, "Not connected to a control plane: the record stays on this machine only. `onedroid connect <url> <code>` connects it.")
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, "onedroid connect:", err)
		return 1
	}
	if asJSON {
		j := connStatusJSON{URL: s.Conn.URL, OrgID: s.Conn.OrgID, TeamID: s.Conn.TeamID, EnvironmentID: s.Conn.EnvironmentID,
			UserID: s.Conn.UserID, MachineID: s.Conn.MachineID, ConnectedAt: s.Conn.ConnectedAt, Backlog: s.Backlog,
			OldestUndelivered: int64(s.OldestUndelivered / time.Second), Pending: s.Pending, Attempts: s.Attempts, LastError: s.LastError,
			LastDelivered: timePtr(s.LastDelivered), LastHeartbeat: timePtr(s.LastHeartbeat), NextAttempt: timePtr(s.NextAttempt),
			CredentialRefused: s.CredentialRefused, Refused: s.Refused, Skipped: s.Skipped}
		if j.Refused == nil {
			j.Refused = []plane.Refused{}
		}
		b, _ := json.MarshalIndent(j, "", "  ")
		fmt.Fprintf(stdout, "%s\n", b)
		return 0
	}
	c := s.Conn
	fmt.Fprintf(stdout, "Connected to %s since %s.\n", c.URL, when(c.ConnectedAt))
	fmt.Fprintf(stdout, "  organisation %s, team %s, environment %s, member %s, machine %s\n", c.OrgID, c.TeamID, c.EnvironmentID, c.UserID, c.MachineID)
	// A heartbeat is the empty batch a sync sends when it has nothing new, so a machine whose every sync carried
	// entries has none: say so, or "never" reads as a fault (a test run, 17 Nov).
	fmt.Fprintf(stdout, "Last delivered: %s. Last heartbeat (sent only by a sync with nothing new to deliver): %s.\n",
		when(s.LastDelivered), when(s.LastHeartbeat))
	if s.Backlog > 0 {
		fmt.Fprintf(stdout, "Not delivered yet: %d entries, the oldest %s old.\n", s.Backlog, s.OldestUndelivered.Round(time.Second))
	} else {
		fmt.Fprintln(stdout, "Not delivered yet: 0 entries.")
	}
	if s.Pending != "" {
		fmt.Fprintf(stdout, "In flight: batch %s, kept until the plane stores it.\n", s.Pending)
	}
	if s.CredentialRefused {
		fmt.Fprintln(stdout, "DELIVERY STOPPED: "+plane.ErrCredentialRefused.Error()+".")
	} else if s.Attempts > 0 {
		fmt.Fprintf(stdout, "Failed attempts in a row: %d, last: %s. Next automatic try after %s.\n", s.Attempts, s.LastError, when(s.NextAttempt))
	}
	if len(s.Refused) > 0 {
		fmt.Fprintf(stdout, "Refused by the plane for good (never re-sent), in %s:\n", filepath.Join(plane.Dir(home), "refused"))
		for _, r := range s.Refused {
			fmt.Fprintf(stdout, "  %s  HTTP %d  %d entries  %s  %s\n", when(r.At), r.Status, r.Entries, r.BatchID, r.Reason)
		}
	}
	if s.Skipped > 0 {
		fmt.Fprintf(stdout, "Lines never sent (not entries the wire accepts): %d, listed in %s.\n", s.Skipped, filepath.Join(plane.Dir(home), "skipped.jsonl"))
	}
	return 0
}

// disconnectCmd forgets the plane on this machine.
func disconnectCmd(args []string, stdout, stderr io.Writer) int {
	home := recorder.Home()
	c, ok, err := plane.Load(home)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid disconnect:", err)
		return 1
	}
	if !ok {
		fmt.Fprintln(stdout, "Not connected.")
		return 0
	}
	if err := recorder.LogChange(store(), "", "disconnected from "+c.URL, true); err != nil {
		fmt.Fprintln(stderr, "onedroid disconnect:", err)
		return 1
	}
	if err := plane.Disconnect(home); err != nil {
		fmt.Fprintln(stderr, "onedroid disconnect:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Disconnected from %s: the credential and the delivery state are gone from this machine, and nothing more is sent. The record itself stays here.\n", c.URL)
	fmt.Fprintln(stdout, "The plane keeps what it was sent, and the credential stays valid until it is revoked on the plane.")
	return 0
}

// syncCmd delivers what is not delivered yet. --auto is what the Stop and SessionEnd hooks start in the
// background (SessionEnd adds --end): it runs only when due and prints nothing. --end without --auto is refused.
func syncCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	auto := fs.Bool("auto", false, "run only when due, silently (the Stop hook's background sync)")
	end := fs.Bool("end", false, "with --auto: a session's end, which does not wait out the two-minute spacing")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *end && !*auto {
		fmt.Fprintln(stderr, "onedroid sync: --end goes with --auto (the SessionEnd hook's background sync)")
		return 2
	}
	home := recorder.Home()
	if *auto {
		if !*end {
			if plane.Due(home, time.Now()) {
				plane.Sync(home, planeOptions("sync --auto"))
			}
			return 0
		}
		// A session's end: deliver even inside the spacing, and wait for a sync still running from the last
		// turn, which may have read the spool before the session's last events were written.
		for deadline := time.Now().Add(endSyncWait); plane.DueAtEnd(home, time.Now()); {
			if _, err := plane.Sync(home, planeOptions("sync --auto --end")); !errors.Is(err, plane.ErrBusy) || time.Now().After(deadline) {
				break
			}
			time.Sleep(endSyncRetry)
		}
		return 0
	}
	r, err := plane.Sync(home, planeOptions("sync"))
	if r.Batches > 0 {
		fmt.Fprintf(stdout, "Delivered %d entries in %d batch(es): %d new to the plane, %d it had already.\n", r.Sent, r.Batches, r.Stored, r.Duplicates)
	}
	if r.Heartbeat {
		backlog, _ := plane.Backlog(home, time.Now())
		fmt.Fprintf(stdout, "Nothing new to deliver: heartbeat sent (not delivered yet: %d).\n", backlog)
	}
	for _, id := range r.Refused {
		fmt.Fprintf(stdout, "The plane refused batch %s for good; it is set aside and never re-sent (`onedroid connect` lists it).\n", id)
	}
	if r.Skipped > 0 {
		fmt.Fprintf(stdout, "%d line(s) were not entries the wire accepts and were not sent (`onedroid connect` says where they are listed).\n", r.Skipped)
	}
	if err != nil {
		fmt.Fprintln(stderr, "onedroid sync:", err)
		return 1
	}
	return 0
}

// How long the sync at a session's end waits for a running sync to finish, and how often it tries.
var (
	endSyncWait  = 30 * time.Second
	endSyncRetry = time.Second
)

// autoSync starts `onedroid sync --auto` in the background after a Claude Code turn, when connected and
// due; at a session's end (end) the two-minute spacing does not apply. It never waits, never prints, and never fails
// the hook.
func autoSync(end bool) {
	args := []string{"sync", "--auto"}
	if end {
		if !plane.DueAtEnd(recorder.Home(), time.Now()) {
			return
		}
		args = append(args, "--end")
	} else if !plane.Due(recorder.Home(), time.Now()) {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, args...)
	detach(cmd)
	if cmd.Start() == nil {
		cmd.Process.Release()
	}
}
