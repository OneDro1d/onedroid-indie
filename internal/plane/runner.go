// SPDX-License-Identifier: Apache-2.0

package plane

// runner.go — the kit's side of remote control: pull a run request addressed to this
// machine, fetch the signed scenario set it pins, return the signed pass list or a refusal. The kit
// opens every connection; the plane never calls in (laptops and workspaces have no inbound port).
//
// The centre's public key is pinned on this machine: from the enrol answer, or on first use from the
// plane's settings over this machine's credential. A pinned key never changes silently: a different
// key from the plane is refused until `onedroid connect` re-enrols.

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// ErrCentreKeyChanged: the plane presents a centre key other than the one pinned here.
var ErrCentreKeyChanged = errors.New("the plane's centre key is not the one this machine pinned: refusing its run requests (re-enrol with `onedroid connect` to pin a new one)")

// ErrNoCentreKey: the plane has no centre key, so it cannot sign run requests.
var ErrNoCentreKey = errors.New("the plane has no centre key configured, so it cannot sign run requests")

const centreKeyFile = "centre.pub"

// runnerCaller is a caller with this machine's credential.
func runnerCaller(home string, o Options) (caller, error) {
	conn, ok, err := Load(home)
	if err != nil {
		return caller{}, err
	}
	if !ok {
		return caller{}, ErrNotConnected
	}
	cb, err := os.ReadFile(path(home, "credential"))
	if err != nil {
		return caller{}, fmt.Errorf("the credential could not be read: run `onedroid connect` again (%v)", err)
	}
	u, err := CheckURL(conn.URL)
	if err != nil {
		return caller{}, err
	}
	return caller{home: home, o: o, base: u, cred: strings.TrimSpace(string(cb))}, nil
}

// expect turns an answer that is not want into an error.
func expect(status int, out []byte, err error, want ...int) error {
	if err == nil {
		for _, w := range want {
			if status == w {
				return nil
			}
		}
	}
	switch {
	case err == nil && status == http.StatusUnauthorized:
		return ErrCredentialRefused
	case err != nil || status >= 500 || (status >= 300 && status < 400):
		return unavailable(status, out, err)
	}
	return fmt.Errorf("the plane refused: HTTP %d %s", status, message(out))
}

func validKey(k string) bool {
	b, err := hex.DecodeString(k)
	return err == nil && len(b) == 32 && strings.ToLower(k) == k
}

// pinCentreKey keeps key as this machine's centre key when none is pinned; an existing pin must match.
func pinCentreKey(home, key string) (string, error) {
	if !validKey(key) {
		return "", fmt.Errorf("the plane's centre key %q is not a 32-byte lowercase hex ed25519 key", key)
	}
	b, err := os.ReadFile(path(home, centreKeyFile))
	switch {
	case err == nil:
		if pinned := strings.TrimSpace(string(b)); pinned != key {
			return pinned, ErrCentreKeyChanged
		}
		return key, nil
	case errors.Is(err, os.ErrNotExist):
		if err := safefile.PrivateDir(Dir(home)); err != nil {
			return "", err
		}
		return key, writeAtomic(path(home, centreKeyFile), []byte(key+"\n"))
	default:
		return "", err
	}
}

// PinnedCentreKey is the centre key pinned on this machine, if any.
func PinnedCentreKey(home string) (string, bool) {
	b, err := os.ReadFile(path(home, centreKeyFile))
	if err != nil {
		return "", false
	}
	k := strings.TrimSpace(string(b))
	return k, validKey(k)
}

// CentreKey returns the pinned centre key, pinning the plane's on first use (over this machine's
// credential). A plane answering another key than the pinned one is ErrCentreKeyChanged.
func CentreKey(home string, o Options) (string, error) {
	c, err := runnerCaller(home, o)
	if err != nil {
		return "", err
	}
	status, out, err := c.call(http.MethodGet, "settings", nil)
	if e := expect(status, out, err, http.StatusOK); e != nil {
		return "", e
	}
	var s struct {
		CentreKey string `json:"centre_public_key"`
	}
	if json.Unmarshal(out, &s) != nil || s.CentreKey == "" {
		if k, ok := PinnedCentreKey(home); ok {
			return k, ErrNoCentreKey
		}
		return "", ErrNoCentreKey
	}
	return pinCentreKey(home, s.CentreKey)
}

// Hello tells the plane this runner's pass-list public key; the plane pins it to this machine's
// credential and checks every pass list against it.
func Hello(home string, o Options, runnerKey, kitVersion string) error {
	c, err := runnerCaller(home, o)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"public_key": runnerKey, "kit_version": kitVersion})
	status, out, err := c.call(http.MethodPost, "runner/hello", body)
	return expect(status, out, err, http.StatusOK)
}

// NextRun asks for the oldest run request addressed to this machine. ok is false when there is none.
func NextRun(home string, o Options) (raw []byte, ok bool, err error) {
	c, err := runnerCaller(home, o)
	if err != nil {
		return nil, false, err
	}
	status, out, err := c.call(http.MethodGet, "runs/next", nil)
	if e := expect(status, out, err, http.StatusOK, http.StatusNoContent); e != nil {
		return nil, false, e
	}
	if status == http.StatusNoContent {
		return nil, false, nil
	}
	var v struct {
		Request json.RawMessage `json:"request"`
	}
	if json.Unmarshal(out, &v) != nil || len(v.Request) == 0 {
		return nil, false, errors.New("the plane's answer holds no run request")
	}
	return v.Request, true, nil
}

