// SPDX-License-Identifier: Apache-2.0

package claimrecord

// auditor.go — the auditor's part on its own: one turn end's claims
// block as a claims-snapshot folder with no witness yet, the hand-over point to a witness (the witness service of
// SPEC.md section 14 adds its files the one way a published folder may change). Build (bundle.go) writes the same
// auditor side and adds the witnesses; both use buildAuditorSide, so the two cannot drift.

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// FormatAuditorPart is the format the auditor part is written in: 0.6, the format of section 14's hand-over.
const FormatAuditorPart = "claims-snapshot/0.6"

// auditorSide is what the auditor's part puts in a folder, with or without witnesses.
type auditorSide struct {
	sources []map[string]any
	sig     json.RawMessage // the auditor's signatures.json entry
	allowed string          // the auditor's allowed_signers line
	sess    map[string]any  // the grading.sessions entry
	pub     ed25519.PublicKey
	notes   []string
}

// buildAuditorSide writes page.txt, the sources, audit.jsonl.sig and (when chosen) the session record into files.
func buildAuditorSide(in Input, audit []row, files map[string][]byte) auditorSide {
	var side auditorSide
	side.pub = in.Auditor.Key.Public().(ed25519.PublicKey)

	// page.txt: the claims' text, one per line (the audited text is the agent's claims; the kit keeps the block, not the reply)
	var page bytes.Buffer
	for _, r := range audit {
		page.WriteString(strings.ReplaceAll(r.str("text"), "\n", " ") + "\n")
	}
	files["page.txt"] = page.Bytes()

	// sources: file copies, then outputs
	n := 0
	for _, f := range in.Files {
		n++
		s := map[string]any{"n": n, "url": nil, "path": f.Path, "role": "file", "file": nil, "sha256": nil}
		switch {
		case f.Missing:
			why := f.Reason
			if why == "" {
				why = "not found in the developer's folder when the bundle was made"
			}
			s["copy"], s["note"] = "none", why
			side.notes = append(side.notes, fmt.Sprintf("%s: not read (%s): its file pointers cannot be checked", f.Path, why))
		case f.HashOnly != "":
			s["copy"], s["sha256"], s["note"] = "hash-only", f.SHA256, f.HashOnly
			side.notes = append(side.notes, fmt.Sprintf("%s: hash only (%s)", f.Path, f.HashOnly))
		default:
			rel := "sources/files/" + f.rel()
			files[rel] = f.Data
			s["copy"], s["file"], s["sha256"] = "text", rel, hexSHA(f.Data)
			s["taken_from"] = "the developer's working tree when the bundle was made"
		}
		if in.Commit != "" {
			s["repo"] = map[string]any{"commit": in.Commit, "path": f.rel()}
		}
		side.sources = append(side.sources, s)
	}
	for _, o := range in.Outputs {
		n++
		h := hexSHA(o.Data)
		rel := "sources/outputs/" + h + ".txt"
		files[rel] = o.Data
		side.sources = append(side.sources, map[string]any{"n": n, "url": nil, "role": "output", "file": rel, "sha256": h, "copy": "text",
			"note": "an output the developer handed in; a command or test pointer names its sha256"})
	}
	if side.sources == nil {
		side.sources = []map[string]any{}
	}

	// the auditor's signature over the format's line, by the machine's enrolled key
	aLine := SignedLine("auditor", "audit.jsonl", in.BlockSHA, "")
	files["audit.jsonl.sig"] = SignSSH(in.Auditor.Key, Namespace, []byte(aLine))
	side.sig, _ = json.Marshal(map[string]any{"role": "auditor", "file": "audit.jsonl", "sha256": in.BlockSHA, "line": aLine,
		"signer":    map[string]any{"name": in.Auditor.Identity, "key_id": Fingerprint(side.pub), "kind": "ssh-ed25519"},
		"signed_at": ts(in.Now), "signature": "audit.jsonl.sig", "commit": nil})
	side.allowed = AllowedSignersLine(in.Auditor.Identity, side.pub)

	// the session record, by hash; the prefix itself only when the developer chose it
	side.sess = map[string]any{"role": "auditor", "recorder": in.Record.Recorder, "session_id": in.SessionID, "machine_id": in.Auditor.MachineID,
		"record_sha256": hexSHA(in.Record.Prefix), "record_upto_sequence": in.Sequence, "complete": in.Record.Gaps == 0,
		"gaps": in.Record.Gaps, "held_by": in.Auditor.Identity, "available": "on request"}
	if in.Record.Include {
		rel := "sessions/" + safeName(in.SessionID) + ".jsonl"
		files[rel] = in.Record.Prefix
		side.sess["file"], side.sess["available"] = rel, "in this folder"
	}
	return side
}

