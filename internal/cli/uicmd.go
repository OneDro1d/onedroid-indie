// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/internal/ui"
)

// One command, one link (product decision, 19 Nov 2026: "pulling up a dashboard should be a single command, that gives you a link,
// and you can keep it open"). `onedroid ui` starts the dashboard in the background and prints its link; run again, it
// prints the same link; `onedroid ui stop` stops it. `--foreground` serves in this terminal until Ctrl-C, as before.
// The running dashboard is named in ui.json in the kit's home (its address and process), so the Stop hook can link a
// turn's audit to its session page.

// uiState is ui.json.
type uiState struct {
	URL string `json:"url"`
	PID int    `json:"pid"`
	Key string `json:"key,omitempty"` // what opens the page (ui.Link); none in a dashboard older than 0.6.40
}

func uiStatePath(s recorder.Store) string { return filepath.Join(s.Dir, "ui.json") }

// ui.lock is held by the serving dashboard for as long as it serves; ui.start.lock by `onedroid ui` while it starts
// one, so two starts at once make one dashboard.
func uiLockPath(s recorder.Store) string      { return filepath.Join(s.Dir, "ui.lock") }
func uiStartLockPath(s recorder.Store) string { return filepath.Join(s.Dir, "ui.start.lock") }

var errLocked = errors.New("held by another process")

// uiServing says whether a dashboard holds ui.lock.
func uiServing(s recorder.Store) bool {
	f, err := tryLock(uiLockPath(s))
	if err == nil {
		f.Close()
	}
	return errors.Is(err, errLocked)
}

// runningUI is the link of the dashboard running for this home, or "" when none is: ui.json names it, its process is
// alive and a dashboard holds ui.lock. A live process alone is not enough: a ui.json left behind may name an id the
// system has since given to another program (the kit opens no connection outside internal/post and internal/plane,
// not even to itself, so it asks the lock instead).
func runningUI(s recorder.Store) string {
	st, ok := readUIState(s)
	if !ok || !processAlive(st.PID) || !uiServing(s) {
		return ""
	}
	return st.URL
}

func readUIState(s recorder.Store) (uiState, bool) {
	var st uiState
	b, err := os.ReadFile(uiStatePath(s))
	if err != nil || json.Unmarshal(b, &st) != nil || st.URL == "" || st.PID <= 0 {
		return st, false
	}
	if u, err := url.Parse(st.URL); err != nil || u.Host == "" {
		return st, false
	}
	return st, true
}

func uiCmd(args []string, stdout, stderr io.Writer) int {
	s := recorder.Store{Dir: recorder.Home()}
	if len(args) == 1 && args[0] == "stop" {
		return uiStop(s, stdout, stderr)
	}
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	port := fs.Int("port", 0, "the port (default: a free one, chosen at random)")
	host := fs.String("host", "127.0.0.1", "a loopback address: 127.0.0.1, ::1 or localhost (any other is refused)")
	fg := fs.Bool("foreground", false, "serve in this terminal until Ctrl-C, instead of in the background")
	serve := fs.Bool("serve", false, "(used by onedroid ui itself) serve, and name the dashboard in ui.json")
	var repoArgs multiFlag
	fs.Var(&repoArgs, "repo", "a repository whose commits' 'Valor:' lines the Costs page reads (repeat for several; default: the one you start in)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 || *port < 0 || *port > 65535 {
		fmt.Fprintln(stderr, "usage: onedroid ui [--port N] [--host 127.0.0.1] [--repo PATH]... [--foreground] | onedroid ui stop")
		return 2
	}
	var repos []string
	if len(repoArgs) > 0 {
		var err error
		if repos, err = repoTops(repoArgs); err != nil {
			fmt.Fprintln(stderr, "onedroid ui:", err)
			return 2
		}
	} else if cwd, err := os.Getwd(); err == nil {
		if top, err := gitx.Run(cwd, "rev-parse", "--show-toplevel"); err == nil {
			repos = []string{top}
		}
	}
	if !*fg && !*serve {
		return uiBackground(s, *host, *port, repos, stdout, stderr)
	}
	return uiServe(s, *host, *port, repos, *serve, stdout, stderr)
}

