// Package transcript reads the token counts out of Claude Code's transcripts.
//
// Claude Code writes one JSONL file per session under <claude home>/projects/<folder>/,
// and one per sub-agent under <session>/subagents/ (a workflow's one or two levels
// deeper). Each assistant message carries message.id, message.model, message.usage,
// timestamp, sessionId, cwd and gitBranch. One message is written as several lines (one
// per content block) with the same id; it is counted once, at the line with the most
// output.
//
// Privacy: only numbers, the model, times, the folder, the branch and the session id are
// kept. Text is never decoded. Tool-call inputs are handed to the caller in memory (the
// attribution matches the paths they name) and never written to the state.
package transcript

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// File is one transcript: a session's own file or a sub-agent's.
type File struct {
	Path    string
	Session string // the session id: the file's name, or for a sub-agent the session folder above subagents/
	Sub     bool
	// Size and MTime come from the directory listing itself (Stat says they were read), so
	// a scan can skip a file nothing was appended to without another call per file.
	Size  int64
	MTime time.Time
	Stat  bool
}

// Roots are the projects folders to read: $CLAUDE_CONFIG_DIR/projects when that is set,
// and ~/.claude/projects, each once and only when it exists.
func Roots() []string {
	var cands []string
	if d := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); d != "" {
		cands = append(cands, filepath.Join(d, "projects"))
	}
	if h, err := os.UserHomeDir(); err == nil {
		cands = append(cands, filepath.Join(h, ".claude", "projects"))
	}
	return existingUnique(cands)
}

func existingUnique(cands []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range cands {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		key := strings.ToLower(filepath.Clean(abs))
		if seen[key] {
			continue
		}
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			continue
		}
		seen[key] = true
		out = append(out, abs)
	}
	return out
}

// maxDepth bounds the walk to folders at most six below the root (as the earlier implementation did):
// <folder>/<session>/subagents/workflows/<wf>/agent-x.jsonl is four.
const maxDepth = 6

// List walks a projects folder for transcripts. A file named agent-*.jsonl under a
// subagents/ folder is a sub-agent's; its session is the folder above subagents/.
func List(root string) []File {
	var out []File
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if d.IsDir() {
			if len(parts) > maxDepth {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		dirs := parts[:len(parts)-1]
		at := -1
		for i := len(dirs) - 1; i >= 0; i-- {
			if dirs[i] == "subagents" {
				at = i
				break
			}
		}
		f := File{Path: p, Session: strings.TrimSuffix(d.Name(), ".jsonl")}
		if info, err := d.Info(); err == nil {
			f.Size, f.MTime, f.Stat = info.Size(), info.ModTime(), true
		}
		if strings.HasPrefix(d.Name(), "agent-") && at > 0 {
			f.Sub = true
			f.Session = dirs[at-1]
		}
		out = append(out, f)
		return nil
	})
	return out
}
