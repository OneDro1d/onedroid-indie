// SPDX-License-Identifier: Apache-2.0

package plugins

import (
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// Efforts are the effort levels Claude Code takes (claude --effort), lowest first.
var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

// reAgentEffort is an agent's effort line in its front matter.
var reAgentEffort = regexp.MustCompile(`(?m)^effort: *[a-z]+ *$`)

// WithEffort is fsys with every agent's effort (the "effort:" line of agents/*.md) set to effort, so a run launches each
// agent at that effort and not at the one the agent file names. An agent's own effort line wins over the session's
// (claude --effort sets only the session that launches them), so both are set. "" leaves fsys as it is.
func WithEffort(fsys fs.FS, effort string) fs.FS {
	if effort == "" {
		return fsys
	}
	return effortFS{fsys, effort}
}

type effortFS struct {
	fs.FS
	effort string
}

func (e effortFS) ReadDir(name string) ([]fs.DirEntry, error) { return fs.ReadDir(e.FS, name) }

func (e effortFS) ReadFile(name string) ([]byte, error) {
	b, err := fs.ReadFile(e.FS, name)
	if err != nil || path.Dir(name) != "agents" || !strings.HasSuffix(name, ".md") {
		return b, err
	}
	return reAgentEffort.ReplaceAll(b, []byte("effort: "+e.effort)), nil
}
