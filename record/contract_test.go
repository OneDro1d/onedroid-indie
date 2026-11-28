package record

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func goodEntry() Entry {
	return Entry{
		Agent: "claude-code", AgentVersion: "2.1.197", SessionID: "s-1",
		Kind: KindToolCall, ToolName: "Bash", Summary: "ran a command",
		Sequence: 3, TSAgent: time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC),
	}
}

func goodManifest() Manifest {
	return Manifest{
		EvidenceRef: "6f1c1a2e-6c7b-4b5e-9f4e-0d6e1c2b3a4f", Kind: EvidencePrompt,
		TotalSize: 10, SHA256Whole: strings.Repeat("a", 64),
		Chunks: []string{strings.Repeat("b", 64)},
	}
}

// LOCAL rules: shape, kind enum, per-kind required fields, summary length.
func TestValidateEntry(t *testing.T) {
	if err := ValidateEntry(goodEntry()); err != nil {
		t.Fatalf("good entry rejected: %v", err)
	}
	bad := map[string]func(*Entry){
		"no agent":            func(e *Entry) { e.Agent = "" },
		"no session":          func(e *Entry) { e.SessionID = "" },
		"unknown kind":        func(e *Entry) { e.Kind = "launch_missiles" },
		"tool kind no tool":   func(e *Entry) { e.ToolName = "" },
		"summary too long":    func(e *Entry) { e.Summary = strings.Repeat("é", 513) },
		"negative sequence":   func(e *Entry) { e.Sequence = -1 },
		"no agent timestamp":  func(e *Entry) { e.TSAgent = time.Time{} },
		"bad correlation":     func(e *Entry) { e.Correlation = "guessed" },
		"bad evidence ref":    func(e *Entry) { e.EvidenceRef = "../../etc/passwd" },
		"control in summary":  func(e *Entry) { e.Summary = "a\x00b" },
		"too many hosts":      func(e *Entry) { e.Hosts = make([]string, 65) },
		"agent name too long": func(e *Entry) { e.Agent = strings.Repeat("a", 65) },
	}
	for name, mut := range bad {
		t.Run(name, func(t *testing.T) {
			e := goodEntry()
			mut(&e)
			if err := ValidateEntry(e); !errors.Is(err, ErrInvalid) {
				t.Fatalf("got %v, want ErrInvalid", err)
			}
		})
	}
	// Non-tool kinds don't need a tool name; summary of exactly 512 characters is fine.
	e := goodEntry()
	e.Kind, e.ToolName, e.Summary = KindPrompt, "", strings.Repeat("é", 512)
	if err := ValidateEntry(e); err != nil {
		t.Fatalf("prompt entry rejected: %v", err)
	}
}

