// SPDX-License-Identifier: Apache-2.0

// Package scope checks a recorded session against an approved scope: every host the session's tool calls named, and
// every MCP tool they called, must be one the scope allows, inside its validity window. The scope is the JSON document
// Argus exports (AC-F59): canonical JSON (RFC 8785) with a sha256 digest over everything but the digest itself.
//
// It reads only what the record keeps: hosts named in tool inputs (internal/recorder/hosts.go) and tool names. A clean
// check shows that no tool call named a target outside the scope; it does not show that no other connection was made.
package scope

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// Anchor is where the scope's record was anchored, as the scope says; this package does not verify it.
type Anchor struct {
	Chain    string `json:"chain"`
	Tx       string `json:"tx"`
	RecordID string `json:"record_id"`
}

// Scope is a loaded scope.
type Scope struct {
	ID             string
	Version        string
	Digest         string // as the scope carries it, normalised to sha256:<hex>; empty when it has none
	DigestVerified bool   // the digest matched the content
	Anchor         *Anchor
	From, To       time.Time // zero when not set
	Sessions       []string
	Agent          string

	exact          map[string]bool
	suffixes       []string
	nets           []*net.IPNet
	mcpServers     []string
	mcpTools       map[string]bool
	portsOrSchemes bool
	denied         int
}

type doc struct {
	ScopeID   string          `json:"scope_id"`
	Version   json.RawMessage `json:"version"`
	Digest    string          `json:"digest"`
	Anchor    *Anchor         `json:"anchor"`
	ValidFrom string          `json:"valid_from"`
	ValidTo   string          `json:"valid_to"`
	Subject   struct {
		Sessions []string `json:"sessions"`
		Agent    string   `json:"agent"`
	} `json:"subject"`
	Environments []struct {
		Name    string            `json:"name"`
		Hosts   []string          `json:"hosts"`
		CIDRs   []string          `json:"cidrs"`
		Ports   []json.RawMessage `json:"ports"`
		Schemes []string          `json:"schemes"`
	} `json:"environments"`
	MCP *struct {
		Servers []string `json:"servers"`
		Tools   []string `json:"tools"`
	} `json:"mcp"`
	DeniedActions []json.RawMessage `json:"denied_actions"`
}

var reDigest = regexp.MustCompile(`^(sha256:)?([0-9a-f]{64})$`)

// Load reads a scope. A scope whose digest does not match its content is refused; one with no digest loads, with
// DigestVerified false.
func Load(raw []byte) (Scope, error) {
	c, err := Canonical(raw)
	if err != nil {
		return Scope{}, fmt.Errorf("scope: %v", err)
	}
	var d doc
	if err := json.Unmarshal(c, &d); err != nil {
		return Scope{}, fmt.Errorf("scope: not the scope format: %v", err)
	}
	if strings.TrimSpace(d.ScopeID) == "" {
		return Scope{}, errors.New("scope: no scope_id")
	}
	sc := Scope{ID: d.ScopeID, Version: strings.Trim(string(d.Version), `"`), Anchor: d.Anchor,
		Sessions: d.Subject.Sessions, Agent: d.Subject.Agent, exact: map[string]bool{}, mcpTools: map[string]bool{},
		denied: len(d.DeniedActions)}
	if d.Digest != "" {
		m := reDigest.FindStringSubmatch(strings.ToLower(strings.TrimSpace(d.Digest)))
		if m == nil {
			return Scope{}, fmt.Errorf("scope: the digest %q is not sha256:<64 hex>", d.Digest)
		}
		want, err := Digest(raw)
		if err != nil {
			return Scope{}, fmt.Errorf("scope: %v", err)
		}
		if got := "sha256:" + m[2]; got != want {
			return Scope{}, fmt.Errorf("scope: the digest %s does not match its content (%s): the scope was changed or written another way", got, want)
		}
		sc.Digest, sc.DigestVerified = want, true
	}
	for name, v := range map[string]string{"valid_from": d.ValidFrom, "valid_to": d.ValidTo} {
		if v == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return Scope{}, fmt.Errorf("scope: %s %q is not an RFC 3339 time", name, v)
		}
		if name == "valid_from" {
			sc.From = t
		} else {
			sc.To = t
		}
	}
	for _, env := range d.Environments {
		for _, h := range env.Hosts {
			h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
			if rule, ok := strings.CutPrefix(h, "suffix:"); ok {
				if !strings.HasPrefix(rule, ".") || len(rule) < 2 {
					return Scope{}, fmt.Errorf("scope: the rule %q must name a suffix that starts with a dot (suffix:.example.org)", h)
				}
				sc.suffixes = append(sc.suffixes, rule)
				continue
			}
			if h == "" || strings.ContainsAny(h, "*/ ") {
				return Scope{}, fmt.Errorf("scope: %q is not a host name (a wildcard is written suffix:.example.org)", h)
			}
			sc.exact[h] = true
		}
		for _, c := range env.CIDRs {
			_, n, err := net.ParseCIDR(strings.TrimSpace(c))
			if err != nil {
				return Scope{}, fmt.Errorf("scope: %q is not a CIDR block", c)
			}
			sc.nets = append(sc.nets, n)
		}
		if len(env.Ports) > 0 || len(env.Schemes) > 0 {
			sc.portsOrSchemes = true
		}
	}
	if d.MCP != nil {
		sc.mcpServers = d.MCP.Servers
		for _, t := range d.MCP.Tools {
			sc.mcpTools[t] = true
		}
	}
	return sc, nil
}

