// SPDX-License-Identifier: Apache-2.0

package plane

// evidence.go — `onedroid evidence push`: a claims-snapshot folder (what `onedroid claims snapshot` or `bundle` wrote)
// sent to the connected plane's evidence service (POST /evidence/v1/records), and the store's receipt checked
// here: its signature by the store's key, over the line that names this folder's manifest sha256. What the manifest names is
// sent, each file with the hash it names, and the format's own files, which no manifest names; both are said (Receipt). The
// store's key is pinned by the first receipt, as the centre key is.

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
)

// EvidencePrefix is the plane's evidence route.
const EvidencePrefix = "/evidence/v1/"

// PushVerb is the subcommand `onedroid evidence push`: the word lives here, in the one package that may reach the
// network, so the egress source test keeps every way out in internal/post and internal/plane.
const PushVerb = "push"

// maxFolderBytes is what the plane takes in one folder.
const maxFolderBytes = 16 << 20

// Receipt is the evidence store's answer for a kept folder.
type Receipt struct {
	RecordID    string `json:"id"`
	ManifestSHA string `json:"manifest_sha256"`
	Kind        string `json:"kind"`
	Anchor      string `json:"anchor"`
	Existed     bool   `json:"-"` // the plane held this manifest already: the first record's receipt

	NotSent []string `json:"-"` // files of the folder that its manifest does not name
	Unnamed []string `json:"-"` // files that were sent though the manifest does not name them: the format's own, and not checked

	Receipt struct {
		Line      string `json:"line"`
		Signature string `json:"signature"`
		StoreKey  string `json:"store_key"`
	} `json:"receipt"`
}

// ReadFolder reads a claims folder: regular files only (a symlink or anything else is refused, never followed), paths
// relative and slash-separated, at most maxFolderBytes in all.
func ReadFolder(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	total := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file: a folder to push holds regular files only", p)
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if total += len(b); total > maxFolderBytes {
			return fmt.Errorf("the folder is larger than %d bytes, the most the plane takes", maxFolderBytes)
		}
		files[filepath.ToSlash(rel)] = b
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, ok := files["manifest.json"]; !ok {
		return nil, errors.New("no manifest.json: not a claims folder (onedroid claims snapshot | bundle writes one)")
	}
	return files, nil
}

// named returns the files the folder's manifest names, checked against the hashes there, with the format's own files the
// manifest never names (claimrecord.Structural): unnamed are those of them that are there, the manifest itself apart. rest
// are the others, which are not sent.
func named(files map[string][]byte) (send map[string][]byte, unnamed, rest []string, err error) {
	var m struct {
		Files map[string]string `json:"files"`
	}
	if err := json.Unmarshal(files["manifest.json"], &m); err != nil {
		return nil, nil, nil, fmt.Errorf("manifest.json does not read: %v", err)
	}
	if len(m.Files) == 0 {
		return nil, nil, nil, errors.New("manifest.json names no files: nothing was sent (onedroid claims snapshot | bundle writes a folder with them)")
	}
	send = map[string][]byte{}
	for f, b := range files {
		want, ok := m.Files[f]
		switch {
		case ok:
			if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != want {
				return nil, nil, nil, fmt.Errorf("%s is not the file manifest.json names (another sha256): nothing was sent", f)
			}
			send[f] = b
		case claimrecord.Structural[f]:
			send[f] = b
			if f != "manifest.json" {
				unnamed = append(unnamed, f)
			}
		default:
			rest = append(rest, f)
		}
	}
	for f := range m.Files {
		if _, ok := files[f]; !ok {
			return nil, nil, nil, fmt.Errorf("manifest.json names %s, which is not in the folder: nothing was sent", f)
		}
	}
	sort.Strings(unnamed)
	sort.Strings(rest)
	return send, unnamed, rest, nil
}

// storeKeyFile holds the evidence store's key, from the first receipt this machine checked.
const storeKeyFile = "evidence-store.pub"

