// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
)

var reUnsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// AuditFile is <dir>/audits/<session><ext>, where the Stop hook keeps a session's turn audits and the dashboard reads
// them. A session id with a character a file name cannot hold gets the start of its sha256 too, so "a/b" and "a_b"
// are two files.
func AuditFile(dir, session, ext string) string {
	name := reUnsafeName.ReplaceAllString(session, "_")
	if name != session {
		sum := sha256.Sum256([]byte(session))
		name += "-" + hex.EncodeToString(sum[:6])
	}
	return filepath.Join(dir, "audits", name+ext)
}