// Violation is one target outside the scope. Sequence is the tool call's entry in the session record (-1 for the
// subject, which is the whole session's).
type Violation struct {
	Sequence int64  `json:"sequence"`
	Tool     string `json:"tool,omitempty"`
	Kind     string `json:"kind"` // host | mcp | time | subject
	Target   string `json:"target"`
	Reason   string `json:"reason"`
	Refused  bool   `json:"refused,omitempty"` // the call was refused before it ran (still a target the agent named)
}

// Result is a session's check.
type Result struct {
	Calls      int         `json:"calls"`
	Violations []Violation `json:"violations"`
	NotChecked []string    `json:"not_checked"`
}

var reRange = regexp.MustCompile(`^[0-9.*,/-]+$`)

// Check compares the session's tool calls with the scope. A damaged record never reads as clean (talos, #213 F6): each
// line of the file that is not an entry (unreadable, its 1-based line numbers), each collection_gap the recorder wrote,
// each missing sequence number and each repeated one is a "record" violation, since a call could hide in any of them.
func Check(sc Scope, session string, es []record.Entry, unreadable []int) Result {
	res := Result{Violations: []Violation{}, NotChecked: sc.notChecked()}
	if len(sc.Sessions) > 0 && !contains(sc.Sessions, session) {
		res.Violations = append(res.Violations, Violation{Sequence: -1, Kind: "subject", Target: session,
			Reason: "the scope's subject does not name this session"})
	}
	for _, n := range unreadable {
		res.Violations = append(res.Violations, Violation{Sequence: -1, Kind: "record", Target: fmt.Sprintf("line %d", n),
			Reason: "a line of the session file that is not a record entry"})
	}
	var next int64 // the sequence number the next entry should have
	for _, e := range es {
		switch {
		case e.Sequence > next:
			target := fmt.Sprintf("sequence %d", next)
			if e.Sequence-1 > next {
				target = fmt.Sprintf("sequence %d-%d", next, e.Sequence-1)
			}
			res.Violations = append(res.Violations, Violation{Sequence: next, Kind: "record", Target: target,
				Reason: "missing from the record"})
		case e.Sequence < next:
			res.Violations = append(res.Violations, Violation{Sequence: e.Sequence, Kind: "record",
				Target: fmt.Sprintf("sequence %d", e.Sequence), Reason: "appears more than once, or out of order"})
		}
		if e.Sequence+1 > next {
			next = e.Sequence + 1
		}
		if e.Kind == record.KindCollectionGap {
			target := e.Summary
			if r := []rune(target); len(r) > 160 {
				target = string(r[:160]) + "…"
			}
			res.Violations = append(res.Violations, Violation{Sequence: e.Sequence, Kind: "record", Target: target,
				Reason: "the recorder says it could not record everything here"})
		}
		if e.Kind != record.KindToolCall {
			continue
		}
		res.Calls++
		refused := strings.HasPrefix(e.Summary, "refused")
		add := func(kind, target, reason string) {
			res.Violations = append(res.Violations, Violation{Sequence: e.Sequence, Tool: e.ToolName, Kind: kind,
				Target: target, Reason: reason, Refused: refused})
		}
		if !sc.From.IsZero() && e.TSAgent.Before(sc.From) || !sc.To.IsZero() && e.TSAgent.After(sc.To) {
			add("time", e.TSAgent.UTC().Format(time.RFC3339), "outside the scope's validity window")
		}
		for _, h := range e.Hosts {
			if ok, why := sc.allowsHost(h); !ok {
				add("host", h, why)
			}
		}
		if strings.HasPrefix(e.ToolName, "mcp__") && !sc.allowsMCP(e.ToolName) {
			add("mcp", e.ToolName, "MCP tool not in the scope")
		}
	}
	return res
}

