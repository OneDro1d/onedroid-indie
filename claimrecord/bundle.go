// SPDX-License-Identifier: Apache-2.0

// Package claimrecord is the one record contract of the OneDroid claims process: the claims-snapshot folder,
// its merge, score, signatures and manifest, public so that the kit, an Enterprise plane and other writers share one
// implementation. It sits beside the kit's `record` package.
//
// Build writes one turn end's claims as one folder in the OneDroid Evidence format: the
// claims-snapshot layout of claims-standard SPEC.md (draft 0.5, section 12, profile "agent-work"), so
// that the format's own checker (check.py K1 to K15) checks it with no OneDroid code.
//
// One folder per task, a task being one turn end that wrote a claims block:
//
//	manifest.json        every file with its sha256, the counts and the score, who audited and who witnessed
//	audit.jsonl          the agent's claims block, byte for byte (VR-I10): its sha256 is the one the kit recorded
//	audit.jsonl.sig      the auditor's signature, by this machine's enrolled key (the pass-list key)
//	witness/<name>.jsonl the witness files of that block, with their .sig, as the witness step wrote them
//	claims.jsonl         the merge of audit.jsonl and the primary witness (check.py merge_rows)
//	page.txt             the claims' text as the agent wrote it, one per line (the kit keeps the block, not the reply)
//	sources/files/<path> copies of the files the evidence points to (file and line), unless they hold a credential
//	sources/outputs/...  outputs the developer handed in whose sha256 a command or test pointer names
//	sessions/<id>.jsonl  only with --with-record: the session record up to the turn end, whose hash the manifest names
//	signatures.json, allowed_signers, anchors.json (empty: nothing is anchored yet)
//
// The bundle never changes a part: the block, the witness files and their signatures are copied as
// they are. Build refuses rather than write a folder the checker would fail: a block with problems,
// a primary witness that is unsigned (unless allowed) or a witness signed with the auditor's key
// (VR-I11).
package claimrecord

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Format is the claims-snapshot draft the bundle writes; Profile is its evidence rule for an agent's
// claims about its own work (SPEC.md 0.5 section 12).
const (
	Format  = "claims-snapshot/0.5"
	Profile = "agent-work"
)

// WitnessPart is one witness file of the block, as the witness step wrote it.
type WitnessPart struct {
	Name string
	Raw  []byte
	Sig  []byte // nil: unsigned, a claim and not a decision (VR-I13)
}

// FileCopy is the file a {file, line} pointer names, read from the developer's folder.
type FileCopy struct {
	Path     string // as the pointer names it (the checker matches the pointer by this)
	Rel      string // where it sits in the developer's folder, slash-separated ("" = Path): an agent may name it absolutely
	Data     []byte // nil when not copied
	SHA256   string // of the file, always when it was readable
	HashOnly string // why only the hash is published ("" = copied)
	Missing  bool   // not read: not found, or refused (Reason says which)
	Reason   string // why it was not read ("" = not found in the folder)
}

// Output is a command's or test's output the developer handed in.
type Output struct {
	Data []byte
}

// Record is the session record up to the turn end.
type Record struct {
	Prefix   []byte // the record's lines up to and including the turn end's entry, as stored
	Gaps     int    // collection_gap entries in that prefix
	Recorder string // e.g. "onedroid-indie dev (380b0a7)"
	Include  bool   // publish the prefix in the folder
}

// Auditor is the agent's side: the machine's enrolled key and who stands behind it.
type Auditor struct {
	Identity     string // allowed_signers principal: the human's name or email, no spaces
	Key          ed25519.PrivateKey
	MachineID    string
	Agent        string // the agent, e.g. "claude-code"
	AgentVersion string
}

// Input is everything a bundle is made of.
type Input struct {
	SessionID      string
	Sequence       int64
	TurnEnd        time.Time
	Block          []byte
	BlockSHA       string
	BlockProblems  []string
	Witnesses      []WitnessPart
	Signatures     []json.RawMessage // the witness folder's signatures.json entries
	AllowedSigners string            // the witness folder's allowed_signers
	Primary        string            // "" = the only signed witness
	AllowUnsigned  bool
	Auditor        Auditor
	Record         Record
	Files          []FileCopy
	Outputs        []Output
	Extra          map[string][]byte // more content files (B13: sbom.spdx.json), listed in the manifest with their sha256
	Commit         string            // HEAD of the developer's folder, "" when not a git work tree
	Now            time.Time
}

