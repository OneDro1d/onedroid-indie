// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// Remote is one branch a recorded push output says it updated on a remote: the remote's URL as git printed it ("To
// <url>"), the branch, and the commit it now points at ("" when the output names none, as for a new branch). The stop
// asks GitHub about it when the user turned that check on (internal/ghclaims); the verdict only reads the output.
type Remote struct {
	URL    string `json:"url"`
	Branch string `json:"branch"`
	SHA    string `json:"sha,omitempty"`
}

var (
	// rePushTo: the line git push prints before the refs of one remote.
	rePushTo = regexp.MustCompile(`^To (\S+)\s*$`)
	// rePushRef: one updated branch: "   abc..def  main -> main" (fast-forward), " + abc...def feat -> feat (forced
	// update)", " * [new branch]      feat -> feat". A rejected ("!"), up-to-date ("=") or tag line never matches.
	rePushRef = regexp.MustCompile(`^\s*(?:\+\s*)?(?:[0-9a-f]{7,40}\.\.\.?([0-9a-f]{7,40})|\*\s+\[new branch\])\s+\S+\s+->\s+(\S+)`)
)

// pushTargets reads the branches a git push output says it updated.
func pushTargets(out string) []Remote {
	var got []Remote
	url := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if m := rePushTo.FindStringSubmatch(line); m != nil {
			url = m[1]
			continue
		}
		m := rePushRef.FindStringSubmatch(line)
		if m == nil || url == "" {
			continue
		}
		got = append(got, Remote{URL: url, Branch: strings.TrimPrefix(m[2], "refs/heads/"), SHA: m[1]})
	}
	return got
}

// withRemote adds to a supported push claim the targets its command's recorded output names. Its first evidence
// string starts with the tool_use id of that command (commandClaim).
func withRemote(c Claim, v Verdict) Claim {
	if c.Kind != "pushed" || c.Status != Supported || len(c.Evidence) == 0 {
		return c
	}
	id, _, ok := strings.Cut(c.Evidence[0], ": ")
	if !ok {
		return c
	}
	for _, cmd := range v.Commands {
		if cmd.ToolUseID == id {
			c.Remote = pushTargets(cmd.output)
			break
		}
	}
	return c
}
