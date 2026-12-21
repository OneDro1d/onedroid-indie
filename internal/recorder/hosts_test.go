// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"reflect"
	"testing"
)

func bashInput(cmd string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"command": cmd, "description": "x"})
	return b
}

// The hosts a tool input names: URLs in any tool's input, and, in a Bash command, the bare hosts and IPs that curl,
// wget, ssh, nc, nmap and dig are pointed at (a scope check reads them: a call to `curl evil.example` names a host as
// surely as `curl https://evil.example`).
func TestHostsInBareArguments(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want []string
	}{
		{"url, as before", "curl -s https://api.example.org/x", []string{"api.example.org"}},
		{"curl bare host with a path", "curl -s evil.example.com/path", []string{"evil.example.com"}},
		{"curl options with values are not hosts", "curl -o out.json -H 'Accept: x' -d '{\"a\":1}' api.example.org:8080/v1", []string{"api.example.org"}},
		{"curl proxy is a host", "curl --proxy proxy.example.com:3128 site.example.org", []string{"proxy.example.com", "site.example.org"}},
		{"curl --url value", "curl --url site.example.org --max-time 5", []string{"site.example.org"}},
		{"wget", "wget -q -O - files.example.net", []string{"files.example.net"}},
		{"ssh user at ip, key file and remote command are not hosts", "ssh -i key.pem -p 2222 deploy@10.1.2.3 uptime", []string{"10.1.2.3"}},
		{"ssh jump host", "ssh -J jump.example.com host.internal", []string{"jump.example.com", "host.internal"}},
		{"nc", "nc -zv db.example.com 5432", []string{"db.example.com"}},
		{"nc ipv6", "nc -6 2001:db8::1 22", []string{"2001:db8::1"}},
		{"nmap targets, output file is not one", "nmap -p 1-1000 -oN scan.txt 10.0.0.0/24 scanme.example.org", []string{"10.0.0.0/24", "scanme.example.org"}},
		{"nmap address range kept as written", "nmap -sS 10.0.0.1-20", []string{"10.0.0.1-20"}},
		{"redirect target is not a host", "curl site.example.org > out.txt 2>/dev/null", []string{"site.example.org"}},
		{"ssh url form", "ssh ssh://ops@bastion.example.net:2222", []string{"bastion.example.net"}},
		{"dig server and name, type is not a host", "dig @1.1.1.1 example.com MX", []string{"1.1.1.1", "example.com"}},
		{"wrappers before the command", "sudo timeout 5 curl x.example.org", []string{"x.example.org"}},
		{"full path to the command", "/usr/bin/curl site.example.org", []string{"site.example.org"}},
		{"only in command position", "cd /tmp && curl a.example.org; echo curl b.example.org | grep c.example.org", []string{"a.example.org"}},
		{"a shell variable names no host", "curl \"$HOST/path\"", nil},
		{"user and password in a URL are not the host", "curl https://user:pw@secret.example.org/", []string{"secret.example.org"}},
		{"other commands name no bare host", "cat notes.md", nil},
		{"duplicates once, lower-cased, no trailing dot", "curl API.Example.org. ; curl https://api.example.org", []string{"api.example.org"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := hostsIn("Bash", bashInput(c.cmd))
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%q: hosts %q, want %q", c.cmd, got, c.want)
			}
		})
	}
}

// Other tools keep the URL rule only: a file path that happens to end in a command name names no host.
func TestHostsInOtherToolsURLsOnly(t *testing.T) {
	in, _ := json.Marshal(map[string]any{"url": "https://docs.example.org/a", "prompt": "curl other.example.org"})
	if got := hostsIn("WebFetch", in); !reflect.DeepEqual(got, []string{"docs.example.org"}) {
		t.Errorf("WebFetch hosts %q", got)
	}
	in, _ = json.Marshal(map[string]any{"file_path": "/home/u/bin/curl"})
	if got := hostsIn("Read", in); got != nil {
		t.Errorf("Read hosts %q", got)
	}
}

// The hook records the bare host on the tool call's entry.
func TestHookRecordsBareHost(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	answer(t, s, "SessionStart", map[string]any{"source": "startup"})
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_h",
		"tool_input": map[string]any{"command": "curl -s evil.example.com"}})
	es := entries(t, s, sess)
	if len(es) != 2 || !reflect.DeepEqual(es[1].Hosts, []string{"evil.example.com"}) {
		t.Fatalf("entries %+v", es)
	}
}
