// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/internal/valorline"
)

func valorMsg(subject, id, ticket, model string, in, out int64) string {
	return subject + "\n\n" + valorline.Line{ID: id, Ticket: ticket, Model: model, Tokens: transcript.Tokens{Input: in, Output: out}}.String()
}

// inDir runs fn with dir as the working directory.
func inDir(t *testing.T, dir string, fn func()) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	fn()
}

// reportWorld: two repositories with Valor lines in their commits, and a recorded session with a
// transcript under the isolated Claude home.
func reportWorld(t *testing.T) (w *world, a, b string) {
	w = newWorld(t)
	t.Setenv("VALOR_HOME", filepath.Join(w.base, "valorhome"))
	a, b = w.repo("alpha"), w.repo("beta")
	w.commit(a, valorMsg("alpha first", "L1", "CAT-1", "claude-opus-5-5", 1e6, 0))
	w.commit(a, valorMsg("alpha second", "L2", "CAT-1", "claude-opus-5-5:fast", 0, 1e6))
	w.commit(b, valorMsg("beta first", "L3", "CAT-2", "claude-opus-5-5", 2e6, 0))

	sid := "aaaaaaaa-0000-0000-0000-000000000001"
	st := recorder.Store{Dir: recorder.Home()}
	p, _ := json.Marshal(map[string]any{"session_id": sid, "hook_event_name": "SessionStart", "source": "startup"})
	recorder.Hook(st, "SessionStart", bytes.NewReader(p), time.Date(2026, 11, 1, 23, 0, 0, 0, time.UTC))
	msg := func(id, at string, in int64) string {
		l, _ := json.Marshal(map[string]any{"type": "assistant", "sessionId": sid, "timestamp": at,
			"message": map[string]any{"id": id, "model": "claude-opus-5-5", "usage": map[string]any{"input_tokens": in, "output_tokens": 0}}})
		return string(l)
	}
	dir := filepath.Join(w.projects, "-proj")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, sid+".jsonl"), []byte(msg("m1", "2026-11-01T23:30:00Z", 1e6)+"\n"+msg("m2", "2026-11-02T00:10:00Z", 2e6)+"\n"), 0o644)
	return w, a, b
}

func TestReportByCommit(t *testing.T) {
	w, a, _ := reportWorld(t)
	inDir(t, a, func() {
		code, out, errs := call("report", "--by", "commit")
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errs)
		}
		for _, want := range []string{"alpha first", "alpha second", "$40.00", "$4.00", "Total:"} {
			if !strings.Contains(out, want) {
				t.Errorf("lacks %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "beta first") {
			t.Errorf("the report runs in this repository only:\n%s", out)
		}
	})
	_ = w
}

func TestReportByRepoWithSeveralRepos(t *testing.T) {
	w, a, b := reportWorld(t)
	inDir(t, a, func() {
		code, out, errs := call("report", "--by", "repo", "--repo", a, "--repo", b)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errs)
		}
		if !strings.Contains(out, "alpha") || !strings.Contains(out, "beta") || !strings.Contains(out, "$44.00") || !strings.Contains(out, "$8.00") {
			t.Errorf("by repo:\n%s", out)
		}
		code, js, _ := call("report", "--by", "repo", "--repo", b, "--json")
		var got struct {
			By     string `json:"by"`
			Groups []struct {
				Name string  `json:"name"`
				USD  float64 `json:"usd_list_price"`
			} `json:"groups"`
		}
		if err := json.Unmarshal([]byte(js), &got); code != 0 || err != nil || got.By != "repo" || len(got.Groups) != 1 || got.Groups[0].USD != 8 || !strings.HasSuffix(got.Groups[0].Name, "beta") {
			t.Errorf("--repo replaces the working directory's repository: %d %v %s", code, err, js)
		}
	})
	_ = w
}

func TestReportByDayAndSessionFromTranscripts(t *testing.T) {
	_, a, _ := reportWorld(t)
	inDir(t, a, func() {
		code, out, errs := call("report", "--by", "day")
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errs)
		}
		for _, want := range []string{"2026-11-01", "2026-11-02", "$4.00", "$8.00", "ESTIMATE"} {
			if !strings.Contains(out, want) {
				t.Errorf("by day lacks %q:\n%s", want, out)
			}
		}
		code, out, _ = call("report", "--by", "session")
		if code != 0 || !strings.Contains(out, "aaaaaaaa-0000-0000-0000-000000000001") || !strings.Contains(out, "$12.00") {
			t.Errorf("by session: %d\n%s", code, out)
		}
	})
}

func TestReportByCSVAndJSON(t *testing.T) {
	_, a, _ := reportWorld(t)
	inDir(t, a, func() {
		code, out, _ := call("report", "--by", "day", "--csv", "-")
		rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
		if code != 0 || err != nil || len(rows) != 3 || rows[0][0] != "by" || rows[1][0] != "day" || rows[1][1] != "2026-11-01" || rows[2][8] != "8.000000" || rows[1][11] != "true" {
			t.Errorf("csv %d %v:\n%s", code, err, out)
		}
		code, out, _ = call("report", "--by", "day", "--json")
		var j struct {
			By       string `json:"by"`
			Estimate bool   `json:"list_price_estimate"`
		}
		if err := json.Unmarshal([]byte(out), &j); code != 0 || err != nil || j.By != "day" || !j.Estimate {
			t.Errorf("json %d %v:\n%s", code, err, out)
		}
	})
}

// The default report is what it was: tickets and models, no grouping, no repo in its JSON.
func TestReportWithoutByIsUnchanged(t *testing.T) {
	_, a, _ := reportWorld(t)
	inDir(t, a, func() {
		code, out, _ := call("report")
		if code != 0 || !strings.Contains(out, "ticket") || !strings.Contains(out, "model") || strings.Contains(out, "ESTIMATE") {
			t.Errorf("default text: %d\n%s", code, out)
		}
		_, js, _ := call("report", "--json")
		if strings.Contains(js, `"repo"`) || strings.Contains(js, `"by"`) || !strings.Contains(js, `"by_ticket"`) {
			t.Errorf("default JSON changed:\n%s", js)
		}
	})
}

func TestReportByRefusals(t *testing.T) {
	_, a, _ := reportWorld(t)
	inDir(t, a, func() {
		for _, args := range [][]string{{"report", "--by", "week"}, {"report", "--by", "day", "--pr", "3"}, {"report", "--by", "day", "--repo", a}} {
			if code, _, errs := call(args...); code != 2 || errs == "" {
				t.Errorf("%v: exit %d, stderr %q", args, code, errs)
			}
		}
	})
}

func TestHelpNamesTheNewReportFlags(t *testing.T) {
	_, _, errs := call()
	for _, want := range []string{"--by commit|repo|day|session", "--repo PATH"} {
		if !strings.Contains(errs, want) {
			t.Errorf("onedroid help lacks %q", want)
		}
	}
}
