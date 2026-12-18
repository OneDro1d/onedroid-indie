// Package post writes Valor's PR comment from the developer's machine:
// for repositories with no Actions minutes or with [skip ci]. It reads the
// PR's own commits from GitHub, builds the report (internal/report) and creates or updates
// one comment: its own, found by the marker at its start and the signed-in account as author.
//
// It talks to GitHub through the `gh` CLI (the developer's own sign-in), or, without gh,
// through the REST API with a token from GH_TOKEN or GITHUB_TOKEN. Tokens are read from the
// environment for the call only; Valor never stores one.
package post

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// API is the slice of GitHub's REST API post needs.
type API interface {
	Do(method, path string, body []byte) ([]byte, error)
}

// ---------- through gh ----------

// GH calls `gh api`. Each call has a deadline (Timeout, GHDefaultTimeout when zero), past which gh is killed.
type GH struct {
	Dir     string
	Timeout time.Duration
}

// GHDefaultTimeout bounds a `gh api` call that names no deadline of its own.
var GHDefaultTimeout = 30 * time.Second

// ViaGH names the gh way out in the egress log.
const ViaGH = "gh"

// Do runs one `gh api` call.
func (g GH) Do(method, path string, body []byte) ([]byte, error) {
	args := []string{"api", "-X", method, "-H", "Accept: application/vnd.github+json", path}
	if body != nil {
		args = append(args, "--input", "-")
	}
	timeout := g.Timeout
	if timeout <= 0 {
		timeout = GHDefaultTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.WaitDelay = time.Second // a child gh left holding the pipes cannot hold the call past the deadline
	cmd.Dir = g.Dir
	if body != nil {
		cmd.Stdin = bytes.NewReader(body)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("gh api %s %s: no answer within the %s deadline", method, path, timeout)
		}
		stderr := strings.TrimSpace(errb.String())
		msg := fmt.Sprintf("gh api %s %s: %v: %s", method, path, err, stderr)
		if code := ghStatus(stderr); code != 0 {
			return nil, &StatusError{Method: method, Path: path, Code: code, Text: stderr, msg: msg}
		}
		return nil, errors.New(msg)
	}
	return out.Bytes(), nil
}

// ---------- through the REST API ----------

// HTTP calls the REST API with a token held for the call only.
type HTTP struct {
	Base   string // https://api.github.com by default
	Token  string
	Client *http.Client
}

// Do makes one request.
func (h HTTP) Do(method, path string, body []byte) ([]byte, error) {
	base := h.Base
	if base == "" {
		base = "https://api.github.com"
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, strings.TrimRight(base, "/")+"/"+strings.TrimLeft(path, "/"), rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "token "+h.Token) // GitHub's token scheme
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c := h.Client
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode >= 300 {
		return nil, &StatusError{Method: method, Path: path, Code: resp.StatusCode, Text: resp.Status}
	}
	return b, nil
}

// Pick chooses gh when it is installed, else the REST API with a token from the
// environment, else says what to do.
func Pick(dir string) (API, string, error) {
	if _, err := exec.LookPath("gh"); err == nil {
		return GH{Dir: dir}, "gh", nil
	}
	for _, v := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if t := strings.TrimSpace(os.Getenv(v)); t != "" {
			return HTTP{Token: t}, "the GitHub API with $" + v, nil
		}
	}
	return nil, "", errors.New("no way to reach GitHub: install gh and run `gh auth login`, or set GH_TOKEN for this command")
}

// ---------- the repository and the PR ----------

var reRemote = regexp.MustCompile(`github\.com[:/]([^/\s]+)/([^/\s]+?)(?:\.git)?/?$`)

// RepoFromRemote reads owner/name from a GitHub remote URL.
func RepoFromRemote(url string) (string, bool) {
	m := reRemote.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil {
		return "", false
	}
	return m[1] + "/" + m[2], true
}

// PR is what post reads of a pull request.
type PR struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Head   struct {
		SHA string `json:"sha"`
		Ref string `json:"ref"`
	} `json:"head"`
	State string `json:"state"`
}

// GetPR reads a PR.
func GetPR(api API, repo string, n int) (PR, error) {
	var pr PR
	b, err := api.Do("GET", fmt.Sprintf("repos/%s/pulls/%d", repo, n), nil)
	if err != nil {
		return pr, err
	}
	return pr, json.Unmarshal(b, &pr)
}

// FindPR is the open PR whose head is branch, or 0.
func FindPR(api API, repo, branch string) (int, error) {
	owner := strings.SplitN(repo, "/", 2)[0]
	// url.Values escapes the branch: a name holding & or # must stay one value, not add a parameter or cut the query off.
	q := url.Values{"state": {"open"}, "head": {owner + ":" + branch}, "per_page": {"5"}}
	b, err := api.Do("GET", fmt.Sprintf("repos/%s/pulls?%s", repo, q.Encode()), nil)
	if err != nil {
		return 0, err
	}
	var prs []PR
	if err := json.Unmarshal(b, &prs); err != nil {
		return 0, err
	}
	if len(prs) == 0 {
		return 0, nil
	}
	return prs[0].Number, nil
}

