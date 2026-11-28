// SPDX-License-Identifier: Apache-2.0

package plane

import (
	"archive/tar"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/egress"
)

// evPlane answers enrol and POST /evidence/v1/records as the plane's evidence service does; mode picks a wrong answer.
type evPlane struct {
	srv   *httptest.Server
	key   ed25519.PrivateKey
	mode  string // "", "other-manifest", "bad-sig", "400", "503"
	files map[string][]byte
}

func newEvPlane(t *testing.T) *evPlane {
	p := &evPlane{key: ed25519.NewKeyFromSeed(bytes.Repeat([]byte{3}, 32))}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := func(code int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			json.NewEncoder(w).Encode(v)
		}
		switch r.URL.Path {
		case "/agent-record/v1/enrol":
			reply(200, map[string]any{"credential": cred, "org_id": "org-1", "team_id": "t", "environment_id": "e", "user_id": "u", "machine_id": "m"})
		case "/evidence/v1/records":
			if r.Header.Get("Authorization") != "Bearer "+cred {
				reply(401, map[string]string{"error": "unauthorized"})
				return
			}
			if r.Header.Get("Content-Type") != "application/x-tar" {
				reply(400, map[string]string{"error": "not a tar"})
				return
			}
			p.files = map[string][]byte{}
			tr := tar.NewReader(r.Body)
			for {
				h, err := tr.Next()
				if err != nil {
					break
				}
				b, _ := io.ReadAll(tr)
				p.files[h.Name] = b
			}
			switch p.mode {
			case "400":
				reply(400, map[string]string{"error": "refused: 1 file(s) do not match the manifest"})
				return
			case "503":
				reply(503, map[string]string{"error": "the evidence store has no receipt key: nothing is kept"})
				return
			}
			sum := sha256.Sum256(p.files["manifest.json"])
			sha := hex.EncodeToString(sum[:])
			if p.mode == "other-manifest" {
				sha = strings.Repeat("0", 64)
			}
			line := "evidence-store/1 receipt evr_1 manifest.json sha256:" + sha + " at 2026-11-13T00:00:00Z"
			sig := claimrecord.SignSSH(p.key, "evidence-store", []byte(line))
			if p.mode == "bad-sig" {
				sig = claimrecord.SignSSH(p.key, "evidence-store", []byte(line+"x"))
			}
			reply(201, map[string]any{"id": "evr_1", "manifest_sha256": sha, "kind": "pre-witness", "anchor": "not anchored yet",
				"receipt": map[string]string{"line": line, "signature": string(sig), "store_key": claimrecord.AuthorizedKey(p.key.Public().(ed25519.PublicKey))}})
		default:
			reply(404, map[string]string{"error": "no such route"})
		}
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func claimsFolder(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "manifest.json"), []byte(`{"format":"claims-snapshot/0.6"}`+"\n"), 0o644)
	os.MkdirAll(filepath.Join(d, "sources", "files"), 0o755)
	os.WriteFile(filepath.Join(d, "audit.jsonl"), []byte(`{"id":"C-001"}`+"\n"), 0o644)
	os.WriteFile(filepath.Join(d, "sources", "files", "a.txt"), []byte("a\n"), 0o644)
	return d
}

func TestPushSendsTheFolderAndChecksTheReceipt(t *testing.T) {
	p := newEvPlane(t)
	home := t.TempDir()
	if _, err := Push(home, claimsFolder(t), opts(nil)); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("not connected: %v", err)
	}
	if _, err := Connect(home, p.srv.URL, goodCode, opts(nil)); err != nil {
		t.Fatal(err)
	}
	dir := claimsFolder(t)
	r, err := Push(home, dir, opts(nil))
	if err != nil {
		t.Fatal(err)
	}
	if r.RecordID != "evr_1" || r.Existed || r.Kind != "pre-witness" {
		t.Fatalf("%+v", r)
	}
	if len(p.files) != 3 || string(p.files["sources/files/a.txt"]) != "a\n" {
		t.Fatalf("the plane received %v", p.files)
	}
	// every call is in the egress log, the credential nowhere but its file
	conns, _ := egress.Read(home)
	if len(conns) != 2 || conns[1].Path != "/evidence/v1/records" || conns[1].Method != "POST" {
		t.Fatalf("egress %+v", conns)
	}
	walkNoSecret(t, home, cred, filepath.Join(Dir(home), "credential"))

	for mode, want := range map[string]string{
		"other-manifest": "not for this folder",
		"bad-sig":        "does not verify",
		"400":            "refused the folder, nothing was kept",
		"503":            "keeps no evidence now",
	} {
		p.mode = mode
		if _, err := Push(home, dir, opts(nil)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", mode, err)
		}
	}
}

func TestPushReadsRegularFilesOnly(t *testing.T) {
	dir := claimsFolder(t)
	if err := os.Symlink("/etc/hostname", filepath.Join(dir, "sources", "files", "link.txt")); err != nil {
		t.Skip("no symlinks here")
	}
	if _, err := ReadFolder(dir); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("a symlink in the folder: %v", err)
	}
	empty := t.TempDir()
	os.WriteFile(filepath.Join(empty, "x.txt"), []byte("x"), 0o644)
	if _, err := ReadFolder(empty); err == nil || !strings.Contains(err.Error(), "no manifest.json") {
		t.Fatalf("no manifest: %v", err)
	}
}
