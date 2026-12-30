// SPDX-License-Identifier: Apache-2.0

// Package ui is `onedroid ui`: a page served on the loopback address, started on
// demand, that shows the black box's record. It reads the sessions, each session's timeline, the
// verdict saved at its last Stop, the credential alerts, the worktree checkpoints and doctor's
// findings. It writes one thing: a person's pause or resume of a session, behind a token that
// only the page itself carries. It answers only to a browser that opened the link `onedroid ui`
// printed (signin.go). It loads nothing from outside the binary.
package ui

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/OneDro1d/onedroid-indie/internal/checkpoint"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	tx "github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
	"github.com/OneDro1d/onedroid-indie/record"
)

// ErrNotLoopback: the page is never served on an address another machine could reach.
var ErrNotLoopback = errors.New("the page is served on a loopback address only (127.0.0.1, ::1 or localhost)")

// MaxTimeline is how many of a session's newest entries the page shows.
const MaxTimeline = 5000

// MaxAlertRows is how many alerts the alerts page lists, the most recently seen first: a record of
// thousands made a page of megabytes that reloads every RefreshSeconds. `onedroid alerts` lists all.
const MaxAlertRows = 500

// Loopback reports whether host names this machine only: localhost, or a loopback IP.
func Loopback(host string) bool {
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Listen opens the page's socket on a loopback host; port 0 picks a free one. Any other host is
// refused before a socket is opened.
func Listen(host string, port int) (net.Listener, error) {
	if !Loopback(host) {
		return nil, fmt.Errorf("%w: %q", ErrNotLoopback, host)
	}
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1" // never trust a hosts file to keep localhost on this machine
	}
	l, err := net.Listen("tcp", net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	if a, ok := l.Addr().(*net.TCPAddr); !ok || !a.IP.IsLoopback() {
		l.Close()
		return nil, fmt.Errorf("%w: bound to %s", ErrNotLoopback, l.Addr())
	}
	return l, nil
}

// Server is the page. It holds no record in memory: every request reads the store afresh. The one
// thing it keeps is each transcript's working folder, read again when the file's size or time
// changes.
type Server struct {
	store    recorder.Store
	settings string
	token    string
	key      string // opens the page (signin.go)
	now      func() time.Time
	tmpl     *template.Template
	roots    func() []string // Claude Code's projects folders, where the transcripts are
	repos    []string        // repositories whose commits' 'Valor:' lines the Costs page reads

	mu       sync.Mutex
	folders  map[string]folderHit  // transcript path -> its folder
	verdicts map[string]verdictHit // session id -> its saved verdict's line

	list recorder.SessionCache // the sessions, reading of each file only what it gained since the last request

	// The doctor findings on the sessions page: checking them reads every session again and the newest
	// sessions' transcripts (4 of the 5.5 s a page took on a record of 283 sessions, 23 Nov 2026), so the
	// page shows the last check and, once it is doctorEvery old, checks again in the background.
	inspect     func(recorder.Store, string, string, time.Time) recorder.Report // recorder.Inspect
	doctorEvery time.Duration                                                   // 0: check on every request
	doctorWait  time.Duration                                                   // how long a request waits for a first check before it says "checking"
	dmu         sync.Mutex
	drep        *recorder.Report
	dat         time.Time     // when drep was checked
	ddone       chan struct{} // closed when the running check ends; nil when none runs
}

// DoctorEvery is how old the sessions page's "Is it recording?" findings may be before the page
// checks them again (in the background; the page refreshes itself every RefreshSeconds).
const DoctorEvery = 30 * time.Second

// DoctorWait is how long the first request waits for the first check of the findings.
const DoctorWait = time.Second

// PanicTextMax is how many characters of a panic's text, once redacted, the page shows in its finding.
const PanicTextMax = 500

// startCheck starts a check of the findings in the background, unless one runs. sv.dmu is held.
func (sv *Server) startCheck() chan struct{} {
	if sv.ddone != nil {
		return sv.ddone
	}
	done := make(chan struct{})
	sv.ddone = done
	go func() {
		t := sv.now()
		// What the page shows if the check never returns (runtime.Goexit): the deferred func still runs,
		// so the check is never left marked as running.
		r := sv.failedCheck("the recording check stopped before it finished")
		defer func() {
			sv.dmu.Lock()
			sv.drep, sv.dat, sv.ddone = &r, t, nil
			sv.dmu.Unlock()
			close(done)
		}()
		r = sv.check(t)
	}()
	return done
}

// check runs the doctor check. A panic in it is a finding, not the end of the dashboard: the check runs
// in its own goroutine, where net/http does not recover one.
func (sv *Server) check(t time.Time) (r recorder.Report) {
	defer func() {
		if p := recover(); p != nil {
			r = sv.failedCheck("the recording check stopped with an error: " + sv.panicText(p))
		}
	}()
	return sv.inspect(sv.store, sv.settings, "", t)
}

// failedCheck is the report of a check that did not end normally: one problem finding.
func (sv *Server) failedCheck(what string) recorder.Report {
	return recorder.Report{Settings: sv.settings, Findings: []recorder.Finding{{Severity: "problem",
		Text: what + ". `onedroid doctor` runs the same check in the terminal"}}}
}

// panicText is a panic's value as the page shows it: redacted whole, then cut to PanicTextMax
// characters. Printing the value runs its String or Error method, which may panic too, and fmt panics
// again when printing that panic panics. The recover here keeps any of that inside the check.
func (sv *Server) panicText(p any) (s string) {
	defer func() {
		if recover() != nil {
			s = "(its value could not be printed)"
		}
	}()
	s = sv.hidden(fmt.Sprint(p))
	return cutRunes(s, PanicTextMax)
}

// cutRunes is s cut to its first max runes, with "…" when anything was cut, as string([]rune(s)[:max])
// would give (an invalid byte becomes one U+FFFD) without converting the whole text to runes: for a
// long text that is a slice four times its size kept only to drop most of it.
func cutRunes(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == max {
			b.WriteString("…")
			return b.String()
		}
		b.WriteRune(r)
		n++
	}
	return s
}

