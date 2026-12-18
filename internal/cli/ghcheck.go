// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/ghclaims"
	"github.com/OneDro1d/onedroid-indie/internal/post"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// The GitHub check at a turn end (D73; `onedroid claims github`). Only the reply's supported push claims are asked
// about, and only what their recorded push output names: the repository of its "To" line, the branch, the commit. It
// always fails open: GitHub unreachable, slow, or not the remote decides nothing, and the line says why. It is kept
// apart from the claim witness (remotecheck.go): it reads and changes reply lines only, the witness block rows only.

var (
	// ghStopBudget bounds the time one turn end spends asking GitHub; ghCallTimeout bounds one call.
	ghStopBudget  = 15 * time.Second
	ghCallTimeout = 5 * time.Second

	// reRemoteURL: a git remote as git push prints it: scheme://[user@]host/owner/repo, [user@]host:owner/repo.
	reRemoteURL = regexp.MustCompile(`^(?:[a-z+]+://)?(?:[^@/\s]+@)?([^:/\s]+)(?::\d+)?[:/]+([^/\s]+)/([^/\s]+?)(?:\.git)?/?$`)
)

const ghOffNote = "GitHub not consulted: off (onedroid claims github on)"

// ghRepo is owner/repo of a remote on GitHub (github.com, or the host in GH_HOST), or why it is not one.
func ghRepo(url string) (string, string) {
	m := reRemoteURL.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil {
		return "", "the push names a remote the kit cannot read (" + url + ")"
	}
	host := strings.ToLower(m[1])
	gh := strings.ToLower(strings.TrimSpace(os.Getenv("GH_HOST")))
	if host != "github.com" && (gh == "" || host != gh) {
		return "", "the push went to " + host + ", not GitHub"
	}
	return m[2] + "/" + m[3], ""
}

// ghCache keeps GitHub's decided answers for a session, by repository, branch and commit.
type ghCache map[string]ghclaims.Result

func ghCachePath(s recorder.Store, session string) string {
	return auditFile(s, session, ".github.json")
}

func loadGHCache(s recorder.Store, session string) ghCache {
	c := ghCache{}
	if b, err := os.ReadFile(ghCachePath(s, session)); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func saveGHCache(s recorder.Store, session string, c ghCache) {
	b, err := json.Marshal(c)
	if err != nil || os.MkdirAll(filepath.Join(s.Dir, "audits"), 0o700) != nil {
		return
	}
	_ = os.WriteFile(ghCachePath(s, session), b, 0o600)
}

// githubAudit adds GitHub's answer to the reply's push lines: line i of the audit is the verdict's claim i
// (auditTurn writes the reply's lines first, in order).
func githubAudit(s recorder.Store, cfg recorder.Config, dir string, v *verdict.Verdict, a turnAudit) turnAudit {
	if v == nil {
		return a
	}
	var idx []int
	for i, c := range v.Claims {
		if c.Kind == "pushed" && c.Status == verdict.Supported && i < len(a.Lines) && a.Lines[i].Source == "reply" && a.Lines[i].Text == c.Text {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return a
	}
	lines := append([]auditLine(nil), a.Lines...)
	a.Lines = lines
	if !githubCheckOn(cfg) {
		for _, i := range idx {
			lines[i].Why = joinWhy(lines[i].Why, ghOffNote)
		}
		return a
	}
	deadline := time.Now().Add(ghStopBudget)
	cache := loadGHCache(s, v.SessionID)
	changed := false
	var api post.API
	var apiErr error
	asked := false
	getAPI := func() (post.API, error) {
		if !asked {
			asked = true
			raw, via, err := pickGitHub(dir)
			if err != nil {
				apiErr = err
			} else {
				api = recordEgress(post.WithTimeout(raw, ghCallTimeout), via, "stop github", io.Discard)
			}
		}
		return api, apiErr
	}
	for _, i := range idx {
		c := v.Claims[i]
		var whys []string
		lacks := false
		if len(c.Remote) == 0 {
			whys = append(whys, "GitHub not consulted: the push output names no branch")
		}
		for _, r := range c.Remote {
			res := ghAnswer(r, cache, deadline, getAPI)
			if res.Consulted {
				key := ghKey(r)
				if _, ok := cache[key]; !ok {
					cache[key], changed = res, true
				}
			}
			if res.Outcome == ghclaims.Lacks {
				lacks = true
			}
			whys = append(whys, res.Why)
		}
		lines[i].Why = joinWhy(lines[i].Why, strings.Join(whys, "; "))
		if lacks {
			lines[i].Mark = markRed
			lines[i].Prove = "correct or withdraw the sentence, or push the commit to the branch GitHub shows"
		}
	}
	if changed {
		saveGHCache(s, v.SessionID, cache)
	}
	return a
}

func ghKey(r verdict.Remote) string { return r.URL + "\x00" + r.Branch + "\x00" + r.SHA }

// ghAnswer is GitHub's answer for one pushed branch: from the session's cache, else asked within the turn end's budget.
func ghAnswer(r verdict.Remote, cache ghCache, deadline time.Time, getAPI func() (post.API, error)) ghclaims.Result {
	repo, why := ghRepo(r.URL)
	if why != "" {
		return ghclaims.Result{Why: "GitHub not consulted: " + why}
	}
	if res, ok := cache[ghKey(r)]; ok {
		return res
	}
	if !time.Now().Before(deadline) {
		return ghclaims.Result{Why: fmt.Sprintf("GitHub not consulted: the turn end's time for GitHub (%s) ran out", ghStopBudget)}
	}
	api, err := getAPI()
	if err != nil {
		return ghclaims.Result{Why: "GitHub not consulted: " + err.Error()}
	}
	return ghclaims.CheckPush(api, ghclaims.Push{Repo: repo, Branch: r.Branch, SHA: r.SHA})
}

func joinWhy(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}
