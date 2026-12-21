// SPDX-License-Identifier: Apache-2.0

package scope

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// RFC 8785: no whitespace, keys in UTF-16 code-unit order (U+1F600's surrogates sort before U+FB33, though its code
// point is larger), only " \ and control characters escaped, integers as written.
func TestCanonicalJCS(t *testing.T) {
	in := `{"b": 1, "a": "<\u20ac>", "\ufb33": 2, "\ud83d\ude00": 3, "c": [true, null, -7, "tab\there\u0001"]}`
	got, err := Canonical([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\"a\":\"<\u20ac>\",\"b\":1,\"c\":[true,null,-7,\"tab\\there\\u0001\"],\"\U0001F600\":3,\"\ufb33\":2}"
	if string(got) != want {
		t.Errorf("canonical\n got %s\nwant %s", got, want)
	}
	if _, err := Canonical([]byte(`{"x": 1.5}`)); err == nil {
		t.Error("a non-integer number is refused, not written in some other form")
	}
	if _, err := Canonical([]byte(`{"x": 1, "x": 2}`)); err == nil {
		t.Error("a duplicate key is refused")
	}
}

const sessID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

func scopeJSON(t *testing.T, digest bool) []byte {
	t.Helper()
	doc := map[string]any{
		"scope_id": "sc-1", "version": 3,
		"anchor":     map[string]any{"chain": "base", "tx": "0xabc", "record_id": "r-1"},
		"valid_from": "2026-12-01T00:00:00Z", "valid_to": "2026-12-31T00:00:00Z",
		"subject": map[string]any{"sessions": []string{sessID}},
		"environments": []any{
			map[string]any{"name": "dev", "hosts": []string{"api.dev.example.org", "suffix:.dev.example.net"},
				"cidrs": []string{"10.20.0.0/16"}, "ports": []int{443}, "schemes": []string{"https"}},
			map[string]any{"name": "prod", "hosts": []string{"app.example.org"}},
		},
		"mcp": map[string]any{"servers": []string{"onedroid"}, "tools": []string{"mcp__argus__author_list_runs"}},
	}
	raw, _ := json.Marshal(doc)
	if digest {
		d, err := Digest(raw)
		if err != nil {
			t.Fatal(err)
		}
		doc["digest"] = d
		raw, _ = json.Marshal(doc)
	}
	return raw
}

func call(seq int64, tool string, at time.Time, hosts ...string) record.Entry {
	return record.Entry{Agent: "claude-code", SessionID: sessID, Kind: record.KindToolCall, ToolName: tool,
		Summary: tool + ": x", Sequence: seq, TSAgent: at, Hosts: hosts}
}

// start is a session's first entry, sequence 0.
func start(at time.Time) record.Entry {
	return record.Entry{Agent: "claude-code", SessionID: sessID, Kind: record.KindSessionStart, Summary: "s", Sequence: 0, TSAgent: at}
}

func TestLoadVerifiesTheDigest(t *testing.T) {
	sc, err := Load(scopeJSON(t, true))
	if err != nil || !sc.DigestVerified || !strings.HasPrefix(sc.Digest, "sha256:") {
		t.Fatalf("load: %v %+v", err, sc)
	}
	sc, err = Load(scopeJSON(t, false))
	if err != nil || sc.DigestVerified {
		t.Fatalf("no digest: not verified, still readable: %v %+v", err, sc)
	}
	bad := strings.Replace(string(scopeJSON(t, true)), "app.example.org", "evil.example.org", 1)
	if _, err := Load([]byte(bad)); err == nil || !strings.Contains(err.Error(), "digest") {
		t.Fatalf("a changed scope is refused on its digest: %v", err)
	}
}

// talos's #213 nit: an nmap range or list wholly inside one allowed block is in scope; one that leaves it, spans two
// blocks, or cannot be read is out.
func TestRangesInsideOneBlock(t *testing.T) {
	raw := []byte(`{"scope_id":"s","version":1,"environments":[{"cidrs":["10.0.0.0/24","192.168.1.0/24"]}]}`)
	sc, err := Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	for h, want := range map[string]bool{
		"192.168.1.1-254":  true,
		"10.0.0.1,2,3":     true,
		"10.0.0.*":         true,
		"10.0.0.-":         true,
		"10.0.0.200-":      true,
		"10.0.0.-9,250":    true,
		"10.0.0-1.1":       false, // 10.0.1.1 is outside 10.0.0.0/24
		"10.0.0.1,2,3.4":   false, // five octets
		"192.168.1-2.1":    false,
		"10.0.0.1-300":     false, // over 255
		"10.0.0.20-1":      false, // backwards
		"10.0.0.1-20/24":   false, // a prefix after a range is not read
		"10.0.0.1,":        false, // empty item
		"10.0.0.1-192.168": false, // not four octets
	} {
		if got, why := sc.allowsHost(h); got != want {
			t.Errorf("%s: allowed %v (%s), want %v", h, got, why, want)
		}
	}
	// One range across both blocks is out: neither block holds both ends.
	wide, _ := Load([]byte(`{"scope_id":"s","version":1,"environments":[{"cidrs":["10.0.0.0/25","10.0.0.128/25"]}]}`))
	if ok, _ := wide.allowsHost("10.0.0.1-200"); ok {
		t.Error("a range split across two blocks is not shown inside one")
	}
}

func TestCheckFindsEachOutOfScopeTarget(t *testing.T) {
	sc, err := Load(scopeJSON(t, true))
	if err != nil {
		t.Fatal(err)
	}
	in := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	es := []record.Entry{
		{Agent: "claude-code", SessionID: sessID, Kind: record.KindSessionStart, Summary: "s", Sequence: 0, TSAgent: in},
		call(1, "Bash", in, "api.dev.example.org"),                                       // exact
		call(2, "Bash", in, "db.dev.example.net"),                                        // suffix rule
		call(3, "Bash", in, "dev.example.net"),                                           // the suffix rule needs the dot: out
		call(4, "Bash", in, "10.20.3.4", "10.20.128.0/24"),                               // inside the CIDR, and a block inside it
		call(5, "Bash", in, "10.21.0.1", "10.0.0.0/8"),                                   // outside, and a block wider than the allowed one
		call(6, "Bash", in, "10.20.0.1-20", "10.21.0.1-20"),                              // a range inside the CIDR, one outside
		call(7, "mcp__onedroid__engram_search", in),                                      // server prefix
		call(8, "mcp__argus__author_list_runs", in),                                      // exact tool
		call(9, "mcp__argus__author_delete_scenario", in),                                // out
		call(10, "Bash", time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC), "app.example.org"), // after valid_to
		call(11, "Read", in),                                                             // names nothing
	}
	res := Check(sc, sessID, es, nil)
	type v struct {
		seq          int64
		kind, target string
	}
	var got []v
	for _, x := range res.Violations {
		got = append(got, v{x.Sequence, x.Kind, x.Target})
	}
	want := []v{{3, "host", "dev.example.net"}, {5, "host", "10.21.0.1"}, {5, "host", "10.0.0.0/8"},
		{6, "host", "10.21.0.1-20"}, {9, "mcp", "mcp__argus__author_delete_scenario"}, {10, "time", "2027-01-02T00:00:00Z"}}
	if len(got) != len(want) {
		t.Fatalf("violations %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("violation %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	if res.Calls != 11 {
		t.Errorf("calls %d", res.Calls)
	}
	joined := strings.Join(res.NotChecked, " | ")
	for _, s := range []string{"ports and schemes", "anchor"} {
		if !strings.Contains(joined, s) {
			t.Errorf("not-checked notes %q lack %q", joined, s)
		}
	}
}

func TestCheckSubjectAndNoMCPList(t *testing.T) {
	raw := []byte(`{"scope_id":"s","version":1,"subject":{"sessions":["other"]},"environments":[{"name":"dev","hosts":["a.example.org"]}]}`)
	sc, err := Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	res := Check(sc, sessID, []record.Entry{start(at), call(1, "mcp__onedroid__engram_search", at), call(2, "Bash", at, "a.example.org")}, nil)
	if len(res.Violations) != 2 || res.Violations[0].Kind != "subject" || res.Violations[0].Sequence != -1 ||
		res.Violations[1].Kind != "mcp" || res.Violations[1].Sequence != 1 {
		t.Fatalf("violations %+v", res.Violations)
	}
}

// RFC 8785 and I-JSON refuse invalid UTF-8 and lone surrogates; the JSON decoder would turn both into U+FFFD, so two
// different documents would share one digest (talos, #213 F7).
func TestCanonicalRefusesBadUnicode(t *testing.T) {
	for _, raw := range []string{"{\"a\":\"\xff\"}", `{"a":"\ud800"}`, `{"a":"\udc00"}`, `{"a":"\ud800x"}`, `{"\udbff":1}`} {
		if _, err := Canonical([]byte(raw)); err == nil {
			t.Errorf("accepted %q", raw)
		}
		if _, err := Digest([]byte(raw)); err == nil {
			t.Errorf("digest of %q", raw)
		}
	}
	for _, raw := range []string{`{"a":"\ud83d\ude00"}`, `{"a":"\\ud800"}`, `{"a":"\ufffd"}`} {
		if _, err := Canonical([]byte(raw)); err != nil {
			t.Errorf("refused %q: %v", raw, err)
		}
	}
}

// An IPv6 block the agent named is allowed only inside an allowed block (talos, #213 F8, with #212's v6 prefix).
func TestCheckIPv6Blocks(t *testing.T) {
	sc, err := Load([]byte(`{"scope_id":"s","version":1,"environments":[{"name":"dev","cidrs":["2001:db8::/48"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	res := Check(sc, sessID, []record.Entry{start(at), call(1, "Bash", at, "2001:db8::/32", "2001:db8:0:1::/64", "2001:db8::5")}, nil)
	if len(res.Violations) != 1 || res.Violations[0].Target != "2001:db8::/32" {
		t.Fatalf("violations %+v", res.Violations)
	}
}

// A damaged record never reads as clean: a collection gap the recorder wrote, a sequence hole, a repeated sequence and
// an unreadable line are each a "record" violation (talos, #213 F6).
func TestCheckRecordDamage(t *testing.T) {
	sc, err := Load([]byte(`{"scope_id":"s","version":1,"environments":[{"name":"dev","hosts":["a.example.org"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	es := []record.Entry{
		{Agent: "claude-code", SessionID: sessID, Kind: record.KindSessionStart, Summary: "s", Sequence: 0, TSAgent: at},
		call(1, "Bash", at, "a.example.org"),
		{Agent: "claude-code", SessionID: sessID, Kind: record.KindCollectionGap, Summary: "hooks were not running for a while", Sequence: 2, TSAgent: at},
		{Agent: "claude-code", SessionID: sessID, Kind: record.KindSessionEnd, Summary: "e", Sequence: 4, TSAgent: at},
		{Agent: "claude-code", SessionID: sessID, Kind: record.KindTranscript, Summary: "t", Sequence: 4, TSAgent: at},
	}
	res := Check(sc, sessID, es, []int{7})
	var got []string
	for _, v := range res.Violations {
		if v.Kind != "record" {
			t.Errorf("not a record violation: %+v", v)
		}
		got = append(got, fmt.Sprintf("%d %s", v.Sequence, v.Target))
	}
	want := []string{"-1 line 7", "2 hooks were not running for a while", "3 sequence 3", "4 sequence 4"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("violations\n got %q\nwant %q", got, want)
	}
}

func TestLoadRefusesABadScope(t *testing.T) {
	for _, raw := range []string{
		`not json`,
		`{"scope_id":"s","version":1,"environments":[{"hosts":["suffix:example.org"]}]}`, // a suffix rule starts with a dot
		`{"scope_id":"s","version":1,"environments":[{"cidrs":["10.0.0.0/33"]}]}`,
		`{"scope_id":"s","version":1,"valid_from":"yesterday"}`,
		`{"version":1}`,
	} {
		if _, err := Load([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