// CheckRecordPointers refuses a {"record": "<session>#<sequence>"} pointer that names another session or an entry the
// recorded prefix does not hold: a pointer the folder's record hash cannot back is a guess (SPEC.md section 12).
func CheckRecordPointers(block []byte, session string, prefix []byte) error {
	rows, err := parseRows(block)
	if err != nil {
		return err
	}
	have := map[int64]bool{}
	for _, l := range bytes.Split(prefix, []byte("\n")) {
		var e struct {
			Sequence *int64 `json:"sequence"`
		}
		if json.Unmarshal(bytes.TrimSpace(l), &e) == nil && e.Sequence != nil {
			have[*e.Sequence] = true
		}
	}
	var bad []string
	for _, r := range rows {
		var ev []pointer
		if v, ok := r["evidence"]; ok {
			json.Unmarshal(v, &ev)
		}
		for _, p := range ev {
			if p.Record == "" {
				continue
			}
			i := strings.LastIndexByte(p.Record, '#')
			seq, err := strconv.ParseInt(p.Record[i+1:], 10, 64)
			switch {
			case i <= 0 || err != nil:
				bad = append(bad, fmt.Sprintf("%s: record pointer %q is not <session>#<sequence>", r.str("id"), p.Record))
			case p.Record[:i] != session:
				bad = append(bad, fmt.Sprintf("%s: record pointer %q names another session than %s", r.str("id"), p.Record, session))
			case !have[seq]:
				bad = append(bad, fmt.Sprintf("%s: record pointer %q names no entry of the recorded session up to this turn end", r.str("id"), p.Record))
			}
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("%d record pointer(s) the session record does not back: refused\n  %s", len(bad), strings.Join(bad, "\n  "))
	}
	return nil
}

// BuildAuditorPart makes the auditor's part of one turn end's claims as a folder with no witness: audit.jsonl (the
// block byte for byte, VR-I10), its signature by the machine's key, page.txt, the sources, the session entry by
// record hash, signatures.json, allowed_signers, anchors.json and the manifest. No claims.jsonl and no score: those
// come from a primary witness.
func BuildAuditorPart(in Input) (Result, error) {
	var res Result
	if hexSHA(in.Block) != in.BlockSHA {
		return res, errors.New("the stored block no longer matches the sha256 recorded with it: refused")
	}
	if len(in.BlockProblems) > 0 {
		return res, fmt.Errorf("the block has %d problem(s) the format check names (onedroid claims shows them): refused:\n  %s",
			len(in.BlockProblems), strings.Join(in.BlockProblems, "\n  "))
	}
	audit, err := parseRows(in.Block)
	if err != nil || len(audit) == 0 {
		return res, fmt.Errorf("the block's rows do not read as JSON lines: %v", err)
	}
	if !witnessIdentityOK(in.Auditor.Identity) {
		return res, errors.New("the auditor identity is the allowed_signers principal: no spaces or commas (an email address or a hyphenated name)")
	}
	if err := CheckRecordPointers(in.Block, in.SessionID, in.Record.Prefix); err != nil {
		return res, err
	}
	files := map[string][]byte{"audit.jsonl": in.Block}
	side := buildAuditorSide(in, audit, files)
	res.Notes = append(res.Notes, side.notes...)
	sj, _ := json.MarshalIndent([]json.RawMessage{side.sig}, "", " ")
	files["signatures.json"] = append(sj, '\n')
	files["allowed_signers"] = []byte(side.allowed)
	files["anchors.json"] = []byte("[]\n")

	checkable := 0 // as score counts it: not marked checkable false, not a promise (no verdict yet, so none withdrawn)
	for _, r := range audit {
		c := true
		if v, ok := r["checkable"]; ok {
			json.Unmarshal(v, &c)
		}
		if c && r.str("kind") != "promise" {
			checkable++
		}
	}
	agent := strings.TrimSpace(in.Auditor.Agent + " " + in.Auditor.AgentVersion)
	m := Manifest{
		Format: FormatAuditorPart,
		Subject: map[string]any{"title": fmt.Sprintf("Claims of agent session %s at turn end #%d", in.SessionID, in.Sequence),
			"url": nil, "publisher": in.Auditor.Identity, "parts": []string{}, "session_id": in.SessionID, "turn_end": in.Sequence},
		TakenAt: ts(in.TurnEnd),
		Pages: []map[string]any{{"file": "page.txt", "sha256": hexSHA(files["page.txt"]), "lines": len(audit),
			"note": "the claims' text as the agent wrote it in its claims block (audit.jsonl), one per line; the kit keeps the block, not the whole reply"}},
		Sources: side.sources,
		Grading: map[string]any{
			"kind": "pre-witness", "profile": Profile, // SPEC 3 (0.6): the auditor's part alone, no primary named yet
			"auditor": map[string]any{"name": "agent", "model": agent, "signer": in.Auditor.Identity + " <" + Fingerprint(side.pub) + ">",
				"file": "audit.jsonl", "sha256": in.BlockSHA,
				"note": "the agent that did the work wrote this block at its turn end; signed by the machine's enrolled key, the human named stands behind it"},
			"witnesses": []any{},
			"sessions":  []map[string]any{side.sess},
			"gates":     []any{},
			"rounds":    []any{},
		},
		Counts:      map[string]any{"claims": len(audit), "checkable": checkable},
		BundledWith: in.Record.Recorder,
	}
	m.Files = contentHashes(files)
	mj, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return res, err
	}
	files["manifest.json"] = append(mj, '\n')
	res.Files, res.Manifest = files, m
	res.Notes = append(res.Notes, untestableNotes(in)...)
	return res, nil
}