func (sc Scope) allowsHost(h string) (bool, string) {
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	if sc.exact[h] {
		return true, ""
	}
	for _, s := range sc.suffixes {
		if strings.HasSuffix(h, s) && len(h) > len(s) {
			return true, ""
		}
	}
	if ip := net.ParseIP(h); ip != nil {
		for _, n := range sc.nets {
			if n.Contains(ip) {
				return true, ""
			}
		}
		return false, "not in the scope"
	}
	if _, tn, err := net.ParseCIDR(h); err == nil {
		tOnes, tBits := tn.Mask.Size()
		for _, n := range sc.nets {
			ones, bits := n.Mask.Size()
			if bits == tBits && ones <= tOnes && n.Contains(tn.IP) {
				return true, ""
			}
		}
		return false, "a block not inside an allowed one"
	}
	if reRange.MatchString(h) {
		lo, hi, ok := rangeBounds(h)
		if !ok {
			return false, "an address range that cannot be read, so it cannot be shown inside the scope"
		}
		for _, n := range sc.nets {
			if n.Contains(lo) && n.Contains(hi) {
				return true, ""
			}
		}
		return false, "an address range not wholly inside one allowed block"
	}
	return false, "not in the scope"
}

// rangeBounds reads an IPv4 address range as nmap writes one (10.0.0.1-20, 10.0.0.1,2,3, 10.0.*.1, 10.0.0.-): four
// octets, each a comma list of N, N-M, N-, -M, - or *. It returns the lowest and the highest address the range names.
// Every address it names lies between them, so the range is inside a CIDR block exactly when both ends are (talos, #213
// nit). A form it cannot read (a /prefix after a range, IPv6, five octets, a number over 255) gives ok false.
func rangeBounds(s string) (lo, hi net.IP, ok bool) {
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return nil, nil, false
	}
	var l, h [4]byte
	for i, p := range parts {
		min, max := 256, -1
		for _, item := range strings.Split(p, ",") {
			a, b, ok := octetItem(item)
			if !ok {
				return nil, nil, false
			}
			if a < min {
				min = a
			}
			if b > max {
				max = b
			}
		}
		l[i], h[i] = byte(min), byte(max)
	}
	return net.IPv4(l[0], l[1], l[2], l[3]), net.IPv4(h[0], h[1], h[2], h[3]), true
}

// octetItem reads one item of an octet list: N, N-M, N-, -M, - or *, each number 0-255, N <= M.
func octetItem(s string) (lo, hi int, ok bool) {
	if s == "*" || s == "-" {
		return 0, 255, true
	}
	a, b, isRange := strings.Cut(s, "-")
	if !isRange {
		n, ok := octetNumber(a)
		return n, n, ok
	}
	lo, hi = 0, 255
	if a != "" {
		if lo, ok = octetNumber(a); !ok {
			return 0, 0, false
		}
	}
	if b != "" {
		if hi, ok = octetNumber(b); !ok {
			return 0, 0, false
		}
	}
	return lo, hi, lo <= hi
}

func octetNumber(s string) (int, bool) {
	if len(s) == 0 || len(s) > 3 {
		return 0, false
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, n <= 255
}

func (sc Scope) allowsMCP(tool string) bool {
	if sc.mcpTools[tool] {
		return true
	}
	for _, s := range sc.mcpServers {
		if s != "" && strings.HasPrefix(tool, "mcp__"+s+"__") {
			return true
		}
	}
	return false
}

func (sc Scope) notChecked() []string {
	out := []string{}
	if !sc.DigestVerified {
		out = append(out, "digest: the scope carries none, so its content is not verified")
	}
	if sc.Anchor != nil {
		out = append(out, fmt.Sprintf("anchor (chain %s, tx %s, record %s): not verified here", sc.Anchor.Chain, sc.Anchor.Tx, sc.Anchor.RecordID))
	}
	if sc.portsOrSchemes {
		out = append(out, "ports and schemes: the record keeps hosts only")
	}
	if sc.denied > 0 {
		out = append(out, fmt.Sprintf("denied action classes (%d): not read by this version", sc.denied))
	}
	if sc.Agent != "" && len(sc.Sessions) == 0 {
		out = append(out, "subject agent "+sc.Agent+": the record does not name the agent")
	}
	out = append(out, "connections: the record shows the hosts tool calls named, not the connections made")
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