// Result is the folder's files and the manifest written among them.
type Result struct {
	Files    map[string][]byte
	Manifest Manifest
	Notes    []string // what a reader should know: unsigned witnesses, hash-only copies, untestable pointers
}

// Manifest is manifest.json (SPEC.md section 3, 0.4 fields, 0.5 profile agent-work).
type Manifest struct {
	Format      string            `json:"format"`
	Subject     map[string]any    `json:"subject"`
	TakenAt     string            `json:"taken_at"`
	Locator     *LocatorJSON      `json:"evidence_locator,omitempty"` // test-run profile only (SPEC 13)
	Pages       []map[string]any  `json:"pages"`
	Sources     []map[string]any  `json:"sources"`
	Grading     map[string]any    `json:"grading"`
	Counts      map[string]any    `json:"counts"`
	Score       map[string]any    `json:"score,omitempty"`         // absent in an auditor part: a score needs a primary witness
	ClaimsSHA   string            `json:"claims_sha256,omitempty"` // absent in an auditor part: no claims.jsonl yet
	Files       map[string]string `json:"files"`
	BundledWith string            `json:"bundled_with"`
}

func hexSHA(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// Structural are the files a manifest never names by hash:
// signatures.json and allowed_signers grow with every signature, anchors.json with every anchor,
// CHECK.* is the checker's report, and the manifest's own signature lands in signatures.json AFTER the manifest is
// hashed. A manifest that named them was stale the moment the folder was signed or witnessed, and no version of it
// could be kept (a store refused the first witness added to a golden folder with two stale hashes).
var Structural = map[string]bool{"manifest.json": true, "signatures.json": true, "allowed_signers": true, "anchors.json": true,
	"CHECK.json": true, "CHECK.txt": true}

// contentHashes is the manifest's files object: every file of the folder by sha256, but the structural ones.
func contentHashes(files map[string][]byte) map[string]string {
	out := map[string]string{}
	for f, b := range files {
		if !Structural[f] {
			out[f] = hexSHA(b)
		}
	}
	return out
}

// SignedLine is the one line a signature covers (SPEC.md 3a; check.py signed_line).
func SignedLine(role, file, sha, over string) string {
	l := fmt.Sprintf("claims-snapshot/0.4 %s %s sha256:%s", role, file, sha)
	if role == "witness" {
		l += " over audit.jsonl sha256:" + over
	}
	return l
}

// ts is a time as the format writes it.
func ts(t time.Time) string { return t.UTC().Truncate(time.Second).Format("2006-01-02T15:04:05Z") }

func (f FileCopy) rel() string {
	if f.Rel != "" {
		return f.Rel
	}
	return f.Path
}

// Resolve maps a file pointer's path to its place in the developer's folder dir: a relative path as it is, an
// absolute one (agents write them) only when it lies inside dir. ok is false for anything that would leave dir.
func Resolve(dir, p string) (rel string, ok bool) {
	if filepath.IsAbs(p) {
		absDir, err := filepath.Abs(dir)
		if err != nil {
			return "", false
		}
		// dir as given and dir resolved: an agent that ran `pwd -P` names the real path of a --dir given through a
		// symlink. Being lenient here is safe: ReadInside checks the real path of every read.
		bases := []string{absDir}
		if real, err := filepath.EvalSymlinks(absDir); err == nil && real != absDir {
			bases = append(bases, real)
		}
		for _, base := range bases {
			if r, err := filepath.Rel(base, filepath.Clean(p)); err == nil && SafePath(filepath.ToSlash(r)) {
				return filepath.ToSlash(r), true
			}
		}
		// the pointer may pass through a symlink in its own folders (an absolute path through repo-link/ when --dir is
		// the real folder): resolve its parent and try again. Lenient for the same reason as above.
		if parent, err := filepath.EvalSymlinks(filepath.Dir(filepath.Clean(p))); err == nil {
			q := filepath.Join(parent, filepath.Base(p))
			for _, base := range bases {
				if r, err := filepath.Rel(base, q); err == nil && SafePath(filepath.ToSlash(r)) {
					return filepath.ToSlash(r), true
				}
			}
		}
		return "", false
	}
	return p, SafePath(p)
}

// ErrOutside is a pointer whose real path leaves the developer's folder.
var ErrOutside = errors.New("its real path leaves --dir (a symlink, or a link in its folders): never read")

// ReadInside reads rel inside dir, symlinks followed, and refuses it when the real path leaves dir or is not a
// regular file. A clean relative path is not enough: `link.txt -> /elsewhere/secret` is relative and clean, and
// reading it would put any readable file of the machine into a folder made to be handed on. The file is opened
// below dir (os.Root: a folder swapped for a link meanwhile cannot lead out), and what is checked is the open file
// itself, the one that is read.
func ReadInside(dir, rel string) ([]byte, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	r, err := filepath.Rel(root, real)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return nil, ErrOutside
	}
	in, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	betweenCheckAndOpen()
	f, err := in.OpenFile(r, os.O_RDONLY|openNoWait, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file: never read")
	}
	if n := linkCount(fi); n > 1 {
		return nil, fmt.Errorf("the file has %d hard links, and another may sit outside --dir: never read", n)
	}
	return io.ReadAll(f)
}

