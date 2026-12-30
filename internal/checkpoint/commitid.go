// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"fmt"
	"regexp"
)

// reObjectID is a whole object id as git writes it: SHA-1, or SHA-256 in a repository of that format.
var reObjectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// Damaged says that the commit is no object id. checkpoints.jsonl is an ordinary file, so what stands there can be anything.
func (c *Checkpoint) Damaged() bool { return !reObjectID.MatchString(c.Commit) }

// ShortCommit is the first 12 characters of the commit's id, or "(damaged)".
func (c *Checkpoint) ShortCommit() string {
	if c.Damaged() {
		return "(damaged)"
	}
	return c.Commit[:12]
}

// start gives back c, the session's lowest number in the list, when it is the session's start. A later one is never taken for
// it. The start is missing when its line cannot be read (List skips it), and in a kit home that is newer than the session.
func (c *Checkpoint) start() (*Checkpoint, error) {
	if c.N != 0 {
		return nil, fmt.Errorf("checkpoint 0 of this session, its start, is not in %s. Nothing was restored; `onedroid checkpoints` "+
			"lists the later ones, and --at N takes one of them", storeFile)
	}
	return c.usable()
}

// usable gives c back, or an error when it is damaged. Its text is not handed to git either, which reads one that starts
// with - as an option.
func (c *Checkpoint) usable() (*Checkpoint, error) {
	if c.Damaged() {
		return nil, fmt.Errorf("checkpoint %d of this session is damaged: its commit in %s is no git object id. Nothing was restored; "+
			"`onedroid checkpoints` lists the others, and --at N takes one of them", c.N, storeFile)
	}
	return c, nil
}
