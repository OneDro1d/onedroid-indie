package gitx

import (
	"path/filepath"
	"strings"
)

// ResolveLinks is p with its symbolic links resolved, as git prints a folder (git reports
// /private/var/... for a /var/... folder on macOS). A path that does not exist (a file not
// written yet, a folder that is gone) keeps its missing tail under its deepest existing
// folder, resolved. A path that cannot be resolved at all is returned cleaned.
func ResolveLinks(p string) string {
	p = filepath.Clean(p)
	var tail []string
	for cur := p; ; {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				real = filepath.Join(real, tail[i])
			}
			return real
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

// SamePath reports whether a and b name the same folder or file by their text, ignoring case
// and a trailing slash, or once their symbolic links are resolved.
func SamePath(a, b string) bool {
	if clean(a) == clean(b) {
		return true
	}
	return clean(ResolveLinks(a)) == clean(ResolveLinks(b))
}

func clean(p string) string {
	p = filepath.ToSlash(filepath.Clean(strings.TrimSpace(p)))
	return strings.ToLower(strings.TrimRight(p, "/"))
}