// betweenCheckAndOpen does nothing; a test replaces it to swap a folder at the worst moment.
var betweenCheckAndOpen = func() {}

// SafePath reports whether a pointer's path stays inside the developer's folder: relative, clean, no "..".
func SafePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || filepath.IsAbs(p) {
		return false
	}
	c := path.Clean(p)
	return c == p && c != "." && !strings.HasPrefix(c, "../") && c != ".."
}

type pointer struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Test   string `json:"test"`
	Cmd    string `json:"command"`
	OutSHA string `json:"output_sha256"`
	Record string `json:"record"`
}

// Pointers returns every evidence pointer of a block's rows.
func Pointers(block []byte) ([]pointer, error) {
	rows, err := parseRows(block)
	if err != nil {
		return nil, err
	}
	var out []pointer
	for _, r := range rows {
		var ev []pointer
		if v, ok := r["evidence"]; ok {
			json.Unmarshal(v, &ev)
		}
		out = append(out, ev...)
	}
	return out, nil
}

// FilePaths are the distinct file paths a block's pointers name, sorted.
func FilePaths(block []byte) []string {
	ps, _ := Pointers(block)
	seen := map[string]bool{}
	var out []string
	for _, p := range ps {
		if p.File != "" && !seen[p.File] {
			seen[p.File] = true
			out = append(out, p.File)
		}
	}
	sort.Strings(out)
	return out
}

