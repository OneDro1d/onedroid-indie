// SPDX-License-Identifier: Apache-2.0

package record

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The kinds this module adds are valid entries.
func TestAddedKindsValidate(t *testing.T) {
	for _, k := range []Kind{KindPause, KindResume, KindSubagentStart, KindSubagentStop, KindPermissionDenied} {
		e := Entry{Agent: "claude-code", SessionID: "s1", Kind: k, Summary: "x", TSAgent: time.Now()}
		if k == KindPermissionDenied {
			e.ToolName = "Bash" // not a tool kind: allowed, not required
		}
		if err := ValidateEntry(e); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
}

func hashOnly(size int64) Manifest {
	f := false
	return Manifest{EvidenceRef: "0d1f6c1e-6f1a-4c55-9b7e-2f4a8f3c9d10", Kind: EvidencePrompt, TotalSize: size,
		SHA256Whole: strings.Repeat("a", 64), Stored: &f}
}

// A hash-only manifest (stored:false) needs no chunks, and still needs its hash.
func TestHashOnlyManifest(t *testing.T) {
	if err := ValidateManifest(hashOnly(4096)); err != nil {
		t.Fatalf("hash-only with no chunks: %v", err)
	}
	m := hashOnly(4096)
	m.SHA256Whole = ""
	if ValidateManifest(m) == nil {
		t.Fatal("hash-only without sha256_whole accepted")
	}
	m = hashOnly(4096)
	m.Chunks = []string{strings.Repeat("b", 64)}
	if ValidateManifest(m) == nil {
		t.Fatal("hash-only listing chunks accepted")
	}
	m = hashOnly(MaxEvidenceBytes + 1)
	if ValidateManifest(m) == nil {
		t.Fatal("hash-only larger than any recorded object accepted")
	}
}

// A manifest without the stored field validates exactly as the recorder's contract does: content
// with no chunks is still refused, and stored:true behaves the same.
func TestStoredAbsentUnchanged(t *testing.T) {
	m := Manifest{EvidenceRef: "0d1f6c1e-6f1a-4c55-9b7e-2f4a8f3c9d10", Kind: EvidencePrompt, TotalSize: 10,
		SHA256Whole: strings.Repeat("a", 64)}
	if err := ValidateManifest(m); err == nil || !strings.Contains(err.Error(), "non-empty object needs chunks") {
		t.Fatalf("absent stored, no chunks: %v", err)
	}
	tr := true
	m.Stored = &tr
	if err := ValidateManifest(m); err == nil || !strings.Contains(err.Error(), "non-empty object needs chunks") {
		t.Fatalf("stored:true, no chunks: %v", err)
	}
	b, _ := json.Marshal(Manifest{EvidenceRef: m.EvidenceRef, Kind: m.Kind, SHA256Whole: m.SHA256Whole})
	if bytes.Contains(b, []byte("stored")) {
		t.Fatalf("absent stored was written: %s", b)
	}
}

// origEntry is the entry type of the earlier PWW session recorder's contract package, field for
// field and tag for tag. record.Entry must marshal to the same bytes.
type origEntry struct {
	HubID           string    `json:"hub_id,omitempty"`
	OrgID           string    `json:"org_id,omitempty"`
	UserID          string    `json:"user_id,omitempty"`
	UserEmail       string    `json:"user_email,omitempty"`
	MachineID       string    `json:"machine_id,omitempty"`
	Agent           string    `json:"agent"`
	AgentVersion    string    `json:"agent_version,omitempty"`
	SessionID       string    `json:"session_id"`
	AgentInstanceID string    `json:"agent_instance_id,omitempty"`
	PromptID        string    `json:"prompt_id,omitempty"`
	ToolUseID       string    `json:"tool_use_id,omitempty"`
	Kind            string    `json:"kind"`
	ToolName        string    `json:"tool_name,omitempty"`
	Summary         string    `json:"summary"`
	EvidenceRef     string    `json:"evidence_ref,omitempty"`
	Sequence        int64     `json:"sequence"`
	TSAgent         time.Time `json:"ts_agent"`
	Hosts           []string  `json:"hosts,omitempty"`
	Correlation     string    `json:"correlation,omitempty"`
}

// origManifest is contract.Manifest at f94f4759 (Span is identical in both).
type origManifest struct {
	EvidenceRef   string   `json:"evidence_ref"`
	Kind          string   `json:"kind"`
	TotalSize     int64    `json:"total_size"`
	SHA256Whole   string   `json:"sha256_whole"`
	SHA256Disk    string   `json:"sha256_disk,omitempty"`
	Chunks        []string `json:"chunks"`
	ScrubbedSpans []Span   `json:"scrubbed_spans,omitempty"`
}

func toOrig(e Entry) origEntry {
	return origEntry{e.HubID, e.OrgID, e.UserID, e.UserEmail, e.MachineID, e.Agent, e.AgentVersion,
		e.SessionID, e.AgentInstanceID, e.PromptID, e.ToolUseID, string(e.Kind), e.ToolName, e.Summary,
		e.EvidenceRef, e.Sequence, e.TSAgent, e.Hosts, e.Correlation}
}

// Wire parity: five entries of different shapes marshal to the same bytes as the recorder's
// struct, and decode back from those bytes unchanged.
func TestWireParity(t *testing.T) {
	ts := time.Date(2026, 11, 10, 9, 30, 0, 123456789, time.UTC)
	samples := []Entry{
		{Agent: "claude-code", SessionID: "s1", Kind: KindSessionStart, Summary: "", TSAgent: ts},
		{Agent: "claude-code", AgentVersion: "2.1.300", SessionID: "s1", PromptID: "p1", Kind: KindPrompt,
			Summary: "fix the failing test", EvidenceRef: "0d1f6c1e-6f1a-4c55-9b7e-2f4a8f3c9d10", Sequence: 1, TSAgent: ts},
		{Agent: "claude-code", SessionID: "s1", ToolUseID: "toolu_01", Kind: KindToolCall, ToolName: "Bash",
			Summary: "curl https://example.org/x", Sequence: 2, TSAgent: ts, Hosts: []string{"example.org"}, Correlation: "exact"},
		{HubID: "h", OrgID: "o", UserID: "u", UserEmail: "dev@example.org", MachineID: "m", Agent: "codex",
			SessionID: "s2", AgentInstanceID: "i", Kind: KindToolResult, ToolName: "shell", Summary: "ok\n\tdone",
			Sequence: 7, TSAgent: ts, Correlation: "inferred"},
		{Agent: "claude-code", SessionID: "s1", Kind: KindCollectionGap, Summary: "1 event(s) could not be recorded",
			Sequence: 9, TSAgent: ts},
	}
	for i, e := range samples {
		got, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := json.Marshal(toOrig(e))
		if !bytes.Equal(got, want) {
			t.Fatalf("entry %d\n got: %s\nwant: %s", i, got, want)
		}
		var back Entry
		if err := json.Unmarshal(want, &back); err != nil || !bytes.Equal(mustJSON(back), want) {
			t.Fatalf("entry %d does not round-trip: %v", i, err)
		}
		t.Logf("entry %d: %s", i, got)
	}
	m := Manifest{EvidenceRef: "0d1f6c1e-6f1a-4c55-9b7e-2f4a8f3c9d10", Kind: EvidenceToolOutput, TotalSize: 20,
		SHA256Whole: strings.Repeat("c", 64), Chunks: []string{strings.Repeat("d", 64)},
		ScrubbedSpans: []Span{{Offset: 2, Length: 4, Reason: "agent-credential"}}}
	got, _ := json.Marshal(m)
	want, _ := json.Marshal(origManifest{m.EvidenceRef, string(m.Kind), m.TotalSize, m.SHA256Whole, m.SHA256Disk, m.Chunks, m.ScrubbedSpans})
	if !bytes.Equal(got, want) {
		t.Fatalf("manifest\n got: %s\nwant: %s", got, want)
	}
	t.Logf("manifest: %s", got)
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
