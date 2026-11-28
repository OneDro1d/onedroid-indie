// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
	"github.com/OneDro1d/onedroid-indie/internal/post"
	"github.com/OneDro1d/onedroid-indie/internal/post/posttest"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

func chdir(t *testing.T, dir string) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
}

// Every connection the kit itself opens is in the record, and `onedroid egress` shows it,
// with the agent's own connections in separate rows.
func TestEgressRecordsEveryGitHubCall(t *testing.T) {
	w := newWorld(t)
	vhome := filepath.Join(w.base, "vhome")
	t.Setenv("VALOR_HOME", vhome)
	a := w.repo("repo-a")
	w.git(a, "remote", "add", "origin", "git@github.com:o/r.git")
	w.git(a, "checkout", "-q", "-b", "feat/x")
	f := &posttest.Fake{}
	old := pickGitHub
	pickGitHub = func(string) (post.API, string, error) { return f, "fake", nil }
	t.Cleanup(func() { pickGitHub = old })
	chdir(t, a)

	if code, _, errs := call("post", "--pr", "7"); code != 0 {
		t.Fatalf("post: %d %s", code, errs)
	}
	if code, _, errs := call("report", "--pr", "7"); code != 0 {
		t.Fatalf("report --pr: %d %s", code, errs)
	}
	cs, err := egress.Read(vhome)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != len(f.Calls) || len(cs) == 0 {
		t.Fatalf("%d calls to GitHub, %d recorded: %v", len(f.Calls), len(cs), f.Calls)
	}
	cmds := map[string]int{}
	for i, c := range cs {
		cmds[c.Cmd]++
		if want := strings.SplitN(f.Calls[i], "?", 2)[0]; c.Method+" "+c.Path != want {
			t.Errorf("line %d: %s %s, want %s", i, c.Method, c.Path, want)
		}
		if c.Dest != "api.github.com" || c.Via != "fake" {
			t.Errorf("line %d: dest %q via %q", i, c.Dest, c.Via)
		}
	}
	if cmds["post"] == 0 || cmds["report --pr"] == 0 {
		t.Errorf("by command: %v", cmds)
	}

	// The agent's hosts, from the record, in their own rows.
	s := recorder.Store{Dir: vhome}
	now := time.Now().UTC()
	if err := s.Append("sess-1", []record.Entry{
		{Agent: "claude-code", SessionID: "sess-1", Kind: record.KindSessionStart, Summary: "start", TSAgent: now},
		{Agent: "claude-code", SessionID: "sess-1", Kind: record.KindToolCall, ToolName: "Bash", Summary: "curl", TSAgent: now, Hosts: []string{"api.payments.invalid"}},
		{Agent: "claude-code", SessionID: "sess-1", Kind: record.KindToolCall, ToolName: "WebFetch", Summary: "fetch", TSAgent: now, Hosts: []string{"api.payments.invalid", "docs.example.com"}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	code, out, errs := call("egress")
	if code != 0 {
		t.Fatalf("egress: %d %s", code, errs)
	}
	kit, agent, ok := strings.Cut(out, "The agent's connections")
	if !ok {
		t.Fatalf("no agent section:\n%s", out)
	}
	for _, want := range []string{"The kit's own connections (" + itoa(len(cs)) + ")", "api.github.com", "repos/o/r/pulls/7", "report --pr"} {
		if !strings.Contains(kit, want) {
			t.Errorf("kit section lacks %q:\n%s", want, kit)
		}
	}
	if strings.Contains(kit, "api.payments.invalid") {
		t.Errorf("the agent's host is in the kit's rows:\n%s", kit)
	}
	for _, want := range []string{"api.payments.invalid  2", "docs.example.com      1"} {
		if !strings.Contains(agent, want) {
			t.Errorf("agent section lacks %q:\n%s", want, agent)
		}
	}

	code, out, _ = call("egress", "--json")
	var j struct {
		Kit   []egress.Conn `json:"kit"`
		Agent []struct {
			Host     string `json:"host"`
			Calls    int    `json:"calls"`
			Sessions int    `json:"sessions"`
		} `json:"agent"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &j) != nil || len(j.Kit) != len(cs) || len(j.Agent) != 2 || j.Agent[0].Host != "api.payments.invalid" || j.Agent[0].Calls != 2 || j.Agent[0].Sessions != 1 {
		t.Errorf("--json: %d %s", code, out)
	}
}

func TestEgressNothingYet(t *testing.T) {
	t.Setenv("VALOR_HOME", t.TempDir())
	code, out, _ := call("egress")
	if code != 0 || !strings.Contains(out, "The kit opened no connections") || !strings.Contains(out, "built in") {
		t.Fatalf("%d\n%s", code, out)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// The recorded way out and host follow how post reaches GitHub.
func TestRecordEgressNamesTheWayOut(t *testing.T) {
	t.Setenv("GH_HOST", "")
	for _, c := range []struct {
		api       post.API
		host      string
		via, dest string
	}{
		{post.GH{}, "", "gh", "api.github.com"},
		{post.GH{}, "github.com", "gh", "api.github.com"},
		{post.GH{}, "ghe.corp.example", "gh", "ghe.corp.example"},
		{post.HTTP{}, "", "https", "api.github.com"},
		{post.HTTP{Base: "https://ghe.example/api/v3"}, "", "https", "ghe.example"},
		{&posttest.Fake{}, "", "fake", "api.github.com"},
	} {
		t.Setenv("GH_HOST", c.host)
		l, ok := recordEgress(c.api, "fake", "post", nil).(egress.Logged)
		if !ok || l.Via != c.via || l.Dest != c.dest || l.Cmd != "post" || l.Home != recorder.Home() {
			t.Errorf("%T GH_HOST=%q: %+v", c.api, c.host, l)
		}
	}
}