// The agent field is an open list: any well-formed name is accepted.
// Every text field the record store keeps must be text the database can hold: a NUL byte or
// invalid UTF-8 is refused here, at the edge, instead of failing the whole batch in Postgres
// (found by the live Claude Code test, 2026-10-05).
func TestValidateEntry_TextTheDatabaseCanHold(t *testing.T) {
	for name, mutate := range map[string]func(*Entry){
		"session_id NUL":        func(e *Entry) { e.SessionID = "s\x00" },
		"agent_version NUL":     func(e *Entry) { e.AgentVersion = "2.1\x00" },
		"prompt_id bad UTF-8":   func(e *Entry) { e.PromptID = "p\xff" },
		"tool_use_id NUL":       func(e *Entry) { e.ToolUseID = "toolu_\x00" },
		"agent_instance_id NUL": func(e *Entry) { e.AgentInstanceID = "a\x00" },
		"tool_name bad UTF-8":   func(e *Entry) { e.ToolName = "Bash\xc3" },
		"host NUL":              func(e *Entry) { e.Hosts = []string{"example.org\x00"} },
	} {
		e := goodEntry()
		mutate(&e)
		if err := ValidateEntry(e); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestValidateEntry_AgentIsOpenList(t *testing.T) {
	for _, a := range []string{"claude-code", "codex", "some-future-agent_2"} {
		e := goodEntry()
		e.Agent = a
		if err := ValidateEntry(e); err != nil {
			t.Errorf("%s: %v", a, err)
		}
	}
}

func TestValidateManifest(t *testing.T) {
	if err := ValidateManifest(goodManifest()); err != nil {
		t.Fatalf("good manifest rejected: %v", err)
	}
	bad := map[string]func(*Manifest){
		"no ref":          func(m *Manifest) { m.EvidenceRef = "" },
		"unknown kind":    func(m *Manifest) { m.Kind = "photo" },
		"short hash":      func(m *Manifest) { m.SHA256Whole = "abc" },
		"upper-case hash": func(m *Manifest) { m.Chunks = []string{strings.Repeat("B", 64)} },
		"negative size":   func(m *Manifest) { m.TotalSize = -1 },
		"no chunks":       func(m *Manifest) { m.Chunks = nil; m.TotalSize = 10 },
		"span past end":   func(m *Manifest) { m.ScrubbedSpans = []Span{{Offset: 8, Length: 5, Reason: "agent-credential"}} },
		"span no reason":  func(m *Manifest) { m.ScrubbedSpans = []Span{{Offset: 0, Length: 2}} },
		"bad disk hash":   func(m *Manifest) { m.SHA256Disk = "zz" },
		"too many chunks": func(m *Manifest) { m.Chunks = make([]string, MaxChunksPerManifest+1) },
	}
	for name, mut := range bad {
		t.Run(name, func(t *testing.T) {
			m := goodManifest()
			mut(&m)
			if err := ValidateManifest(m); !errors.Is(err, ErrInvalid) {
				t.Fatalf("got %v, want ErrInvalid", err)
			}
		})
	}
	// An empty object has no chunks and size 0.
	m := goodManifest()
	m.TotalSize, m.Chunks = 0, nil
	if err := ValidateManifest(m); err != nil {
		t.Fatalf("empty object rejected: %v", err)
	}
}

func TestValidateBatch(t *testing.T) {
	m := goodManifest()
	e := goodEntry()
	e.EvidenceRef = m.EvidenceRef
	b := Batch{BatchID: "0b8e8f1a-1c2d-4e5f-8a9b-0c1d2e3f4a5b", Entries: []Entry{e}, Manifests: []Manifest{m}}
	if err := ValidateBatch(b); err != nil {
		t.Fatalf("good batch rejected: %v", err)
	}

	t.Run("evidence ref with no manifest in the batch", func(t *testing.T) {
		b2 := b
		b2.Manifests = nil
		if err := ValidateBatch(b2); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("bad batch id", func(t *testing.T) {
		b2 := b
		b2.BatchID = "x"
		if err := ValidateBatch(b2); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("too many entries", func(t *testing.T) {
		b2 := b
		b2.Entries = make([]Entry, MaxEntriesPerBatch+1)
		for i := range b2.Entries {
			b2.Entries[i] = goodEntry()
			b2.Entries[i].Sequence = int64(i)
		}
		if err := ValidateBatch(b2); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("duplicate key inside one batch", func(t *testing.T) {
		b2 := b
		b2.Entries = []Entry{e, e}
		if err := ValidateBatch(b2); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("empty batch is a heartbeat", func(t *testing.T) {
		b2 := Batch{BatchID: b.BatchID}
		if err := ValidateBatch(b2); err != nil {
			t.Fatalf("heartbeat-only batch rejected: %v", err)
		}
	})
}

// The identity fields exist on the wire type but the recorder credential's binding overwrites them; the helper does
// exactly that and nothing else.
func TestBindIdentity(t *testing.T) {
	e := goodEntry()
	e.HubID, e.UserEmail, e.MachineID = "attacker-hub", "eve@example.com", "other-machine"
	id := Identity{HubID: "hub-1", OrgID: "org-1", UserID: "u-1", UserEmail: "a@example.com", MachineID: "m-1"}
	got := BindIdentity(e, id)
	if got.HubID != "hub-1" || got.OrgID != "org-1" || got.UserID != "u-1" ||
		got.UserEmail != "a@example.com" || got.MachineID != "m-1" {
		t.Fatalf("identity not overwritten: %+v", got)
	}
	got.HubID, got.OrgID, got.UserID, got.UserEmail, got.MachineID = e.HubID, e.OrgID, e.UserID, e.UserEmail, e.MachineID
	if got.Summary != e.Summary || got.Sequence != e.Sequence || got.Kind != e.Kind {
		t.Fatal("BindIdentity changed non-identity fields")
	}
}
