// SPDX-License-Identifier: Apache-2.0

// Package record holds the agent record's wire types and their LOCAL validation rules: one record
// line is one Entry, keyed by (session_id, sequence), and an Entry's evidence is described by a
// Manifest.
//
// It is a rewrite of the earlier PWW session recorder's contract package and stays
// byte-compatible with it on the wire. This
// module owns it: PWW's scenario-test suite imports it. Two additive changes are made here, and both are
// accepted by nothing older:
//   - the kinds pause, resume, subagent_start, subagent_stop and permission_denied;
//   - Manifest.Stored: false marks a hash-only manifest (the default stores the hash, not the
//     payload), which may have no chunks. A manifest without the field validates as before.
//
// ValidateEntryMax is a local-file helper, not a wire change: the wire's summary bound stays at
// MaxSummaryRunes, and ValidateEntry and ValidateBatch apply it.
//
// Standard library only: it is compiled into the kit's binary.
package record

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrInvalid = errors.New("invalid agent record")

// dbText: text Postgres can store — valid UTF-8 and no NUL byte. Anything else fails the whole
// batch in the database, every time it is retried.
func dbText(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

type Kind string

const (
	KindSessionStart     Kind = "session_start"
	KindPrompt           Kind = "prompt"
	KindModelRequest     Kind = "model_request"
	KindModelResponse    Kind = "model_response"
	KindToolCall         Kind = "tool_call"
	KindToolResult       Kind = "tool_result"
	KindToolFailure      Kind = "tool_failure"
	KindAssistantMessage Kind = "assistant_message"
	KindConfigChange     Kind = "config_change"
	KindSessionEnd       Kind = "session_end"
	KindTranscript       Kind = "transcript"
	KindCollectionGap    Kind = "collection_gap"

	// Added by this module (not in the recorder's contract at f94f4759).
	KindPause            Kind = "pause"
	KindResume           Kind = "resume"
	KindSubagentStart    Kind = "subagent_start"
	KindSubagentStop     Kind = "subagent_stop"
	KindPermissionDenied Kind = "permission_denied"

	// KindWitness (B14) is a turn end's word on the claim witness: checked=<n> with its counts, or not_checked with
	// reason=<why>. It stays in the local record: a plane built on v0.1.0 does not know the kind, so sync leaves it out
	// (LocalOnly).
	KindWitness Kind = "witness"
)

// LocalOnly says whether entries of a kind stay on the machine: sync never sends them to a plane.
func LocalOnly(k Kind) bool { return k == KindWitness }

// SessionUnattributed is the session a recorder files model traffic under when the request names
// none and no hook has named one yet (e.g. Claude Code's start-up calls).
const SessionUnattributed = "unattributed"

type EvidenceKind string

const (
	EvidencePrompt        EvidenceKind = "prompt"
	EvidenceToolInput     EvidenceKind = "tool_input"
	EvidenceToolOutput    EvidenceKind = "tool_output"
	EvidenceModelRequest  EvidenceKind = "model_request"
	EvidenceModelResponse EvidenceKind = "model_response"
	EvidenceTranscript    EvidenceKind = "transcript"
	EvidenceHookPayload   EvidenceKind = "hook_payload"
)

const (
	MaxEntriesPerBatch   = 500
	MaxManifestsPerBatch = 500
	MaxChunksPerManifest = 16384

	// Chunk and object bounds. The recorder's content-defined chunker
	// (internal/agentrecord/cdc, Default) cuts every chunk but the last at MinChunkBytes or more
	// and never above MaxChunkBytes; the largest object it records is a 256 MiB transcript.
	MinChunkBytes    = 16 << 10
	MaxChunkBytes    = 256 << 10
	MaxEvidenceBytes = 256 << 20
)

type Entry struct {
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
	Kind            Kind      `json:"kind"`
	ToolName        string    `json:"tool_name,omitempty"`
	Summary         string    `json:"summary"`
	EvidenceRef     string    `json:"evidence_ref,omitempty"`
	Sequence        int64     `json:"sequence"`
	TSAgent         time.Time `json:"ts_agent"`
	Hosts           []string  `json:"hosts,omitempty"`
	Correlation     string    `json:"correlation,omitempty"` // exact (default) | inferred
}

type Span struct {
	Offset int64  `json:"offset"`
	Length int64  `json:"length"`
	Reason string `json:"reason"`
}

type Manifest struct {
	EvidenceRef   string       `json:"evidence_ref"`
	Kind          EvidenceKind `json:"kind"`
	TotalSize     int64        `json:"total_size"`
	SHA256Whole   string       `json:"sha256_whole"`
	SHA256Disk    string       `json:"sha256_disk,omitempty"`
	Chunks        []string     `json:"chunks"`
	ScrubbedSpans []Span       `json:"scrubbed_spans,omitempty"`
	// Stored is nil (absent on the wire) for a manifest whose content was kept in chunks, as in
	// the recorder's contract. A pointer to false marks a hash-only manifest: the content was
	// hashed and measured, never kept, so it may have no chunks and SHA256Whole is required.
	Stored *bool `json:"stored,omitempty"`
}

// HashOnly reports whether m describes content that was hashed and never kept.
func (m Manifest) HashOnly() bool { return m.Stored != nil && !*m.Stored }

type Heartbeat struct {
	RecorderVersion   string `json:"recorder_version"`
	Platform          string `json:"platform,omitempty"`
	SpoolBacklog      int64  `json:"spool_backlog"`
	OldestUndelivered int64  `json:"oldest_undelivered_seconds"`
}

type Batch struct {
	BatchID   string     `json:"batch_id"`
	Heartbeat Heartbeat  `json:"heartbeat"`
	Entries   []Entry    `json:"entries"`
	Manifests []Manifest `json:"manifests"`
	Usage     []UsageRow `json:"usage,omitempty"` // usage.go: omitted when empty, so older planes see the same batch
}

type Identity struct {
	HubID, OrgID, UserID, UserEmail, MachineID string
}

var (
	reUUID   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	reSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

var kinds = map[Kind]bool{
	KindSessionStart: true, KindPrompt: true, KindModelRequest: true, KindModelResponse: true,
	KindToolCall: true, KindToolResult: true, KindToolFailure: true, KindAssistantMessage: true,
	KindConfigChange: true, KindSessionEnd: true, KindTranscript: true, KindCollectionGap: true,
	KindPause: true, KindResume: true, KindSubagentStart: true, KindSubagentStop: true,
	KindPermissionDenied: true, KindWitness: true,
}

var toolKinds = map[Kind]bool{KindToolCall: true, KindToolResult: true, KindToolFailure: true}

var evidenceKinds = map[EvidenceKind]bool{
	EvidencePrompt: true, EvidenceToolInput: true, EvidenceToolOutput: true,
	EvidenceModelRequest: true, EvidenceModelResponse: true, EvidenceTranscript: true,
	EvidenceHookPayload: true,
}

// MaxSummaryRunes is the longest summary the wire takes.
const MaxSummaryRunes = 512

const (
	maxSummaryRunes = MaxSummaryRunes
	maxIDLen        = 256
	maxHosts        = 64
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

// ValidateEntry applies the per-entry LOCAL rules. Identity fields are not checked here: the
// recorder credential's binding overwrites them from the credential binding (BindIdentity) before anything else reads them.
func ValidateEntry(e Entry) error { return ValidateEntryMax(e, maxSummaryRunes) }

// ValidateEntryMax is ValidateEntry with a longer summary allowed, for a local record file that keeps whole
// texts (the recorder's "full" text mode). The wire rule, what a plane takes, stays maxSummaryRunes: use
// ValidateEntry for anything that is sent.
func ValidateEntryMax(e Entry, maxSummary int) error {
	if !reName.MatchString(e.Agent) {
		return invalid("agent must be a short name")
	}
	if len(e.AgentVersion) > 64 {
		return invalid("agent_version too long")
	}
	if e.SessionID == "" || len(e.SessionID) > maxIDLen {
		return invalid("session_id required, at most %d bytes", maxIDLen)
	}
	for name, v := range map[string]string{"agent_version": e.AgentVersion, "session_id": e.SessionID,
		"agent_instance_id": e.AgentInstanceID, "prompt_id": e.PromptID, "tool_use_id": e.ToolUseID,
		"tool_name": e.ToolName} {
		if len(v) > maxIDLen {
			return invalid("%s too long", name)
		}
		if !dbText(v) {
			return invalid("%s must be UTF-8 text without NUL", name)
		}
	}
	if !kinds[e.Kind] {
		return invalid("unknown kind")
	}
	if toolKinds[e.Kind] && e.ToolName == "" {
		return invalid("tool_name required for %s", e.Kind)
	}
	if len(e.ToolName) > 128 {
		return invalid("tool_name too long")
	}
	if !utf8.ValidString(e.Summary) || utf8.RuneCountInString(e.Summary) > maxSummary {
		return invalid("summary must be valid UTF-8, at most %d characters", maxSummary)
	}
	for _, r := range e.Summary {
		if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f {
			return invalid("summary contains a control character")
		}
	}
	if e.EvidenceRef != "" && !reUUID.MatchString(e.EvidenceRef) {
		return invalid("evidence_ref must be a UUID")
	}
	if e.Sequence < 0 {
		return invalid("sequence must be >= 0")
	}
	if e.TSAgent.IsZero() {
		return invalid("ts_agent required")
	}
	if len(e.Hosts) > maxHosts {
		return invalid("at most %d hosts", maxHosts)
	}
	for _, h := range e.Hosts {
		if h == "" || len(h) > 253 || !dbText(h) {
			return invalid("bad host")
		}
	}
	if e.Correlation != "" && e.Correlation != "exact" && e.Correlation != "inferred" {
		return invalid("correlation must be exact or inferred")
	}
	return nil
}

// ValidateManifest applies the per-manifest LOCAL rules.
func ValidateManifest(m Manifest) error {
	if !reUUID.MatchString(m.EvidenceRef) {
		return invalid("evidence_ref must be a UUID")
	}
	if !evidenceKinds[m.Kind] {
		return invalid("unknown evidence kind")
	}
	if m.TotalSize < 0 {
		return invalid("total_size must be >= 0")
	}
	if !reSHA256.MatchString(m.SHA256Whole) {
		return invalid("sha256_whole must be lower-case hex sha256")
	}
	if m.SHA256Disk != "" && !reSHA256.MatchString(m.SHA256Disk) {
		return invalid("sha256_disk must be lower-case hex sha256")
	}
	if len(m.Chunks) > MaxChunksPerManifest {
		return invalid("too many chunks")
	}
	if m.HashOnly() {
		// Hash-only: nothing was kept, so there is nothing for chunks or spans to describe.
		if len(m.Chunks) > 0 {
			return invalid("hash-only manifest lists chunks")
		}
		if len(m.ScrubbedSpans) > 0 {
			return invalid("hash-only manifest lists scrubbed spans")
		}
		if m.TotalSize > MaxEvidenceBytes {
			return invalid("evidence object larger than any recorded object")
		}
		return nil
	}
	if m.TotalSize > 0 && len(m.Chunks) == 0 {
		return invalid("non-empty object needs chunks")
	}
	// total_size must be one the listed chunks can actually make up, so a read can never be made
	// to assemble more than the object claims.
	if m.TotalSize > MaxEvidenceBytes {
		return invalid("evidence object larger than any recorded object")
	}
	if m.TotalSize > int64(len(m.Chunks))*MaxChunkBytes {
		return invalid("total_size larger than its chunks can carry")
	}
	if int64(len(m.Chunks)) > m.TotalSize/MinChunkBytes+1 {
		return invalid("more chunks than total_size can hold")
	}
	for _, c := range m.Chunks {
		if !reSHA256.MatchString(c) {
			return invalid("chunk id must be lower-case hex sha256")
		}
	}
	for _, sp := range m.ScrubbedSpans {
		if sp.Offset < 0 || sp.Length <= 0 || sp.Offset+sp.Length > m.TotalSize {
			return invalid("scrubbed span outside the object")
		}
		if sp.Reason == "" || len(sp.Reason) > 64 {
			return invalid("scrubbed span needs a short reason")
		}
	}
	return nil
}

// ValidateBatch applies every entry and manifest rule plus the cross-item ones: sizes, unique
// keys inside the batch, and every evidence_ref backed by a manifest in the same batch.
func ValidateBatch(b Batch) error {
	if !reUUID.MatchString(b.BatchID) {
		return invalid("batch_id must be a UUID")
	}
	if len(b.Entries) > MaxEntriesPerBatch || len(b.Manifests) > MaxManifestsPerBatch {
		return invalid("batch too large")
	}
	refs := make(map[string]bool, len(b.Manifests))
	for _, m := range b.Manifests {
		if err := ValidateManifest(m); err != nil {
			return err
		}
		refs[m.EvidenceRef] = true
	}
	type key struct {
		session string
		seq     int64
	}
	seen := make(map[key]bool, len(b.Entries))
	for _, e := range b.Entries {
		if err := ValidateEntry(e); err != nil {
			return err
		}
		k := key{e.SessionID, e.Sequence}
		if seen[k] {
			return invalid("duplicate (session_id, sequence) in batch")
		}
		seen[k] = true
		if e.EvidenceRef != "" && !refs[e.EvidenceRef] {
			return invalid("evidence_ref without a manifest in the batch")
		}
	}
	return validateUsageRows(b.Usage)
}

// BindIdentity overwrites the identity fields from the recorder credential's binding:
// nothing the machine says about who it is survives.
func BindIdentity(e Entry, id Identity) Entry {
	e.HubID, e.OrgID, e.UserID, e.UserEmail, e.MachineID = id.HubID, id.OrgID, id.UserID, id.UserEmail, id.MachineID
	return e
}