// FetchSet fetches a scenario set's signed bytes and its files. The caller verifies both.
func FetchSet(home string, o Options, setID, version string) ([]byte, map[string][]byte, error) {
	c, err := runnerCaller(home, o)
	if err != nil {
		return nil, nil, err
	}
	status, out, err := c.call(http.MethodGet, "sets/"+url.PathEscape(setID)+"/"+url.PathEscape(version), nil)
	if e := expect(status, out, err, http.StatusOK); e != nil {
		return nil, nil, e
	}
	var v struct {
		Set   json.RawMessage `json:"set"`
		Files []struct {
			Name string `json:"name"`
			Body string `json:"body_base64"`
		} `json:"files"`
	}
	if err := json.Unmarshal(out, &v); err != nil || len(v.Set) == 0 {
		return nil, nil, errors.New("the plane's answer holds no scenario set")
	}
	files := map[string][]byte{}
	for _, f := range v.Files {
		b, err := base64.StdEncoding.DecodeString(f.Body)
		if err != nil {
			return nil, nil, fmt.Errorf("file %s: not base64", f.Name)
		}
		if _, dup := files[f.Name]; dup {
			return nil, nil, fmt.Errorf("file %s twice", f.Name)
		}
		files[f.Name] = b
	}
	return v.Set, files, nil
}

// Bundle names a run bundle uploaded as chunks: the whole tar's sha256 and size, and its chunks' hashes in order.
type Bundle struct {
	SHA256 string   `json:"sha256"`
	Size   int64    `json:"size"`
	Chunks []string `json:"chunks"`
}

// KeepBytes asks the plane whether this machine's organisation keeps the bytes a runner uploads (settings keep_bytes).
func KeepBytes(home string, o Options) (bool, error) {
	c, err := runnerCaller(home, o)
	if err != nil {
		return false, err
	}
	status, out, err := c.call(http.MethodGet, "settings", nil)
	if e := expect(status, out, err, http.StatusOK); e != nil {
		return false, e
	}
	var s struct {
		KeepBytes bool `json:"keep_bytes"`
	}
	json.Unmarshal(out, &s)
	return s.KeepBytes, nil
}

// PutChunk uploads one chunk (at most record.MaxChunkBytes) under its sha256. ⚠ This is the only call that sends
// content to the plane, and only a runner's own run bundle goes through it, when its organisation keeps bytes.
func PutChunk(home string, o Options, sha string, data []byte) error {
	c, err := runnerCaller(home, o)
	if err != nil {
		return err
	}
	status, out, err := c.call(http.MethodPut, "chunks/"+url.PathEscape(sha), data)
	return expect(status, out, err, http.StatusNoContent)
}

// RunRecord is one scenario's run record as the plane gets it (claims-standard SPEC 13, test-run): the runner's part
// only, its claims and hashes, no artefact bytes. The bytes are in the run bundle when the organisation keeps bytes,
// else on this machine; the record's evidence_locator says which.
type RunRecord struct {
	Scenario string          `json:"scenario"`
	RunPart  json.RawMessage `json:"run_part"`            // run.json
	Audit    string          `json:"audit_jsonl"`         // the three claims, byte for byte
	AuditSig string          `json:"audit_sig,omitempty"` // the SSH signature over the format's line
}

// ResultBody is what PostResult sends: a run's signed pass list, with the run bundle's name when one was uploaded and
// one run record per scenario (a plane that does not know run_records ignores them).
func ResultBody(passList []byte, bundle *Bundle, records []RunRecord) ([]byte, error) {
	v := map[string]any{"pass_list": json.RawMessage(passList)}
	if bundle != nil {
		v["bundle"] = bundle
	}
	if len(records) > 0 {
		v["run_records"] = records
	}
	body, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("the pass list is not JSON: %v", err)
	}
	return body, nil
}

// PostResult returns a run's result (ResultBody) for requestID.
func PostResult(home string, o Options, requestID string, body []byte) error {
	c, err := runnerCaller(home, o)
	if err != nil {
		return err
	}
	status, out, err := c.call(http.MethodPost, "runs/"+url.PathEscape(requestID)+"/result", body)
	return expect(status, out, err, http.StatusOK)
}

// PostRefusal tells the plane this runner refused requestID, and why.
func PostRefusal(home string, o Options, requestID, reason string) error {
	c, err := runnerCaller(home, o)
	if err != nil {
		return err
	}
	if requestID == "" {
		requestID = "unknown"
	}
	body, _ := json.Marshal(map[string]string{"reason": reason})
	status, out, err := c.call(http.MethodPost, "runs/"+url.PathEscape(requestID)+"/refusal", body)
	return expect(status, out, err, http.StatusOK, http.StatusNotFound)
}

// RunnerRefusal is one line of <plane>/runner-refusals.jsonl: a request this machine would not act on.
type RunnerRefusal struct {
	TS        time.Time `json:"ts"`
	RequestID string    `json:"request_id"`
	Reason    string    `json:"reason"`
	Reported  bool      `json:"reported"`
}

// NoteRefusal appends a refusal to this machine's own log, whether or not the plane heard of it.
func NoteRefusal(home string, r RunnerRefusal) error {
	if err := safefile.PrivateDir(Dir(home)); err != nil {
		return err
	}
	b, _ := json.Marshal(r)
	return safefile.Append(path(home, "runner-refusals.jsonl"), append(b, '\n')) // never through a link
}