// ErrStoreKeyChanged: a receipt is signed with another key than the pinned one.
var ErrStoreKeyChanged = errors.New("the receipt is signed with another key than the evidence store's key pinned on this machine: the plane answered that it has the folder, but this receipt does not prove it (once the plane's administrator confirms a new key, `onedroid connect` again pins it)")

// bareKey is a public key line without its comment: the type and the key.
func bareKey(line string) string {
	f := strings.Fields(line)
	return strings.Join(f[:min(2, len(f))], " ")
}

// pinStoreKey keeps key as the store's key when none is pinned; a pinned one must be the same, whatever the comment behind it
// says.
func pinStoreKey(home, key string) error {
	key = bareKey(key)
	b, err := os.ReadFile(path(home, storeKeyFile))
	switch {
	case err == nil && bareKey(string(b)) == key:
		return nil
	case err == nil:
		return ErrStoreKeyChanged
	case errors.Is(err, fs.ErrNotExist):
		return writeAtomic(path(home, storeKeyFile), []byte(key+"\n"))
	}
	return err
}

// tarOf is the folder as a tar stream: sorted paths, regular files 0644, a fixed time (the same folder, the same bytes).
func tarOf(files map[string][]byte) ([]byte, error) {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, p := range paths {
		if err := tw.WriteHeader(&tar.Header{Name: p, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(files[p])),
			ModTime: time.Unix(0, 0).UTC(), Format: tar.FormatPAX}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(files[p]); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Push sends a claims folder to the connected plane's evidence store and checks the receipt it answers.
func Push(home, dir string, o Options) (Receipt, error) {
	var r Receipt
	conn, ok, err := Load(home)
	if err != nil {
		return r, err
	}
	if !ok {
		return r, ErrNotConnected
	}
	files, err := ReadFolder(dir)
	if err != nil {
		return r, err
	}
	files, unnamed, notSent, err := named(files)
	if err != nil {
		return r, err
	}
	body, err := tarOf(files)
	if err != nil {
		return r, err
	}
	cb, err := os.ReadFile(path(home, "credential"))
	if err != nil {
		return r, fmt.Errorf("the credential could not be read: run `onedroid connect` again (%v)", err)
	}
	u, err := CheckURL(conn.URL)
	if err != nil {
		return r, err
	}
	c := caller{home: home, o: o, base: u, cred: strings.TrimSpace(string(cb))}
	status, out, err := c.callAt(http.MethodPost, EvidencePrefix+"records", "application/x-tar", body)
	switch {
	case err != nil || status >= 500 && status != http.StatusServiceUnavailable || (status >= 300 && status < 400):
		return r, unavailable(status, out, err)
	case status == http.StatusUnauthorized:
		return r, ErrCredentialRefused
	case status == http.StatusServiceUnavailable:
		return r, fmt.Errorf("the plane keeps no evidence now: %s", message(out))
	case status == http.StatusBadRequest:
		return r, fmt.Errorf("the plane refused the folder, nothing was kept: %s", message(out))
	case status != http.StatusCreated && status != http.StatusOK:
		return r, fmt.Errorf("the plane answered HTTP %d %s", status, message(out))
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return r, fmt.Errorf("the plane's answer does not read: %v", err)
	}
	r.Existed, r.NotSent, r.Unnamed = status == http.StatusOK, notSent, unnamed
	// the receipt is about this folder, and the store signed it
	sum := sha256.Sum256(files["manifest.json"])
	want := hex.EncodeToString(sum[:])
	if r.ManifestSHA != want || !strings.Contains(r.Receipt.Line, " manifest.json sha256:"+want+" ") ||
		!strings.HasPrefix(r.Receipt.Line, "evidence-store/1 receipt "+r.RecordID+" ") {
		return r, fmt.Errorf("the receipt is not for this folder (manifest sha256 %s): %q", want, r.Receipt.Line)
	}
	if err := claimrecord.VerifySSH(r.Receipt.StoreKey, "evidence-store", []byte(r.Receipt.Line), []byte(r.Receipt.Signature)); err != nil {
		return r, fmt.Errorf("the receipt's signature does not verify with the store key the plane names: %v", err)
	}
	return r, pinStoreKey(home, r.Receipt.StoreKey)
}