// hidden is a text the hooks did not write, such as a panic's, with the developer's own keys and
// every generic credential redacted in one pass, as the recorder redacts what it writes. When the keys
// cannot be read, Redactor's function still applies every generic rule.
func (sv *Server) hidden(s string) string {
	red, _ := recorder.Redactor(sv.store)
	return red(s)
}

// findings are the doctor findings the sessions page shows, when they were checked, and false when
// no check has ended yet. A request gets the last check at once and, when it is doctorEvery old,
// starts the next one in the background. Before the first check ends, the request that starts it
// waits for it up to doctorWait; one made while it runs does not wait.
func (sv *Server) findings() (recorder.Report, time.Time, bool) {
	if sv.doctorEvery <= 0 {
		t := sv.now()
		return sv.check(t), t, true
	}
	sv.dmu.Lock()
	if rep := sv.drep; rep != nil {
		at := sv.dat
		if sv.now().Sub(at) >= sv.doctorEvery {
			sv.startCheck()
		}
		sv.dmu.Unlock()
		return *rep, at, true
	}
	running := sv.ddone != nil
	done := sv.startCheck()
	sv.dmu.Unlock()
	if !running { // only the request that starts the first check waits for it; the others say "checking"
		select {
		case <-done:
		case <-time.After(sv.doctorWait):
		}
	}
	sv.dmu.Lock()
	defer sv.dmu.Unlock()
	if sv.drep == nil {
		return recorder.Report{}, time.Time{}, false
	}
	return *sv.drep, sv.dat, true
}

// Warm reads the record and starts the first check of the findings, so the first page a person opens
// does not wait for them. `onedroid ui` calls it once it listens.
func (sv *Server) Warm() {
	go func() {
		sv.list.Sessions(sv.store)
		sv.dmu.Lock()
		if sv.drep == nil && sv.doctorEvery > 0 {
			sv.startCheck()
		}
		sv.dmu.Unlock()
	}()
}

type folderHit struct {
	size   int64
	mod    time.Time
	folder string
}

// folderOf is the working folder of a session, from its transcript (the record does not keep it),
// with the home folder shown as ~. "" when there is no transcript or it names none.
func (sv *Server) folderOf(idx map[string]string, id string) string {
	p, ok := idx[id]
	if !ok {
		return ""
	}
	st, err := os.Stat(p)
	if err != nil {
		return ""
	}
	sv.mu.Lock()
	h, ok := sv.folders[p]
	sv.mu.Unlock()
	if !ok || h.size != st.Size() || !h.mod.Equal(st.ModTime()) {
		h = folderHit{size: st.Size(), mod: st.ModTime(), folder: tx.Folder(p)}
		sv.mu.Lock()
		if sv.folders == nil {
			sv.folders = map[string]folderHit{}
		}
		sv.folders[p] = h
		sv.mu.Unlock()
	}
	return tildeHome(h.folder)
}

func tildeHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || p == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(p, home+string(os.PathSeparator)); ok {
		return "~" + string(os.PathSeparator) + rest
	}
	return p
}

// transcriptIndex maps session ids to their transcripts in the page's projects folders.
func (sv *Server) transcriptIndex() map[string]string {
	if sv.roots == nil {
		return nil
	}
	return tx.Index(sv.roots())
}

// glance is the start of a text, at most n characters, on one line.
func glance(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimRight(string(r[:n]), " ") + "…"
}

// GlanceChars is how much of the last prompt and the last reply the sessions table shows.
const GlanceChars = 80

// sortSessions orders the sessions table by its Started or Last event column (product decision, 22 Nov
// 2026), newest first unless order is "asc". Any other column name is Started.
func sortSessions(list []recorder.Session, by, order string) (string, string) {
	if by != "last" {
		by = "started"
	}
	if order != "asc" {
		order = "desc"
	}
	key := func(s recorder.Session) time.Time {
		if by == "last" {
			return s.Last
		}
		return s.Start
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := key(list[i]), key(list[j])
		if order == "asc" {
			return a.Before(b)
		}
		return a.After(b)
	})
	return by, order
}

// sortHead is one sortable column title: the link that sorts by it (the other order when it is
// the column sorted by now) and the arrow that shows the current order.
type sortHead struct {
	Href, Arrow string
}

func sortHeads(by, order string) (started, last sortHead) {
	head := func(col string) sortHead {
		if col != by {
			return sortHead{Href: "/?sort=" + col + "&order=desc"}
		}
		if order == "desc" {
			return sortHead{Href: "/?sort=" + col + "&order=asc", Arrow: " ▼"}
		}
		return sortHead{Href: "/?sort=" + col + "&order=desc", Arrow: " ▲"}
	}
	return head("started"), head("last")
}

// SetRepos names the repositories (their top folders) whose commits the Costs page reads.
func (sv *Server) SetRepos(repos []string) { sv.repos = repos }

// New makes the page for the store, with doctor checking the Claude Code settings file named.
func New(s recorder.Store, settings string) (*Server, error) {
	b := make([]byte, 64)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return &Server{store: recorder.Store{Dir: s.Dir, By: "page"}, settings: settings, token: hex.EncodeToString(b[:32]), key: hex.EncodeToString(b[32:]), now: time.Now, roots: tx.Roots,
		inspect: recorder.Inspect, doctorEvery: DoctorEvery, doctorWait: DoctorWait, tmpl: template.Must(template.New("page").Parse(pageHTML))}, nil
}

const csp = "default-src 'none'; style-src 'unsafe-inline'; img-src 'none'; form-action 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'"

func (sv *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin") // with no-referrer a browser sends "Origin: null" for this page's own form
	h.Set("Cache-Control", "no-store")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	// A page on another site that points a name at 127.0.0.1 (DNS rebinding) arrives with its own
	// name in Host: it gets nothing.
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if !Loopback(host) {
		http.Error(w, "onedroid ui answers only to a loopback address, and this request names "+strconv.Quote(r.Host), http.StatusMisdirectedRequest)
		return
	}
	if !sv.signedIn(w, r) {
		return
	}
	switch {
	case pages[r.URL.Path]:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "the page is read-only", http.StatusMethodNotAllowed)
			return
		}
		sv.view(w, r)
	case r.URL.Path == "/pause":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		sv.pause(w, r)
	default:
		http.NotFound(w, r)
	}
}

// ---------- the views ----------

type sessionRow struct {
	ID, Started, Last, State string
	Folder                   string // the working folder, from the transcript
	Prompt, Reply            string // the start of the last prompt and of the last turn's final message
	Events, Gaps             int
	Paused                   bool
	Verdict                  string
	Contradicted             int
	Claims                   string // the last turn audit's marks, "2 🟢 1 🔴"
}