// uiBackground prints the running dashboard's link, or starts one in the background and prints its.
func uiBackground(s recorder.Store, host string, port int, repos []string, stdout, stderr io.Writer) int {
	if !ui.Loopback(host) {
		fmt.Fprintf(stderr, "onedroid ui: %v: %q\n", ui.ErrNotLoopback, host)
		return 2
	}
	safefile.Home(s.Dir)
	// One start at a time: a second `onedroid ui` waits, then finds the first one's dashboard.
	var start *os.File
	for i := 0; ; i++ {
		f, err := tryLock(uiStartLockPath(s))
		if err == nil {
			start = f
			break
		}
		if !errors.Is(err, errLocked) || i >= 150 {
			fmt.Fprintln(stderr, "onedroid ui: another `onedroid ui` is starting the dashboard:", err)
			return 1
		}
		time.Sleep(100 * time.Millisecond)
	}
	defer start.Close()
	if u := runningUI(s); u != "" {
		st, _ := readUIState(s)
		if st.Key == "" {
			fmt.Fprintf(stderr, "onedroid ui: the dashboard at %s was started by an older version, and opens for every user of this machine. Restart it: onedroid ui stop, then onedroid ui\n", u)
			return 1
		}
		fmt.Fprintf(stdout, "OneDroid Indie dashboard: %s\nAlready running; it refreshes itself. Stop it: onedroid ui stop\n", ui.Link(u, st.Key))
		return 0
	}
	if uiServing(s) {
		fmt.Fprintf(stderr, "onedroid ui: a dashboard holds %s but %s does not name it; stop it, or wait a moment and run onedroid ui again\n",
			uiLockPath(s), uiStatePath(s))
		return 1
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "onedroid ui:", err)
		return 1
	}
	args := []string{"ui", "--serve", "--host", host, "--port", fmt.Sprint(port)}
	for _, r := range repos {
		args = append(args, "--repo", r)
	}
	logPath := filepath.Join(s.Dir, "ui.log")
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid ui:", err)
		return 1
	}
	defer log.Close()
	os.Remove(uiStatePath(s))
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = log, log
	detach(cmd)
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(stderr, "onedroid ui:", err)
		return 1
	}
	pid := cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			b, _ := os.ReadFile(logPath)
			fmt.Fprintf(stderr, "onedroid ui: the dashboard did not start:\n%s", b)
			return 1
		case <-time.After(100 * time.Millisecond):
		}
		if u := runningUI(s); u != "" {
			st, _ := readUIState(s)
			fmt.Fprintf(stdout, "OneDroid Indie dashboard: %s\nRunning in the background (process %d); keep it open, it refreshes itself. Stop it: onedroid ui stop\n", ui.Link(u, st.Key), pid)
			return 0
		}
	}
	fmt.Fprintf(stderr, "onedroid ui: the dashboard did not answer within 10 s; see %s\n", logPath)
	return 1
}

// uiStop stops the background dashboard of this home.
func uiStop(s recorder.Store, stdout, stderr io.Writer) int {
	safefile.CloseHome(s.Dir)
	st, _ := readUIState(s)
	if runningUI(s) == "" {
		if uiServing(s) {
			// a dashboard holds ui.lock, but ui.json does not name it (deleted by hand): its process is not known here
			fmt.Fprintf(stderr, "onedroid ui stop: a dashboard is still serving %s (it holds %s), but %s does not name its process; stop it with Ctrl-C where it runs, or end that onedroid process\n",
				s.Dir, uiLockPath(s), uiStatePath(s))
			return 1
		}
		os.Remove(uiStatePath(s)) // left behind, or naming a process that is not the dashboard: never signalled
		fmt.Fprintln(stdout, "No dashboard is running for", s.Dir)
		return 0
	}
	p, err := os.FindProcess(st.PID)
	if err == nil {
		err = stopProcess(p)
	}
	if err != nil {
		fmt.Fprintf(stderr, "onedroid ui stop: could not stop process %d: %v\n", st.PID, err)
		return 1
	}
	for i := 0; i < 50 && uiServing(s); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if uiServing(s) {
		fmt.Fprintf(stderr, "onedroid ui stop: the dashboard (process %d) is still running after 5 s\n", st.PID)
		return 1
	}
	os.Remove(uiStatePath(s))
	fmt.Fprintf(stdout, "Stopped the dashboard at %s\n", st.URL)
	return 0
}

// uiServe serves the page on a loopback address until it is stopped. named: write ui.json while serving.
func uiServe(s recorder.Store, host string, port int, repos []string, named bool, stdout, stderr io.Writer) int {
	if named {
		// one named dashboard per home: it holds ui.lock while it serves, so a ui.json is trusted only with it
		safefile.Home(s.Dir)
		lock, err := tryLock(uiLockPath(s))
		if err != nil {
			fmt.Fprintln(stderr, "onedroid ui: another dashboard is already serving this home:", err)
			return 3
		}
		defer lock.Close()
	}
	l, err := ui.Listen(host, port)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid ui:", err)
		if errors.Is(err, ui.ErrNotLoopback) {
			return 2
		}
		return 1
	}
	sv, err := ui.New(s, recorder.ClaudeSettingsPath())
	if err != nil {
		l.Close()
		fmt.Fprintln(stderr, "onedroid ui:", err)
		return 1
	}
	sv.SetRepos(repos)
	sv.Warm() // read the record and check it now, so the first page opened does not wait
	srv := &http.Server{Handler: sv, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(c)
	}()
	base := fmt.Sprintf("http://%s/", l.Addr())
	link := ui.Link(base, sv.Key())
	if named {
		link = base // this goes to ui.log; the key is in ui.json alone
		b, _ := json.Marshal(uiState{URL: base, PID: os.Getpid(), Key: sv.Key()})
		safefile.Home(s.Dir)
		if err := safefile.WriteAtomic(uiStatePath(s), b, 0o600); err != nil { // a new file: never one others can read
			fmt.Fprintln(stderr, "onedroid ui:", err)
		}
		defer func() {
			// only our own name is removed: a later dashboard may have written its own
			if b, err := os.ReadFile(uiStatePath(s)); err == nil {
				var st uiState
				if json.Unmarshal(b, &st) == nil && st.PID == os.Getpid() {
					os.Remove(uiStatePath(s))
				}
			}
		}()
	}
	fmt.Fprintf(stdout, "onedroid ui: %s\nRead-only on %s, except the Pause/Resume button. Ctrl-C stops it.\n", link, s.Dir)
	if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(stderr, "onedroid ui:", err)
		return 1
	}
	return 0
}
