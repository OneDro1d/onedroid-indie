// SPDX-License-Identifier: Apache-2.0

package checkpoint

// credential.go: a changed or untracked file that holds a credential goes the way of a private file (private.go), whoever may
// read it. A copy among the repository's objects outlives the file: it is still there when the file is deleted, and
// `git push --mirror` or a backup of the repository takes it along.

import (
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/redact"
)

// lookFor is the part of a checkpoint's budget that the search for credentials may take: 2 of the 20 seconds, about 5 MB of
// files. What it did not get to is kept like a file that holds one. A test replaces it.
var lookFor = func(budget time.Duration) time.Duration { return budget / 10 }

// credential says whether the file at p has to stay out of the repository: by its name, by what the kit's rules find in it,
// or because the time for looking is over. A file that is wrongly taken for one is only kept in another place.
func (k *keeper) credential(p string) bool {
	if credentialName(path.Base(p)) {
		return true
	}
	if k.look <= 0 {
		return true
	}
	start := time.Now()
	defer func() { k.look -= time.Since(start) }()
	f, err := k.top.Open(filepath.FromSlash(p))
	if err != nil {
		return true // keep says that it could not be read
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, k.max))
	return err != nil || len(redact.Scan(string(b))) > 0 || k.own != nil && k.own(string(b))
}

// changedSince keeps in the home, and takes out of take, the files that were written after they were looked at: what git
// is about to read is not what was searched. A write between this look and git's is not seen. gone are the files that are
// not there any more.
func (k *keeper) changedSince(take []string, looked map[string]fs.FileInfo) (rest, gone []string, err error) {
	for _, p := range take {
		was := looked[p]
		if was == nil { // a link, or a file that is gone
			rest = append(rest, p)
			continue
		}
		fi, err := k.top.Lstat(filepath.FromSlash(p))
		if err == nil && os.SameFile(was, fi) && fi.Size() == was.Size() && fi.ModTime().Equal(was.ModTime()) && fi.Mode() == was.Mode() {
			rest = append(rest, p)
			continue
		}
		if err != nil {
			gone = append(gone, p)
			continue
		}
		if !fi.Mode().IsRegular() {
			k.late = append(k.late, Skipped{Path: Name(p), Reason: "replaced while the checkpoint was taken"})
			continue
		}
		if _, why, err := k.keep(p); err != nil {
			return nil, nil, err
		} else if why != "" {
			k.late = append(k.late, Skipped{Path: Name(p), Size: fi.Size(), Reason: why})
		}
	}
	return rest, gone, nil
}

// credentialName: files that hold a credential which no rule may know by its look, such as a password or a binary key store.
func credentialName(name string) bool {
	name = strings.ToLower(name)
	for cut := true; cut; { // a copy of such a file: "id_rsa.old", ".env copy", "server.key.bak"
		cut = false
		for _, end := range []string{"~", ".bak", ".old", ".orig", ".save", ".copy", " copy", ".backup"} {
			if n, ok := strings.CutSuffix(name, end); ok && n != "" {
				name, cut = n, true
			}
		}
	}
	switch name {
	case ".env", ".envrc", ".netrc", "_netrc", ".pgpass", ".git-credentials", ".htpasswd", ".npmrc", ".pypirc", "credentials", "credentials.json",
		"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519":
		return true
	case ".env.example", ".env.sample", ".env.template", ".env.dist":
		return false
	}
	if strings.HasPrefix(name, ".env.") {
		return true
	}
	switch path.Ext(name) {
	case ".env", ".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".kdbx", ".ppk":
		return true
	}
	return false
}