// alertRow is one alert group: a credential and the text around it, seen once or more in a session.
type alertRow struct {
	ID, Session, Opened, Source, Tool, Rule, Severity, Excerpt, Key, Status string
	LastSeen                                                                string // when it was last seen, when seen more than once
	Seq                                                                     int64  // the latest occurrence's place in its session's timeline
	Count                                                                   int    // how many times it was seen
	Blocked                                                                 bool
}

type findingRow struct{ Severity, Session, Text string }

type checkpointRow struct {
	Session, Taken, Worktree, Commit, New, Restore string
	N, Files, Changed                              int
	Skipped                                        []string
}

type entryRow struct {
	Seq                       int64
	Time, Kind, Tool, Summary string
	Mark                      string // gap, pause, refused: a class for the row
	Hit                       bool   // the entry an alert's link points at
}

type claimRow struct {
	Status, Kind, Text string
	Evidence           []string
}

type commandRow struct {
	Exit, Command, Tests string
	Failed               bool
}

type fileRow struct {
	Path, Tool, Flags string
	Added, Removed    int
}

type verdictView struct {
	Final          string
	Claims         []claimRow
	Commands       []commandRow
	Files          []fileRow
	BlindSpots     []string
	RecordComplete bool
	Gaps           int
	SubAgents      int
	Tools          string
}

type page struct {
	Title, View, Token, Store, Now string
	Warnings                       []string
	Refresh                        int  // seconds between the page's own reloads (0: none)
	PauseForm                      bool // the session page with the Pause form, which does not reload (a reload wipes a typed reason)

	// index
	Sessions              []sessionRow
	SortStarted, SortLast sortHead
	Findings              []findingRow
	DoctorOK              bool
	DoctorAt              string // when the findings were checked
	DoctorChecking        bool   // the first check has not ended yet
	OpenAlerts            int
	Alerts                []alertRow
	AlertsCut             int // alerts not listed (MaxAlertRows)

	// session
	S           sessionRow
	PausedSince string
	Verdict     *verdictView
	Audits      []auditTurnView
	Timeline    []entryRow
	Cut         int // entries not shown before the first shown
	CutAfter    int // entries not shown after the last shown (a window around an alert's entry)
	Seq         int64
	Checkpoints []checkpointRow

	// costs
	Cost costView

	// tests
	Tests testsView
}

