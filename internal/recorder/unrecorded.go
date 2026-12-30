// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// unrecorded.go: sessions Claude Code ran and no hook recorded. A session with no record leaves no trace in the record,
// so doctor looks for it on the other side, in Claude Code's own transcripts. One line in a project's settings
// ("disableAllHooks") switches off every hook, the person's own too (seen live on 25 Dec 2026 with 2.1.358); only hooks in
// Claude Code's managed settings run then.

// unrecordedLooked is how many of the newest transcripts are looked at.
const unrecordedLooked = 40

// checkUnrecorded names the newest sessions since the install that hold a conversation and have no record.
func checkUnrecorded(s Store, settings string, add func(sev, session, text string)) {
	since := installedAt(s)
	if since.IsZero() {
		return
	}
	type file struct {
		path string
		at   time.Time
	}
	var fs []file
	paths, _ := filepath.Glob(filepath.Join(filepath.Dir(settings), "projects", "*", "*.jsonl"))
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.ModTime().After(since) {
			fs = append(fs, file{p, fi.ModTime()})
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].at.After(fs[j].at) })
	if len(fs) > unrecordedLooked {
		fs = fs[:unrecordedLooked]
	}
	for _, f := range fs {
		id := strings.TrimSuffix(filepath.Base(f.path), ".jsonl")
		if _, err := os.Stat(filepath.Join(s.sessions(), fileKey(id)+".jsonl")); err == nil {
			continue
		}
		cwd, began := sessionBegan(f.path)
		if began.IsZero() || began.Before(since) {
			continue // no conversation, or one that began before the hooks were there
		}
		if hookRan(f.path) {
			continue // recorded in another home: another machine that shares Claude Code's folder, or another VALOR_HOME
		}
		why := "The hooks did not run"
		if p := hooksOffIn(cwd); p != "" {
			why = p + " switches every hook off (disableAllHooks), yours too"
		}
		add("problem", id, fmt.Sprintf("Claude Code ran this session (%s, in %s) and nothing of it is recorded. %s", began.UTC().Format("2006-01-02 15:04 UTC"), cwd, why))
	}
}

// sessionBegan is the folder and the time of a transcript's first answer of the model; zero when it holds none.
func sessionBegan(path string) (cwd string, at time.Time) {
	f, err := os.Open(path)
	if err != nil {
		return "", at
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, 8<<20))
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		var l struct {
			Type      string    `json:"type"`
			Cwd       string    `json:"cwd"`
			Timestamp time.Time `json:"timestamp"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		if cwd == "" {
			cwd = l.Cwd
		}
		if l.Type == "assistant" && !l.Timestamp.IsZero() {
			return cwd, l.Timestamp
		}
	}
	return cwd, at
}

// hookRan says whether the transcript shows the kit's hook at a turn's end: Claude Code writes the commands it ran there.
func hookRan(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, maxTranscript))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		if !bytes.Contains(sc.Bytes(), []byte(`"stop_hook_summary"`)) {
			continue
		}
		var l struct {
			Type  string `json:"type"`
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hookInfos"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Type != "system" {
			continue
		}
		for _, h := range l.Hooks {
			if reOurs.MatchString(h.Command) {
				return true
			}
		}
	}
	return false
}

// hooksOffIn is the settings file of dir, or of a folder above it, that switches every hook off now; "" when none does.
func hooksOffIn(dir string) string {
	if !filepath.IsAbs(dir) {
		return ""
	}
	for d := dir; ; d = filepath.Dir(d) {
		for _, name := range []string{"settings.json", "settings.local.json"} {
			p := filepath.Join(d, ".claude", name)
			fi, err := os.Stat(p)
			if err != nil || !fi.Mode().IsRegular() || fi.Size() > 4<<20 {
				continue
			}
			b, err := os.ReadFile(p)
			var doc struct {
				Off bool `json:"disableAllHooks"`
			}
			if err == nil && json.Unmarshal(b, &doc) == nil && doc.Off {
				return p
			}
		}
		if d == filepath.Dir(d) {
			return ""
		}
	}
}
