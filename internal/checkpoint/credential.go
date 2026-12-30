// SPDX-License-Identifier: Apache-2.0

package checkpoint

// credential.go: a changed or untracked file that holds a credential goes the way of a private file (private.go), whoever may
// read it. A copy among the repository's objects outlives the file: it is still there when the file is deleted, and
// `git push --mirror` or a backup of the repository takes it along.

import (
	"io"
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
	return err != nil || len(redact.Scan(string(b))) > 0
}

// credentialName: files that hold a credential which no rule may know by its look, such as a password or a binary key store.
func credentialName(name string) bool {
	name = strings.ToLower(name)
	switch name {
	case ".env", ".netrc", "_netrc", ".pgpass", ".git-credentials", ".htpasswd", ".npmrc", ".pypirc", "credentials", "credentials.json",
		"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519":
		return true
	case ".env.example", ".env.sample", ".env.template", ".env.dist":
		return false
	}
	if strings.HasPrefix(name, ".env.") {
		return true
	}
	switch path.Ext(name) {
	case ".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".kdbx", ".ppk":
		return true
	}
	return false
}