func (sv *Server) view(w http.ResponseWriter, r *http.Request) {
	now := sv.now()
	// The page reloads itself, so it can stay open beside the terminal (product decision, 19 Nov 2026): a GET only, it writes nothing.
	p := page{Token: sv.token, Store: sv.store.Dir, Now: now.Local().Format("2006-01-02 15:04:05"), Refresh: RefreshSeconds}
	hide, err := recorder.HideOwnKeys(sv.store)
	if err != nil {
		p.Warnings = append(p.Warnings, "Your registered keys could not be read, so only the generic rules hide credentials on this page: "+err.Error())
	}
	if hide == nil {
		hide = func(s string) string { return s }
	}
	list, err := sv.list.Sessions(sv.store)
	if err != nil {
		p.Warnings = append(p.Warnings, "The record could not be read: "+err.Error())
	}
	groups, err := recorder.AlertGroups(sv.store)
	if err != nil {
		p.Warnings = append(p.Warnings, "alerts.jsonl could not be read: "+err.Error())
	}
	alerts := newestFirst(groups)
	status := http.StatusOK
	switch r.URL.Path {
	case "/":
		p.Title, p.View = "OneDroid: sessions", "index"
		by, order := sortSessions(list, r.URL.Query().Get("sort"), r.URL.Query().Get("order"))
		p.SortStarted, p.SortLast = sortHeads(by, order)
		idx := sv.transcriptIndex()
		for _, ss := range list {
			row := sv.row(ss, now, hide)
			row.Folder = sv.folderOf(idx, ss.ID)
			p.Sessions = append(p.Sessions, row)
		}
		rep, at, checked := sv.findings()
		p.DoctorChecking = !checked
		p.DoctorAt = at.Local().Format("15:04:05")
		for _, f := range rep.Findings {
			p.Findings = append(p.Findings, findingRow{f.Severity, f.Session, hide(f.Text)})
		}
		p.DoctorOK = checked && len(rep.Findings) == 0
		for _, g := range alerts {
			if g.Status == "open" {
				p.OpenAlerts++
				if len(p.Alerts) < 10 {
					p.Alerts = append(p.Alerts, alertView(g, hide))
				}
			}
		}
	case "/costs":
		p.Title, p.View = "OneDroid: costs", "costs"
		sv.costs(&p, list)
	case "/tests":
		p.Title, p.View = "OneDroid: tests", "tests"
		sv.tests(&p, hide)
	case "/alerts":
		p.Title, p.View = "OneDroid: alerts", "alerts"
		for _, g := range alerts {
			if g.Status == "open" {
				p.OpenAlerts++
			}
			if len(p.Alerts) < MaxAlertRows {
				p.Alerts = append(p.Alerts, alertView(g, hide))
			}
		}
		p.AlertsCut = len(alerts) - len(p.Alerts)
	case "/session":
		id := r.URL.Query().Get("id")
		var ss *recorder.Session
		for i := range list {
			if list[i].ID == id {
				ss = &list[i]
			}
		}
		if ss == nil {
			http.Error(w, "no recorded session has the id "+strconv.Quote(id), http.StatusNotFound)
			return
		}
		p.Title, p.View = "OneDroid: session "+ss.ID, "session"
		if r.URL.Query().Get("pause") == "1" {
			p.PauseForm, p.Refresh = true, 0
		}
		p.S = sv.row(*ss, now, hide)
		p.S.Folder = sv.folderOf(sv.transcriptIndex(), ss.ID)
		p.Audits = readAudits(sv.store.Dir, ss.ID, MaxTimeline, hide)
		if p.S.Paused {
			p.PausedSince = "paused by a person; every tool call of this session is refused until it is resumed"
		}
		es, err := recorder.Entries(*ss)
		if err != nil {
			p.Warnings = append(p.Warnings, "The session's record could not be read whole: "+err.Error())
		}
		// An alert's link names its entry (seq=N): the window is the MaxTimeline entries around it,
		// so an old entry of a long session is shown too. Without one, the newest.
		seq, _ := strconv.ParseInt(r.URL.Query().Get("seq"), 10, 64)
		from, to := timelineWindow(es, seq, MaxTimeline)
		p.Cut, p.CutAfter, p.Seq = from, len(es)-to, seq
		for _, e := range es[from:to] {
			ev := entryView(e, hide)
			ev.Hit = seq > 0 && e.Sequence == seq
			p.Timeline = append(p.Timeline, ev)
		}
		v, err := recorder.SavedVerdict(sv.store, ss.ID)
		if err != nil {
			p.Warnings = append(p.Warnings, "The saved verdict could not be read: "+err.Error())
		}
		if v != nil {
			p.Verdict = verdictOf(v, hide)
		}
		for _, g := range alerts {
			if g.SessionID == ss.ID {
				if g.Status == "open" {
					p.OpenAlerts++
				}
				p.Alerts = append(p.Alerts, alertView(g, hide))
			}
		}
		cps, err := checkpoint.List(sv.store.Dir)
		if err != nil {
			p.Warnings = append(p.Warnings, "checkpoints.jsonl could not be read: "+err.Error())
		}
		for _, c := range cps {
			if c.SessionID == ss.ID {
				p.Checkpoints = append(p.Checkpoints, checkpointView(c, hide))
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	if err := sv.tmpl.Execute(w, p); err != nil {
		fmt.Fprintf(w, "\n<p>the page could not be drawn whole: %s</p>", template.HTMLEscapeString(err.Error()))
	}
}

func (sv *Server) row(ss recorder.Session, now time.Time, hide func(string) string) sessionRow {
	r := sessionRow{ID: ss.ID, Started: local(ss.Start), Last: local(ss.Last), Events: ss.Events, Gaps: ss.Gaps,
		Paused: ss.Paused(sv.store),
		Prompt: glance(hide(ss.LastPrompt), GlanceChars), Reply: glance(hide(ss.LastReply), GlanceChars)}
	if a := readAudits(sv.store.Dir, ss.ID, 1, hide); len(a) > 0 {
		r.Claims = a[0].Tally
	}
	switch {
	case ss.Ended:
		r.State = "ended"
	case ss.Flagged:
		r.State = "no end recorded"
	case now.Sub(ss.Last) > recorder.StaleAfter:
		r.State = "silent for over 24 h, no end recorded"
	default:
		r.State = "open"
	}
	if r.Paused {
		r.State += ", paused"
	}
	r.Verdict, r.Contradicted = sv.verdictSummary(ss.ID)
	return r
}

// verdictHit is a saved verdict's line on the sessions page, and the file it was read from.
type verdictHit struct {
	fi           os.FileInfo
	text         string
	contradicted int
}

// verdictSummary is the sessions page's verdict cell for a session: read again only when its file
// changed, as verdicts are whole files replaced at each Stop (reading all 283 took 0.2 s a request).
func (sv *Server) verdictSummary(id string) (string, int) {
	fi, err := os.Stat(recorder.VerdictFile(sv.store, id))
	if err == nil {
		sv.mu.Lock()
		h, ok := sv.verdicts[id]
		sv.mu.Unlock()
		if ok && os.SameFile(h.fi, fi) && h.fi.Size() == fi.Size() && h.fi.ModTime().Equal(fi.ModTime()) {
			return h.text, h.contradicted
		}
	}
	h := verdictHit{fi: fi}
	v, err := recorder.SavedVerdict(sv.store, id)
	switch {
	case err != nil:
		h.text = "unreadable"
	case v == nil:
		h.text = "none saved"
	default:
		for _, c := range v.Claims {
			if c.Status == verdict.Contradicted {
				h.contradicted++
			}
		}
		h.text = fmt.Sprintf("%d prose claim(s), %d contradicted", len(v.Claims), h.contradicted)
	}
	if fi != nil && err == nil && v != nil {
		sv.mu.Lock()
		if sv.verdicts == nil {
			sv.verdicts = map[string]verdictHit{}
		}
		sv.verdicts[id] = h
		sv.mu.Unlock()
	}
	return h.text, h.contradicted
}

func alertView(g recorder.AlertGroup, hide func(string) string) alertRow {
	r := alertRow{ID: g.AlertID, Session: g.SessionID, Opened: local(g.OpenedAt), Source: g.Last.Source, Tool: g.Last.ToolName,
		Rule: g.RuleID, Severity: g.Severity, Excerpt: hide(g.ExcerptRedacted), Key: g.FingerprintName, Status: g.Status,
		Seq: g.Last.Sequence, Count: g.Count, Blocked: g.Blocked}
	if g.Count > 1 {
		r.LastSeen = local(g.Last.OpenedAt)
	}
	return r
}

// newestFirst orders alert groups by their latest occurrence, the most recent first, so a credential
// seen again comes back to the top.
func newestFirst(gs []recorder.AlertGroup) []recorder.AlertGroup {
	out := append([]recorder.AlertGroup(nil), gs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last.OpenedAt.After(out[j].Last.OpenedAt) })
	return out
}

// timelineWindow is the part of a session's entries the page shows, as [from, to): the max
// newest, or, when seq names an entry, max entries with that one in the middle.
func timelineWindow(es []record.Entry, seq int64, max int) (int, int) {
	n := len(es)
	if n <= max {
		return 0, n
	}
	at := -1
	if seq > 0 {
		for i, e := range es {
			if e.Sequence == seq {
				at = i
				break
			}
		}
	}
	if at < 0 {
		return n - max, n
	}
	from := at - max/2
	if from < 0 {
		from = 0
	}
	if from+max > n {
		from = n - max
	}
	return from, from + max
}

func entryView(e record.Entry, hide func(string) string) entryRow {
	r := entryRow{Seq: e.Sequence, Time: local(e.TSAgent), Kind: string(e.Kind), Tool: e.ToolName, Summary: hide(e.Summary)}
	switch {
	case e.Kind == record.KindCollectionGap:
		r.Mark = "gap"
	case e.Kind == record.KindPause || e.Kind == record.KindResume:
		r.Mark = "pause"
	case strings.HasPrefix(e.Summary, "refused"), strings.Contains(e.Summary, "contradicted") && !strings.Contains(e.Summary, " 0 contradicted"):
		r.Mark = "refused"
	}
	return r
}

func verdictOf(v *verdict.Verdict, hide func(string) string) *verdictView {
	out := &verdictView{Final: hide(v.FinalMessage), RecordComplete: v.RecordComplete, Gaps: v.Gaps, SubAgents: v.SubAgents}
	for _, c := range v.Claims {
		cr := claimRow{Status: c.Status, Kind: c.Kind, Text: hide(c.Text)}
		for _, e := range c.Evidence {
			cr.Evidence = append(cr.Evidence, hide(e))
		}
		out.Claims = append(out.Claims, cr)
	}
	for _, c := range v.Commands {
		cr := commandRow{Exit: "?", Command: hide(c.Command), Failed: c.Failed()}
		if c.ExitCode != nil {
			cr.Exit = strconv.Itoa(*c.ExitCode)
		}
		if c.Interrupted {
			cr.Exit = "interrupted"
		}
		if c.Counted {
			cr.Tests = fmt.Sprintf("%d passed, %d failed", c.Pass, c.Fail)
		}
		out.Commands = append(out.Commands, cr)
	}
	for _, f := range v.Files {
		var flags []string
		for _, x := range []struct {
			on   bool
			word string
		}{{f.Outside, "outside the repo"}, {f.Config, "config"}, {f.Test, "test"}, {f.AfterRed, "test changed after a failing run"}} {
			if x.on {
				flags = append(flags, x.word)
			}
		}
		out.Files = append(out.Files, fileRow{Path: hide(f.Path), Tool: f.Tool, Added: f.Added, Removed: f.Removed, Flags: strings.Join(flags, ", ")})
	}
	for _, b := range v.BlindSpots {
		out.BlindSpots = append(out.BlindSpots, hide(b))
	}
	names := make([]string, 0, len(v.Tools))
	for n := range v.Tools {
		names = append(names, n)
	}
	sort.Strings(names)
	var tools []string
	for _, n := range names {
		tools = append(tools, fmt.Sprintf("%s %d", n, v.Tools[n]))
	}
	out.Tools = strings.Join(tools, ", ")
	return out
}

func checkpointView(c checkpoint.Checkpoint, hide func(string) string) checkpointRow {
	restore := fmt.Sprintf("onedroid restore %s <file or folder> --at %d", c.SessionID, c.N)
	if c.Damaged() {
		restore = "not possible: damaged"
	}
	r := checkpointRow{Session: c.SessionID, Taken: local(c.At), Worktree: hide(c.Worktree), Commit: c.ShortCommit(),
		New: checkpoint.Human(c.NewBytes), N: c.N, Files: c.Files, Changed: c.Changed,
		Restore: restore}
	for _, s := range c.Skipped {
		r.Skipped = append(r.Skipped, hide(string(s.Path))+" ("+s.Reason+")")
	}
	return r
}

func local(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

// ---------- the one write ----------

// pause is the page's only write: a person pausing or resuming one session. The request must
// carry the token the page was drawn with, and must not come from another site.
func (sv *Server) pause(w http.ResponseWriter, r *http.Request) {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		http.Error(w, "refused: the request came from another site ("+site+")", http.StatusForbidden)
		return
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		if err != nil || !strings.EqualFold(u.Host, r.Host) { // this page's own address, its port too
			http.Error(w, "refused: the request came from "+strconv.Quote(o), http.StatusForbidden)
			return
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "refused: the form could not be read", http.StatusBadRequest)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("token")), []byte(sv.token)) != 1 {
		http.Error(w, "refused: the request does not carry this page's token (reload the page and try again)", http.StatusForbidden)
		return
	}
	id := r.PostForm.Get("session")
	list, err := recorder.Sessions(sv.store)
	if err != nil {
		http.Error(w, "the record could not be read: "+err.Error(), http.StatusInternalServerError)
		return
	}
	found := false
	for _, ss := range list {
		found = found || ss.ID == id
	}
	if !found {
		http.Error(w, "no recorded session has the id "+strconv.Quote(id), http.StatusNotFound)
		return
	}
	switch r.PostForm.Get("action") {
	case "pause":
		reason := strings.TrimSpace(r.PostForm.Get("reason"))
		if reason == "" {
			reason = "paused on the page"
		}
		err = recorder.Pause(sv.store, id, reason, sv.now())
	case "resume":
		_, err = recorder.Resume(sv.store, id, sv.now())
	default:
		http.Error(w, "action must be pause or resume", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, "not done: "+err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/session?id="+url.QueryEscape(id), http.StatusSeeOther)
}