// Build makes the folder's files. It refuses what the format's checker would fail.
func Build(in Input) (Result, error) {
	var res Result
	if hexSHA(in.Block) != in.BlockSHA {
		return res, errors.New("the stored block no longer matches the sha256 recorded with it: refused")
	}
	if len(in.BlockProblems) > 0 {
		return res, fmt.Errorf("the block has %d problem(s) the format check names (onedroid claims shows them): a bundle of it would fail the checker:\n  %s",
			len(in.BlockProblems), strings.Join(in.BlockProblems, "\n  "))
	}
	audit, err := parseRows(in.Block)
	if err != nil || len(audit) == 0 {
		return res, fmt.Errorf("the block's rows do not read as JSON lines: %v", err)
	}
	if len(in.Witnesses) == 0 {
		return res, errors.New("no witness file for this block: decide it first (onedroid witness --seq N --name NAME --key … --identity …)")
	}
	if !witnessIdentityOK(in.Auditor.Identity) {
		return res, errors.New("the auditor identity is the allowed_signers principal: no spaces or commas (an email address or a hyphenated name)")
	}
	auditorPub := in.Auditor.Key.Public().(ed25519.PublicKey)

	ws, err := gatherWitnesses(in.Witnesses, in.Signatures, in.AllowedSigners, in.BlockSHA, AuthorizedKey(auditorPub),
		"this machine's enrolled key, the auditor's", "this block", "onedroid witness", in.Primary, in.AllowUnsigned)
	if err != nil {
		return res, err
	}
	res.Notes = append(res.Notes, ws.notes...)
	files := map[string][]byte{"audit.jsonl": in.Block}
	for k, v := range ws.files {
		files[k] = v
	}
	for k, v := range in.Extra {
		if _, dup := files[k]; dup || Structural[k] {
			return res, fmt.Errorf("the extra file %s is the name of a file the bundle already has", k)
		}
		files[k] = v
	}
	var witnessEntries []map[string]any
	primary, rowsByName, headers, sigs, sigOut := ws.primary, ws.rows, ws.headers, ws.sigs, ws.sigOut

	merged := merge(audit, rowsByName[primary], primary)
	for _, r := range merged {
		if string(get(r, "verdict")) == "null" {
			return res, fmt.Errorf("the primary witness %s left %s undecided", primary, r.str("id"))
		}
	}
	claimsJSONL := dumpRows(merged)
	files["claims.jsonl"] = claimsJSONL
	sc := score(merged)
	if sc.Checkable == 0 {
		return res, errors.New("no checkable claim in the block (only promises or withdrawn claims): nothing to score")
	}

	side := buildAuditorSide(in, audit, files)
	res.Notes = append(res.Notes, side.notes...)
	sources := side.sources
	auditSHA := in.BlockSHA
	sigOut = append([]json.RawMessage{side.sig}, sigOut...)
	sigJSON, _ := json.MarshalIndent(sigOut, "", " ")
	files["signatures.json"] = append(sigJSON, '\n')
	allowed := side.allowed
	for _, l := range strings.Split(in.AllowedSigners, "\n") {
		if strings.TrimSpace(l) != "" && l+"\n" != allowed {
			allowed += l + "\n"
		}
	}
	files["allowed_signers"] = []byte(allowed)
	files["anchors.json"] = []byte("[]\n")

	// witness entries, each with its own recomputed score
	names := make([]string, 0, len(rowsByName))
	for name := range rowsByName {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		rel := "witness/" + name + ".jsonl"
		ws := score(merge(audit, rowsByName[name], name))
		missing := 0
		for _, r := range rowsByName[name] {
			if r.str("verdict") == "MISSING CLAIM" {
				missing++
			}
		}
		e := map[string]any{"name": name, "model": headers[name].str("model"), "method": headers[name].str("method"), "file": rel,
			"sha256": hexSHA(files[rel]), "primary": name == primary, "missing_claims": missing,
			"score": map[string]any{"coverage_pct": ws.CoveragePct, "contradiction_pct": ws.ContradictionPct, "band": ws.Band}}
		if s, ok := sigs[rel]; ok && files[rel+".sig"] != nil {
			e["signer"] = s.Signer.Name
		} else {
			e["signer"] = nil
			e["status"] = "unsigned: a claim, not a decision"
		}
		witnessEntries = append(witnessEntries, e)
	}

	sess := side.sess
	ph := headers[primary]
	agent := strings.TrimSpace(in.Auditor.Agent + " " + in.Auditor.AgentVersion)
	m := Manifest{
		Format: Format,
		Subject: map[string]any{"title": fmt.Sprintf("Claims of agent session %s at turn end #%d", in.SessionID, in.Sequence),
			"url": nil, "publisher": in.Auditor.Identity, "parts": []string{}, "session_id": in.SessionID, "turn_end": in.Sequence},
		TakenAt: ts(in.TurnEnd),
		Pages: []map[string]any{{"file": "page.txt", "sha256": hexSHA(files["page.txt"]), "lines": len(audit),
			"note": "the claims' text as the agent wrote it in its claims block (audit.jsonl), one per line; the kit keeps the block, not the whole reply"}},
		Sources: sources,
		Grading: map[string]any{
			"kind": "split", "profile": Profile, "grader": primary, "model": ph.str("model"), "method": ph.str("method"),
			"graded_at": ph.str("finished_at"),
			"auditor": map[string]any{"name": "agent", "model": agent, "signer": in.Auditor.Identity + " <" + Fingerprint(auditorPub) + ">",
				"file": "audit.jsonl", "sha256": auditSHA,
				"note": "the agent that did the work wrote this block at its turn end; signed by the machine's enrolled key, the human named stands behind it"},
			"witnesses": witnessEntries,
			"sessions":  []map[string]any{sess},
			"gates":     []any{},
			"rounds":    []any{},
		},
		Counts: map[string]any{"claims": sc.Claims, "checkable": sc.Checkable, "evidenced": sc.Evidenced, "on_request": sc.OnRequest,
			"no_evidence": sc.NoEvidence, "contradicted": sc.Contradicted, "contradicted_high": sc.ContradictedHigh,
			"withdrawn": sc.Withdrawn, "author_read": sc.AuthorRead},
		Score:       map[string]any{"coverage_pct": sc.CoveragePct, "contradiction_pct": sc.ContradictionPct, "band": sc.Band, "formula": "evidence-score/1"},
		ClaimsSHA:   hexSHA(claimsJSONL),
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

// untestableNotes names the pointers a reader cannot check from the folder alone.
func untestableNotes(in Input) []string {
	var notes []string
	ps, _ := Pointers(in.Block)
	outs := map[string]bool{}
	for _, o := range in.Outputs {
		outs[hexSHA(o.Data)] = true
	}
	for _, p := range ps {
		switch {
		case (p.Cmd != "" || p.Test != "") && !outs[p.OutSHA]:
			notes = append(notes, fmt.Sprintf("output %s… (%s%s): not in the folder, the pointer is untestable (hand it in with --output FILE)", p.OutSHA[:12], p.Cmd, p.Test))
		case p.Record != "" && !in.Record.Include:
			notes = append(notes, fmt.Sprintf("record %s: the record is held by hash, the pointer is untestable from the folder (--with-record publishes it)", p.Record))
		}
	}
	return notes
}

// sigEntry is one entry of a witness folder's signatures.json.
type sigEntry struct {
	raw    json.RawMessage
	File   string `json:"file"`
	Role   string `json:"role"`
	SHA256 string `json:"sha256"`
	Signer struct {
		Name string `json:"name"`
	} `json:"signer"`
}

// witnessSet is the witness files of one auditor's part, read and their signatures matched.
type witnessSet struct {
	files   map[string][]byte // witness/<name>.jsonl and, when signed, its .sig
	sigOut  []json.RawMessage // the signatures.json entries of the signed ones
	rows    map[string][]row  // decisions, by witness name
	headers map[string]row
	sigs    map[string]sigEntry
	primary string
	notes   []string
}

// gatherWitnesses reads the witness files over the auditor's part auditSHA, keeps a signature only when it is over
// the file as it is, refuses a witness signed with the auditor's key (VR-I11: auditorKey "<type> <base64>", what
// names that key in the message, what names the part, the command that signs), and picks the primary.
func gatherWitnesses(ws []WitnessPart, sigRaw []json.RawMessage, allowed, auditSHA, auditorKey, auditorWhat, partWhat, signCmd, primary string,
	allowUnsigned bool) (witnessSet, error) {
	out := witnessSet{files: map[string][]byte{}, rows: map[string][]row{}, headers: map[string]row{}, sigs: map[string]sigEntry{}}
	for _, raw := range sigRaw {
		var e sigEntry
		if json.Unmarshal(raw, &e) == nil && e.Role == "witness" {
			e.raw = raw
			out.sigs[e.File] = e
		}
	}
	signerKeys := parseAllowed(allowed)
	signedCount, signedName := 0, ""
	for _, w := range ws {
		rel := "witness/" + w.Name + ".jsonl"
		rows, err := witnessRows(w.Raw)
		if err != nil {
			return out, fmt.Errorf("%s: %v", rel, err)
		}
		hdr, _ := parseRows(w.Raw)
		out.headers[w.Name] = hdr[0]
		var over struct {
			Over struct {
				File   string `json:"file"`
				SHA256 string `json:"sha256"`
			} `json:"over"`
		}
		hj, _ := json.Marshal(hdr[0])
		json.Unmarshal(hj, &over)
		if over.Over.File != "audit.jsonl" || over.Over.SHA256 != auditSHA {
			return out, fmt.Errorf("%s is over %s sha256:%s, not %s (sha256:%s)", rel, over.Over.File, over.Over.SHA256, partWhat, auditSHA)
		}
		out.rows[w.Name] = rows
		out.files[rel] = w.Raw
		e, signed := out.sigs[rel]
		if signed && w.Sig != nil && e.SHA256 == hexSHA(w.Raw) {
			// VR-I11: the witness is never the auditor
			for _, k := range signerKeys[e.Signer.Name] {
				if auditorKey != "" && k == auditorKey {
					return out, fmt.Errorf("%s is signed by %s with %s: the witness is never the auditor (VR-I11)", rel, e.Signer.Name, auditorWhat)
				}
			}
			out.files[rel+".sig"] = w.Sig
			out.sigOut = append(out.sigOut, e.raw)
			signedCount++
			signedName = w.Name
		} else {
			out.notes = append(out.notes, fmt.Sprintf("witness %s is UNSIGNED: its verdicts are a claim, not a decision (VR-I13)", w.Name))
		}
	}
	if primary == "" {
		switch {
		case signedCount == 1:
			primary = signedName
		case signedCount == 0 && len(ws) == 1 && allowUnsigned:
			primary = ws[0].Name
		case signedCount == 0:
			return out, fmt.Errorf("no witness file of %s is signed: a bundle rests on a signed decision (sign with %s --key --identity under a new --name, or pass --allow-unsigned)", partWhat, signCmd)
		default:
			return out, errors.New("more than one signed witness: name the primary with --primary NAME")
		}
	}
	if _, ok := out.rows[primary]; !ok {
		return out, fmt.Errorf("no witness named %q for %s", primary, partWhat)
	}
	if _, signed := out.files["witness/"+primary+".jsonl.sig"]; !signed && !allowUnsigned {
		return out, fmt.Errorf("the primary witness %s is unsigned: pass --allow-unsigned to bundle a claim as the primary decision", primary)
	}
	out.primary = primary
	return out, nil
}

// parseAllowed maps each allowed_signers principal to its keys ("<type> <base64>"). The key is found by its type
// field, never as the last two fields: ssh-keygen ignores a trailing comment, so `… ssh-ed25519 <key> a-comment` is
// that key, and reading the last two fields would see another (the same fix as the adopted check.py).
func parseAllowed(text string) map[string][]string {
	out := map[string][]string{}
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 3 || strings.HasPrefix(f[0], "#") {
			continue
		}
		for i := 1; i+1 < len(f); i++ {
			if isKeyType(f[i]) {
				for _, p := range strings.Split(f[0], ",") {
					out[p] = append(out[p], f[i]+" "+f[i+1])
				}
				break
			}
		}
	}
	return out
}

func isKeyType(s string) bool {
	for _, p := range []string{"ssh-", "ecdsa-sha2-", "sk-ssh-", "sk-ecdsa-sha2-"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func witnessIdentityOK(id string) bool {
	return id != "" && len(id) <= 128 && !strings.ContainsAny(id, " \t\n,")
}

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// Write puts the files in dir, which must not exist yet: a published folder is never changed (a
// correction is a new folder). Files are 0644, folders 0755: a bundle is made to be handed on.
func Write(dir string, files map[string][]byte) error {
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s already exists: a bundle is never rewritten (remove it, or choose another --out)", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	names := make([]string, 0, len(files))
	for f := range files {
		names = append(names, f)
	}
	sort.Strings(names)
	for _, f := range names {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		fh, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		if _, err := fh.Write(files[f]); err != nil {
			fh.Close()
			return err
		}
		if err := fh.Close(); err != nil {
			return err
		}
	}
	return nil
}
