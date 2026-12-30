// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"fmt"
	"regexp"
)

// reObjectID is a whole object id as git writes it: SHA-1, or SHA-256 in a repository of that format.
var reObjectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// ShortCommit is the first 12 characters of the commit's id. checkpoints.jsonl is an ordinary file, so what stands there
// can be anything: what is no object id is "(damaged)".
func (c *Checkpoint) ShortCommit() string {
	if !reObjectID.MatchString(c.Commit) {
		return "(damaged)"
	}
	return c.Commit[:12]
}

// usable gives c back, or an error when its commit is no object id. Another checkpoint is never taken in its place: the
// next one would be shown as the session's start and is not. Nor is the text handed to git, which reads one that starts with - as an option.
func (c *Checkpoint) usable() (*Checkpoint, error) {
	if !reObjectID.MatchString(c.Commit) {
		return nil, fmt.Errorf("checkpoint %d of this session is damaged: its commit in %s is no git object id. Nothing was restored; "+
			"`onedroid checkpoints` lists the others, and --at N takes one of them", c.N, storeFile)
	}
	return c, nil
}