// CommitOf is one commit as the PR commits list gives it.
type CommitOf struct {
	SHA    string `json:"sha"`
	Commit struct {
		Message string `json:"message"`
		Author  struct {
			Name string    `json:"name"`
			Date time.Time `json:"date"`
		} `json:"author"`
		Committer struct {
			Date time.Time `json:"date"`
		} `json:"committer"`
	} `json:"commit"`
}

// Commits reads a PR's commits (GitHub lists at most 250).
func Commits(api API, repo string, n int) ([]CommitOf, error) {
	var all []CommitOf
	for page := 1; page <= 10; page++ {
		b, err := api.Do("GET", fmt.Sprintf("repos/%s/pulls/%d/commits?per_page=100&page=%d", repo, n, page), nil)
		if err != nil {
			return nil, err
		}
		var cs []CommitOf
		if err := json.Unmarshal(b, &cs); err != nil {
			return nil, err
		}
		all = append(all, cs...)
		if len(cs) < 100 {
			break
		}
	}
	return all, nil
}

type comment struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
	User struct {
		Login string `json:"login"`
	} `json:"user"`
}

// Login is the GitHub account the API acts as, or "" when it can't say (a GitHub Actions
// token has no /user).
func Login(api API) string {
	b, err := api.Do("GET", "user", nil)
	if err != nil {
		return ""
	}
	var u struct {
		Login string `json:"login"`
	}
	if json.Unmarshal(b, &u) != nil {
		return ""
	}
	return u.Login
}

// FindComment is the id of Valor's own comment, or 0: one that starts with marker and was
// written by login. A comment by anyone else that quotes the marker is never taken for it
// (an update would overwrite their text with a maintainer's token, or fail with 403). With no
// login, nothing matches and Upsert adds a new comment.
func FindComment(api API, repo string, n int, marker, login string) (int64, error) {
	if login == "" {
		return 0, nil
	}
	for page := 1; page <= 30; page++ {
		b, err := api.Do("GET", fmt.Sprintf("repos/%s/issues/%d/comments?per_page=100&page=%d", repo, n, page), nil)
		if err != nil {
			return 0, err
		}
		var cs []comment
		if err := json.Unmarshal(b, &cs); err != nil {
			return 0, err
		}
		for _, c := range cs {
			if strings.HasPrefix(strings.TrimSpace(c.Body), marker) && strings.EqualFold(c.User.Login, login) {
				return c.ID, nil
			}
		}
		if len(cs) < 100 {
			break
		}
	}
	return 0, nil
}

// Upsert creates the comment, or updates the one found (Valor's own, by the same account); it
// answers the comment's URL and whether it was new.
func Upsert(api API, repo string, n int, marker, body string) (string, bool, error) {
	id, err := FindComment(api, repo, n, marker, Login(api))
	if err != nil {
		return "", false, err
	}
	payload, _ := json.Marshal(map[string]string{"body": body})
	var b []byte
	created := id == 0
	if created {
		b, err = api.Do("POST", fmt.Sprintf("repos/%s/issues/%d/comments", repo, n), payload)
	} else {
		b, err = api.Do("PATCH", fmt.Sprintf("repos/%s/issues/comments/%d", repo, id), payload)
	}
	if err != nil {
		return "", false, err
	}
	var c struct {
		HTMLURL string `json:"html_url"`
	}
	_ = json.Unmarshal(b, &c)
	return c.HTMLURL, created, nil
}

// Argus is the outcome of the repository's scenario-test check on a commit: a check run whose
// name starts with "Argus" (the name those workflows already use, so it stays), as "passed (name)",
// "failure (name)", "name: in_progress" or "not run" when there is none.
func Argus(api API, repo, sha string) string {
	if sha == "" {
		return "not run"
	}
	b, err := api.Do("GET", fmt.Sprintf("repos/%s/commits/%s/check-runs?per_page=100", repo, sha), nil)
	if err != nil {
		return "not run"
	}
	var r struct {
		CheckRuns []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"check_runs"`
	}
	if json.Unmarshal(b, &r) != nil {
		return "not run"
	}
	for _, c := range r.CheckRuns {
		if strings.HasPrefix(c.Name, "Argus") {
			switch {
			case c.Status != "completed":
				return c.Name + ": " + c.Status
			case c.Conclusion == "success":
				return "passed (" + c.Name + ")"
			default:
				return c.Conclusion + " (" + c.Name + ")"
			}
		}
	}
	return "not run"
}
